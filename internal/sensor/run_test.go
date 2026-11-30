package sensor

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/engine"
)

type scriptedSensor struct {
	mu     sync.Mutex
	script []any // int or error
	i      int
}

func (s *scriptedSensor) Name() string      { return "cpu_package" }
func (s *scriptedSensor) CurveName() string { return "cpu" }

func (s *scriptedSensor) Poll(context.Context) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.i >= len(s.script) {
		return 0, errors.New("script exhausted")
	}
	v := s.script[s.i]
	s.i++
	if err, ok := v.(error); ok {
		return 0, err
	}
	return v.(int), nil
}

func collect(t *testing.T, ch <-chan Reading, n int) []Reading {
	t.Helper()
	var out []Reading
	timeout := time.After(2 * time.Second)
	for len(out) < n {
		select {
		case r := <-ch:
			out = append(out, r)
		case <-timeout:
			t.Fatalf("got %d readings, want %d", len(out), n)
		}
	}
	return out
}

func TestRun_SendsSmoothedReadings(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan Reading, 8)
	go Run(ctx, &scriptedSensor{script: []any{10, 20, 30}}, 5*time.Millisecond, 2, out)

	got := collect(t, out, 3)
	for i, want := range []int{10, 15, 25} {
		if got[i].Value != want {
			t.Errorf("reading %d = %d, want %d", i, got[i].Value, want)
		}
	}
}

func TestRun_PollErrorProducesNoReading(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan Reading, 8)
	go Run(ctx, &scriptedSensor{script: []any{errors.New("eio"), 40}}, 5*time.Millisecond, 1, out)

	got := collect(t, out, 1)
	if got[0].Value != 40 {
		t.Errorf("first reading = %d, want 40 (the failed poll must not emit one)", got[0].Value)
	}
}

func TestRun_ReadingCarriesNames(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := make(chan Reading, 8)
	go Run(ctx, &scriptedSensor{script: []any{42}}, 5*time.Millisecond, 1, out)

	r := collect(t, out, 1)[0]
	if r.SensorName != "cpu_package" || r.CurveName != "cpu" || r.Timestamp.IsZero() {
		t.Errorf("reading = %+v, want names and a timestamp", r)
	}
}

func TestRun_StopsOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Run(ctx, &scriptedSensor{}, 5*time.Millisecond, 1, make(chan Reading))
		close(done)
	}()
	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestPollOnce_CarriesRawAndSmoothedValues(t *testing.T) {
	out := make(chan Reading, 1)
	avg := engine.NewSMA(2)
	avg.Add(40)
	pollOnce(context.Background(), &fixedSensor{value: 90}, avg, out)

	if r := <-out; r.Value != 65 || r.Raw != 90 {
		t.Errorf("Value/Raw = %d/%d, want 65/90", r.Value, r.Raw)
	}
}

type fixedSensor struct{ value int }

func (s *fixedSensor) Name() string                      { return "fixed" }
func (s *fixedSensor) CurveName() string                 { return "cpu" }
func (s *fixedSensor) Poll(context.Context) (int, error) { return s.value, nil }
