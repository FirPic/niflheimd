package failsafe

import "time"

const (
	restoreAttempts = 3
	restoreDelay    = 500 * time.Millisecond
	restoreTimeout  = 5 * time.Second
)

// Guard restores auto mode when the goroutine it is deferred in panics, then
// re-panics with the original value. Use it as `defer failsafe.Guard(r)`.
func Guard(r Restorer) {
	v := recover()
	if v == nil {
		return
	}
	_ = RestoreWithRetry(r, restoreAttempts, restoreDelay, restoreTimeout)
	panic(v)
}
