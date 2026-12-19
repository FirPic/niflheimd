package daemon

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/metrics"
)

type fakeFan struct {
	mu       sync.Mutex
	calls    []string
	probeErr error
	pwmErr   error
	pwmSeen  chan struct{}
	pwmPanic bool
	enterErr error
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
	return f.enterErr
}
func (f *fakeFan) RestoreAuto(context.Context) error { f.record("RestoreAuto"); return nil }
func (f *fakeFan) SetPWM(_ context.Context, p int) error {
	f.record(fmt.Sprintf("SetPWM(%d)", p))
	if f.pwmPanic {
		panic("boom")
	}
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

func steepCurves(hardLimit int) config.CurvesConfig {
	return config.CurvesConfig{"cpu": {HardLimitCelsius: hardLimit, Steps: map[int]int{40: 20, 55: 90}}}
}

func waitForCall(t *testing.T, fan *fakeFan, call string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if slices.Contains(fan.Calls(), call) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("call %q never happened; calls = %v", call, fan.Calls())
}

func TestRun_ReloadChangesCurves(t *testing.T) {
	fan := newFakeFan()
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.Reloads = reloads
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, d)

	<-fan.pwmSeen
	reloads <- Reload{Curves: steepCurves(80), HysteresisPWM: 4}
	waitForCall(t, fan, "SetPWM(90)")
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRun_ReloadLowersHardLimit(t *testing.T) {
	fan := newFakeFan()
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.Reloads = reloads
	done := runAsync(context.Background(), d)

	<-fan.pwmSeen
	reloads <- Reload{Curves: steepCurves(50), HysteresisPWM: 4}

	err := wait(t, done)
	if err == nil || !strings.Contains(err.Error(), "cpu0") {
		t.Fatalf("err = %v, want a hard-limit emergency on cpu0", err)
	}
	calls := fan.Calls()
	if calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want RestoreAuto last", calls)
	}
}

func TestRun_ReloadToDryRunRestoresAuto(t *testing.T) {
	fan := newFakeFan()
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.Reloads = reloads
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, d)

	<-fan.pwmSeen
	reloads <- Reload{Curves: steepCurves(80), HysteresisPWM: 4, DryRun: true}
	waitForCall(t, fan, "RestoreAuto")
	time.Sleep(60 * time.Millisecond)
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := fan.Calls()
	restoreAt := slices.Index(calls, "RestoreAuto")
	for _, c := range calls[restoreAt:] {
		if strings.HasPrefix(c, "SetPWM(") {
			t.Fatalf("calls = %v, SetPWM after switching to dry-run", calls)
		}
	}
}

func TestRun_ReloadToLiveEntersManual(t *testing.T) {
	fan := newFakeFan()
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.DryRun = true
	d.Reloads = reloads
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, d)

	time.Sleep(80 * time.Millisecond)
	if calls := fan.Calls(); len(calls) != 0 {
		t.Fatalf("dry-run made BMC calls %v before the reload", calls)
	}
	reloads <- Reload{Curves: steepCurves(80), HysteresisPWM: 4}
	<-fan.pwmSeen
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}

	calls := fan.Calls()
	if calls[0] != "Probe" || calls[1] != "EnterManual" || !strings.HasPrefix(calls[2], "SetPWM(") {
		t.Errorf("calls = %v, want Probe, EnterManual, SetPWM...", calls)
	}
}

func TestRun_ReloadDuringStabilizationIsKept(t *testing.T) {
	fan := newFakeFan()
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.Stabilization = 150 * time.Millisecond
	d.Reloads = reloads
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, d)

	reloads <- Reload{Curves: steepCurves(80), HysteresisPWM: 4}
	time.Sleep(60 * time.Millisecond)
	if slices.Contains(fan.Calls(), "EnterManual") {
		t.Fatal("EnterManual was sent before the stabilization delay")
	}
	waitForCall(t, fan, "SetPWM(90)")
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}
}

func TestRun_PanicInControlLoopRestoresAuto(t *testing.T) {
	fan := newFakeFan()
	fan.pwmPanic = true
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})

	recovered := func() (v any) {
		defer func() { v = recover() }()
		_ = Run(context.Background(), d)
		return nil
	}()

	if recovered != "boom" {
		t.Fatalf("recovered %v, want the original panic", recovered)
	}
	if calls := fan.Calls(); calls[len(calls)-1] != "RestoreAuto" {
		t.Errorf("calls = %v, want RestoreAuto last", calls)
	}
}

// The BMC may have applied EnterManual even though the reply was lost.
func TestRun_FailedSwitchToLiveRestoresAuto(t *testing.T) {
	fan := newFakeFan()
	fan.enterErr = errors.New("reply lost")
	reloads := make(chan Reload, 1)
	d := deps(fan, &notifications{}, fakeSensor{name: "cpu0", value: 60})
	d.DryRun = true
	d.Reloads = reloads
	done := runAsync(context.Background(), d)

	reloads <- Reload{Curves: steepCurves(80), HysteresisPWM: 4}
	if err := wait(t, done); !errors.Is(err, fan.enterErr) {
		t.Fatalf("err = %v, want it to wrap the EnterManual error", err)
	}
	calls := fan.Calls()
	if calls[len(calls)-1] != "RestoreAuto" || !slices.Contains(calls, "EnterManual") {
		t.Errorf("calls = %v, want RestoreAuto after EnterManual", calls)
	}
}

func TestRun_StopDuringStabilizationNotifiesStopping(t *testing.T) {
	n := &notifications{}
	d := deps(newFakeFan(), n, fakeSensor{name: "cpu0", value: 60})
	d.Stabilization = 500 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(5*time.Millisecond, cancel)

	if err := wait(t, runAsync(ctx, d)); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := n.List(); !slices.Equal(got, []string{"STOPPING=1"}) {
		t.Errorf("notifications = %v, want [STOPPING=1]", got)
	}
}

func TestRun_ExposesMetrics(t *testing.T) {
	fan, n := newFakeFan(), &notifications{}
	d := deps(fan, n, fakeSensor{name: "cpu0", value: 60})
	d.Metrics = metrics.New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := runAsync(ctx, d)

	<-fan.pwmSeen
	rec := httptest.NewRecorder()
	d.Metrics.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	cancel()
	if err := wait(t, done); err != nil {
		t.Fatalf("Run: %v", err)
	}

	body := rec.Body.String()
	for _, want := range []string{
		`niflheimd_sensor_temperature_celsius{sensor="cpu0",curve="cpu"} 60`,
		`niflheimd_curve_pwm_percent{curve="cpu"} 40`,
		`niflheimd_fan_pwm_percent 40`,
		`niflheimd_curve_hard_limit_celsius{curve="cpu"} 80`,
		`niflheimd_dry_run 0`,
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("missing %q in:\n%s", want, body)
		}
	}
}

func TestCountedSensor_CountsFailedPolls(t *testing.T) {
	reg := metrics.New()
	s := &session{d: Deps{Metrics: reg}}
	c := countedSensor{fakeSensor{name: "cpu0", fail: true}, s}
	if _, err := c.Poll(context.Background()); err == nil {
		t.Fatal("want error")
	}
	rec := httptest.NewRecorder()
	reg.ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if want := `niflheimd_sensor_poll_errors_total{sensor="cpu0"} 1`; !strings.Contains(rec.Body.String(), want) {
		t.Errorf("missing %q in:\n%s", want, rec.Body)
	}
}
