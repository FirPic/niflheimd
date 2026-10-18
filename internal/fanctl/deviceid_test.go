package fanctl

import (
	"context"
	"errors"
	"testing"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

func TestManufacturerID_Dell(t *testing.T) {
	fc := &fakeCommander{resp: ipmibus.Response{Data: []byte{
		0x20, 0x01, 0x00, 0x00, 0x02, 0x00, 0xA2, 0x02, 0x00, 0x00, 0x00,
	}}}

	got, err := ManufacturerID(context.Background(), fc)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 674 {
		t.Errorf("ManufacturerID = %d, want 674", got)
	}
	if len(fc.reqs) != 1 {
		t.Fatalf("sent %d requests, want 1", len(fc.reqs))
	}
	req := fc.reqs[0]
	if req.NetFn != 0x06 || req.Cmd != 0x01 || len(req.Data) != 0 {
		t.Errorf("request = %+v, want NetFn 0x06 Cmd 0x01 no data", req)
	}
}

func TestManufacturerID_ShortReply(t *testing.T) {
	fc := &fakeCommander{resp: ipmibus.Response{Data: make([]byte, 8)}}
	if _, err := ManufacturerID(context.Background(), fc); err == nil {
		t.Fatal("expected an error for a reply shorter than 9 bytes, got nil")
	}
}

func TestManufacturerID_TransportError(t *testing.T) {
	boom := errors.New("boom")
	fc := &fakeCommander{err: boom}
	_, err := ManufacturerID(context.Background(), fc)
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap the transport error", err)
	}
}
