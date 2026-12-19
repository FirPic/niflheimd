package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
)

type fakeHost struct {
	sys, dev string
}

func newFakeHost(t *testing.T) fakeHost {
	t.Helper()
	h := fakeHost{sys: t.TempDir(), dev: t.TempDir()}
	for _, dir := range []string{filepath.Join(h.sys, "class", "hwmon"), filepath.Join(h.dev, "dev", "disk", "by-id")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// addDisk creates block/<name> with a vendor/model, optionally a drivetemp chip, and /dev/<name>.
func (h fakeHost) addDisk(t *testing.T, name, vendor, model string, withChip bool) {
	t.Helper()
	devDir := filepath.Join(h.sys, "devices", name)
	if err := os.MkdirAll(devDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(devDir, "vendor"), vendor+"\n")
	write(filepath.Join(devDir, "model"), model+"\n")

	block := filepath.Join(h.sys, "block", name)
	if err := os.MkdirAll(block, 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(block, "stat"), "0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n")
	if err := os.Symlink(devDir, filepath.Join(block, "device")); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(h.dev, "dev", name), "")

	if withChip {
		chip := filepath.Join(h.sys, "class", "hwmon", "hwmon-"+name)
		if err := os.MkdirAll(chip, 0o755); err != nil {
			t.Fatal(err)
		}
		write(filepath.Join(chip, "name"), "drivetemp\n")
		write(filepath.Join(chip, "temp1_input"), "35000\n")
		if err := os.Symlink(devDir, filepath.Join(chip, "device")); err != nil {
			t.Fatal(err)
		}
	}
}

func (h fakeHost) byID(t *testing.T, id, name string) string {
	t.Helper()
	link := filepath.Join(h.dev, "dev", "disk", "by-id", id)
	if err := os.Symlink("../../"+name, link); err != nil {
		t.Fatal(err)
	}
	return "/dev/disk/by-id/" + id
}

func disksConfig(devices ...config.DiskDeviceConfig) config.LocalDisksSensorConfig {
	return config.LocalDisksSensorConfig{PollSeconds: 7, Curve: "disk", IdleAfterSeconds: 600, Devices: devices}
}

func TestDiskSpecs_DisabledSection(t *testing.T) {
	h := newFakeHost(t)
	specs, err := diskSpecs(config.LocalDisksSensorConfig{}, h.sys, h.dev)
	if err != nil || len(specs) != 0 {
		t.Errorf("specs = %v, err = %v; want none", specs, err)
	}
}

func TestDiskSpecs_AutoDetectsReadableDisks(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "ATA     ", "WDC WD120EFAX", true)
	h.addDisk(t, "sdb", "DELL    ", "PERC H730P Mini", false)

	specs, err := diskSpecs(disksConfig(), h.sys, h.dev)
	if err != nil {
		t.Fatalf("diskSpecs: %v", err)
	}
	if len(specs) != 1 || specs[0].Sensor.Name() != "disk_sda" {
		t.Fatalf("specs = %v, want exactly disk_sda", specs)
	}
	if specs[0].Interval != 7*time.Second || specs[0].Window != 1 {
		t.Errorf("spec = %+v, want 7s interval and window 1", specs[0])
	}
}

func TestDiskSpecs_AutoModeNothingReadable(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "DELL    ", "PERC H730P Mini", false)

	_, err := diskSpecs(disksConfig(), h.sys, h.dev)
	if err == nil || !strings.Contains(err.Error(), "local_disks") {
		t.Errorf("err = %v, want a refusal naming sensors.local_disks", err)
	}
}

func TestDiskSpecs_ExplicitDevice(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "ATA     ", "WDC", true)
	path := h.byID(t, "wwn-0x5000", "sda")

	specs, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path, Type: "auto"}), h.sys, h.dev)
	if err != nil || len(specs) != 1 || specs[0].Sensor.Name() != "disk_sda" {
		t.Errorf("specs = %v, err = %v; want disk_sda", specs, err)
	}
}

func TestDiskSpecs_ExplicitRaidFails(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "DELL    ", "PERC H730P Mini", false)
	path := h.byID(t, "wwn-0x5000", "sda")

	for _, typ := range []string{"auto", "raid"} {
		_, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path, Type: typ}), h.sys, h.dev)
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Errorf("type %q: err = %v, want an error naming %s", typ, err, path)
		}
	}
}

func TestDiskSpecs_DeclaredTypeOverridesDetection(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "FOO     ", "Mystery", true)
	path := h.byID(t, "wwn-0x5000", "sda")

	if _, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path, Type: "auto"}), h.sys, h.dev); err == nil {
		t.Error("an undetectable disk declared auto: expected an error asking for a type")
	}
	specs, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path, Type: "ata"}), h.sys, h.dev)
	if err != nil || len(specs) != 1 {
		t.Errorf("declared ata: specs = %v, err = %v; want one sensor", specs, err)
	}
}

func TestDiskSpecs_ExplicitWithoutChipFails(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "ATA     ", "WDC", false)
	path := h.byID(t, "wwn-0x5000", "sda")

	_, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path}), h.sys, h.dev)
	if err == nil || !strings.Contains(err.Error(), "drivetemp") {
		t.Errorf("err = %v, want it to mention drivetemp", err)
	}
}

func TestDiskSpecs_ExplicitSasNotAnSCSIDeviceFails(t *testing.T) {
	h := newFakeHost(t)
	h.addDisk(t, "sda", "SEAGATE ", "ST1000NX0453", false)
	path := h.byID(t, "wwn-0x5000", "sda")

	_, err := diskSpecs(disksConfig(config.DiskDeviceConfig{Path: path, Type: "sas"}), h.sys, h.dev)
	if err == nil || !strings.Contains(err.Error(), path) {
		t.Errorf("err = %v, want an error naming %s", err, path)
	}
}
