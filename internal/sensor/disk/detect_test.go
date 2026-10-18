package disk

import (
	"os"
	"path/filepath"
	"testing"
)

// writeDisk builds /sys-like block/<name>/device -> <devDir> with vendor and model files.
func writeDisk(t *testing.T, sysRoot, name, vendor, model, devDir string) {
	t.Helper()
	dev := filepath.Join(sysRoot, "devices", devDir)
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	for file, content := range map[string]string{"vendor": vendor, "model": model} {
		if err := os.WriteFile(filepath.Join(dev, file), []byte(content+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	block := filepath.Join(sysRoot, "block", name)
	if err := os.MkdirAll(block, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dev, filepath.Join(block, "device")); err != nil {
		t.Fatal(err)
	}
}

func TestDetect(t *testing.T) {
	cases := []struct {
		name, vendor, model, devDir string
		want                        Kind
	}{
		{"ATA disk", "ATA     ", "WDC WD120EFAX-68", "host0/target0:0:0/0:0:0:0", ATA},
		{"SAS disk", "SEAGATE ", "ST4000NM0023", "host1/port-1:0/end_device-1:0/target1:0:0/1:0:0:0", SAS},
		{"PERC virtual disk", "DELL    ", "PERC H730P Mini", "host2/target2:2:0/2:2:0:0", RAID},
		{"generic virtual disk", "DELL    ", "Virtual Disk", "host2/target2:2:1/2:2:1:0", RAID},
		{"unknown", "FOO     ", "Mystery", "host3/target3:0:0/3:0:0:0", Unknown},
	}
	for _, c := range cases {
		sys := t.TempDir()
		writeDisk(t, sys, "sda", c.vendor, c.model, c.devDir)
		got, err := Detect(sys, "sda")
		if err != nil || got != c.want {
			t.Errorf("%s: Detect = %q, %v; want %q", c.name, got, err, c.want)
		}
	}
}

func TestDetect_RAIDWinsOverATAVendor(t *testing.T) {
	sys := t.TempDir()
	writeDisk(t, sys, "sda", "ATA     ", "MegaRAID virtual", "host0/target0:0:0/0:0:0:0")
	if got, err := Detect(sys, "sda"); err != nil || got != RAID {
		t.Errorf("Detect = %q, %v; want raid", got, err)
	}
}

func TestDetect_MissingDevice(t *testing.T) {
	if _, err := Detect(t.TempDir(), "sdz"); err == nil {
		t.Error("expected an error for a disk absent from sysfs, got nil")
	}
}

func TestKernelName_ByIdSymlink(t *testing.T) {
	dev := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dev, "dev", "disk", "by-id"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "dev", "sdb"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../../sdb", filepath.Join(dev, "dev", "disk", "by-id", "wwn-0x5000")); err != nil {
		t.Fatal(err)
	}

	got, err := KernelName(dev, "/dev/disk/by-id/wwn-0x5000")
	if err != nil || got != "sdb" {
		t.Errorf("KernelName = %q, %v; want sdb", got, err)
	}
}

func TestList_OnlySd(t *testing.T) {
	sys := t.TempDir()
	for _, name := range []string{"sdb", "sda", "loop0", "dm-0", "md0", "sr0", "nvme0n1", "ram0"} {
		if err := os.MkdirAll(filepath.Join(sys, "block", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got, err := List(sys)
	if err != nil || len(got) != 2 || got[0] != "sda" || got[1] != "sdb" {
		t.Errorf("List = %v, %v; want [sda sdb]", got, err)
	}
}
