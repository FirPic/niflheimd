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

// chipDirs returns the paths under root in hwmon number order (hwmon2 before
// hwmon10).
func chipDirs(root string) ([]string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("failed to read hwmon root %s: %w", root, err)
	}

	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	sortByTrailingNumber(names, chipDirPattern)

	for i, name := range names {
		names[i] = filepath.Join(root, name)
	}
	return names, nil
}

// FindChips returns every hwmon chip directory under root whose "name" file
// matches chipName, in hwmon number order. Several chips may share a name (one
// coretemp per CPU socket). It returns an error when there is none.
func FindChips(root string, chipName string) ([]string, error) {
	dirs, err := chipDirs(root)
	if err != nil {
		return nil, err
	}

	var found []string
	var readErrs []error
	for _, chipPath := range dirs {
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
			found = append(found, chipPath)
		}
	}
	if len(found) > 0 {
		return found, nil
	}

	notFound := fmt.Errorf("hwmon chip %q not found under %s", chipName, root)
	if len(readErrs) > 0 {
		return nil, errors.Join(notFound, errors.Join(readErrs...))
	}
	return nil, notFound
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
	dirs, err := chipDirs(root)
	if err != nil {
		return "", err
	}

	for _, chipPath := range dirs {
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
