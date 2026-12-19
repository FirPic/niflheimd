package failsafe

import (
	"context"
	"errors"
	"testing"

	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
)

type fakeCommander struct {
	reqs []ipmibus.Request
	resp ipmibus.Response
}

func (f *fakeCommander) Do(_ context.Context, _ ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	f.reqs = append(f.reqs, req)
	return f.resp, nil
}

func deviceID(manufacturer uint32) ipmibus.Response {
	return ipmibus.Response{Data: []byte{
		0x20, 0x01, 0x00, 0x00, 0x02, 0x00,
		byte(manufacturer), byte(manufacturer >> 8), byte(manufacturer >> 16),
		0x00, 0x00,
	}}
}

// lastFanRequest skips the watchdog Get that follows the restore.
func lastFanRequest(reqs []ipmibus.Request) ipmibus.Request {
	for i := len(reqs) - 1; i >= 0; i-- {
		if reqs[i].NetFn == 0x30 {
			return reqs[i]
		}
	}
	return ipmibus.Request{}
}

func TestRestoreAuto_Dell(t *testing.T) {
	fc := &fakeCommander{resp: deviceID(674)}
	if err := RestoreAuto(fc, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	last := lastFanRequest(fc.reqs)
	if last.NetFn != 0x30 || last.Cmd != 0x30 || string(last.Data) != string([]byte{0x01, 0x01}) {
		t.Errorf("last request = %+v, want the Dell auto-mode command", last)
	}
}

// A daemon killed with the BMC watchdog armed must not leave it to power the
// host down once the service is stopped.
func TestRestoreAuto_StopsAnArmedBMCWatchdog(t *testing.T) {
	fc := &watchdogCommander{}
	if err := RestoreAuto(fc, "dell"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	var cmds []byte
	for _, r := range fc.reqs {
		if r.NetFn == 0x06 {
			cmds = append(cmds, r.Cmd)
		}
	}
	if string(cmds) != string([]byte{0x25, 0x24}) {
		t.Errorf("app commands = % x, want Get (0x25) then Set (0x24) to stop the timer", cmds)
	}
}

// watchdogCommander answers Get Watchdog Timer with a running OEM timer.
type watchdogCommander struct{ fakeCommander }

func (w *watchdogCommander) Do(ctx context.Context, p ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	resp, err := w.fakeCommander.Do(ctx, p, req)
	if req.NetFn == 0x06 && req.Cmd == 0x25 {
		return ipmibus.Response{Data: []byte{0x45, 0, 0, 0, 0, 0, 0, 0}}, nil
	}
	return resp, err
}

func TestRestoreAuto_UnsupportedVendor(t *testing.T) {
	fc := &fakeCommander{resp: deviceID(10876)}
	err := RestoreAuto(fc, "")
	if !errors.Is(err, fanctl.ErrUnsupportedVendor) {
		t.Fatalf("err = %v, want ErrUnsupportedVendor", err)
	}
	if len(fc.reqs) != 1 {
		t.Errorf("sent %d requests, want only Get Device ID", len(fc.reqs))
	}
}

// The override comes from a file that may have changed since the daemon
// started: a name nobody knows must not stop the restore.
func TestRestoreAuto_UnknownOverrideFallsBackToDetection(t *testing.T) {
	fc := &fakeCommander{resp: deviceID(674)}
	if err := RestoreAuto(fc, "dle"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	last := lastFanRequest(fc.reqs)
	if last.NetFn != 0x30 || string(last.Data) != string([]byte{0x01, 0x01}) {
		t.Errorf("last request = %+v, want the Dell auto-mode command", last)
	}
}

type busyCommander struct {
	fakeCommander
	busy int // requests that fail before the BMC answers
}

func (b *busyCommander) Do(ctx context.Context, p ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	resp, err := b.fakeCommander.Do(ctx, p, req)
	if b.busy > 0 {
		b.busy--
		return ipmibus.Response{}, &ipmibus.CompletionError{Code: 0xC0}
	}
	return resp, err
}

func TestRestoreAuto_RetriesDetection(t *testing.T) {
	bc := &busyCommander{fakeCommander: fakeCommander{resp: deviceID(674)}, busy: 2}
	if err := RestoreAuto(bc, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
