package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"sort"

	"github.com/FirPic/niflheimd/internal/logger"
	"gopkg.in/yaml.v3"
)

const (
	defaultDiskIdleAfterSeconds = 600
	maxStabilizationSeconds     = 60
	// DefaultMinCommandIntervalMS paces commands sent without a configuration.
	DefaultMinCommandIntervalMS = 250
)

type Config struct {
	System        SystemConfig        `yaml:"system"`
	Startup       StartupConfig       `yaml:"startup"`
	Failsafe      FailsafeConfig      `yaml:"failsafe"`
	IPMI          IPMIConfig          `yaml:"ipmi"`
	Sensors       SensorsConfig       `yaml:"sensors"`
	Curves        CurvesConfig        `yaml:"curves"`
	ControlSocket ControlSocketConfig `yaml:"control_socket"`
	Metrics       MetricsConfig       `yaml:"metrics"`
}

// MetricsConfig enables the Prometheus endpoint; an empty Listen disables it.
type MetricsConfig struct {
	Listen string `yaml:"listen"` // host:port, for example 127.0.0.1:9877
	// TokenFile holds the bearer token scrapers must send.
	TokenFile string `yaml:"token_file"`
	// TLSCertFile and TLSKeyFile turn on HTTPS; TLSClientCAFile also requires
	// scrapers to present a certificate signed by that CA (mutual TLS).
	TLSCertFile     string `yaml:"tls_cert_file"`
	TLSKeyFile      string `yaml:"tls_key_file"`
	TLSClientCAFile string `yaml:"tls_client_ca_file"`
}

func (m MetricsConfig) validate() error {
	if m.Listen == "" {
		if m != (MetricsConfig{}) {
			return fmt.Errorf("metrics: settings are present but metrics.listen is empty")
		}
		return nil
	}
	if _, port, err := net.SplitHostPort(m.Listen); err != nil || port == "" {
		return fmt.Errorf("metrics.listen %q must be host:port", m.Listen)
	}
	if (m.TLSCertFile == "") != (m.TLSKeyFile == "") {
		return fmt.Errorf("metrics.tls_cert_file and metrics.tls_key_file go together")
	}
	if m.TLSClientCAFile != "" && m.TLSCertFile == "" {
		return fmt.Errorf("metrics.tls_client_ca_file needs metrics.tls_cert_file")
	}
	// Beyond loopback a scraper must prove who it is: by token or by certificate.
	if !isLoopback(m.Listen) && m.TokenFile == "" && m.TLSClientCAFile == "" {
		return fmt.Errorf("metrics.listen %q is not a loopback address: metrics.token_file or metrics.tls_client_ca_file is required", m.Listen)
	}
	return nil
}

