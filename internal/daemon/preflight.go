package daemon

import (
	"fmt"
	"os/exec"
)

// RequiredBinaries is a list of external commands that niflheimd depends on.
var RequiredBinaries = []string{"ipmitool", "smartctl", "sensors"}

// PreflightCheck verifies that all required external binaries are present in the system's PATH.
// It returns an error if any of the required binaries are not found.
func PreflightCheck() error {
	for _, bin := range RequiredBinaries {
		path, err := exec.LookPath(bin)
		if err != nil {
			return fmt.Errorf("required binary '%s' not found in PATH. Please install it or ensure it's accessible: %w", bin, err)
		}
		// Optionally log the path for debugging or info
		// fmt.Printf("Found %s at: %s\n", bin, path)
		_ = path // To avoid unused variable warning if logging is removed
	}
	return nil
}
