package aggregator

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/FirPic/niflheimd/internal/sensor"
)

// State is the last known value for a single sensor.
type State struct {
	Value     int
	CurveName string
	Timestamp time.Time
}

// Aggregator owns all sensor state; Ingest and Snapshot are safe for
// concurrent use.
type Aggregator struct {
	mu    sync.RWMutex
	state map[string]State
}

// New creates an empty Aggregator.
func New() *Aggregator {
	return &Aggregator{state: make(map[string]State)}
}

// Ingest records a single reading.
func (a *Aggregator) Ingest(r sensor.Reading) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state[r.SensorName] = State{Value: r.Value, CurveName: r.CurveName, Timestamp: r.Timestamp}
}

// Snapshot returns an independent copy of the current state.
func (a *Aggregator) Snapshot() map[string]State {
	a.mu.RLock()
	defer a.mu.RUnlock()
	out := make(map[string]State, len(a.state))
	for k, v := range a.state {
		out[k] = v
	}
	return out
}

// EmergencyReason describes why the aggregator raised an emergency.
type EmergencyReason struct {
	Kind   string // "hard_limit" or "dead_sensor"
	Sensor string
	Detail string
}

// Run ingests readings until ctx is done, raising a hard_limit emergency
// the instant a reading crosses its curve's limit, and a dead_sensor
// emergency if a sensor in sensorNames stays silent past watchdogTimeout.
// hardLimitByCurve maps a curve name to its hard_limit_celsius and may be
// nil.
func (a *Aggregator) Run(
	ctx context.Context,
	readings <-chan sensor.Reading,
	sensorNames []string,
	hardLimitByCurve map[string]int,
	watchdogTimeout time.Duration,
	checkInterval time.Duration,
	emergency chan<- EmergencyReason,
) {
	lastSeen := newLastSeenTracker(sensorNames)
	ticker := time.NewTicker(checkInterval)
	defer ticker.Stop()

	for {
		select {
		case r, ok := <-readings:
			if !ok {
				return
			}
			a.handleReading(r, lastSeen, hardLimitByCurve, emergency)
		case now := <-ticker.C:
			checkDeadSensors(now, lastSeen, watchdogTimeout, emergency)
		case <-ctx.Done():
			return
		}
	}
}

func newLastSeenTracker(sensorNames []string) map[string]time.Time {
	now := time.Now()
	tracker := make(map[string]time.Time, len(sensorNames))
	for _, name := range sensorNames {
		tracker[name] = now
	}
	return tracker
}

func (a *Aggregator) handleReading(r sensor.Reading, lastSeen map[string]time.Time, hardLimitByCurve map[string]int, emergency chan<- EmergencyReason) {
	a.Ingest(r)
	lastSeen[r.SensorName] = r.Timestamp

	limit, ok := hardLimitByCurve[r.CurveName]
	if !ok || r.Value < limit {
		return
	}
	sendEmergency(emergency, EmergencyReason{
		Kind:   "hard_limit",
		Sensor: r.SensorName,
		Detail: fmt.Sprintf("%s reached %d, hard limit is %d", r.SensorName, r.Value, limit),
	})
}

func checkDeadSensors(now time.Time, lastSeen map[string]time.Time, timeout time.Duration, emergency chan<- EmergencyReason) {
	for name, seen := range lastSeen {
		if now.Sub(seen) <= timeout {
			continue
		}
		sendEmergency(emergency, EmergencyReason{
			Kind:   "dead_sensor",
			Sensor: name,
			Detail: fmt.Sprintf("%s has not reported in over %s", name, timeout),
		})
	}
}

func sendEmergency(ch chan<- EmergencyReason, reason EmergencyReason) {
	select {
	case ch <- reason:
	default:
	}
}
