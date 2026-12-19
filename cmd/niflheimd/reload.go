package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
	"github.com/FirPic/niflheimd/internal/logger"
	"github.com/FirPic/niflheimd/internal/metrics"
)

type intervalSetter interface {
	SetMinInterval(time.Duration)
}

// loadReload reads and fully validates the configuration at path. It returns
// the restart-only settings that differ from the running configuration.
func loadReload(path string, running *config.Config) (*config.Config, []string, error) {
	next, err := config.Load(path)
	if err != nil {
		return nil, nil, err
	}
	if err := next.Validate(); err != nil {
		return nil, nil, fmt.Errorf("invalid configuration: %w", err)
	}
	for _, curve := range running.Sensors.CurveNames() {
		if _, ok := next.Curves[curve]; !ok {
			return nil, nil, fmt.Errorf("curve %q is used by a running sensor: removing or renaming it needs a restart", curve)
		}
	}
	return next, config.RestartKeys(running, next), nil
}

func toReload(cfg *config.Config) daemon.Reload {
	return daemon.Reload{
		Curves:        cfg.Curves,
		HysteresisPWM: cfg.System.HysteresisPWMPercent,
		DryRun:        cfg.System.DryRun,
	}
}

// watchReloads applies a new configuration on every signal on hup. An invalid
// file changes nothing. out has capacity 1 and the latest reload replaces a
// pending one.
func watchReloads(ctx context.Context, hup <-chan os.Signal, path string, running *config.Config, bus intervalSetter, out chan daemon.Reload, reg *metrics.Registry) {
	for {
		select {
		case <-hup:
			running = reloadOnce(path, running, bus, out, reg)
		case <-ctx.Done():
			return
		}
	}
}

func reloadOnce(path string, running *config.Config, bus intervalSetter, out chan daemon.Reload, reg *metrics.Registry) *config.Config {
	const name, help = "niflheimd_config_reloads_total", "Configuration reloads on SIGHUP."
	next, restart, err := loadReload(path, running)
	if err != nil {
		reg.Inc(name, help, "result", "error")
		slog.Error("configuration reload rejected, keeping the current settings", "error", err)
		return running
	}
	reg.Inc(name, help, "result", "ok")
	if len(restart) > 0 {
		slog.Warn("these settings changed but need a restart to apply", "keys", restart)
	}

	warnDeprecated(next)
	logger.SetLevel(next.System.LogLevel)
	bus.SetMinInterval(time.Duration(next.IPMI.MinCommandIntervalMS) * time.Millisecond)

	select {
	case <-out:
	default:
	}
	out <- toReload(next)
	return config.WithReloadable(running, next)
}
