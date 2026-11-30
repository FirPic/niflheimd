package main

import (
	"flag"
	"fmt"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/ipmibus/openipmi"
)

const restoreCommandInterval = config.DefaultMinCommandIntervalMS * time.Millisecond

// runRestore hands fan control back to the BMC. systemd runs it after the
// daemon stops, whatever the reason, so the only setting it takes from the
// configuration is the vendor override, and it works without one.
func runRestore(args []string) int {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	device := fs.String("device", ipmiDevice, "IPMI device path")
	vendor := fs.String("vendor", "", "BMC vendor override (default: ipmi.vendor, else auto-detect)")
	configPath := fs.String("config", defaultConfigPath, "configuration to take ipmi.vendor from")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if err := restoreAuto(*device, restoreVendor(*vendor, *configPath)); err != nil {
		slog.Error("failed to restore BMC automatic fan control", "error", err)
		return 1
	}
	slog.Info("BMC automatic fan control restored")
	return 0
}

// restoreVendor prefers the flag over the configuration file.
func restoreVendor(flagVendor, configPath string) string {
	if flagVendor != "" {
		return flagVendor
	}
	return config.VendorOverride(configPath)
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
