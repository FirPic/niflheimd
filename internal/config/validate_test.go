package config

import "testing"

func validConfig() Config {
	return Config{
		System: SystemConfig{
			TickIntervalSeconds:  5,
			HysteresisPWMPercent: 4,
			LogLevel:             "info",
		},
		Startup: StartupConfig{StabilizationDelaySeconds: 30},
		Failsafe: FailsafeConfig{
			WatchdogTimeoutSeconds: 15,
		},
		IPMI: IPMIConfig{MinCommandIntervalMS: 250},
		Sensors: SensorsConfig{
			Hwmon: []HwmonSensorConfig{
				{Name: "cpu_package", Chip: "coretemp", PollSeconds: 1, MovingAverageWindow: 5, Curve: "cpu"},
			},
			LocalDisks: LocalDisksSensorConfig{
				PollSeconds: 5,
				Curve:       "disk",
				Devices:     []DiskDeviceConfig{{Path: "/dev/sda", Type: "auto"}},
			},
			ChassisExhaust: ChassisExhaustSensorConfig{
				PollSeconds: 5,
				SensorName:  "Exhaust Temp",
				Curve:       "exhaust",
			},
		},
		Curves: CurvesConfig{
			"cpu":     {HardLimitCelsius: 80, Steps: map[int]int{40: 20, 70: 60}},
			"disk":    {HardLimitCelsius: 55, Steps: map[int]int{35: 20, 45: 50}},
			"exhaust": {HardLimitCelsius: 60, Steps: map[int]int{30: 20, 50: 60}},
		},
	}
}

func TestValidate_ValidConfigPasses(t *testing.T) {
	cfg := validConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config to pass, got error: %v", err)
	}
}

func TestValidate_BMCWatchdogSeconds(t *testing.T) {
	for _, tc := range []struct {
		seconds int
		ok      bool
	}{
		{0, true}, // off
		{15, true},
		{6553, true},
		{-1, false},
		{14, false}, // under 3 ticks of 5 s
		{6554, false},
	} {
		cfg := validConfig()
		cfg.Failsafe.BMCWatchdogSeconds = tc.seconds
		if err := cfg.Validate(); (err == nil) != tc.ok {
			t.Errorf("bmc_watchdog_seconds = %d: err = %v, want ok = %v", tc.seconds, err, tc.ok)
		}
	}
}

func TestValidate_HwmonSensorMustReferenceExistingCurve(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.Hwmon[0].Curve = "does_not_exist"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for hwmon sensor referencing unknown curve")
	}
}

func TestValidate_DiskTypeMustBeValid(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.LocalDisks.Devices[0].Type = "scsi"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for invalid disk type")
	}
}

func TestValidate_CurveStepsMustBeMonotonic(t *testing.T) {
	cfg := validConfig()
	cfg.Curves["cpu"] = CurveDef{HardLimitCelsius: 80, Steps: map[int]int{40: 60, 70: 20}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for non-monotonic curve steps")
	}
}

func TestValidate_HardLimitMustExceedHighestStep(t *testing.T) {
	cfg := validConfig()
	cfg.Curves["cpu"] = CurveDef{HardLimitCelsius: 50, Steps: map[int]int{40: 20, 70: 60}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when hard_limit_celsius does not exceed highest step")
	}
}

func TestValidate_StepPWMMustBeInRange(t *testing.T) {
	cfg := validConfig()
	cfg.Curves["cpu"] = CurveDef{HardLimitCelsius: 80, Steps: map[int]int{40: 20, 70: 150}}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for out-of-range PWM step value")
	}
}

func TestValidate_AtLeastOneCurveRequired(t *testing.T) {
	cfg := validConfig()
	cfg.Curves = CurvesConfig{}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when no curves are defined")
	}
}

func TestValidate_AtLeastOneSensorRequired(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors = SensorsConfig{}
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error when no sensors are configured")
	}
}

func TestValidate_DuplicateSensorNamesRejected(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.Hwmon = append(cfg.Sensors.Hwmon, cfg.Sensors.Hwmon[0])
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for duplicate sensor name")
	}
}

