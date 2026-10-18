package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/aggregator"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/control"
	"github.com/FirPic/niflheimd/internal/engine"
	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/fanctl"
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
}

type noopRestorer struct{}

func (noopRestorer) RestoreAuto(context.Context) error { return nil }

type session struct {
	d           Deps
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
	s.start(runCtx)

	err := s.lifecycle(ctx)
	cancel()

	if errors.Is(err, errStopped) {
		err = nil
	}
	if rerr := failsafe.RestoreNow(s.restorer()); rerr != nil {
		err = errors.Join(err, rerr)
	}
	return err
}

func (s *session) restorer() failsafe.Restorer {
	if s.d.DryRun {
		return noopRestorer{}
	}
	return s.d.Fan
}

func (s *session) start(ctx context.Context) {
	readings := make(chan sensor.Reading, 64)
	names := make([]string, 0, len(s.d.Sensors))
	for _, spec := range s.d.Sensors {
		names = append(names, spec.Sensor.Name())
	}
	hardLimits := make(map[string]int, len(s.d.Curves))
	for name, curve := range s.d.Curves {
		hardLimits[name] = curve.HardLimitCelsius
	}
	checkEvery := max(s.d.SensorTimeout/3, minCheckInterval)

	go func() {
		defer failsafe.Guard(s.restorer())
		s.agg.Run(ctx, readings, names, hardLimits, s.d.SensorTimeout, checkEvery, s.emergencies)
	}()
	for _, spec := range s.d.Sensors {
		go func() {
			defer failsafe.Guard(s.restorer())
			sensor.Run(ctx, spec.Sensor, spec.Interval, spec.Window, readings)
		}()
	}
}

func (s *session) lifecycle(ctx context.Context) error {
	if err := s.stabilize(ctx); err != nil {
		return err
	}
	if !s.d.DryRun {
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
	loop := control.New(s.agg, engine.NewArbiter(s.d.Curves, s.d.HysteresisPWM), s.d.Fan, s.d.DryRun)
	ticker := time.NewTicker(s.d.Tick)
	defer ticker.Stop()

	for {
		if _, err := loop.Tick(ctx); err != nil {
			if ctx.Err() != nil {
				return errStopped
			}
			return err
		}
		s.notify("WATCHDOG=1")
		if err := s.waitFor(ctx, ticker.C); err != nil {
			s.notifyIfStopped(err)
			return err
		}
	}
}

func (s *session) notifyIfStopped(err error) {
	if errors.Is(err, errStopped) {
		s.notify("STOPPING=1")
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
