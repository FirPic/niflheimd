package ipmi

import (
	"context"
	"errors"
	"testing"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/ipmibus"

	"github.com/FirPic/niflheimd/internal/sensor/ipmi/ipmitest"
)

func exhaustConfig() config.ChassisExhaustSensorConfig {
	return config.ChassisExhaustSensorConfig{PollSeconds: 5, SensorName: "Exhaust Temp", Curve: "exhaust"}
}

func repoWith(m, b, rExp int, reading ipmibus.Response) *fakeSDR {
	return &fakeSDR{
		records:  [][]byte{ipmitest.FullRecord(0x04, "Exhaust Temp", m, b, 0, rExp, 0)},
		readings: map[byte]ipmibus.Response{0x04: reading},
	}
}

func TestNew_And_Poll(t *testing.T) {
	fs := repoWith(1, 0, 0, ipmibus.Response{Data: []byte{34, 0x40, 0x00}})
	s, err := New(context.Background(), fs, exhaustConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if s.Name() != "chassis_exhaust" || s.CurveName() != "exhaust" {
		t.Errorf("Name/CurveName = %q/%q, want chassis_exhaust/exhaust", s.Name(), s.CurveName())
	}

	got, err := s.Poll(context.Background())
	if err != nil || got != 34 {
		t.Errorf("Poll = %d, %v; want 34, nil", got, err)
	}
	last := fs.reqs[len(fs.reqs)-1]
	if last.NetFn != 0x04 || last.Cmd != 0x2D || len(last.Data) != 1 || last.Data[0] != 0x04 {
		t.Errorf("last request = %+v, want Get Sensor Reading for sensor 4", last)
	}
}

func TestPoll_Rounds(t *testing.T) {
	cases := map[byte]int{8: 1, 12: 2}
	for raw, want := range cases {
		fs := repoWith(1, 5, -1, ipmibus.Response{Data: []byte{raw, 0x40, 0x00}})
		s, err := New(context.Background(), fs, exhaustConfig())
		if err != nil {
			t.Fatalf("New: %v", err)
		}
		if got, err := s.Poll(context.Background()); err != nil || got != want {
			t.Errorf("raw %d: Poll = %d, %v; want %d", raw, got, err, want)
		}
	}
}

func TestPoll_UnavailableReading(t *testing.T) {
	fs := repoWith(1, 0, 0, ipmibus.Response{Data: []byte{34, 0x20, 0x00}})
	s, err := New(context.Background(), fs, exhaustConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := s.Poll(context.Background()); err == nil {
		t.Error("expected an error for an unavailable reading, got nil")
	}
}

func TestPoll_ShortReply(t *testing.T) {
	fs := repoWith(1, 0, 0, ipmibus.Response{Data: []byte{34}})
	s, err := New(context.Background(), fs, exhaustConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := s.Poll(context.Background()); err == nil {
		t.Error("expected an error for a one-byte reply, got nil")
	}
}

func TestNew_UnknownSensorFails(t *testing.T) {
	cfg := exhaustConfig()
	cfg.SensorName = "Nope"
	fs := repoWith(1, 0, 0, ipmibus.Response{})
	if _, err := New(context.Background(), fs, cfg); err == nil {
		t.Error("expected an error for a sensor absent from the repository, got nil")
	}
}

func TestPoll_BusError(t *testing.T) {
	fs := repoWith(1, 0, 0, ipmibus.Response{Data: []byte{34, 0x40, 0x00}})
	s, err := New(context.Background(), fs, exhaustConfig())
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	boom := errors.New("bus down")
	fs.err = boom
	if _, err := s.Poll(context.Background()); !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap the bus error", err)
	}
}
