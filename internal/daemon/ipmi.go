package daemon

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

// ipmiMutex protects access to the IPMI bus. Only one ipmitool command can be
// executed at a time to prevent bus collisions and timeouts.
var ipmiMutex sync.Mutex

// ExecuteIPMICommand safely executes an ipmitool command using a global mutex.
// It acquires the mutex before execution and releases it afterwards.
// A timeout is applied to prevent indefinite blocking.
func ExecuteIPMICommand(timeout time.Duration, args ...string) ([]byte, error) {
	ipmiMutex.Lock()
	defer ipmiMutex.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "ipmitool", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return output, fmt.Errorf("ipmitool command timed out after %s: %w, output: %s", timeout, ctx.Err(), string(output))
		}
		return output, fmt.Errorf("ipmitool command failed: %w, output: %s", err, string(output))
	}
	return output, nil
}
