// Package disk reads disk temperatures and activity without waking idle disks.
package disk

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Kind is the sort of disk a block device is.
type Kind string

const (
	ATA     Kind = "ata"
	SAS     Kind = "sas"
	RAID    Kind = "raid"
	Unknown Kind = "unknown"
)

var raidModelMarkers = []string{"PERC", "VIRTUAL DISK", "MEGARAID", "LOGICAL VOLUME", "RAID"}

// KernelName resolves a device path such as /dev/disk/by-id/wwn-... to the
// kernel name (sda). devRoot is prefixed to path ("/" in production).
func KernelName(devRoot, path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(filepath.Join(devRoot, path))
	if err != nil {
		return "", fmt.Errorf("resolve disk %s: %w", path, err)
	}
	return filepath.Base(resolved), nil
}

// Detect classifies the block device name from sysfs.
func Detect(sysRoot, name string) (Kind, error) {
	device := filepath.Join(sysRoot, "block", name, "device")
	resolved, err := filepath.EvalSymlinks(device)
	if err != nil {
		return Unknown, fmt.Errorf("disk %s: %w", name, err)
	}

	vendor, err := readTrimmed(filepath.Join(device, "vendor"))
	if err != nil {
		return Unknown, fmt.Errorf("disk %s: %w", name, err)
	}
	model, _ := readTrimmed(filepath.Join(device, "model"))

	switch {
	case isRAIDModel(model):
		return RAID, nil
	case vendor == "ATA":
		return ATA, nil
	case strings.Contains(resolved, "end_device"):
		return SAS, nil
	}
	return Unknown, nil
}

func isRAIDModel(model string) bool {
	upper := strings.ToUpper(model)
	for _, marker := range raidModelMarkers {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}

// List returns the sorted names of the SCSI/SATA disks (sd*) in sysfs.
func List(sysRoot string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(sysRoot, "block"))
	if err != nil {
		return nil, fmt.Errorf("list block devices: %w", err)
	}
	var names []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "sd") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func readTrimmed(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}
