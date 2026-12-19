// Package bmcwatchdog arms the BMC's IPMI watchdog timer while the fans are in
// manual mode. If the operating system freezes, nothing pets the timer and the
// BMC powers the host down, instead of leaving the fans at a stale speed.
//
// The timer cannot hand the fans back to the BMC: its only actions act on the
// host. These are standard IPMI commands (IPMI 2.0 section 27), not vendor ones.
package bmcwatchdog

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
)

const (
	netFnApp = 0x06
	cmdReset = 0x22
	cmdSet   = 0x24
	cmdGet   = 0x25

	// useOEM keeps clear of the kernel's ipmi_watchdog driver, which uses SMS/OS.
	useOEM        = 0x05
	useMask       = 0x07
	timerRunning  = 0x40
	actionNone    = 0x00
	actionPowerDn = 0x02

	completionInvalidCommand = 0xC1

	// MaxTimeout is what the 16-bit countdown, in 100 ms units, can hold.
	MaxTimeout = 6553 * time.Second
)

// ErrBusy means another user of the BMC's watchdog timer is running: arming
// would take it over.
var ErrBusy = errors.New("the BMC watchdog timer is already in use by something else")

// Fan wraps a fan controller: it arms the timer before manual mode, pets it
// after every fan speed written, and stops it once auto mode is restored. If
// restoring fails the timer stays armed, which is the safe direction.
type Fan struct {
	fanctl.FanController
	bus     ipmibus.Commander
	timeout time.Duration
}

// Wrap returns fan guarded by the BMC watchdog. A timeout of zero never arms
// it but still stops a timer this package armed, which is what the standalone
// restore needs after the daemon died.
func Wrap(fan fanctl.FanController, bus ipmibus.Commander, timeout time.Duration) *Fan {
	return &Fan{FanController: fan, bus: bus, timeout: timeout}
}

// EnterManual arms the timer, then takes manual control. If arming fails the
// fans stay under the BMC.
func (f *Fan) EnterManual(ctx context.Context) error {
	if f.timeout > 0 {
		if err := f.arm(ctx); err != nil {
			return fmt.Errorf("arm the BMC watchdog: %w", err)
		}
	}
	return f.FanController.EnterManual(ctx)
}

// SetPWM writes the speed, then restarts the countdown.
func (f *Fan) SetPWM(ctx context.Context, percent int) error {
	if err := f.FanController.SetPWM(ctx, percent); err != nil {
		return err
	}
	if f.timeout == 0 {
		return nil
	}
	if err := f.send(ctx, ipmibus.Normal, cmdReset); err != nil {
		return fmt.Errorf("pet the BMC watchdog: %w", err)
	}
	return nil
}

// RestoreAuto hands the fans back to the BMC, then stops the timer.
func (f *Fan) RestoreAuto(ctx context.Context) error {
	if err := f.FanController.RestoreAuto(ctx); err != nil {
		return err
	}
	if err := f.disarm(ctx); err != nil {
		return fmt.Errorf("stop the BMC watchdog: %w", err)
	}
	return nil
}

func (f *Fan) arm(ctx context.Context) error {
	running, use, err := f.state(ctx, ipmibus.Normal)
	if err != nil {
		return err
	}
	if running && use != useOEM {
		return ErrBusy
	}
	if err := f.set(ctx, ipmibus.Normal, actionPowerDn, f.timeout); err != nil {
		return err
	}
	// Set only loads the timer; Reset starts the countdown.
	return f.send(ctx, ipmibus.Normal, cmdReset)
}

// disarm stops the timer if it is ours, never another user's. A stopped timer
// of ours is cleared too: after a Set that worked and a Reset that failed it is
// still loaded with its action, and any later Reset would start it.
func (f *Fan) disarm(ctx context.Context) error {
	use, err := f.use(ctx, ipmibus.High)
	var ce *ipmibus.CompletionError
	if errors.As(err, &ce) && ce.Code == completionInvalidCommand {
		return nil // a BMC without the command has no timer to stop
	}
	if err != nil || use != useOEM {
		return err
	}
	// Set stops the timer; the countdown stays non-zero because some BMCs
	// reject a Set with none.
	return f.set(ctx, ipmibus.High, actionNone, MaxTimeout)
}

// state reads whether the timer is running and which use owns it.
func (f *Fan) state(ctx context.Context, p ipmibus.Priority) (running bool, use byte, err error) {
	resp, err := f.bus.Do(ctx, p, ipmibus.Request{NetFn: netFnApp, Cmd: cmdGet})
	if err != nil {
		return false, 0, err
	}
	if len(resp.Data) < 8 {
		return false, 0, fmt.Errorf("short Get Watchdog Timer reply (%d bytes)", len(resp.Data))
	}
	return resp.Data[0]&timerRunning != 0, resp.Data[0] & useMask, nil
}

func (f *Fan) use(ctx context.Context, p ipmibus.Priority) (byte, error) {
	_, use, err := f.state(ctx, p)
	return use, err
}

// set loads the timer; with a zero timeout and no action it leaves it stopped.
// The use is logged in the BMC's event log when the timer expires.
func (f *Fan) set(ctx context.Context, p ipmibus.Priority, action byte, timeout time.Duration) error {
	ticks := uint16(timeout / (100 * time.Millisecond))
	return f.send(ctx, p, cmdSet,
		useOEM,      // log expiry, stop the timer while loading it
		action,      // no pre-timeout interrupt
		0,           // pre-timeout interval
		1<<useOEM,   // clear this use's expiry flag
		byte(ticks), // countdown, LSB first
		byte(ticks>>8),
	)
}

func (f *Fan) send(ctx context.Context, p ipmibus.Priority, cmd byte, data ...byte) error {
	_, err := f.bus.Do(ctx, p, ipmibus.Request{NetFn: netFnApp, Cmd: cmd, Data: data})
	return err
}
