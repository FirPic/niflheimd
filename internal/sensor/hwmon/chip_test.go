package hwmon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeChip(t *testing.T, root, dir, name string) string {
	t.Helper()
	chipPath := filepath.Join(root, dir)
	if err := os.MkdirAll(chipPath, 0o755); err != nil {
		t.Fatalf("failed to create chip dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(chipPath, "name"), []byte(name+"\n"), 0o644); err != nil {
		t.Fatalf("failed to write name file: %v", err)
	}
	return chipPath
}

func TestFindChip(t *testing.T) {
	t.Run("finds a chip by exact name", func(t *testing.T) {
		root := t.TempDir()
		writeChip(t, root, "hwmon0", "nct6775")
		want := writeChip(t, root, "hwmon1", "coretemp")

		got, err := FindChip(root, "coretemp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("trims whitespace from the name file", func(t *testing.T) {
		root := t.TempDir()
		want := writeChip(t, root, "hwmon0", "k10temp")

		got, err := FindChip(root, "k10temp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	})

	t.Run("returns an error when no chip matches", func(t *testing.T) {
		root := t.TempDir()
		writeChip(t, root, "hwmon0", "nct6775")

		if _, err := FindChip(root, "coretemp"); err == nil {
			t.Fatal("expected an error for a missing chip, got nil")
		}
	})

	t.Run("returns an error when root does not exist", func(t *testing.T) {
		if _, err := FindChip("/nonexistent/hwmon/root", "coretemp"); err == nil {
			t.Fatal("expected an error for a missing root directory, got nil")
		}
	})
}

func TestFindChip_DuplicateNamesPickLowestNumber(t *testing.T) {
	root := t.TempDir()
	writeChip(t, root, "hwmon10", "nvme")
	want := writeChip(t, root, "hwmon2", "nvme")

	got, err := FindChip(root, "nvme")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFindChip_ReportsUnreadableNameFile(t *testing.T) {
	root := t.TempDir()
	// A directory named "name" makes ReadFile fail with something other than ErrNotExist.
	if err := os.MkdirAll(filepath.Join(root, "hwmon0", "name"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := FindChip(root, "coretemp")
	if err == nil || !strings.Contains(err.Error(), "name") || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("expected the read error to be reported, got %v", err)
	}
}
