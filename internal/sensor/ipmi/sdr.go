package ipmi

import (
	"context"
	"errors"
	"fmt"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

const (
	netFnStorage                   = 0x0A
	cmdReserveSDR                  = 0x22
	cmdGetSDR                      = 0x23
	lastRecord                     = 0xFFFF
	maxRecords                     = 4096
	wholeRecord                    = 0xFF
	chunkSize                      = 16
	headerLen                      = 5
	completionRange                = 0xCA // "cannot return the requested number of bytes"
	completionReservationCancelled = 0xC5
	scanAttempts                   = 3
)

// findSensor walks the SDR repository and returns the first full sensor
// record named name. Another client (ipmitool, ipmievd) reserving the
// repository cancels our reservation, so the walk starts over a few times.
func findSensor(ctx context.Context, c ipmibus.Commander, name string) (fullSensor, error) {
	for attempt := 1; ; attempt++ {
		f, err := scanSDR(ctx, c, name)
		var ce *ipmibus.CompletionError
		if !errors.As(err, &ce) || ce.Code != completionReservationCancelled || attempt == scanAttempts {
			return f, err
		}
	}
}

func scanSDR(ctx context.Context, c ipmibus.Commander, name string) (fullSensor, error) {
	reservation, err := reserve(ctx, c)
	if err != nil {
		return fullSensor{}, err
	}

	id := uint16(0)
	for scanned := 1; scanned <= maxRecords; scanned++ {
		next, rec, err := readRecord(ctx, c, reservation, id)
		if err != nil {
			return fullSensor{}, err
		}
		if f, perr := parseFull(rec); perr == nil && f.name == name {
			return f, nil
		}
		if next == lastRecord {
			return fullSensor{}, fmt.Errorf("sensor %q not found in the SDR repository (%d records scanned)", name, scanned)
		}
		id = next
	}
	return fullSensor{}, fmt.Errorf("sensor %q not found: SDR repository has more than %d records or never ends", name, maxRecords)
}

func reserve(ctx context.Context, c ipmibus.Commander) ([]byte, error) {
	resp, err := c.Do(ctx, ipmibus.Normal, ipmibus.Request{NetFn: netFnStorage, Cmd: cmdReserveSDR})
	if err != nil {
		return nil, fmt.Errorf("reserve SDR repository: %w", err)
	}
	if len(resp.Data) < 2 {
		return nil, fmt.Errorf("reserve SDR repository: short reply (%d bytes)", len(resp.Data))
	}
	return resp.Data[:2], nil
}

// readRecord returns the next record ID and the whole record at id.
func readRecord(ctx context.Context, c ipmibus.Commander, reservation []byte, id uint16) (uint16, []byte, error) {
	next, rec, err := getSDR(ctx, c, reservation, id, 0, wholeRecord)
	var ce *ipmibus.CompletionError
	if errors.As(err, &ce) && ce.Code == completionRange {
		return readChunked(ctx, c, reservation, id)
	}
	return next, rec, err
}

func readChunked(ctx context.Context, c ipmibus.Commander, reservation []byte, id uint16) (uint16, []byte, error) {
	next, rec, err := getSDR(ctx, c, reservation, id, 0, chunkSize)
	if err != nil {
		return 0, nil, err
	}
	if len(rec) < headerLen {
		return 0, nil, fmt.Errorf("sdr record %d: header truncated", id)
	}

	total := int(rec[4]) + headerLen
	for len(rec) < total {
		_, part, err := getSDR(ctx, c, reservation, id, byte(len(rec)), byte(min(chunkSize, total-len(rec))))
		if err != nil {
			return 0, nil, err
		}
		if len(part) == 0 {
			return 0, nil, fmt.Errorf("sdr record %d: empty chunk at offset %d", id, len(rec))
		}
		rec = append(rec, part...)
	}
	return next, rec, nil
}

func getSDR(ctx context.Context, c ipmibus.Commander, reservation []byte, id uint16, offset, count byte) (uint16, []byte, error) {
	data := []byte{reservation[0], reservation[1], byte(id), byte(id >> 8), offset, count}
	resp, err := c.Do(ctx, ipmibus.Normal, ipmibus.Request{NetFn: netFnStorage, Cmd: cmdGetSDR, Data: data})
	if err != nil {
		return 0, nil, fmt.Errorf("get SDR record %d: %w", id, err)
	}
	if len(resp.Data) < 2 {
		return 0, nil, fmt.Errorf("get SDR record %d: short reply (%d bytes)", id, len(resp.Data))
	}
	return uint16(resp.Data[0]) | uint16(resp.Data[1])<<8, resp.Data[2:], nil
}
