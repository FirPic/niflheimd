// Package control turns the aggregator's latest readings into a fan speed.
package control

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/FirPic/niflheimd/internal/aggregator"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/engine"
)

// Snapshotter exposes the latest reading of every sensor.
type Snapshotter interface {
	Snapshot() map[string]aggregator.State
}

// Fan applies a fan speed.
type Fan interface {
	SetPWM(ctx context.Context, percent int) error
}

// Loop computes and applies one PWM per Tick. It is owned by a single
// goroutine because the arbiter keeps hysteresis state.
type Loop struct {
	snap   Snapshotter
	arb    *engine.Arbiter
	fan    Fan
	dryRun bool
}

// New returns a Loop; in dry-run mode it logs instead of calling fan.
func New(snap Snapshotter, arb *engine.Arbiter, fan Fan, dryRun bool) *Loop {
	return &Loop{snap: snap, arb: arb, fan: fan, dryRun: dryRun}
}

// Tick arbitrates the current readings into a PWM and applies it.
func (l *Loop) Tick(ctx context.Context) (int, error) {
	readings := make(map[string]int)
	sensorCurve := make(map[string]string)
	for name, st := range l.snap.Snapshot() {
		readings[name] = st.Value
		sensorCurve[name] = st.CurveName
	}

	pwm, err := l.arb.CalculatePWM(engine.WorstPerCurve(readings, sensorCurve))
	if err != nil {
		return 0, fmt.Errorf("calculate pwm: %w", err)
	}

	if l.dryRun {
		slog.Info("dry-run: would set PWM", "pwm", pwm)
		return pwm, nil
	}
	if err := l.fan.SetPWM(ctx, pwm); err != nil {
		return 0, fmt.Errorf("set pwm %d: %w", pwm, err)
	}
	return pwm, nil
}

// CurvePWMs returns what each curve asked for in the last Tick.
func (l *Loop) CurvePWMs() map[string]int { return l.arb.CurvePWMs() }

// Apply swaps the curves, hysteresis and dry-run flag between ticks, keeping
// the arbiter's last PWM. It must be called from the goroutine that calls Tick.
func (l *Loop) Apply(curves config.CurvesConfig, hysteresisPercent int, dryRun bool) {
	l.arb.Reconfigure(curves, hysteresisPercent)
	l.dryRun = dryRun
}
