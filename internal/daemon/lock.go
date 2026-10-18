package daemon

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// AcquireLock attempts to acquire an exclusive lock on the specified file.
// It returns the locked file object, which must be kept alive for the duration
// of the program, or an error if the lock cannot be acquired (e.g., another instance is running).
func AcquireLock(lockPath string) (*os.File, error) {
	// Open the lock file, creating it if it doesn't exist.
	// Permissions are 0600 to ensure only the owner can read/write it.
	file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("failed to open lock file %s: %w", lockPath, err)
	}

	// Attempt to acquire an exclusive, non-blocking lock.
	// LOCK_EX: Exclusive lock. Only one process can hold an exclusive lock.
	// LOCK_NB: Non-blocking. Return immediately if the lock cannot be acquired.
	err = syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		file.Close() // Clean up the file descriptor on failure
		// If the error is EWOULDBLOCK or EAGAIN, it means another process holds the lock.
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, fmt.Errorf("another instance of niflheimd is already running (lock held on %s)", lockPath)
		}
		return nil, fmt.Errorf("failed to acquire lock on %s: %w", lockPath, err)
	}

	// Return the file. As long as this file remains open in this process, the lock is held.
	// The kernel will automatically release the lock if the process exits or crashes.
	return file, nil
}

// ReleaseLock explicitly removes the lock and closes the file descriptor.
// This should be called during graceful shutdown.
func ReleaseLock(file *os.File) error {
	if file == nil {
		return nil
	}

	// Attempt to unlock before closing.
	syscall.Flock(int(file.Fd()), syscall.LOCK_UN)

	return file.Close()
}
