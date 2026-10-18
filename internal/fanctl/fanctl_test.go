package fanctl

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestDetect_DellByManufacturerID(t *testing.T) {
	fc := &fakeCommander{resp: deviceIDReply(674)}
	fan, err := Detect(context.Background(), fc, "")
	if err != nil || fan == nil {
		t.Fatalf("Detect = %v, %v; want a controller", fan, err)
	}
	if len(fc.reqs) != 1 || fc.reqs[0].NetFn != 0x06 || fc.reqs[0].Cmd != 0x01 {
		t.Errorf("requests = %+v, want only Get Device ID", fc.reqs)
	}
}

func TestDetect_UnknownManufacturer(t *testing.T) {
	fc := &fakeCommander{resp: deviceIDReply(10876)}
	fan, err := Detect(context.Background(), fc, "")
	if !errors.Is(err, ErrUnsupportedVendor) {
		t.Fatalf("err = %v, want ErrUnsupportedVendor", err)
	}
	if fan != nil {
		t.Error("expected a nil controller for an unsupported vendor")
	}
	if msg := err.Error(); !strings.Contains(msg, "10876") || !strings.Contains(msg, "dell") {
		t.Errorf("message %q should name the detected ID and the supported vendors", msg)
	}
	if len(fc.reqs) != 1 {
		t.Errorf("sent %d requests, want only Get Device ID", len(fc.reqs))
	}
}

func TestDetect_OverrideSkipsDetection(t *testing.T) {
	fc := &fakeCommander{}
	fan, err := Detect(context.Background(), fc, " Dell ")
	if err != nil || fan == nil {
		t.Fatalf("Detect = %v, %v; want a controller", fan, err)
	}
	if len(fc.reqs) != 0 {
		t.Errorf("sent %d requests, want none", len(fc.reqs))
	}
}

func TestDetect_OverrideUnknown(t *testing.T) {
	fc := &fakeCommander{}
	_, err := Detect(context.Background(), fc, "supermicro")
	if !errors.Is(err, ErrUnsupportedVendor) {
		t.Fatalf("err = %v, want ErrUnsupportedVendor", err)
	}
	if len(fc.reqs) != 0 {
		t.Errorf("sent %d requests, want none", len(fc.reqs))
	}
}

func TestDetect_ControllerWorksEndToEnd(t *testing.T) {
	fc := &fakeCommander{resp: deviceIDReply(674)}
	fan, err := Detect(context.Background(), fc, "")
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if err := fan.SetPWM(context.Background(), 30); err != nil {
		t.Fatalf("SetPWM: %v", err)
	}
	last := fc.reqs[len(fc.reqs)-1]
	if last.NetFn != 0x30 || last.Cmd != 0x30 || string(last.Data) != string([]byte{0x02, 0xFF, 0x1E}) {
		t.Errorf("last request = %+v, want Dell set-PWM 30%%", last)
	}
}