func TestLocalDisks_EnabledByPollSecondsOrDevices(t *testing.T) {
	cases := []struct {
		name string
		cfg  LocalDisksSensorConfig
		want bool
	}{
		{"omitted", LocalDisksSensorConfig{}, false},
		{"poll seconds", LocalDisksSensorConfig{PollSeconds: 5}, true},
		{"devices only", LocalDisksSensorConfig{Devices: []DiskDeviceConfig{{Path: "/dev/sda"}}}, true},
	}
	for _, c := range cases {
		if got := c.cfg.Enabled(); got != c.want {
			t.Errorf("%s: Enabled() = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestValidate_DisksWithoutDevicesIsValid(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.LocalDisks.Devices = nil
	cfg.Sensors.LocalDisks.PollSeconds = 5
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v, want nil when devices are auto-detected", err)
	}
}

func TestValidate_DiskTypeValues(t *testing.T) {
	for _, typ := range []string{"", "auto", "ata", "sas", "raid"} {
		cfg := validConfig()
		cfg.Sensors.LocalDisks.Devices[0].Type = typ
		if err := cfg.Validate(); err != nil {
			t.Errorf("type %q: %v, want valid", typ, err)
		}
	}
	cfg := validConfig()
	cfg.Sensors.LocalDisks.Devices[0].Type = "scsi"
	if err := cfg.Validate(); err == nil {
		t.Error("type scsi: expected an error, got nil")
	}
}

func TestValidate_DisksNeedPollSecondsAndKnownCurve(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.LocalDisks.PollSeconds = 0
	if err := cfg.Validate(); err == nil {
		t.Error("devices without poll_seconds: expected an error, got nil")
	}

	cfg = validConfig()
	cfg.Sensors.LocalDisks.Curve = "nope"
	if err := cfg.Validate(); err == nil {
		t.Error("unknown curve: expected an error, got nil")
	}

	cfg = validConfig()
	cfg.Sensors.LocalDisks.IdleAfterSeconds = -1
	if err := cfg.Validate(); err == nil {
		t.Error("negative idle_after_seconds: expected an error, got nil")
	}
}

func TestValidate_LogLevel(t *testing.T) {
	cfg := validConfig()
	cfg.System.LogLevel = "verbose"
	if err := cfg.Validate(); err == nil {
		t.Error("unknown log_level: expected an error, got nil")
	}
	for _, level := range []string{"", "debug", "INFO", "warn", "error"} {
		cfg.System.LogLevel = level
		if err := cfg.Validate(); err != nil {
			t.Errorf("log_level %q: %v, want valid", level, err)
		}
	}
}

func TestValidate_AutoDetectedDisksAreEnough(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors = SensorsConfig{LocalDisks: LocalDisksSensorConfig{PollSeconds: 5, Curve: "disk"}}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate: %v, want auto-detected disks to count as sensors", err)
	}
}

func TestValidate_TimingsMustBeConsistent(t *testing.T) {
	cases := map[string]func(*Config){
		"hysteresis over 100":     func(c *Config) { c.System.HysteresisPWMPercent = 101 },
		"stabilization too long":  func(c *Config) { c.Startup.StabilizationDelaySeconds = 61 },
		"hwmon slower than watch": func(c *Config) { c.Sensors.Hwmon[0].PollSeconds = 15 },
		"disks slower than watch": func(c *Config) { c.Sensors.LocalDisks.PollSeconds = 15 },
		"exhaust slower":          func(c *Config) { c.Sensors.ChassisExhaust.PollSeconds = 60 },
	}
	for name, edit := range cases {
		cfg := validConfig()
		edit(&cfg)
		if err := cfg.Validate(); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

func TestValidate_Metrics(t *testing.T) {
	const tok, crt, key, ca = "/t", "/c", "/k", "/ca"
	for _, c := range []struct {
		name string
		m    MetricsConfig
		ok   bool
	}{
		{"off", MetricsConfig{}, true},
		{"loopback", MetricsConfig{Listen: "127.0.0.1:9877"}, true},
		{"localhost", MetricsConfig{Listen: "localhost:9877"}, true},
		{"ipv6 loopback", MetricsConfig{Listen: "[::1]:9877"}, true},
		{"loopback with token", MetricsConfig{Listen: "127.0.0.1:9877", TokenFile: tok}, true},
		{"vlan, token without tls", MetricsConfig{Listen: "10.20.0.5:9877", TokenFile: tok}, false},
		{"vlan, no auth", MetricsConfig{Listen: "10.20.0.5:9877"}, false},
		{"vlan, tls only", MetricsConfig{Listen: "10.20.0.5:9877", TLSCertFile: crt, TLSKeyFile: key}, false},
		{"vlan, tls and token", MetricsConfig{Listen: "10.20.0.5:9877", TLSCertFile: crt, TLSKeyFile: key, TokenFile: tok}, true},
		{"vlan, mtls", MetricsConfig{Listen: "10.20.0.5:9877", TLSCertFile: crt, TLSKeyFile: key, TLSClientCAFile: ca}, true},
		{"all interfaces, no auth", MetricsConfig{Listen: ":9877"}, false},
		{"no port", MetricsConfig{Listen: "localhost"}, false},
		{"bare port", MetricsConfig{Listen: "9877"}, false},
		{"cert without key", MetricsConfig{Listen: "127.0.0.1:9877", TLSCertFile: crt}, false},
		{"key without cert", MetricsConfig{Listen: "127.0.0.1:9877", TLSKeyFile: key}, false},
		{"client ca without tls", MetricsConfig{Listen: "127.0.0.1:9877", TLSClientCAFile: ca}, false},
		{"token, no listen", MetricsConfig{TokenFile: tok}, false},
		{"tls, no listen", MetricsConfig{TLSCertFile: crt, TLSKeyFile: key}, false},
	} {
		cfg := validConfig()
		cfg.Metrics = c.m
		if err := cfg.Validate(); (err == nil) != c.ok {
			t.Errorf("%s: err = %v, want ok=%v", c.name, err, c.ok)
		}
	}
}
