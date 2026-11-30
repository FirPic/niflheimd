package disk

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

	"github.com/FirPic/niflheimd/internal/sensor"
	"github.com/FirPic/niflheimd/internal/sensor/hwmon"
)

var _ sensor.Sensor = (*Sensor)(nil)

// Activity is the I/O load observed between the last two polls.
type Activity struct {
	ReadIOPS, WriteIOPS               float64
	ReadBytesPerSec, WriteBytesPerSec float64
	Active                            bool
}

// Config describes one disk sensor.
type Config struct {
	SysRoot   string
	Name      string // kernel name, for example sda
	Curve     string
	IdleAfter time.Duration
	Now       func() time.Time
}

// Sensor reads one disk's temperature through its drivetemp hwmon chip, but
// only while the disk has recently been in use, so it does not wake it.
type Sensor struct {
	cfg      Config
	statPath string

	mu         sync.Mutex
	prev       ioStat
	prevAt     time.Time
	havePrev   bool
	lastActive time.Time
	value      int
	haveValue  bool
	activity   Activity
}

// New checks the disk has a drivetemp chip so a missing module fails at startup.
func New(cfg Config) (*Sensor, error) {
	s := &Sensor{cfg: cfg, statPath: filepath.Join(cfg.SysRoot, "block", cfg.Name, "stat")}
	if _, err := s.chip(); err != nil {
		return nil, err
	}
	return s, nil
}

// chip looks the disk's drivetemp chip up on every call: hwmonN numbers are not
// stable across module reloads or hotplug.
func (s *Sensor) chip() (string, error) {
	device := filepath.Join(s.cfg.SysRoot, "block", s.cfg.Name, "device")
	chip, err := hwmon.FindChipForDevice(filepath.Join(s.cfg.SysRoot, "class", "hwmon"), "drivetemp", device)
	if err != nil {
		return "", fmt.Errorf("disk %s: %w (is the drivetemp module loaded? try: modprobe drivetemp)", s.cfg.Name, err)
	}
	return chip, nil
}

func (s *Sensor) Name() string      { return "disk_" + s.cfg.Name }
func (s *Sensor) CurveName() string { return s.cfg.Curve }

// Activity returns the latest observed I/O load.
func (s *Sensor) Activity() Activity {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.activity
}

// Poll returns the disk temperature. The first poll always reads it; later
// polls read it only while the disk was active within IdleAfter (zero means
// always read), and otherwise return the last value.
func (s *Sensor) Poll(_ context.Context) (int, error) {
	now := s.cfg.Now()
	st, err := readStat(s.statPath)
	if err != nil {
		return 0, fmt.Errorf("disk %s: %w", s.cfg.Name, err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.observe(st, now); err != nil {
		return 0, fmt.Errorf("disk %s: %w", s.cfg.Name, err)
	}
	slog.Debug("disk activity", "disk", s.cfg.Name, "read_iops", s.activity.ReadIOPS, "write_iops", s.activity.WriteIOPS,
		"read_bytes_per_sec", s.activity.ReadBytesPerSec, "write_bytes_per_sec", s.activity.WriteBytesPerSec)
	if s.haveValue && s.cfg.IdleAfter > 0 && now.Sub(s.lastActive) >= s.cfg.IdleAfter {
		return s.value, nil
	}

	chip, err := s.chip()
	if err != nil {
		return 0, err
	}
	temp, err := hwmon.ReadTemperature(chip)
	if err != nil {
		return 0, fmt.Errorf("disk %s: %w", s.cfg.Name, err)
	}
	s.value, s.haveValue = temp, true
	return temp, nil
}

// observe updates the activity figures from the new counters.
func (s *Sensor) observe(st ioStat, now time.Time) error {
	if !s.havePrev {
		s.prev, s.prevAt, s.havePrev = st, now, true
		return nil
	}
	if st.reads < s.prev.reads || st.writes < s.prev.writes ||
		st.readSectors < s.prev.readSectors || st.writeSectors < s.prev.writeSectors {
		return fmt.Errorf("I/O counters went backwards")
	}

	a := Activity{Active: st.reads != s.prev.reads || st.writes != s.prev.writes}
	if dt := now.Sub(s.prevAt).Seconds(); dt > 0 {
		a.ReadIOPS = float64(st.reads-s.prev.reads) / dt
		a.WriteIOPS = float64(st.writes-s.prev.writes) / dt
		a.ReadBytesPerSec = float64(st.readSectors-s.prev.readSectors) * sectorBytes / dt
		a.WriteBytesPerSec = float64(st.writeSectors-s.prev.writeSectors) * sectorBytes / dt
	}
	if a.Active {
		s.lastActive = now
	}
	s.activity = a
	s.prev, s.prevAt = st, now
	return nil
}
