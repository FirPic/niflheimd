package daemon

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
)

type fakeFan struct {
	mu       sync.Mutex
	calls    []string
	probeErr error
	pwmErr   error
	pwmSeen  chan struct{}
}

func newFakeFan() *fakeFan { return &fakeFan{pwmSeen: make(chan struct{}, 64)} }

func (f *fakeFan) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakeFan) Calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.calls)
}

func (f *fakeFan) Probe(context.Context) error { f.record("Probe"); return f.probeErr }
func (f *fakeFan) EnterManual(context.Context) error {
	f.record("EnterManual")
	return nil
}
func (f *fakeFan) RestoreAuto(context.Context) error { f.record("RestoreAuto"); return nil }
func (f *fakeFan) SetPWM(_ context.Context, p int) error {
	f.record(fmt.Sprintf("SetPWM(%d)", p))
	f.pwmSeen <- struct{}{}
	return f.pwmErr
}

type fakeSensor struct {
	name  string
	value int
	fail  bool
}

func (s fakeSensor) Name() string      { return s.name }
func (s fakeSensor) CurveName() string { return "cpu" }
func (s fakeSensor) Poll(context.Context) (int, error) {
	if s.fail {
		return 0, errors.New("eio")
	}
	return s.value, nil
}

type notifications struct {
	mu    sync.Mutex
	items []string
}

func (n *notifications) Notify(state string) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.items = append(n.items, state)
	return nil
}

func (n *notifications) List() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	return slices.Clone(n.items)
}

func deps(fan *fakeFan, n *notifications, sensors ...fakeSensor) Deps {
	var specs []SensorSpec
	for _, s := range sensors {
		specs = append(specs, SensorSpec{Sensor: s, Interval: 5 * time.Millisecond, Window: 1})
	}
	return Deps{
		Fan:     fan,
		Sensors: specs,
		Curves: config.CurvesConfig{
			"cpu": {HardLimitCelsius: 80, Steps: map[int]int{40: 20, 55: 30, 70: 60}},
		},
		HysteresisPWM: 4,
		Tick:          10 * time.Millisecond,
		Stabilization: 30 * time.Millisecond,
		SensorTimeout: 100 * time.Millisecond,
		Notify:        n.Notify,
	}
}

func runAsync(ctx context.Context, d Deps) <-chan error {
	done := make(chan error, 1)
	go func() { done <- Run(ctx, d) }()
	return done
}

func wait(t *testing.T, done <-chan error) error {
	t.Helper()
	select {
	case err := <-done:
		return err
	case <-time.After(3 * time.Second):
		t.Fatal("Run did not return")
		return nil
	}
}

func hasPrefix(calls []string, prefix string) bool {
	return slices.ContainsFunc(calls, func(c string) bool { return strings.HasPrefix(c, prefix) })
}

func TestRun_HappyPath(t *testing.T) {
	fan, n := newFakeFan(), &notifications{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, deps(fan, n, fakeSensor{name: "cpu0", value: 60}))

	<-fan.pwmSeen
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := fan.Calls()
	if calls[0] != "Probe" || calls[1] != "EnterManual" || !hasPrefix(calls, "SetPWM(") || calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want Probe, EnterManual, SetPWM..., RestoreAuto", calls)
	}
	got := n.List()
	if got[0] != "READY=1" || got[len(got)-1] != "STOPPING=1" || !slices.Contains(got, "WATCHDOG=1") {
		t.Errorf("notifications = %v, want READY=1 first, WATCHDOG=1, STOPPING=1 last", got)
	}
}

func TestRun_HardLimitDuringStabilization(t *testing.T) {
	fan := newFakeFan()
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 85})
	d.Stabilization = 500 * time.Millisecond

	err := wait(t, runAsync(context.Background(), d))
	if err == nil || !strings.Contains(err.Error(), "cpu0") {
		t.Fatalf("err = %v, want an emergency naming cpu0", err)
	}
	calls := fan.Calls()
	if slices.Contains(calls, "EnterManual") || calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want RestoreAuto and no EnterManual", calls)
	}
}

func TestRun_DeadSensorNeverEntersManual(t *testing.T) {
	fan := newFakeFan()
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", fail: true})

	if err := wait(t, runAsync(context.Background(), d)); err == nil {
		t.Fatal("expected an error for a sensor that never reports, got nil")
	}
	if slices.Contains(fan.Calls(), "EnterManual") {
		t.Errorf("calls = %v, EnterManual must never be sent", fan.Calls())
	}
}

func TestRun_SetPWMFailureRestoresAuto(t *testing.T) {
	fan := newFakeFan()
	fan.pwmErr = errors.New("bmc refused")

	err := wait(t, runAsync(context.Background(), deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})))
	if !errors.Is(err, fan.pwmErr) {
		t.Fatalf("err = %v, want it to wrap the SetPWM error", err)
	}
	calls := fan.Calls()
	if calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want RestoreAuto last", calls)
	}
}

func TestRun_ProbeFailureSendsNothingElse(t *testing.T) {
	fan := newFakeFan()
	fan.probeErr = errors.New("firmware rejects")

	err := wait(t, runAsync(context.Background(), deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})))
	if !errors.Is(err, fan.probeErr) {
		t.Fatalf("err = %v, want it to wrap the Probe error", err)
	}
	if calls := fan.Calls(); !slices.Equal(calls, []string{"Probe"}) {
		t.Errorf("calls = %v, want exactly [Probe]", calls)
	}
}

func TestRun_CancelDuringStabilization(t *testing.T) {
	fan := newFakeFan()
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.Stabilization = 500 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(5*time.Millisecond, cancel)

	if err := wait(t, runAsync(ctx, d)); err != nil {
		t.Fatalf("Run: %v, want nil on a clean shutdown", err)
	}
	calls := fan.Calls()
	if slices.Contains(calls, "EnterManual") || calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want RestoreAuto and no EnterManual", calls)
	}
}

func TestRun_DryRunWritesNothing(t *testing.T) {
	fan := newFakeFan()
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.DryRun = true
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	if err := wait(t, runAsync(ctx, d)); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if calls := fan.Calls(); len(calls) != 0 {
		t.Errorf("dry-run made BMC calls %v, want none", calls)
	}
}
