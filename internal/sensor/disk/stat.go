package disk

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const sectorBytes = 512

// ioStat holds the cumulative I/O counters of /sys/block/<disk>/stat.
type ioStat struct {
	reads, writes, readSectors, writeSectors uint64
}

// readStat parses the kernel's block layer counters: fields 1, 3, 5 and 7 are
// reads completed, sectors read, writes completed and sectors written.
func readStat(path string) (ioStat, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return ioStat{}, fmt.Errorf("read disk counters: %w", err)
	}
	fields := strings.Fields(string(data))
	if len(fields) < 7 {
		return ioStat{}, fmt.Errorf("disk counters %s: %d fields, want at least 7", path, len(fields))
	}

	var v [4]uint64
	for i, idx := range []int{0, 2, 4, 6} {
		n, err := strconv.ParseUint(fields[idx], 10, 64)
		if err != nil {
			return ioStat{}, fmt.Errorf("disk counters %s: field %d: %w", path, idx+1, err)
		}
		v[i] = n
	}
	return ioStat{reads: v[0], readSectors: v[1], writes: v[2], writeSectors: v[3]}, nil
}
