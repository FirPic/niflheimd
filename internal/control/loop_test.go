package control

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/aggregator"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/engine"
)

type fakeSnap map[string]aggregator.State

func (f fakeSnap) Snapshot() map[string]aggregator.State { return f }

type fakeFan struct {
	calls []int
	err   error
}

func (f *fakeFan) SetPWM(_ context.Context, percent int) error {
	f.calls = append(f.calls, percent)
	return f.err
}

func curves() config.CurvesConfig {
	return config.CurvesConfig{
		"cpu":  {HardLimitCelsius: 80, Steps: map[int]int{40: 20, 55: 30, 70: 60}},
		"disk": {HardLimitCelsius: 55, Steps: map[int]int{35: 20, 40: 30, 45: 50}},
	}
}

func state(value int, curve string) aggregator.State {
	return aggregator.State{Value: value, CurveName: curve, Timestamp: time.Now()}
}

func newLoop(snap fakeSnap, fan *fakeFan, dryRun bool) *Loop {
	return New(snap, engine.NewArbiter(curves(), 4), fan, dryRun)
}

func TestTick_WorstPerCurve(t *testing.T) {
	fan := &fakeFan{}
	loop := newLoop(fakeSnap{"a": state(50, "cpu"), "b": state(70, "cpu")}, fan, false)

	pwm, err := loop.Tick(context.Background())
	if err != nil || pwm != 60 {
		t.Fatalf("Tick = %d, %v; want 60, nil (worst reading 70 on the cpu curve)", pwm, err)
	}
	if len(fan.calls) != 1 || fan.calls[0] != 60 {
		t.Errorf("SetPWM calls = %v, want [60]", fan.calls)
	}
}

func TestTick_MaxAcrossCurves(t *testing.T) {
	fan := &fakeFan{}
	loop := newLoop(fakeSnap{"cpu0": state(55, "cpu"), "sda": state(45, "disk")}, fan, false)

	pwm, err := loop.Tick(context.Background())
	if err != nil || pwm != 50 {
		t.Fatalf("Tick = %d, %v; want 50, nil (disk curve is higher than cpu's 30)", pwm, err)
	}
}

func TestTick_DryRunDoesNotWrite(t *testing.T) {
	fan := &fakeFan{}
	loop := newLoop(fakeSnap{"a": state(70, "cpu")}, fan, true)

	pwm, err := loop.Tick(context.Background())
	if err != nil || pwm != 60 {
		t.Fatalf("Tick = %d, %v; want 60, nil", pwm, err)
	}
	if len(fan.calls) != 0 {
		t.Errorf("dry-run called SetPWM %v, want no call", fan.calls)
	}
}

func TestTick_SetPWMError(t *testing.T) {
	boom := errors.New("bmc refused")
	fan := &fakeFan{err: boom}
	loop := newLoop(fakeSnap{"a": state(70, "cpu")}, fan, false)

	if _, err := loop.Tick(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap the SetPWM error", err)
	}
}

func TestTick_EmptySnapshotErrors(t *testing.T) {
	loop := newLoop(fakeSnap{}, &fakeFan{}, false)
	if _, err := loop.Tick(context.Background()); err == nil {
		t.Error("expected an error with no sensor data, got nil")
	}
}

func TestLoop_ApplyChangesCurvesAndDryRun(t *testing.T) {
	fan := &fakeFan{}
	loop := newLoop(fakeSnap{"a": state(60, "cpu")}, fan, false)

	steeper := config.CurvesConfig{"cpu": {HardLimitCelsius: 80, Steps: map[int]int{40: 20, 55: 90}}}
	loop.Apply(steeper, 4, true)

	pwm, err := loop.Tick(context.Background())
	if err != nil || pwm != 90 {
		t.Fatalf("Tick = %d, %v; want 90 from the new curve", pwm, err)
	}
	if len(fan.calls) != 0 {
		t.Errorf("dry-run after Apply called SetPWM %v, want no call", fan.calls)
	}
}
