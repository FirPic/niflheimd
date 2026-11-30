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
	ctx, cancel := context.WithTimeout(context.Background(), detectTimeout)
	defer cancel()

	fan, err := fanctl.Detect(ctx, c, vendorOverride)
	if vendorOverride != "" && errors.Is(err, fanctl.ErrUnsupportedVendor) {
		slog.Warn("ignoring the vendor override, detecting the BMC instead", "error", err)
		fan, err = fanctl.Detect(ctx, c, "")
	}
	if err != nil {
		return err
	}
	return RestoreWithRetry(fan, restoreAttempts, restoreDelay, restoreTimeout)
}
