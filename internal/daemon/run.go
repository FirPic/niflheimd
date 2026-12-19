package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/FirPic/niflheimd/internal/aggregator"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/control"
	"github.com/FirPic/niflheimd/internal/engine"
	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/metrics"
	"github.com/FirPic/niflheimd/internal/sensor"
)

const (
	minCheckInterval = 10 * time.Millisecond
	reportPollEvery  = 10 * time.Millisecond
)

// errStopped marks a shutdown requested through the context.
var errStopped = errors.New("stopped")

// SensorSpec is a sensor with its polling settings.
type SensorSpec struct {
	Sensor   sensor.Sensor
	Interval time.Duration
	Window   int
}

// Deps is everything Run needs; it carries no hardware access of its own.
type Deps struct {
	Fan           fanctl.FanController
	Sensors       []SensorSpec
	Curves        config.CurvesConfig
	HysteresisPWM int
	DryRun        bool
	Tick          time.Duration
	Stabilization time.Duration
	SensorTimeout time.Duration
	Notify        func(state string) error
	// Reloads delivers settings changed at runtime; nil means none.
	Reloads <-chan Reload
	// Metrics receives the daemon's gauges and counters; nil means none.
	Metrics *metrics.Registry
}

// Reload carries the settings a SIGHUP can change in the control loop.
type Reload struct {
	Curves        config.CurvesConfig
	HysteresisPWM int
	DryRun        bool
}

type session struct {
	d           Deps
	dryRun      atomic.Bool
	agg         *aggregator.Aggregator
	emergencies chan aggregator.EmergencyReason
}

// Run keeps the BMC in automatic mode while sensors stabilize, then drives
// the fans until ctx is done or something goes wrong. Every exit after the
// initial probe hands control back to the BMC, unless dry-run.
func Run(ctx context.Context, d Deps) error {
	if d.Notify == nil {
		d.Notify = func(string) error { return nil }
	}
	if !d.DryRun {
		if err := d.Fan.Probe(ctx); err != nil {
			return fmt.Errorf("probe BMC fan commands: %w", err)
		}
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	s := &session{d: d, agg: aggregator.New(), emergencies: make(chan aggregator.EmergencyReason, 8)}
	s.dryRun.Store(d.DryRun)
	s.instrument()
	s.start(runCtx)
	// The control loop runs on this goroutine. A panic in the bus worker cannot
	// be handled here, the bus is what restores: ExecStopPost covers it.
	defer failsafe.Guard(s.restorer())

	err := s.lifecycle(ctx)
	cancel()

	if errors.Is(err, errStopped) {
		s.notify("STOPPING=1")
		err = nil
	}
	if rerr := failsafe.RestoreNow(s.restorer()); rerr != nil {
		err = errors.Join(err, rerr)
	}
	return err
}

// liveRestorer restores auto mode unless the session is in dry-run at call time.
type liveRestorer struct{ s *session }

func (r liveRestorer) RestoreAuto(ctx context.Context) error {
	if r.s.dryRun.Load() {
		return nil
	}
	return r.s.d.Fan.RestoreAuto(ctx)
}

func (s *session) restorer() failsafe.Restorer { return liveRestorer{s} }

func (s *session) start(ctx context.Context) {
	readings := make(chan sensor.Reading, 64)
	names := make([]string, 0, len(s.d.Sensors))
	for _, spec := range s.d.Sensors {
		names = append(names, spec.Sensor.Name())
	}
	hardLimits := hardLimitsOf(s.d.Curves)
	checkEvery := max(s.d.SensorTimeout/3, minCheckInterval)

	go func() {
		defer failsafe.Guard(s.restorer())
		s.agg.Run(ctx, readings, names, hardLimits, s.d.SensorTimeout, checkEvery, s.emergencies)
	}()
	for _, spec := range s.d.Sensors {
		go func() {
			defer failsafe.Guard(s.restorer())
			sensor.Run(ctx, countedSensor{spec.Sensor, s}, spec.Interval, spec.Window, readings)
		}()
	}
}

func (s *session) lifecycle(ctx context.Context) error {
	if err := s.stabilize(ctx); err != nil {
		return err
	}
	if !s.dryRun.Load() {
		if err := s.d.Fan.EnterManual(ctx); err != nil {
			return fmt.Errorf("enter manual mode: %w", err)
		}
	}
	s.notify("READY=1")
	return s.control(ctx)
}

// stabilize waits out the stabilization delay, then until every sensor has
// reported. The aggregator's watchdog ends the wait if one never does.
func (s *session) stabilize(ctx context.Context) error {
	timer := time.NewTimer(s.d.Stabilization)
	defer timer.Stop()
	if err := s.waitFor(ctx, timer.C); err != nil {
		return err
	}

	ticker := time.NewTicker(reportPollEvery)
	defer ticker.Stop()
	for len(s.agg.Snapshot()) < len(s.d.Sensors) {
		if err := s.waitFor(ctx, ticker.C); err != nil {
			return err
		}
	}
	return nil
}

// waitFor blocks until tick fires, ctx is done, or an emergency arrives.
func (s *session) waitFor(ctx context.Context, tick <-chan time.Time) error {
	select {
	case <-tick:
		return nil
	case <-ctx.Done():
		return errStopped
	case e := <-s.emergencies:
		return emergencyError(e)
	}
}

func (s *session) control(ctx context.Context) error {
	loop := control.New(s.agg, engine.NewArbiter(s.d.Curves, s.d.HysteresisPWM), s.d.Fan, s.dryRun.Load())
	ticker := time.NewTicker(s.d.Tick)
	defer ticker.Stop()

	if err := s.applyPendingReload(ctx, loop); err != nil {
		return err
	}
	for {
		pwm, err := loop.Tick(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return errStopped
			}
			return err
		}
		s.recordTick(pwm, loop.CurvePWMs())
		s.notify("WATCHDOG=1")
		if err := s.waitTick(ctx, loop, ticker.C); err != nil {
			return err
		}
	}
}

