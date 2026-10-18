package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
)

func hwmonConfig(chip string) *config.Config {
	return &config.Config{
		System:   config.SystemConfig{TickIntervalSeconds: 5, HysteresisPWMPercent: 4, DryRun: true},
		Startup:  config.StartupConfig{StabilizationDelaySeconds: 30},
		Failsafe: config.FailsafeConfig{WatchdogTimeoutSeconds: 15},
		Sensors: config.SensorsConfig{Hwmon: []config.HwmonSensorConfig{
			{Name: "cpu_package", Chip: chip, PollSeconds: 2, MovingAverageWindow: 5, Curve: "cpu"},
		}},
		Curves: config.CurvesConfig{"cpu": {HardLimitCelsius: 80, Steps: map[int]int{40: 20}}},
	}
}

func TestCheckSupported_HwmonOnlyOK(t *testing.T) {
	if err := checkSupported(hwmonConfig("coretemp")); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestCheckSupported_RejectsDisks(t *testing.T) {
	cfg := hwmonConfig("coretemp")
	cfg.Sensors.LocalDisks.Devices = []config.DiskDeviceConfig{{Path: "/dev/sda", Protocol: "auto"}}
	err := checkSupported(cfg)
	if err == nil || !strings.Contains(err.Error(), "local_disks") {
		t.Errorf("err = %v, want an error naming local_disks", err)
	}
}

func TestCheckSupported_RejectsExhaust(t *testing.T) {
	cfg := hwmonConfig("coretemp")
	cfg.Sensors.ChassisExhaust.SensorName = "Exhaust Temp"
	err := checkSupported(cfg)
	if err == nil || !strings.Contains(err.Error(), "chassis_exhaust") {
		t.Errorf("err = %v, want an error naming chassis_exhaust", err)
	}
}

func writeChip(t *testing.T, root, dir, name string) {
	t.Helper()
	path := filepath.Join(root, dir)
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "name"), []byte(name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "temp1_input"), []byte("42000\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuildDeps_HwmonSensors(t *testing.T) {
	root := t.TempDir()
	writeChip(t, root, "hwmon0", "coretemp")

	d, err := buildDeps(hwmonConfig("coretemp"), root, nil)
	if err != nil {
		t.Fatalf("buildDeps: %v", err)
	}
	if len(d.Sensors) != 1 {
		t.Fatalf("sensors = %d, want 1", len(d.Sensors))
	}
	spec := d.Sensors[0]
	if spec.Sensor.Name() != "cpu_package" || spec.Window != 5 || spec.Interval != 2*time.Second {
		t.Errorf("spec = %+v, want cpu_package, window 5, interval 2s", spec)
	}
	if d.Tick != 5*time.Second || d.Stabilization != 30*time.Second || d.SensorTimeout != 15*time.Second {
		t.Errorf("durations = %v %v %v, want 5s 30s 15s", d.Tick, d.Stabilization, d.SensorTimeout)
	}
	if !d.DryRun || d.HysteresisPWM != 4 || d.Notify == nil {
		t.Errorf("deps = %+v, want dry-run, hysteresis 4 and a Notify func", d)
	}
}

func TestBuildDeps_MissingChipFails(t *testing.T) {
	if _, err := buildDeps(hwmonConfig("coretemp"), t.TempDir(), nil); err == nil {
		t.Error("expected an error when the configured chip is absent, got nil")
	}
}
