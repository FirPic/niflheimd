package aggregator

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/sensor"
)

func TestAggregator_IngestAndSnapshot(t *testing.T) {
	agg := New()

	if snap := agg.Snapshot(); len(snap) != 0 {
		t.Fatalf("expected empty snapshot initially, got %v", snap)
	}

	now := time.Now()
	agg.Ingest(sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 42, Timestamp: now})

	snap := agg.Snapshot()
	got, ok := snap["cpu_package"]
	if !ok {
		t.Fatal("expected cpu_package in snapshot")
	}
	if got.Value != 42 || !got.Timestamp.Equal(now) {
		t.Errorf("got %+v, want Value=42 Timestamp=%v", got, now)
	}
}

func TestAggregator_IngestOverwritesPreviousValue(t *testing.T) {
	agg := New()
	agg.Ingest(sensor.Reading{SensorName: "cpu_package", Value: 10, Timestamp: time.Now()})
	agg.Ingest(sensor.Reading{SensorName: "cpu_package", Value: 20, Timestamp: time.Now()})

	snap := agg.Snapshot()
	if snap["cpu_package"].Value != 20 {
		t.Errorf("expected latest value 20, got %d", snap["cpu_package"].Value)
	}
}

func TestAggregator_SnapshotIsIndependentCopy(t *testing.T) {
	agg := New()
	agg.Ingest(sensor.Reading{SensorName: "cpu_package", Value: 10, Timestamp: time.Now()})

	snap := agg.Snapshot()
	snap["cpu_package"] = State{Value: 999}

	fresh := agg.Snapshot()
	if fresh["cpu_package"].Value != 10 {
		t.Errorf("mutating a returned snapshot must not affect aggregator state, got %d", fresh["cpu_package"].Value)
	}
}

func TestAggregator_Run_RaisesEmergencyOnHardLimit(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 1)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 85, Timestamp: time.Now()}

	select {
	case reason := <-emergency:
		if reason.Kind != "hard_limit" || reason.Sensor != "cpu_package" {
			t.Errorf("unexpected emergency reason: %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected an emergency to be raised, got none")
	}
}

func TestAggregator_Run_NoEmergencyBelowHardLimit(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 1)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 50, Timestamp: time.Now()}

	select {
	case reason := <-emergency:
		t.Fatalf("expected no emergency, got %+v", reason)
	case <-time.After(100 * time.Millisecond):
		// expected: nothing arrived
	}

	if agg.Snapshot()["cpu_package"].Value != 50 {
		t.Error("expected reading to still be ingested even without emergency")
	}
}

func TestAggregator_Run_RaisesEmergencyOnDeadSensor(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, nil, 50*time.Millisecond, 10*time.Millisecond, emergency)

	select {
	case reason := <-emergency:
		if reason.Kind != "dead_sensor" || reason.Sensor != "cpu_package" {
			t.Errorf("unexpected emergency reason: %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a dead_sensor emergency, got none")
	}
}

func TestAggregator_Run_NoDeadSensorEmergencyWhileReporting(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 10)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, nil, 100*time.Millisecond, 10*time.Millisecond, emergency)

	stop := time.After(250 * time.Millisecond)
	pingTicker := time.NewTicker(20 * time.Millisecond)
	defer pingTicker.Stop()

loop:
	for {
		select {
		case <-pingTicker.C:
			readings <- sensor.Reading{SensorName: "cpu_package", Value: 40, Timestamp: time.Now()}
		case <-stop:
			break loop
		}
	}

	select {
	case reason := <-emergency:
		t.Fatalf("expected no emergency while sensor keeps reporting, got %+v", reason)
	default:
	}
}

func TestAggregator_Run_ExitsWhenReadingsChannelClosed(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan struct{})
	go func() {
		agg.Run(ctx, readings, []string{"cpu_package"}, nil, time.Hour, time.Hour, emergency)
		close(done)
	}()

	close(readings)

	select {
	case <-done:
		// Run returned, as expected.
	case <-time.After(time.Second):
		t.Fatal("expected Run to return promptly after readings channel closed")
	}
}

