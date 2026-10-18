package ipmi

import (
	"context"
	"fmt"
	"math"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/sensor"
)

const (
	netFnSensor      = 0x04
	cmdGetReading    = 0x2D
	readingUnavail   = 0x20
	exhaustSensorKey = "chassis_exhaust"
)

var _ sensor.Sensor = (*Sensor)(nil)

// Sensor reads the chassis exhaust temperature from the BMC.
type Sensor struct {
	bus   ipmibus.Commander
	curve string
	rec   fullSensor
}

// New resolves cfg.SensorName in the SDR repository, so a wrong name fails at
// startup rather than on the first poll.
func New(ctx context.Context, c ipmibus.Commander, cfg config.ChassisExhaustSensorConfig) (*Sensor, error) {
	rec, err := findSensor(ctx, c, cfg.SensorName)
	if err != nil {
		return nil, fmt.Errorf("%s sensor %q: %w", exhaustSensorKey, cfg.SensorName, err)
	}
	return &Sensor{bus: c, curve: cfg.Curve, rec: rec}, nil
}

func (s *Sensor) Name() string      { return exhaustSensorKey }
func (s *Sensor) CurveName() string { return s.curve }

// Poll reads the sensor and returns whole degrees Celsius.
func (s *Sensor) Poll(ctx context.Context) (int, error) {
	resp, err := s.bus.Do(ctx, ipmibus.Normal, ipmibus.Request{
		NetFn: netFnSensor, Cmd: cmdGetReading, Data: []byte{s.rec.number},
	})
	if err != nil {
		return 0, fmt.Errorf("read sensor %q: %w", s.rec.name, err)
	}
	if len(resp.Data) < 2 {
		return 0, fmt.Errorf("read sensor %q: short reply (%d bytes)", s.rec.name, len(resp.Data))
	}
	if resp.Data[1]&readingUnavail != 0 {
		return 0, fmt.Errorf("read sensor %q: reading unavailable", s.rec.name)
	}

	celsius, err := s.rec.convert(resp.Data[0])
	if err != nil {
		return 0, err
	}
	return int(math.Round(celsius)), nil
}
