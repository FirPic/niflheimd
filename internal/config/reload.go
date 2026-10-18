package config

import (
	"reflect"
	"sort"
)

// RestartKeys lists the settings that differ between old and new but only
// take effect after a restart.
func RestartKeys(old, new *Config) []string {
	checks := []struct {
		key     string
		changed bool
	}{
		{"sensors", !reflect.DeepEqual(old.Sensors, new.Sensors)},
		{"startup", old.Startup != new.Startup},
		{"failsafe", old.Failsafe != new.Failsafe},
		{"system.tick_interval_seconds", old.System.TickIntervalSeconds != new.System.TickIntervalSeconds},
		{"system.log_file", old.System.LogFile != new.System.LogFile},
		{"control_socket.path", old.ControlSocket.Path != new.ControlSocket.Path},
		{"ipmi.vendor", old.IPMI.Vendor != new.IPMI.Vendor},
	}

	var keys []string
	for _, c := range checks {
		if c.changed {
			keys = append(keys, c.key)
		}
	}
	sort.Strings(keys)
	return keys
}

// ReloadableChanged reports whether any setting a reload can apply differs.
func ReloadableChanged(old, new *Config) bool {
	return !reflect.DeepEqual(old.Curves, new.Curves) ||
		old.System.HysteresisPWMPercent != new.System.HysteresisPWMPercent ||
		old.System.LogLevel != new.System.LogLevel ||
		old.System.DryRun != new.System.DryRun ||
		old.IPMI.MinCommandIntervalMS != new.IPMI.MinCommandIntervalMS
}

// WithReloadable returns a copy of running whose reloadable settings come from
// next. Restart-only settings keep their running values.
func WithReloadable(running, next *Config) *Config {
	out := *running
	out.Curves = next.Curves
	out.System.HysteresisPWMPercent = next.System.HysteresisPWMPercent
	out.System.LogLevel = next.System.LogLevel
	out.System.DryRun = next.System.DryRun
	out.IPMI.MinCommandIntervalMS = next.IPMI.MinCommandIntervalMS
	return &out
}
