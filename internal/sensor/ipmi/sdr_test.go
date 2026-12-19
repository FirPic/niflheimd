package ipmi

import (
	"context"
	"strings"
	"testing"

	"github.com/FirPic/niflheimd/internal/ipmibus"

	"github.com/FirPic/niflheimd/internal/sensor/ipmi/ipmitest"
)

// fakeSDR serves a small SDR repository and sensor readings.
type fakeSDR struct {
	records     [][]byte
	rejectWhole bool // answer whole-record reads with completion code 0xCA
	loop        bool // every record claims to be followed by itself
	readings    map[byte]ipmibus.Response
	err         error
	reqs        []ipmibus.Request
	cancelNext  int // answer this many record reads with 0xC5 (reservation cancelled)
}

func (f *fakeSDR) Do(_ context.Context, _ ipmibus.Priority, req ipmibus.Request) (ipmibus.Response, error) {
	f.reqs = append(f.reqs, req)
	if f.err != nil {
		return ipmibus.Response{}, f.err
	}
	switch {
	case req.NetFn == 0x0A && req.Cmd == 0x22:
		return ipmibus.Response{Data: []byte{0x01, 0x00}}, nil
	case req.NetFn == 0x0A && req.Cmd == 0x23:
		if f.cancelNext > 0 {
			f.cancelNext--
			return ipmibus.Response{}, &ipmibus.CompletionError{Code: 0xC5}
		}
		return f.getSDR(req.Data)
	case req.NetFn == 0x04 && req.Cmd == 0x2D:
		return f.readings[req.Data[0]], nil
	}
	return ipmibus.Response{}, &ipmibus.CompletionError{Code: 0xC1}
}

func (f *fakeSDR) getSDR(data []byte) (ipmibus.Response, error) {
	id := int(data[2]) | int(data[3])<<8
	offset, count := int(data[4]), int(data[5])
	if count == 0xFF && f.rejectWhole {
		return ipmibus.Response{}, &ipmibus.CompletionError{Code: 0xCA}
	}

	rec := f.records[id]
	end := min(offset+count, len(rec))
	if count == 0xFF {
		end = len(rec)
	}
	next := id + 1
	switch {
	case f.loop:
		next = id
	case next >= len(f.records):
		next = 0xFFFF
	}
	return ipmibus.Response{Data: append([]byte{byte(next), byte(next >> 8)}, rec[offset:end]...)}, nil
}

func threeRecords() [][]byte {
	other := ipmitest.FullRecord(0x01, "Other", 1, 0, 0, 0, 0)
	other[3] = 0x02
	return [][]byte{
		other,
		ipmitest.FullRecord(0x02, "Inlet Temp", 1, 0, 0, 0, 0),
		ipmitest.FullRecord(0x04, "Exhaust Temp", 1, 0, 0, 0, 0),
	}
}

func TestFindSensor_Found(t *testing.T) {
	f, err := findSensor(context.Background(), &fakeSDR{records: threeRecords()}, "Exhaust Temp")
	if err != nil {
		t.Fatalf("findSensor: %v", err)
	}
	if f.number != 0x04 || f.name != "Exhaust Temp" {
		t.Errorf("found %+v, want sensor 0x04 Exhaust Temp", f)
	}
}

func TestFindSensor_NotFound(t *testing.T) {
	_, err := findSensor(context.Background(), &fakeSDR{records: threeRecords()}, "Fan Speed")
	if err == nil || !strings.Contains(err.Error(), "Fan Speed") || !strings.Contains(err.Error(), "3 records") {
		t.Errorf("err = %v, want it to name the sensor and the 3 scanned records", err)
	}
}

func TestFindSensor_ChunkedFallback(t *testing.T) {
	f, err := findSensor(context.Background(), &fakeSDR{records: threeRecords(), rejectWhole: true}, "Exhaust Temp")
	if err != nil || f.number != 0x04 {
		t.Fatalf("findSensor = %+v, %v; want sensor 0x04 through chunked reads", f, err)
	}
}

func TestFindSensor_Loop(t *testing.T) {
	_, err := findSensor(context.Background(), &fakeSDR{records: threeRecords(), loop: true}, "Nope")
	if err == nil {
		t.Fatal("expected an error for a repository that never ends, got nil")
	}
}

func TestFindSensor_StopsEarly(t *testing.T) {
	fs := &fakeSDR{records: threeRecords()}
	fs.records[0] = ipmitest.FullRecord(0x01, "Exhaust Temp", 1, 0, 0, 0, 0)
	if _, err := findSensor(context.Background(), fs, "Exhaust Temp"); err != nil {
		t.Fatalf("findSensor: %v", err)
	}
	if len(fs.reqs) != 2 {
		t.Errorf("sent %d requests, want 2 (reserve + first record)", len(fs.reqs))
	}
}

func TestFindSensor_RetriesWhenTheReservationIsCancelled(t *testing.T) {
	f, err := findSensor(context.Background(), &fakeSDR{records: threeRecords(), cancelNext: scanAttempts - 1}, "Exhaust Temp")
	if err != nil || f.number != 0x04 {
		t.Fatalf("findSensor = %+v, %v; want sensor 0x04 after retries", f, err)
	}
	if _, err := findSensor(context.Background(), &fakeSDR{records: threeRecords(), cancelNext: scanAttempts}, "Exhaust Temp"); err == nil {
		t.Error("expected an error once every attempt is cancelled, got nil")
	}
}
