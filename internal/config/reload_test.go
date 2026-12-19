package config

import (
	"slices"
	"testing"
)

func pair() (*Config, *Config) {
	a, b := validConfig(), validConfig()
	return &a, &b
}

func TestRestartKeys_None(t *testing.T) {
	a, b := pair()
	if got := RestartKeys(a, b); len(got) != 0 {
		t.Errorf("RestartKeys = %v, want none", got)
	}
}

func TestRestartKeys_Sensors(t *testing.T) {
	a, b := pair()
	b.Sensors.Hwmon[0].PollSeconds = 9
	if got := RestartKeys(a, b); !slices.Equal(got, []string{"sensors"}) {
		t.Errorf("RestartKeys = %v, want [sensors]", got)
	}
}

func TestRestartKeys_BMCWatchdog(t *testing.T) {
	a, b := pair()
	b.Failsafe.BMCWatchdogSeconds = 60
	if got := RestartKeys(a, b); !slices.Equal(got, []string{"failsafe"}) {
		t.Errorf("RestartKeys = %v, want [failsafe]", got)
	}
}

func TestRestartKeys_Several(t *testing.T) {
	a, b := pair()
	b.System.TickIntervalSeconds = 10
	b.IPMI.Vendor = "dell"
	want := []string{"ipmi.vendor", "system.tick_interval_seconds"}
	if got := RestartKeys(a, b); !slices.Equal(got, want) {
		t.Errorf("RestartKeys = %v, want %v", got, want)
	}
}

func TestRestartKeys_IgnoresReloadable(t *testing.T) {
	a, b := pair()
	b.Curves["cpu"] = CurveDef{HardLimitCelsius: 75, Steps: map[int]int{40: 25, 70: 70}}
	b.System.HysteresisPWMPercent = 8
	b.System.LogLevel = "debug"
	b.System.DryRun = true
	b.IPMI.MinCommandIntervalMS = 500
	if got := RestartKeys(a, b); len(got) != 0 {
		t.Errorf("RestartKeys = %v, want none for reloadable-only changes", got)
	}
}

func TestWithReloadable_KeepsRestartOnlyKeys(t *testing.T) {
	running, next := pair()
	next.Curves["cpu"] = CurveDef{HardLimitCelsius: 75, Steps: map[int]int{40: 25, 70: 70}}
	next.System.LogLevel = "debug"
	next.System.TickIntervalSeconds = 99

	got := WithReloadable(running, next)
	if got.Curves["cpu"].HardLimitCelsius != 75 || got.System.LogLevel != "debug" {
		t.Errorf("reloadable keys not taken from next: %+v", got.System)
	}
	if got.System.TickIntervalSeconds != running.System.TickIntervalSeconds {
		t.Errorf("tick interval = %d, want the running value %d", got.System.TickIntervalSeconds, running.System.TickIntervalSeconds)
	}
	if running.System.LogLevel == "debug" {
		t.Error("WithReloadable must not modify the running config")
	}
}

func TestRestartKeys_MetricsListen(t *testing.T) {
	a, b := pair()
	b.Metrics.Listen = "127.0.0.1:9877"
	if got := RestartKeys(a, b); !slices.Equal(got, []string{"metrics.listen"}) {
		t.Errorf("RestartKeys = %v, want [metrics.listen]", got)
	}
}
