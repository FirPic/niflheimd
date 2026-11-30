// Package failsafe hands fan control back to the BMC when anything goes wrong.
package failsafe

import (
	"context"
	"fmt"
	"time"
)

// Restorer is the part of a fan controller the fail-safe needs.
type Restorer interface {
	RestoreAuto(ctx context.Context) error
}

// RestoreWithRetry asks the BMC to resume automatic fan control, trying up to
// attempts times. Each attempt has its own timeout and never inherits a
// caller's context, which may already be cancelled during shutdown.
func RestoreWithRetry(r Restorer, attempts int, delay, timeout time.Duration) error {
	err := retry(attempts, delay, func() (bool, error) {
		err := restoreOnce(r, timeout)
		return err != nil, err
	})
	if err != nil {
		return fmt.Errorf("restore auto mode failed after %d attempts: %w", attempts, err)
	}
	return nil
}

// retry calls fn until it says not to try again or attempts run out, waiting
// delay in between, and returns its last error.
func retry(attempts int, delay time.Duration, fn func() (again bool, err error)) error {
	var again bool
	var err error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			time.Sleep(delay)
		}
		if again, err = fn(); !again {
			break
		}
	}
	return err
}

func restoreOnce(r Restorer, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return r.RestoreAuto(ctx)
}
