package hwmon

import (
	"context"
	"fmt"

	"github.com/FirPic/niflheimd/internal/config"
)

// Sensor reads a temperature from a single hwmon chip, implementing the
// internal/sensor.Sensor interface.
type Sensor struct {
	name      string
	curveName string
	root      string
	chip      string
	chipPath  string
}

// NewSensor resolves cfg.Chip under root immediately, so a misconfigured
// chip name fails at startup rather than on the first poll.
func NewSensor(root string, cfg config.HwmonSensorConfig) (*Sensor, error) {
	chipPath, err := FindChip(root, cfg.Chip)
	if err != nil {
		return nil, fmt.Errorf("hwmon sensor %q: %w", cfg.Name, err)
	}
	return &Sensor{name: cfg.Name, curveName: cfg.Curve, root: root, chip: cfg.Chip, chipPath: chipPath}, nil
}

func (s *Sensor) Name() string      { return s.name }
func (s *Sensor) CurveName() string { return s.curveName }

// Poll ignores ctx: reading a sysfs file is a single non-blocking syscall,
// never worth cancelling mid-flight.
//
// hwmonN numbers are not stable across module reloads, hotplug or resume, so
// the cached chip path is checked against the chip name before each read and
// re-resolved when it no longer matches.
func (s *Sensor) Poll(ctx context.Context) (int, error) {
	if name, err := readChipName(s.chipPath); err != nil || name != s.chip {
		chipPath, err := FindChip(s.root, s.chip)
		if err != nil {
			return 0, fmt.Errorf("hwmon sensor %q: %w", s.name, err)
		}
		s.chipPath = chipPath
	}
	return ReadTemperature(s.chipPath)
}
