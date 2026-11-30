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

// A dual-socket server has one coretemp chip per CPU: the hottest one wins.
func TestSensor_Poll_HottestOfSameNamedChips(t *testing.T) {
	root := t.TempDir()
	cpu0 := writeChip(t, root, "hwmon0", "coretemp")
	cpu1 := writeChip(t, root, "hwmon1", "coretemp")
	writeTempInput(t, cpu0, "temp1_input", "40000")
	writeTempInput(t, cpu1, "temp1_input", "72000")
	s, err := NewSensor(root, config.HwmonSensorConfig{Name: "cpu", Chip: "coretemp", Curve: "cpu"})
	if err != nil {
		t.Fatal(err)
	}

	if got, err := s.Poll(context.Background()); err != nil || got != 72 {
		t.Fatalf("got %d, %v; want 72, nil", got, err)
	}
}

// Losing sight of one CPU must silence the sensor, not hide that CPU.
func TestSensor_Poll_FailsWhenOneChipIsLost(t *testing.T) {
	cases := map[string]func(t *testing.T, chip string){
		"chip gone": func(t *testing.T, chip string) {
			if err := os.RemoveAll(chip); err != nil {
				t.Fatal(err)
			}
		},
		"reading unreadable": func(t *testing.T, chip string) {
			writeTempInput(t, chip, "temp1_input", "garbage")
		},
	}
	for name, breakChip := range cases {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			cpu0 := writeChip(t, root, "hwmon0", "coretemp")
			cpu1 := writeChip(t, root, "hwmon1", "coretemp")
			writeTempInput(t, cpu0, "temp1_input", "40000")
			writeTempInput(t, cpu1, "temp1_input", "50000")
			s, err := NewSensor(root, config.HwmonSensorConfig{Name: "cpu", Chip: "coretemp", Curve: "cpu"})
			if err != nil {
				t.Fatal(err)
			}

			breakChip(t, cpu1)
			if got, err := s.Poll(context.Background()); err == nil {
				t.Fatalf("got %d, nil; want an error", got)
			}
		})
	}
}

// A restart must not make a missing CPU the new normal.
func TestNewSensor_ExpectedChips(t *testing.T) {
	root := t.TempDir()
	writeChip(t, root, "hwmon0", "coretemp")
	cfg := config.HwmonSensorConfig{Name: "cpu", Chip: "coretemp", Curve: "cpu", ExpectedChips: 2}
	if _, err := NewSensor(root, cfg); err == nil {
		t.Fatal("one chip out of two: expected an error, got nil")
	}

	writeChip(t, root, "hwmon1", "coretemp")
	if _, err := NewSensor(root, cfg); err != nil {
		t.Errorf("both chips present: %v", err)
	}
}
