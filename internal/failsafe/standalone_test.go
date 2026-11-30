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

func TestRestoreAuto_Dell(t *testing.T) {
	fc := &fakeCommander{resp: deviceID(674)}
	if err := RestoreAuto(fc, ""); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	last := fc.reqs[len(fc.reqs)-1]
	if last.NetFn != 0x30 || last.Cmd != 0x30 || string(last.Data) != string([]byte{0x01, 0x01}) {
		t.Errorf("last request = %+v, want the Dell auto-mode command", last)
	}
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
	last := fc.reqs[len(fc.reqs)-1]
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
