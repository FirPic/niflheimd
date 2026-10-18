// Package dell drives fan control on Dell PowerEdge BMCs with OEM IPMI commands.
package dell

import (
	"context"
	"fmt"

	"github.com/FirPic/niflheimd/internal/ipmibus"
)

// ManufacturerID is Dell's IANA enterprise number.
const ManufacturerID uint32 = 674

const (
	netFnOEM = 0x30
	cmdFan   = 0x30

	subModeSelect = 0x01
	modeManual    = 0x00
	modeAuto      = 0x01

	subSetPWM = 0x02
	allFans   = 0xFF
)

// Controller implements fan control over a Commander.
type Controller struct {
	bus ipmibus.Commander
}

// New returns a Controller that sends its commands through c.
func New(c ipmibus.Commander) *Controller {
	return &Controller{bus: c}
}

// Probe checks that the firmware accepts the Dell fan commands. It sends the
// auto-mode command, which is idempotent: auto is the BMC's default state.
func (c *Controller) Probe(ctx context.Context) error {
	if err := c.RestoreAuto(ctx); err != nil {
		return fmt.Errorf("dell fan commands rejected by the firmware: %w", err)
	}
	return nil
}

// EnterManual switches the BMC to manual fan control.
func (c *Controller) EnterManual(ctx context.Context) error {
	return c.send(ctx, ipmibus.Normal, subModeSelect, modeManual)
}

// SetPWM sets every fan to percent (0-100).
func (c *Controller) SetPWM(ctx context.Context, percent int) error {
	if percent < 0 || percent > 100 {
		return fmt.Errorf("pwm %d out of range [0-100]", percent)
	}
	return c.send(ctx, ipmibus.Normal, subSetPWM, allFans, byte(percent))
}

// RestoreAuto hands fan control back to the BMC, ahead of routine traffic.
func (c *Controller) RestoreAuto(ctx context.Context) error {
	return c.send(ctx, ipmibus.High, subModeSelect, modeAuto)
}

func (c *Controller) send(ctx context.Context, p ipmibus.Priority, data ...byte) error {
	_, err := c.bus.Do(ctx, p, ipmibus.Request{NetFn: netFnOEM, Cmd: cmdFan, Data: data})
	return err
}