func isLoopback(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

type SystemConfig struct {
	TickIntervalSeconds  int    `yaml:"tick_interval_seconds"`
	HysteresisPWMPercent int    `yaml:"hysteresis_pwm_percent"`
	LogLevel             string `yaml:"log_level"`
	LogFile              string `yaml:"log_file"`
	DryRun               bool   `yaml:"dry_run"`
}

type StartupConfig struct {
	StabilizationDelaySeconds int `yaml:"stabilization_delay_seconds"`
}

type FailsafeConfig struct {
	WatchdogTimeoutSeconds     int `yaml:"watchdog_timeout_seconds"`
	IPMIWatchdogTimeoutSeconds int `yaml:"ipmi_watchdog_timeout_seconds"`
}

type IPMIConfig struct {
	MinCommandIntervalMS int    `yaml:"min_command_interval_ms"`
	Vendor               string `yaml:"vendor"`
}

type SensorsConfig struct {
	Hwmon          []HwmonSensorConfig        `yaml:"hwmon"`
	LocalDisks     LocalDisksSensorConfig     `yaml:"local_disks"`
	ChassisExhaust ChassisExhaustSensorConfig `yaml:"chassis_exhaust"`
}

type HwmonSensorConfig struct {
	Name                string `yaml:"name"`
	Chip                string `yaml:"chip"`
	PollSeconds         int    `yaml:"poll_seconds"`
	MovingAverageWindow int    `yaml:"moving_average_window"`
	Curve               string `yaml:"curve"`
	// ExpectedChips, when set, is how many chips of that name must be present.
	ExpectedChips int `yaml:"expected_chips"`
}

type LocalDisksSensorConfig struct {
	PollSeconds      int                `yaml:"poll_seconds"`
	Curve            string             `yaml:"curve"`
	IdleAfterSeconds int                `yaml:"idle_after_seconds"`
	Devices          []DiskDeviceConfig `yaml:"devices"`
}

// Enabled reports whether the disk sensors are configured at all. With no
// devices listed, every detected disk is used.
func (d LocalDisksSensorConfig) Enabled() bool {
	return d.PollSeconds > 0 || len(d.Devices) > 0
}

type DiskDeviceConfig struct {
	Path string `yaml:"path"`
	Type string `yaml:"type"` // "auto" (detect), "ata", "sas" or "raid"
}

type ChassisExhaustSensorConfig struct {
	PollSeconds int    `yaml:"poll_seconds"`
	SensorName  string `yaml:"sensor_name"`
	Curve       string `yaml:"curve"`
}

// CurvesConfig maps a curve name (e.g. "cpu", "disk") to its definition.
type CurvesConfig map[string]CurveDef

type CurveDef struct {
	HardLimitCelsius int         `yaml:"hard_limit_celsius"`
	Steps            map[int]int `yaml:"steps"`
}

type ControlSocketConfig struct {
	Path string `yaml:"path"`
}

// Load reads and parses the YAML configuration file.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read configuration file: %w", err)
	}

	var cfg Config
	// An unknown key is a typo that would silently leave a default in place.
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("failed to parse YAML configuration: %w", err)
	}

	if cfg.Sensors.LocalDisks.Enabled() && cfg.Sensors.LocalDisks.IdleAfterSeconds == 0 {
		cfg.Sensors.LocalDisks.IdleAfterSeconds = defaultDiskIdleAfterSeconds
	}

	for i := range cfg.Sensors.Hwmon {
		if cfg.Sensors.Hwmon[i].MovingAverageWindow <= 0 {
			cfg.Sensors.Hwmon[i].MovingAverageWindow = 1
		}
	}

	return &cfg, nil
}

// Validate checks that the configuration is internally consistent and
// safe to run with.
func (c *Config) Validate() error {
	if c.System.TickIntervalSeconds <= 0 {
		return fmt.Errorf("system.tick_interval_seconds must be > 0")
	}
	if c.System.HysteresisPWMPercent > 100 {
		return fmt.Errorf("system.hysteresis_pwm_percent cannot exceed 100")
	}
	if c.System.HysteresisPWMPercent < 0 {
		return fmt.Errorf("system.hysteresis_pwm_percent cannot be negative")
	}
	// systemd gives the daemon 90 s to become ready.
	if c.Startup.StabilizationDelaySeconds > maxStabilizationSeconds {
		return fmt.Errorf("startup.stabilization_delay_seconds cannot exceed %d", maxStabilizationSeconds)
	}
	if c.Startup.StabilizationDelaySeconds < 0 {
		return fmt.Errorf("startup.stabilization_delay_seconds cannot be negative")
	}
	if c.Failsafe.WatchdogTimeoutSeconds <= 0 {
		return fmt.Errorf("failsafe.watchdog_timeout_seconds must be > 0")
	}
	if c.IPMI.MinCommandIntervalMS < 0 {
		return fmt.Errorf("ipmi.min_command_interval_ms cannot be negative")
	}
	if _, ok := logger.ParseLevel(c.System.LogLevel); !ok {
		return fmt.Errorf("system.log_level %q is unknown (debug, info, warn or error)", c.System.LogLevel)
	}
	if err := c.Metrics.validate(); err != nil {
		return err
	}
	if err := validateCurves(c.Curves); err != nil {
		return err
	}
	if err := validateHwmonSensors(c.Sensors.Hwmon, c.Curves); err != nil {
		return err
	}
	if err := validateLocalDisks(c.Sensors.LocalDisks, c.Curves); err != nil {
		return err
	}
	if err := validateChassisExhaust(c.Sensors.ChassisExhaust, c.Curves); err != nil {
		return err
	}
	if err := validatePollIntervals(c.Sensors, c.Failsafe.WatchdogTimeoutSeconds); err != nil {
		return err
	}
	if err := validateUniqueSensorNames(c.Sensors.Hwmon); err != nil {
		return err
	}
	if len(c.Sensors.Hwmon) == 0 && !c.Sensors.LocalDisks.Enabled() && c.Sensors.ChassisExhaust.SensorName == "" {
		return fmt.Errorf("sensors: at least one sensor must be configured")
	}
	return nil
}

