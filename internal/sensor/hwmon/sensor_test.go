package hwmon

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/FirPic/niflheimd/internal/config"
)

func TestNewSensor(t *testing.T) {
	t.Run("resolves the chip at construction time", func(t *testing.T) {
		root := t.TempDir()
		writeChip(t, root, "hwmon0", "coretemp")
		writeTempInput(t, filepath.Join(root, "hwmon0"), "temp1_input", "42000")

		cfg := config.HwmonSensorConfig{Name: "cpu_package", Chip: "coretemp", Curve: "cpu"}
		s, err := NewSensor(root, cfg)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if s.Name() != "cpu_package" {
			t.Errorf("Name() = %q, want %q", s.Name(), "cpu_package")
		}
		if s.CurveName() != "cpu" {
			t.Errorf("CurveName() = %q, want %q", s.CurveName(), "cpu")
		}
	})

	t.Run("fails construction when the chip cannot be found", func(t *testing.T) {
		root := t.TempDir()
		cfg := config.HwmonSensorConfig{Name: "cpu_package", Chip: "coretemp", Curve: "cpu"}
		if _, err := NewSensor(root, cfg); err == nil {
			t.Fatal("expected an error when the configured chip is absent, got nil")
		}
	})
}

func TestSensor_Poll(t *testing.T) {
	root := t.TempDir()
	writeChip(t, root, "hwmon0", "coretemp")
	chipPath := filepath.Join(root, "hwmon0")
	writeTempInput(t, chipPath, "temp1_input", "42000")

	cfg := config.HwmonSensorConfig{Name: "cpu_package", Chip: "coretemp", Curve: "cpu"}
	s, err := NewSensor(root, cfg)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	got, err := s.Poll(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 42 {
		t.Errorf("Poll() = %d, want 42", got)
	}

	// Poll reflects the current file content on every call, not a cached value.
	if err := os.WriteFile(filepath.Join(chipPath, "temp1_input"), []byte("55000\n"), 0o644); err != nil {
		t.Fatalf("failed to update temp_input: %v", err)
	}
	got, err = s.Poll(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 55 {
		t.Errorf("Poll() after update = %d, want 55", got)
	}
}

func TestSensor_Poll_RecoversFromRenumberedChip(t *testing.T) {
	root := t.TempDir()
	old := writeChip(t, root, "hwmon0", "coretemp")
	writeTempInput(t, old, "temp1_input", "40000")
	s, err := NewSensor(root, config.HwmonSensorConfig{Name: "cpu", Chip: "coretemp", Curve: "cpu"})
	if err != nil {
		t.Fatal(err)
	}

	// hwmon0 now belongs to another chip; coretemp moved to hwmon3.
	if err := os.WriteFile(filepath.Join(old, "name"), []byte("nvme\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	moved := writeChip(t, root, "hwmon3", "coretemp")
	writeTempInput(t, moved, "temp1_input", "61000")

	got, err := s.Poll(context.Background())
	if err != nil || got != 61 {
		t.Fatalf("got %d, %v; want 61, nil", got, err)
	}
}
