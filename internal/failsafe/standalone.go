package failsafe

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/bmcwatchdog"
	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
)

const detectTimeout = 5 * time.Second

// RestoreAuto detects the BMC vendor behind c and hands fan control back to
// it. An unknown override is ignored in favour of detection. An unsupported
// vendor returns the detection error and sends no fan command. It is the whole
// job of the standalone restore executable.
func RestoreAuto(c ipmibus.Commander, vendorOverride string) error {
	fan, err := detectWithRetry(c, vendorOverride)
	if vendorOverride != "" && errors.Is(err, fanctl.ErrUnsupportedVendor) {
		slog.Warn("ignoring the vendor override, detecting the BMC instead", "error", err)
		fan, err = detectWithRetry(c, "")
	}
	if err != nil {
		return err
	}
	// The daemon may have died with the BMC watchdog armed: stop it once auto mode
	// is back, or the BMC would power the host down. Off in the config or not,
	// only a timer of this package's own use is stopped.
	return RestoreWithRetry(bmcwatchdog.Wrap(fan, c, 0), restoreAttempts, restoreDelay, restoreTimeout)
}

// detectWithRetry gives a momentarily busy BMC the same number of chances as
// the restore itself. An unsupported vendor is a definitive answer.
func detectWithRetry(c ipmibus.Commander, vendorOverride string) (fanctl.FanController, error) {
	var fan fanctl.FanController
	err := retry(restoreAttempts, restoreDelay, func() (bool, error) {
		ctx, cancel := context.WithTimeout(context.Background(), detectTimeout)
		defer cancel()
		var err error
		fan, err = fanctl.Detect(ctx, c, vendorOverride)
		return err != nil && !errors.Is(err, fanctl.ErrUnsupportedVendor), err
	})
	return fan, err
}
