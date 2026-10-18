//go:build linux

package openipmi

import (
	"testing"
	"unsafe"
)

func TestStructSizes(t *testing.T) {
	if unsafe.Sizeof(uintptr(0)) != 8 {
		t.Skip("kernel struct sizes below are for 64-bit")
	}
	if got := unsafe.Sizeof(ipmiReq{}); got != 40 {
		t.Errorf("sizeof(ipmiReq) = %d, want 40", got)
	}
	if got := unsafe.Sizeof(ipmiRecv{}); got != 48 {
		t.Errorf("sizeof(ipmiRecv) = %d, want 48", got)
	}
	if got := unsafe.Sizeof(systemInterfaceAddr{}); got != 8 {
		t.Errorf("sizeof(systemInterfaceAddr) = %d, want 8", got)
	}
}

func TestDecodeReply(t *testing.T) {
	resp, err := decodeReply([]byte{0x00, 0xA2, 0x02}, 3)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.CompletionCode != 0 || string(resp.Data) != string([]byte{0xA2, 0x02}) {
		t.Errorf("resp = %+v, want code 0 and data a2 02", resp)
	}

	resp, err = decodeReply([]byte{0xC1}, 1)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.CompletionCode != 0xC1 || len(resp.Data) != 0 {
		t.Errorf("resp = %+v, want code 0xC1 and no data", resp)
	}
}

func TestDecodeReply_Empty(t *testing.T) {
	if _, err := decodeReply([]byte{0x00}, 0); err == nil {
		t.Fatal("expected an error for an empty reply, got nil")
	}
}

func TestDecodeReply_LengthBeyondBuffer(t *testing.T) {
	if _, err := decodeReply([]byte{0x00}, 5); err == nil {
		t.Fatal("expected an error when n exceeds the buffer, got nil")
	}
}
