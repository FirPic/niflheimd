package fanctl

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/FirPic/niflheimd/internal/fanctl/dell"
	"github.com/FirPic/niflheimd/internal/ipmibus"
)

// ErrUnsupportedVendor means no fan controller exists for the BMC's vendor.
var ErrUnsupportedVendor = errors.New("unsupported BMC vendor")

// FanController is the only place vendor-specific fan commands live.
type FanController interface {
	// Probe checks that the BMC accepts this vendor's fan commands.
	Probe(ctx context.Context) error
	EnterManual(ctx context.Context) error
	SetPWM(ctx context.Context, percent int) error
	// RestoreAuto hands fan control back to the BMC.
	RestoreAuto(ctx context.Context) error
}

var _ FanController = (*dell.Controller)(nil)

type constructor func(ipmibus.Commander) FanController

type entry struct {
	name string
	id   uint32
	new  constructor
}

var registry = []entry{
	{name: "dell", id: dell.ManufacturerID, new: func(c ipmibus.Commander) FanController { return dell.New(c) }},
}

// Supported lists the vendor names Detect accepts as an override.
func Supported() []string {
	names := make([]string, 0, len(registry))
	for _, e := range registry {
		names = append(names, e.name)
	}
	sort.Strings(names)
	return names
}

// Detect returns the fan controller for the BMC behind c. A non-empty
// override names the vendor and skips detection. It sends no fan command.
func Detect(ctx context.Context, c ipmibus.Commander, override string) (FanController, error) {
	if override = strings.ToLower(strings.TrimSpace(override)); override != "" {
		return byName(c, override)
	}

	id, err := ManufacturerID(ctx, c)
	if err != nil {
		return nil, err
	}
	return lookup(c, func(e entry) bool { return e.id == id }, fmt.Sprintf("manufacturer ID %d", id))
}

func byName(c ipmibus.Commander, name string) (FanController, error) {
	return lookup(c, func(e entry) bool { return e.name == name }, fmt.Sprintf("%q", name))
}

// lookup builds the controller of the first registry entry that matches; what
// names the wanted vendor in the error otherwise.
func lookup(c ipmibus.Commander, match func(entry) bool, what string) (FanController, error) {
	for _, e := range registry {
		if match(e) {
			return e.new(c), nil
		}
	}
	return nil, fmt.Errorf("%w: %s (supported: %s)", ErrUnsupportedVendor, what, strings.Join(Supported(), ", "))
}
