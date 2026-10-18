// Package fanctl selects the fan controller matching the BMC's manufacturer.
package fanctl

import (
	"context"
	"fmt"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

const (
	netFnApp       = 0x06
	cmdGetDeviceID = 0x01
	// Get Device ID reply: the manufacturer ID is bytes 6-8, least-significant first.
	manufacturerOffset = 6
	minDeviceIDLen     = 9
)

// ManufacturerID returns the BMC's IANA enterprise number from Get Device ID.
func ManufacturerID(ctx context.Context, c ipmibus.Commander) (uint32, error) {
	resp, err := c.Do(ctx, ipmibus.Normal, ipmibus.Request{NetFn: netFnApp, Cmd: cmdGetDeviceID})
	if err != nil {
		return 0, fmt.Errorf("get device id: %w", err)
	}
	if len(resp.Data) < minDeviceIDLen {
		return 0, fmt.Errorf("get device id: reply has %d bytes, want at least %d", len(resp.Data), minDeviceIDLen)
	}

	d := resp.Data[manufacturerOffset:]
	return uint32(d[0]) | uint32(d[1])<<8 | uint32(d[2])<<16, nil
}
