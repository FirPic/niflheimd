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
			WatchdogTimeoutSeconds:     15,
			IPMIWatchdogTimeoutSeconds: 30,
		},
		IPMI: IPMIConfig{MinCommandIntervalMS: 250},
		Sensors: SensorsConfig{
			Hwmon: []HwmonSensorConfig{
				{Name: "cpu_package", Chip: "coretemp", PollSeconds: 1, MovingAverageWindow: 5, Curve: "cpu"},
			},
			LocalDisks: LocalDisksSensorConfig{
				PollSeconds: 5,
				Curve:       "disk",
				Devices:     []DiskDeviceConfig{{Path: "/dev/sda", Protocol: "auto"}},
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
		ControlSocket: ControlSocketConfig{Path: "/run/niflheimd/control.sock"},
	}
}

func TestValidate_ValidConfigPasses(t *testing.T) {
	cfg := validConfig()
	if err := cfg.Validate(); err != nil {
		t.Fatalf("expected valid config to pass, got error: %v", err)
	}
}

func TestValidate_HwmonSensorMustReferenceExistingCurve(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.Hwmon[0].Curve = "does_not_exist"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for hwmon sensor referencing unknown curve")
	}
}

func TestValidate_DiskProtocolMustBeValid(t *testing.T) {
	cfg := validConfig()
	cfg.Sensors.LocalDisks.Devices[0].Protocol = "scsi"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for invalid disk protocol")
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
