package hwmon

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTempInput(t *testing.T, chipPath, filename, value string) {
	t.Helper()
	if err := os.MkdirAll(chipPath, 0o755); err != nil {
		t.Fatalf("failed to create chip dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chipPath, filename), []byte(value+"\n"), 0o644); err != nil {
		t.Fatalf("failed to write %s: %v", filename, err)
	}
}

func TestReadTemperature(t *testing.T) {
	t.Run("reads a single temp_input in millidegrees", func(t *testing.T) {
		chipPath := filepath.Join(t.TempDir(), "hwmon0")
		writeTempInput(t, chipPath, "temp1_input", "45000")

		got, err := ReadTemperature(chipPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != 45 {
			t.Errorf("got %d, want 45", got)
		}
	})

	t.Run("picks the numerically-lowest temp*_input when several exist", func(t *testing.T) {
		chipPath := filepath.Join(t.TempDir(), "hwmon0")
		writeTempInput(t, chipPath, "temp2_input", "60000")
		writeTempInput(t, chipPath, "temp1_input", "50000")
		writeTempInput(t, chipPath, "temp10_input", "70000")

		got, err := ReadTemperature(chipPath)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != 50 {
			t.Errorf("got %d, want 50 (from temp1_input)", got)
		}
	})

	t.Run("returns an error when no temp_input file exists", func(t *testing.T) {
		chipPath := filepath.Join(t.TempDir(), "hwmon0")
		if err := os.MkdirAll(chipPath, 0o755); err != nil {
			t.Fatalf("failed to create chip dir: %v", err)
		}

		if _, err := ReadTemperature(chipPath); err == nil {
			t.Fatal("expected an error when no temp_input file exists, got nil")
		}
	})

	t.Run("returns an error for malformed content", func(t *testing.T) {
		chipPath := filepath.Join(t.TempDir(), "hwmon0")
		writeTempInput(t, chipPath, "temp1_input", "not-a-number")

		if _, err := ReadTemperature(chipPath); err == nil {
			t.Fatal("expected an error for malformed temp_input content, got nil")
		}
	})
}

func TestRoundMilliCelsius(t *testing.T) {
	for in, want := range map[int]int{45999: 46, 45400: 45, 45500: 46, 0: 0, -499: 0, -500: 0, -501: -1, -1500: -1, -1501: -2} {
		if got := roundMilliCelsius(in); got != want {
			t.Errorf("roundMilliCelsius(%d) = %d, want %d", in, got, want)
		}
	}
}

func TestReadTemperature_FallsBackToNextChannel(t *testing.T) {
	dir := t.TempDir()
	writeTempInput(t, dir, "temp1_input", "garbage")
	writeTempInput(t, dir, "temp2_input", "47000")
	got, err := ReadTemperature(dir)
	if err != nil || got != 47 {
		t.Fatalf("got %d, %v; want 47, nil", got, err)
	}
}
