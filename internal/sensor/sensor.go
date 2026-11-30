package sensor

import (
	"context"
	"time"
)

// Reading is a single measurement pushed by a running sensor loop.
type Reading struct {
	SensorName string
	CurveName  string
	Value      int // moving average, drives the curves
	Raw        int // last measurement, checked against the hard limit
	Timestamp  time.Time
}

// Sensor takes one measurement; a generic runner (Phase 2) handles
// polling and timestamps.
type Sensor interface {
	Name() string
	CurveName() string
	Poll(ctx context.Context) (int, error)
}
