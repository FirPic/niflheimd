package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoad_ParsesNewSchema(t *testing.T) {
	yamlContent := `
system:
  tick_interval_seconds: 5
  hysteresis_pwm_percent: 4
  log_level: "info"
  log_file: ""
  dry_run: true

startup:
  stabilization_delay_seconds: 30

failsafe:
  watchdog_timeout_seconds: 15
  ipmi_watchdog_timeout_seconds: 30

ipmi:
  min_command_interval_ms: 250

sensors:
  hwmon:
    - name: "cpu_package"
      chip: "coretemp"
      poll_seconds: 1
      moving_average_window: 5
      curve: "cpu"
  local_disks:
    poll_seconds: 5
    idle_after_seconds: 300
    curve: "disk"
    devices:
      - path: "/dev/disk/by-id/wwn-0x5000"
        type: "auto"
  chassis_exhaust:
    poll_seconds: 5
    sensor_name: "Exhaust Temp"
    curve: "exhaust"

curves:
  cpu:
    hard_limit_celsius: 80
    steps:
      40: 20
      55: 30
  disk:
    hard_limit_celsius: 55
    steps:
      35: 20

control_socket:
  path: "/run/niflheimd/control.sock"
`
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(yamlContent), 0o644); err != nil {
		t.Fatalf("failed to write temp config: %v", err)
	}

	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load returned error: %v", err)
	}

	if !cfg.System.DryRun {
		t.Error("expected DryRun to be true")
	}
	if cfg.Failsafe.IPMIWatchdogTimeoutSeconds != 30 {
		t.Errorf("expected IPMIWatchdogTimeoutSeconds 30, got %d", cfg.Failsafe.IPMIWatchdogTimeoutSeconds)
	}
	if cfg.IPMI.MinCommandIntervalMS != 250 {
		t.Errorf("expected MinCommandIntervalMS 250, got %d", cfg.IPMI.MinCommandIntervalMS)
	}
	if len(cfg.Sensors.Hwmon) != 1 || cfg.Sensors.Hwmon[0].Chip != "coretemp" {
		t.Errorf("expected one hwmon sensor with chip coretemp, got %+v", cfg.Sensors.Hwmon)
	}
	if len(cfg.Sensors.LocalDisks.Devices) != 1 || cfg.Sensors.LocalDisks.Devices[0].Type != "auto" {
		t.Errorf("expected one disk device with type auto, got %+v", cfg.Sensors.LocalDisks.Devices)
	}
	if cfg.Sensors.ChassisExhaust.Curve != "exhaust" {
		t.Errorf("expected chassis exhaust curve 'exhaust', got %q", cfg.Sensors.ChassisExhaust.Curve)
	}
	cpuCurve, ok := cfg.Curves["cpu"]
	if !ok {
		t.Fatal("expected curves map to contain 'cpu'")
	}
	if cpuCurve.HardLimitCelsius != 80 {
		t.Errorf("expected cpu hard limit 80, got %d", cpuCurve.HardLimitCelsius)
	}
	if cfg.ControlSocket.Path != "/run/niflheimd/control.sock" {
		t.Errorf("expected control socket path, got %q", cfg.ControlSocket.Path)
	}
}

func TestConfigExample_LoadsAndValidates(t *testing.T) {
	cfg, err := Load("../../deploy/config.yaml.example")
	if err != nil {
		t.Fatalf("Load(config.yaml.example) failed: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("config.yaml.example failed Validate(): %v", err)
	}
}

func TestLoad_IPMIVendor(t *testing.T) {
	cases := map[string]string{
		"override": "ipmi:\n  vendor: \"dell\"\n",
		"absent":   "ipmi:\n  min_command_interval_ms: 250\n",
	}
	want := map[string]string{"override": "dell", "absent": ""}

	for name, yamlContent := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(yamlContent), 0o644); err != nil {
				t.Fatalf("failed to write temp config: %v", err)
			}
			cfg, err := Load(path)
			if err != nil {
				t.Fatalf("Load returned error: %v", err)
			}
			if cfg.IPMI.Vendor != want[name] {
				t.Errorf("Vendor = %q, want %q", cfg.IPMI.Vendor, want[name])
			}
		})
	}
}

func TestLoad_IdleAfterDefault(t *testing.T) {
	cases := map[string]struct {
		yaml string
		want int
	}{
		"enabled and unset": {"sensors:\n  local_disks:\n    poll_seconds: 5\n", 600},
		"explicit":          {"sensors:\n  local_disks:\n    poll_seconds: 5\n    idle_after_seconds: 120\n", 120},
		"disabled":          {"sensors:\n  hwmon: []\n", 0},
	}
	for name, c := range cases {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(c.yaml), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := Load(path)
		if err != nil {
			t.Fatalf("%s: Load: %v", name, err)
		}
		if got := cfg.Sensors.LocalDisks.IdleAfterSeconds; got != c.want {
			t.Errorf("%s: IdleAfterSeconds = %d, want %d", name, got, c.want)
		}
	}
}

func TestVendorOverride(t *testing.T) {
	cases := map[string]struct{ yaml, want string }{
		"set":                       {"ipmi:\n  vendor: dell\n", "dell"},
		"unset":                     {"ipmi:\n  min_command_interval_ms: 250\n", ""},
		"other settings are broken": {"ipmi:\n  vendor: dell\n  min_command_interval_ms: abc\ncurves: 3\n", "dell"},
		"not yaml":                  {"ipmi: [\n", ""},
	}
	for name, c := range cases {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(path, []byte(c.yaml), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := VendorOverride(path); got != c.want {
			t.Errorf("%s: VendorOverride = %q, want %q", name, got, c.want)
		}
	}
	if got := VendorOverride("/nonexistent/config.yaml"); got != "" {
		t.Errorf("missing file: VendorOverride = %q, want empty", got)
	}
}

func TestLoad_RejectsUnknownKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("system:\n  dryrun: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil || !strings.Contains(err.Error(), "dryrun") {
		t.Errorf("err = %v, want it to name the unknown key", err)
	}
}

func TestLoad_EmptyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Errorf("Load: %v, want nil (Validate reports what is missing)", err)
	}
}

func TestDeprecatedKeys(t *testing.T) {
	cfg := validConfig()
	cfg.Failsafe.IPMIWatchdogTimeoutSeconds, cfg.ControlSocket.Path = 0, ""
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v, want the unused keys to be optional", err)
	}
	if got := cfg.Deprecated(); len(got) != 0 {
		t.Errorf("Deprecated = %v, want none", got)
	}

	cfg.Failsafe.IPMIWatchdogTimeoutSeconds, cfg.ControlSocket.Path = 30, "/run/x.sock"
	want := []string{"failsafe.ipmi_watchdog_timeout_seconds", "control_socket"}
	if got := cfg.Deprecated(); !slices.Equal(got, want) {
		t.Errorf("Deprecated = %v, want %v", got, want)
	}
}

func TestConfigExample_UsesTheDefaultCommandInterval(t *testing.T) {
	cfg, err := Load("../../deploy/config.yaml.example")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.IPMI.MinCommandIntervalMS; got != DefaultMinCommandIntervalMS {
		t.Errorf("example interval = %d, want %d", got, DefaultMinCommandIntervalMS)
	}
}
