package dell

import (
	"context"
	"errors"
	"testing"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

type call struct {
	prio ipmibus.Priority
	req  ipmibus.Request
}

type fakeCommander struct {
	calls []call
	err   error
}

func (f *fakeCommander) Do(_ context.Context, p ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	f.calls = append(f.calls, call{p, req})
	return ipmibus.Response{}, f.err
}

func assertCall(t *testing.T, fc *fakeCommander, prio ipmibus.Priority, data ...byte) {
	t.Helper()
	if len(fc.calls) != 1 {
		t.Fatalf("sent %d requests, want 1", len(fc.calls))
	}
	got := fc.calls[0]
	if got.req.NetFn != 0x30 || got.req.Cmd != 0x30 {
		t.Errorf("NetFn/Cmd = %#x/%#x, want 0x30/0x30", got.req.NetFn, got.req.Cmd)
	}
	if string(got.req.Data) != string(data) {
		t.Errorf("Data = %#v, want %#v", got.req.Data, data)
	}
	if got.prio != prio {
		t.Errorf("priority = %v, want %v", got.prio, prio)
	}
}

func TestController_EnterManual(t *testing.T) {
	fc := &fakeCommander{}
	if err := New(fc).EnterManual(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCall(t, fc, ipmibus.Normal, 0x01, 0x00)
}

func TestController_RestoreAuto(t *testing.T) {
	fc := &fakeCommander{}
	if err := New(fc).RestoreAuto(context.Background()); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCall(t, fc, ipmibus.High, 0x01, 0x01)
}

func TestController_SetPWM(t *testing.T) {
	fc := &fakeCommander{}
	if err := New(fc).SetPWM(context.Background(), 42); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	assertCall(t, fc, ipmibus.Normal, 0x02, 0xFF, 0x2A)
}

func TestController_SetPWM_OutOfRange(t *testing.T) {
	for _, pct := range []int{-1, 101} {
		fc := &fakeCommander{}
		if err := New(fc).SetPWM(context.Background(), pct); err == nil {
			t.Errorf("SetPWM(%d): expected an error, got nil", pct)
		}
		if len(fc.calls) != 0 {
			t.Errorf("SetPWM(%d) sent %d requests, want 0", pct, len(fc.calls))
		}
	}
}

func TestController_Probe_FirmwareRejects(t *testing.T) {
	fc := &fakeCommander{err: &ipmibus.CompletionError{Code: 0xC1}}
	err := New(fc).Probe(context.Background())
	var ce *ipmibus.CompletionError
	if !errors.As(err, &ce) || ce.Code != 0xC1 {
		t.Fatalf("err = %v, want it to wrap CompletionError 0xC1", err)
	}
}
