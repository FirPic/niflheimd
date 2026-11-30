package hwmon

import (
	"os"
	"path/filepath"
	"slices"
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

func TestFindChips(t *testing.T) {
	t.Run("finds a chip by exact name", func(t *testing.T) {
		root := t.TempDir()
		writeChip(t, root, "hwmon0", "nct6775")
		want := writeChip(t, root, "hwmon1", "coretemp")

		got, err := FindChips(root, "coretemp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("got %q, want [%q]", got, want)
		}
	})

	t.Run("trims whitespace from the name file", func(t *testing.T) {
		root := t.TempDir()
		want := writeChip(t, root, "hwmon0", "k10temp")

		got, err := FindChips(root, "k10temp")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !slices.Equal(got, []string{want}) {
			t.Errorf("got %q, want [%q]", got, want)
		}
	})

	t.Run("returns an error when no chip matches", func(t *testing.T) {
		root := t.TempDir()
		writeChip(t, root, "hwmon0", "nct6775")

		if _, err := FindChips(root, "coretemp"); err == nil {
			t.Fatal("expected an error for a missing chip, got nil")
		}
	})

	t.Run("returns an error when root does not exist", func(t *testing.T) {
		if _, err := FindChips("/nonexistent/hwmon/root", "coretemp"); err == nil {
			t.Fatal("expected an error for a missing root directory, got nil")
		}
	})
}

func TestFindChips_DuplicateNamesInNumberOrder(t *testing.T) {
	root := t.TempDir()
	last := writeChip(t, root, "hwmon10", "nvme")
	want := writeChip(t, root, "hwmon2", "nvme")

	got, err := FindChips(root, "nvme")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !slices.Equal(got, []string{want, last}) {
		t.Errorf("got %q, want [%q %q]", got, want, last)
	}
}

func TestFindChips_ReportsUnreadableNameFile(t *testing.T) {
	root := t.TempDir()
	// A directory named "name" makes ReadFile fail with something other than ErrNotExist.
	if err := os.MkdirAll(filepath.Join(root, "hwmon0", "name"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, err := FindChips(root, "coretemp")
	if err == nil || !strings.Contains(err.Error(), "name") || !strings.Contains(err.Error(), "directory") {
		t.Fatalf("expected the read error to be reported, got %v", err)
	}
}

// writeBoundChip creates a hwmon chip whose "device" symlink points at devDir.
func writeBoundChip(t *testing.T, root, dir, name, devDir string) string {
	t.Helper()
	chipPath := writeChip(t, root, dir, name)
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(devDir, filepath.Join(chipPath, "device")); err != nil {
		t.Fatal(err)
	}
	return chipPath
}

func TestFindChipForDevice_Match(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "hwmon")
	devA, devB := filepath.Join(base, "devs", "a"), filepath.Join(base, "devs", "b")
	writeBoundChip(t, root, "hwmon0", "drivetemp", devA)
	want := writeBoundChip(t, root, "hwmon1", "drivetemp", devB)

	got, err := FindChipForDevice(root, "drivetemp", devB)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestFindChipForDevice_MatchThroughSymlink(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "hwmon")
	dev := filepath.Join(base, "devs", "a")
	want := writeBoundChip(t, root, "hwmon0", "drivetemp", dev)
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(dev, alias); err != nil {
		t.Fatal(err)
	}

	got, err := FindChipForDevice(root, "drivetemp", alias)
	if err != nil || got != want {
		t.Errorf("got %q, %v; want %q", got, err, want)
	}
}

func TestFindChipForDevice_NoMatch(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "hwmon")
	writeBoundChip(t, root, "hwmon0", "drivetemp", filepath.Join(base, "devs", "a"))
	other := filepath.Join(base, "devs", "z")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := FindChipForDevice(root, "drivetemp", other)
	if err == nil || !strings.Contains(err.Error(), "drivetemp") || !strings.Contains(err.Error(), other) {
		t.Errorf("err = %v, want it to name the chip and the device", err)
	}
}

func TestFindChipForDevice_IgnoresOtherNames(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "hwmon")
	dev := filepath.Join(base, "devs", "a")
	writeBoundChip(t, root, "hwmon0", "nvme", dev)

	if _, err := FindChipForDevice(root, "drivetemp", dev); err == nil {
		t.Error("expected an error: the only chip bound to the device has another name")
	}
}
