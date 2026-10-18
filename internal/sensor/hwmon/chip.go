package hwmon

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var chipDirPattern = regexp.MustCompile(`^hwmon(\d+)$`)

// FindChip searches root for an hwmon chip directory whose "name" file
// matches chipName, and returns that directory's path. When several chips
// share the name, the lowest-numbered hwmonN wins (hwmon2 before hwmon10).
func FindChip(root string, chipName string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("failed to read hwmon root %s: %w", root, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sortByTrailingNumber(names, chipDirPattern)

	var readErrs []error
	for _, dir := range names {
		chipPath := filepath.Join(root, dir)
		name, err := readChipName(chipPath)
		if err != nil {
			// A directory without a name file is not a chip; anything else
			// (permissions, I/O) may hide the chip we want, so report it.
			if !errors.Is(err, fs.ErrNotExist) {
				readErrs = append(readErrs, err)
			}
			continue
		}
		if name == chipName {
			return chipPath, nil
		}
	}

	notFound := fmt.Errorf("hwmon chip %q not found under %s", chipName, root)
	if len(readErrs) > 0 {
		return "", errors.Join(notFound, errors.Join(readErrs...))
	}
	return "", notFound
}

func readChipName(chipPath string) (string, error) {
	data, err := os.ReadFile(filepath.Join(chipPath, "name"))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// sortByTrailingNumber orders names matching pattern (one capture group: an
// integer) by that integer; non-matching names go last, in lexical order.
func sortByTrailingNumber(names []string, pattern *regexp.Regexp) {
	index := func(s string) int {
		if m := pattern.FindStringSubmatch(s); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil {
				return n
			}
		}
		return -1
	}
	sort.SliceStable(names, func(i, j int) bool {
		a, b := index(names[i]), index(names[j])
		switch {
		case a >= 0 && b >= 0:
			return a < b
		case a >= 0:
			return true
		case b >= 0:
			return false
		default:
			return names[i] < names[j]
		}
	})
}

// FindChipForDevice returns the hwmon chip named chipName whose "device"
// symlink resolves to devicePath, to pick one chip among several with the same
// name (one per disk for drivetemp).
func FindChipForDevice(root, chipName, devicePath string) (string, error) {
	want, err := filepath.EvalSymlinks(devicePath)
	if err != nil {
		return "", fmt.Errorf("resolve device %s: %w", devicePath, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("failed to read hwmon root %s: %w", root, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sortByTrailingNumber(names, chipDirPattern)

	for _, dir := range names {
		chipPath := filepath.Join(root, dir)
		if boundTo(chipPath, chipName, want) {
			return chipPath, nil
		}
	}
	return "", fmt.Errorf("no hwmon chip %q bound to device %s under %s", chipName, devicePath, root)
}

func boundTo(chipPath, chipName, resolvedDevice string) bool {
	name, err := readChipName(chipPath)
	if err != nil || name != chipName {
		return false
	}
	got, err := filepath.EvalSymlinks(filepath.Join(chipPath, "device"))
	return err == nil && got == resolvedDevice
}