func TestAggregator_Run_HardLimitBoundaryIsInclusive(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 1)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 80, Timestamp: time.Now()}

	select {
	case reason := <-emergency:
		if reason.Kind != "hard_limit" {
			t.Errorf("expected hard_limit emergency at Value == limit, got %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected emergency when Value equals the hard limit exactly")
	}
}

func TestAggregator_Run_JustBelowHardLimitDoesNotFire(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 1)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 79, Timestamp: time.Now()}

	select {
	case reason := <-emergency:
		t.Fatalf("expected no emergency at Value == limit-1, got %+v", reason)
	case <-time.After(100 * time.Millisecond):
		// expected: nothing arrived
	}
}

func TestAggregator_Run_SensorGoesSilentAfterReporting(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 10)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, nil, 80*time.Millisecond, 10*time.Millisecond, emergency)

	// Report a few times, then go silent.
	for i := 0; i < 3; i++ {
		readings <- sensor.Reading{SensorName: "cpu_package", Value: 40, Timestamp: time.Now()}
		time.Sleep(20 * time.Millisecond)
	}

	select {
	case reason := <-emergency:
		if reason.Kind != "dead_sensor" || reason.Sensor != "cpu_package" {
			t.Errorf("unexpected emergency after sensor went silent: %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a dead_sensor emergency after the sensor stopped reporting")
	}
}

func TestAggregator_Run_DeadSensorAmongMultipleNamesCorrectSensor(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 10)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package", "disk_a"}, nil, 80*time.Millisecond, 10*time.Millisecond, emergency)

	// Keep disk_a alive; never report cpu_package.
	stop := time.After(200 * time.Millisecond)
	pingTicker := time.NewTicker(20 * time.Millisecond)
	defer pingTicker.Stop()
loop:
	for {
		select {
		case <-pingTicker.C:
			readings <- sensor.Reading{SensorName: "disk_a", Value: 30, Timestamp: time.Now()}
		case <-stop:
			break loop
		}
	}

	select {
	case reason := <-emergency:
		if reason.Kind != "dead_sensor" || reason.Sensor != "cpu_package" {
			t.Errorf("expected dead_sensor for cpu_package specifically, got %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a dead_sensor emergency naming cpu_package")
	}
}

func TestAggregator_ConcurrentIngestAndSnapshot(t *testing.T) {
	agg := New()
	var wg sync.WaitGroup

	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				agg.Ingest(sensor.Reading{SensorName: fmt.Sprintf("sensor-%d", n), Value: j, Timestamp: time.Now()})
			}
		}(i)
	}
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				_ = agg.Snapshot()
			}
		}()
	}
	wg.Wait()
}

func TestAggregator_SetHardLimits(t *testing.T) {
	agg := New()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	readings := make(chan sensor.Reading)
	emergency := make(chan EmergencyReason, 4)
	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 75, Timestamp: time.Now()}
	select {
	case e := <-emergency:
		t.Fatalf("unexpected emergency below the limit: %+v", e)
	case <-time.After(50 * time.Millisecond):
	}

	agg.SetHardLimits(map[string]int{"cpu": 70})
	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 75, Timestamp: time.Now()}
	select {
	case e := <-emergency:
		if e.Kind != "hard_limit" {
			t.Errorf("Kind = %q, want hard_limit", e.Kind)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a hard_limit emergency after lowering the limit")
	}
}

// A spike must not be averaged away before the hard limit sees it.
func TestAggregator_Run_HardLimitUsesTheRawValue(t *testing.T) {
	agg := New()
	readings := make(chan sensor.Reading, 1)
	emergency := make(chan EmergencyReason, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	go agg.Run(ctx, readings, []string{"cpu_package"}, map[string]int{"cpu": 80}, time.Second, 10*time.Millisecond, emergency)

	readings <- sensor.Reading{SensorName: "cpu_package", CurveName: "cpu", Value: 63, Raw: 95, Timestamp: time.Now()}

	select {
	case reason := <-emergency:
		if reason.Kind != "hard_limit" || !strings.Contains(reason.Detail, "95") {
			t.Errorf("unexpected emergency: %+v", reason)
		}
	case <-time.After(time.Second):
		t.Fatal("expected a hard_limit emergency on the raw value")
	}
}
