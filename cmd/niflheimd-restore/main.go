// Command niflheimd-restore hands fan control back to the BMC. systemd runs it
// after niflheimd stops, whatever the reason.
package main

import (
	"flag"
	"log/slog"
	"os"
	"time"

	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/ipmibus/openipmi"
)

const minCommandInterval = 250 * time.Millisecond

func main() {
	device := flag.String("device", "/dev/ipmi0", "IPMI device path")
	vendor := flag.String("vendor", "", "BMC vendor override (default: auto-detect)")
	flag.Parse()

	if err := run(*device, *vendor); err != nil {
		slog.Error("failed to restore BMC automatic fan control", "error", err)
		os.Exit(1)
	}
	slog.Info("BMC automatic fan control restored")
}

func run(device, vendor string) error {
	dev, err := openipmi.Open(device)
	if err != nil {
		return err
	}
	defer dev.Close()

	bus := ipmibus.New(dev, minCommandInterval)
	defer bus.Close()

	return failsafe.RestoreAuto(bus, vendor)
}
