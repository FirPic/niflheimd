package main

import (
	"context"
	"fmt"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/sensor"
	"github.com/FirPic/niflheimd/internal/sensor/hwmon"
	"github.com/FirPic/niflheimd/internal/sensor/ipmi"
)

func buildDeps(ctx context.Context, cfg *config.Config, hwmonRoot string, bus ipmibus.Commander, fan fanctl.FanController) (daemon.Deps, error) {
	specs := make([]daemon.SensorSpec, 0, len(cfg.Sensors.Hwmon))
	for _, h := range cfg.Sensors.Hwmon {
		s, err := hwmon.NewSensor(hwmonRoot, h)
		if err != nil {
			return daemon.Deps{}, err
		}
		specs = append(specs, newSpec(s, h.PollSeconds, h.MovingAverageWindow))
	}

	exhaust, err := exhaustSpec(ctx, cfg, bus)
	if err != nil {
		return daemon.Deps{}, err
	}
	specs = append(specs, exhaust...)

	disks, err := diskSpecs(cfg.Sensors.LocalDisks, sysRoot, devRoot)
	if err != nil {
		return daemon.Deps{}, err
	}
	specs = append(specs, disks...)

	if err := checkUniqueNames(specs); err != nil {
		return daemon.Deps{}, err
	}

	return daemon.Deps{
		Fan:           fan,
		Sensors:       specs,
		Curves:        cfg.Curves,
		HysteresisPWM: cfg.System.HysteresisPWMPercent,
		DryRun:        cfg.System.DryRun,
		Tick:          time.Duration(cfg.System.TickIntervalSeconds) * time.Second,
		Stabilization: time.Duration(cfg.Startup.StabilizationDelaySeconds) * time.Second,
		SensorTimeout: time.Duration(cfg.Failsafe.WatchdogTimeoutSeconds) * time.Second,
		Notify:        daemon.Notify,
	}, nil
}

// exhaustSpec returns the chassis exhaust sensor, or nothing when it is not configured.
func exhaustSpec(ctx context.Context, cfg *config.Config, bus ipmibus.Commander) ([]daemon.SensorSpec, error) {
	exhaust := cfg.Sensors.ChassisExhaust
	if exhaust.SensorName == "" {
		return nil, nil
	}
	s, err := ipmi.New(ctx, bus, exhaust)
	if err != nil {
		return nil, err
	}
	return []daemon.SensorSpec{newSpec(s, exhaust.PollSeconds, 1)}, nil
}

// newSpec pairs a sensor with its poll interval and moving-average window.
func newSpec(s sensor.Sensor, pollSeconds, window int) daemon.SensorSpec {
	return daemon.SensorSpec{Sensor: s, Interval: time.Duration(pollSeconds) * time.Second, Window: window}
}

// checkUniqueNames rejects sensors sharing a name: their readings would
// overwrite each other and stabilization would never complete.
func checkUniqueNames(specs []daemon.SensorSpec) error {
	seen := make(map[string]bool, len(specs))
	for _, spec := range specs {
		name := spec.Sensor.Name()
		if seen[name] {
			return fmt.Errorf("sensors: two sensors are named %q (same disk listed twice, or a reserved name)", name)
		}
		seen[name] = true
	}
	return nil
}
