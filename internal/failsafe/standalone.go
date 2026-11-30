package failsafe

import (
	"context"
	"errors"
	"log/slog"
	"time"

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
	return RestoreWithRetry(fan, restoreAttempts, restoreDelay, restoreTimeout)
}

// detectWithRetry gives a momentarily busy BMC the same number of chances as
// the restore itself. An unsupported vendor is a definitive answer.
func detectWithRetry(c ipmibus.Commander, vendorOverride string) (fanctl.FanController, error) {
	var fan fanctl.FanController
	var err error
	for i := 0; i < restoreAttempts; i++ {
		if i > 0 {
			time.Sleep(restoreDelay)
		}
		ctx, cancel := context.WithTimeout(context.Background(), detectTimeout)
		fan, err = fanctl.Detect(ctx, c, vendorOverride)
		cancel()
		if err == nil || errors.Is(err, fanctl.ErrUnsupportedVendor) {
			break
		}
	}
	return fan, err
}