func (s *session) notify(state string) {
	if err := s.d.Notify(state); err != nil {
		slog.Warn("sd_notify failed", "state", state, "error", err)
	}
}

func emergencyError(e aggregator.EmergencyReason) error {
	return fmt.Errorf("emergency (%s) on %s: %s", e.Kind, e.Sensor, e.Detail)
}

func hardLimitsOf(curves config.CurvesConfig) map[string]int {
	limits := make(map[string]int, len(curves))
	for name, curve := range curves {
		limits[name] = curve.HardLimitCelsius
	}
	return limits
}

// waitTick blocks until the next tick, applying any reload that arrives meanwhile.
func (s *session) waitTick(ctx context.Context, loop *control.Loop, tick <-chan time.Time) error {
	for {
		select {
		case <-tick:
			return nil
		case <-ctx.Done():
			return errStopped
		case e := <-s.emergencies:
			return emergencyError(e)
		case r := <-s.d.Reloads:
			if err := s.applyReload(ctx, loop, r); err != nil {
				return err
			}
		}
	}
}

func (s *session) applyPendingReload(ctx context.Context, loop *control.Loop) error {
	select {
	case r := <-s.d.Reloads:
		return s.applyReload(ctx, loop, r)
	default:
		return nil
	}
}

func (s *session) applyReload(ctx context.Context, loop *control.Loop, r Reload) error {
	s.agg.SetHardLimits(hardLimitsOf(r.Curves))
	s.recordHardLimits(r.Curves)
	if r.DryRun != s.dryRun.Load() {
		if err := s.switchMode(ctx, r.DryRun); err != nil {
			return err
		}
	}
	loop.Apply(r.Curves, r.HysteresisPWM, s.dryRun.Load())
	slog.Info("configuration reloaded", "dry_run", s.dryRun.Load())
	return nil
}

// switchMode moves between dry-run and live control. Leaving live control
// hands the fans back to the BMC first; entering it probes and takes manual
// control before the next write.
func (s *session) switchMode(ctx context.Context, toDryRun bool) error {
	if toDryRun {
		if err := failsafe.RestoreNow(s.d.Fan); err != nil {
			return fmt.Errorf("switch to dry-run: %w", err)
		}
		s.dryRun.Store(true)
		return nil
	}
	if err := s.d.Fan.Probe(ctx); err != nil {
		return fmt.Errorf("switch to live control: probe: %w", err)
	}
	// Live from here on: the BMC may apply EnterManual even when the call
	// fails, and the exit path must then restore auto mode.
	s.dryRun.Store(false)
	if err := s.d.Fan.EnterManual(ctx); err != nil {
		return fmt.Errorf("switch to live control: %w", err)
	}
	return nil
}
