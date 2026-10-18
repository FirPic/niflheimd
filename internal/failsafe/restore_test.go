package failsafe

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRestorer struct {
	failures  int
	calls     int
	badCtx    bool
	lastError error
}

func (f *fakeRestorer) RestoreAuto(ctx context.Context) error {
	f.calls++
	if _, ok := ctx.Deadline(); !ok || ctx.Err() != nil {
		f.badCtx = true
	}
	if f.calls <= f.failures {
		f.lastError = errors.New("bmc busy")
		return f.lastError
	}
	return nil
}

func TestRestoreWithRetry_SucceedsAfterFailures(t *testing.T) {
	f := &fakeRestorer{failures: 2}
	if err := RestoreWithRetry(f, 3, time.Millisecond, time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.calls != 3 {
		t.Errorf("calls = %d, want 3", f.calls)
	}
}

func TestRestoreWithRetry_AllFail(t *testing.T) {
	f := &fakeRestorer{failures: 100}
	err := RestoreWithRetry(f, 3, time.Millisecond, time.Second)
	if err == nil || !errors.Is(err, f.lastError) {
		t.Fatalf("err = %v, want the last attempt's error", err)
	}
	if f.calls != 3 {
		t.Errorf("calls = %d, want exactly 3", f.calls)
	}
}

func TestRestoreWithRetry_UsesItsOwnContext(t *testing.T) {
	f := &fakeRestorer{}
	if err := RestoreWithRetry(f, 1, 0, time.Second); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if f.badCtx {
		t.Error("attempt context must carry a deadline and not be cancelled")
	}
}

func TestRestoreWithRetry_WaitsBetweenAttempts(t *testing.T) {
	f := &fakeRestorer{failures: 100}
	start := time.Now()
	_ = RestoreWithRetry(f, 3, 40*time.Millisecond, time.Second)
	if elapsed := time.Since(start); elapsed < 80*time.Millisecond {
		t.Errorf("took %v, want >= 80ms (two delays)", elapsed)
	}
}
