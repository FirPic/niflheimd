package main

import (
	"flag"
	"fmt"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/ipmibus/openipmi"
)

const restoreCommandInterval = 250 * time.Millisecond

// runRestore hands fan control back to the BMC. systemd runs it after the
// daemon stops, whatever the reason, so it reads no configuration.
func runRestore(args []string) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	device := fs.String("device", ipmiDevice, "IPMI device path")
	vendor := fs.String("vendor", "", "BMC vendor override (default: auto-detect)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if err := restoreAuto(*device, *vendor); err != nil {
		slog.Error("failed to restore BMC automatic fan control", "error", err)
		return 1
	}
	slog.Info("BMC automatic fan control restored")
	return 0
}

func restoreAuto(device, vendor string) error {
	dev, err := openipmi.Open(device)
	if err != nil {
		return fmt.Errorf("restore: %w", err)
	}
	defer dev.Close()

	bus := ipmibus.New(dev, restoreCommandInterval)
	defer bus.Close()

	return failsafe.RestoreAuto(bus, vendor)
}
