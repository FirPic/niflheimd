package hwmon

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var tempInputPattern = regexp.MustCompile(`^temp(\d+)_input$`)

// ReadTemperature reads the temp*_input files directly inside chipPath in
// ascending channel order and returns the first one that reads and parses,
// in whole degrees Celsius (rounded to nearest).
func ReadTemperature(chipPath string) (int, error) {
	filenames, err := tempInputFiles(chipPath)
	if err != nil {
		return 0, err
	}

	var errs []error
	for _, filename := range filenames {
		celsius, err := readTempInput(filepath.Join(chipPath, filename))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", filename, err))
			continue
		}
		return celsius, nil
	}
	return 0, fmt.Errorf("no readable temp*_input in %s: %w", chipPath, errors.Join(errs...))
}

func readTempInput(path string) (int, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return 0, fmt.Errorf("failed to read: %w", err)
	}

	milliCelsius, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		return 0, fmt.Errorf("failed to parse content as an integer: %w", err)
	}

	return roundMilliCelsius(milliCelsius), nil
}

// roundMilliCelsius rounds to the nearest degree (halves towards +infinity),
// using floor division so negative values round correctly.
func roundMilliCelsius(m int) int {
	v := m + 500
	q := v / 1000
	if v%1000 < 0 {
		q--
	}
	return q
}

// tempInputFiles returns the temp*_input file names in chipPath, sorted by
// channel number.
func tempInputFiles(chipPath string) ([]string, error) {
	entries, err := os.ReadDir(chipPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read chip directory %s: %w", chipPath, err)
	}

	var names []string
	for _, entry := range entries {
		if tempInputPattern.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("no temp*_input file found in %s", chipPath)
	}

	sortByTrailingNumber(names, tempInputPattern)
	return names, nil
}
