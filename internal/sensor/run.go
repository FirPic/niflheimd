package sensor

import (
	"context"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/engine"
)

// Run polls s every interval and sends a moving-average Reading on out. A
// failed poll sends nothing: silence is what the aggregator's watchdog
// detects. It returns when ctx is done.
func Run(ctx context.Context, s Sensor, interval time.Duration, window int, out chan<- Reading) {
	avg := engine.NewSMA(window)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if !pollOnce(ctx, s, avg, out) {
			return
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// pollOnce reports false when ctx ended before the reading could be sent.
func pollOnce(ctx context.Context, s Sensor, avg *engine.SMA, out chan<- Reading) bool {
	value, err := s.Poll(ctx)
	if err != nil {
		slog.Warn("sensor poll failed", "sensor", s.Name(), "error", err)
		return ctx.Err() == nil
	}

	avg.Add(value)
	reading := Reading{
		SensorName: s.Name(),
		CurveName:  s.CurveName(),
		Value:      avg.GetAverage(),
		Raw:        value,
		Timestamp:  time.Now(),
	}
	select {
	case out <- reading:
		return true
	case <-ctx.Done():
		return false
	}
}