// validateUniqueSensorNames covers the names the file chooses; buildDeps
// checks the runtime names, which only exist once disks are resolved.
func validateUniqueSensorNames(sensors []HwmonSensorConfig) error {
	seen := make(map[string]bool)
	for _, h := range sensors {
		if seen[h.Name] {
			return fmt.Errorf("sensors: duplicate sensor name %q", h.Name)
		}
		seen[h.Name] = true
	}
	return nil
}

func validateCurves(curves CurvesConfig) error {
	if len(curves) == 0 {
		return fmt.Errorf("curves: at least one curve must be defined")
	}
	for name, curve := range curves {
		if err := validateCurve(name, curve); err != nil {
			return err
		}
	}
	return nil
}

func validateCurve(name string, curve CurveDef) error {
	if len(curve.Steps) == 0 {
		return fmt.Errorf("curves.%s: at least one step must be defined", name)
	}
	temps, err := sortedStepTemps(name, curve.Steps)
	if err != nil {
		return err
	}
	if err := checkMonotonicSteps(name, temps, curve.Steps); err != nil {
		return err
	}
	highest := temps[len(temps)-1]
	if curve.HardLimitCelsius <= highest {
		return fmt.Errorf("curves.%s: hard_limit_celsius (%d) must be greater than the highest step temperature (%d)", name, curve.HardLimitCelsius, highest)
	}
	return nil
}

func sortedStepTemps(name string, steps map[int]int) ([]int, error) {
	temps := make([]int, 0, len(steps))
	for t, pwm := range steps {
		if pwm < 0 || pwm > 100 {
			return nil, fmt.Errorf("curves.%s: step at %d°C has pwm %d out of range [0,100]", name, t, pwm)
		}
		temps = append(temps, t)
	}
	sort.Ints(temps)
	return temps, nil
}

func checkMonotonicSteps(name string, temps []int, steps map[int]int) error {
	lastPWM := steps[temps[0]]
	for _, t := range temps[1:] {
		pwm := steps[t]
		if pwm < lastPWM {
			return fmt.Errorf("curves.%s: steps must be monotonically non-decreasing, but %d°C -> %d%% follows a higher value %d%%", name, t, pwm, lastPWM)
		}
		lastPWM = pwm
	}
	return nil
}

func validateHwmonSensors(sensors []HwmonSensorConfig, curves CurvesConfig) error {
	for _, h := range sensors {
		if err := validateHwmonSensor(h, curves); err != nil {
			return err
		}
	}
	return nil
}

func validateHwmonSensor(h HwmonSensorConfig, curves CurvesConfig) error {
	if h.Name == "" {
		return fmt.Errorf("sensors.hwmon: entry with empty name")
	}
	if h.ExpectedChips < 0 {
		return fmt.Errorf("sensors.hwmon[%s].expected_chips cannot be negative", h.Name)
	}
	if h.PollSeconds <= 0 {
		return fmt.Errorf("sensors.hwmon[%s].poll_seconds must be > 0", h.Name)
	}
	if h.MovingAverageWindow <= 0 {
		return fmt.Errorf("sensors.hwmon[%s].moving_average_window must be > 0", h.Name)
	}
	if _, ok := curves[h.Curve]; !ok {
		return fmt.Errorf("sensors.hwmon[%s].curve %q not defined in curves", h.Name, h.Curve)
	}
	return nil
}

