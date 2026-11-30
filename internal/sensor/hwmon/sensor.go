package hwmon

import (
	"context"
	"fmt"

	"github.com/FirPic/niflheimd/internal/config"
)

// Sensor reads the hottest temperature among the hwmon chips sharing a name,
// implementing the internal/sensor.Sensor interface.
type Sensor struct {
	name      string
	curveName string
	root      string
	chip      string
	chips     int // most chips seen so far under that name
}

// NewSensor looks cfg.Chip up under root immediately, so a misconfigured
// chip name fails at startup rather than on the first poll.
func NewSensor(root string, cfg config.HwmonSensorConfig) (*Sensor, error) {
	paths, err := FindChips(root, cfg.Chip)
	if err != nil {
		return nil, fmt.Errorf("hwmon sensor %q: %w", cfg.Name, err)
	}
	if len(paths) < cfg.ExpectedChips {
		return nil, fmt.Errorf("hwmon sensor %q: %d %q chips found, expected_chips is %d", cfg.Name, len(paths), cfg.Chip, cfg.ExpectedChips)
	}
	return &Sensor{name: cfg.Name, curveName: cfg.Curve, root: root, chip: cfg.Chip, chips: len(paths)}, nil
}

func (s *Sensor) Name() string      { return s.name }
func (s *Sensor) CurveName() string { return s.curveName }

// Poll ignores ctx: reading a sysfs file is a single non-blocking syscall,
// never worth cancelling mid-flight.
//
// hwmonN numbers are not stable across module reloads, hotplug or resume, so
// the chips are looked up again on every call. Losing one of them, or failing
// to read one, is an error: reporting the others would hide its temperature.
func (s *Sensor) Poll(_ context.Context) (int, error) {
	paths, err := FindChips(s.root, s.chip)
	if err != nil {
		return 0, fmt.Errorf("hwmon sensor %q: %w", s.name, err)
	}
	if len(paths) < s.chips {
		return 0, fmt.Errorf("hwmon sensor %q: %d %q chips left out of %d", s.name, len(paths), s.chip, s.chips)
	}
	s.chips = len(paths)

	var hottest int
	for i, path := range paths {
		temp, err := ReadTemperature(path)
		if err != nil {
			return 0, fmt.Errorf("hwmon sensor %q: %w", s.name, err)
		}
		if i == 0 || temp > hottest {
			hottest = temp
		}
	}
	return hottest, nil
}
