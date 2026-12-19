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

	// Kind selects how the temperature is read: SAS asks the disk with SCSI
	// LOG SENSE through DevRoot/dev/<Name>; anything else uses drivetemp.
	Kind    Kind
	DevRoot string
	// ReadSCSI replaces the SG_IO reader (tests only).
	ReadSCSI func(path string) (int, error)
}

// Sensor reads one disk's temperature (drivetemp for ATA, SCSI LOG SENSE for
// SAS), but only while the disk has recently been in use, so it does not wake it.
type Sensor struct {
	cfg      Config
	read     func() (int, error)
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

// New binds the disk to its temperature source, so a missing drivetemp module or an
// unreadable SAS disk fails at startup.
func New(cfg Config) (*Sensor, error) {
	s := &Sensor{cfg: cfg, statPath: filepath.Join(cfg.SysRoot, "block", cfg.Name, "stat")}
	if cfg.Kind == SAS {
		path, readSCSI := filepath.Join(cfg.DevRoot, "dev", cfg.Name), cfg.ReadSCSI
		if readSCSI == nil {
			readSCSI = readSCSITemperature
		}
		s.read = func() (int, error) {
			temp, err := readSCSI(path)
			if err != nil {
				return 0, fmt.Errorf("disk %s: %w", cfg.Name, err)
			}
			return temp, nil
		}
		if _, err := s.read(); err != nil {
			return nil, err
		}
		return s, nil
	}

	if _, err := s.chip(); err != nil {
		return nil, err
	}
	s.read = s.readDrivetemp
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

func (s *Sensor) readDrivetemp() (int, error) {
	chip, err := s.chip()
	if err != nil {
		return 0, err
	}
	temp, err := hwmon.ReadTemperature(chip)
	if err != nil {
		return 0, fmt.Errorf("disk %s: %w", s.cfg.Name, err)
	}
	return temp, nil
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
// always read), and otherwise return the last value. The idle value has no
// age limit by design: reading a sleeping disk would wake it, which this
// sensor exists to avoid.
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

	temp, err := s.read()
	if err != nil {
		return 0, err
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
		// The counters were reset (device re-attached, driver reset): start
		// again from the new values, with no activity for this interval.
		s.prev, s.prevAt, s.activity = st, now, Activity{}
		return nil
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
