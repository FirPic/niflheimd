package daemon

import (
	"context"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/sensor"
)

// countedSensor counts failed polls, which the sensor runner only logs.
type countedSensor struct {
	sensor.Sensor
	s *session
}

func (c countedSensor) Poll(ctx context.Context) (int, error) {
	v, err := c.Sensor.Poll(ctx)
	if err != nil && ctx.Err() == nil {
		c.s.d.Metrics.Inc("niflheimd_sensor_poll_errors_total", "Failed sensor polls.", "sensor", c.Name())
	}
	return v, err
}

// instrument registers what is read at scrape time; with no registry it does nothing.
func (s *session) instrument() {
	m := s.d.Metrics
	m.Collect(func() {
		for name, st := range s.agg.Snapshot() {
			m.Gauge("niflheimd_sensor_temperature_celsius", "Moving average that drives the curves.",
				float64(st.Value), "sensor", name, "curve", st.CurveName)
			m.Gauge("niflheimd_sensor_last_reading_timestamp_seconds", "Unix time of the sensor's last reading.",
				float64(st.Timestamp.UnixNano())/1e9, "sensor", name)
		}
		dry := 0.0
		if s.dryRun.Load() {
			dry = 1
		}
		m.Gauge("niflheimd_dry_run", "1 when fans are computed but not driven.", dry)
	})
	s.recordHardLimits(s.d.Curves)
}

// recordHardLimits publishes each curve's emergency threshold.
// shortcut: a curve dropped by a reload keeps its last series, upgrade if curves are renamed often.
func (s *session) recordHardLimits(curves config.CurvesConfig) {
	for name, c := range curves {
		s.d.Metrics.Gauge("niflheimd_curve_hard_limit_celsius", "Temperature that triggers an emergency.",
			float64(c.HardLimitCelsius), "curve", name)
	}
}

func (s *session) recordTick(pwm int, curvePWM map[string]int) {
	m := s.d.Metrics
	m.Gauge("niflheimd_fan_pwm_percent", "Arbitrated fan speed; computed but not applied in dry-run.", float64(pwm))
	for name, v := range curvePWM {
		m.Gauge("niflheimd_curve_pwm_percent", "Fan speed each curve asks for, before arbitration.", float64(v), "curve", name)
	}
}