func validateLocalDisks(disks LocalDisksSensorConfig, curves CurvesConfig) error {
	if !disks.Enabled() {
		return nil
	}
	if disks.IdleAfterSeconds < 0 {
		return fmt.Errorf("sensors.local_disks.idle_after_seconds cannot be negative")
	}
	if disks.PollSeconds <= 0 {
		return fmt.Errorf("sensors.local_disks.poll_seconds must be > 0")
	}
	if _, ok := curves[disks.Curve]; !ok {
		return fmt.Errorf("sensors.local_disks.curve %q not defined in curves", disks.Curve)
	}
	for _, d := range disks.Devices {
		if err := validateDiskDevice(d); err != nil {
			return err
		}
	}
	return nil
}

func validateDiskDevice(d DiskDeviceConfig) error {
	if d.Path == "" {
		return fmt.Errorf("sensors.local_disks: device entry with empty path")
	}
	switch d.Type {
	case "", "auto", "ata", "sas", "raid":
		return nil
	default:
		return fmt.Errorf("sensors.local_disks: device %q has invalid type %q (must be auto, ata, sas or raid)", d.Path, d.Type)
	}
}

func validateChassisExhaust(exhaust ChassisExhaustSensorConfig, curves CurvesConfig) error {
	if exhaust.SensorName == "" {
		return nil
	}
	if exhaust.PollSeconds <= 0 {
		return fmt.Errorf("sensors.chassis_exhaust.poll_seconds must be > 0")
	}
	if _, ok := curves[exhaust.Curve]; !ok {
		return fmt.Errorf("sensors.chassis_exhaust.curve %q not defined in curves", exhaust.Curve)
	}
	return nil
}

// VendorOverride returns ipmi.vendor from the file at path, or "" when it
// cannot be read or parsed. It validates nothing else: the restore path must
// work even when the rest of the configuration is broken.
func VendorOverride(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var cfg struct {
		IPMI IPMIConfig `yaml:"ipmi"`
	}
	// A type error elsewhere still leaves the vendor decoded.
	_ = yaml.Unmarshal(data, &cfg)
	return cfg.IPMI.Vendor
}

// Deprecated lists the keys present in the file that nothing uses. They are
// still accepted so that an installed configuration keeps loading.
func (c *Config) Deprecated() []string {
	var keys []string
	if c.Failsafe.IPMIWatchdogTimeoutSeconds != 0 {
		keys = append(keys, "failsafe.ipmi_watchdog_timeout_seconds")
	}
	if c.ControlSocket.Path != "" {
		keys = append(keys, "control_socket")
	}
	return keys
}

// sensorEntry is what one configured sensor section asks for.
type sensorEntry struct {
	key, curve  string
	pollSeconds int
}

// entries lists the configured sensor sections.
func (s SensorsConfig) entries() []sensorEntry {
	var out []sensorEntry
	for _, h := range s.Hwmon {
		out = append(out, sensorEntry{"sensors.hwmon[" + h.Name + "]", h.Curve, h.PollSeconds})
	}
	if s.LocalDisks.Enabled() {
		out = append(out, sensorEntry{"sensors.local_disks", s.LocalDisks.Curve, s.LocalDisks.PollSeconds})
	}
	if s.ChassisExhaust.SensorName != "" {
		out = append(out, sensorEntry{"sensors.chassis_exhaust", s.ChassisExhaust.Curve, s.ChassisExhaust.PollSeconds})
	}
	return out
}

// validatePollIntervals rejects a sensor polled too rarely for the watchdog,
// which would be declared dead between two polls.
func validatePollIntervals(s SensorsConfig, watchdogSeconds int) error {
	for _, e := range s.entries() {
		if e.pollSeconds >= watchdogSeconds {
			return fmt.Errorf("%s.poll_seconds (%d) must be less than failsafe.watchdog_timeout_seconds (%d)", e.key, e.pollSeconds, watchdogSeconds)
		}
	}
	return nil
}

// CurveNames lists the curve each configured sensor feeds.
func (s SensorsConfig) CurveNames() []string {
	var names []string
	for _, e := range s.entries() {
		names = append(names, e.curve)
	}
	return names
}
