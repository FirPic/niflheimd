// Command niflheimd drives server fans from temperatures over local IPMI.
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/FirPic/niflheimd/deploy"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/ipmibus/openipmi"
	"github.com/FirPic/niflheimd/internal/logger"
	"github.com/FirPic/niflheimd/internal/metrics"
)

var version = "dev"

const (
	defaultConfigPath = deploy.ConfigPath
	lockPath          = deploy.RuntimeDir + "/niflheimd.lock"
	hwmonRoot         = "/sys/class/hwmon"
	sysRoot           = "/sys"
	devRoot           = "/"
	ipmiDevice        = "/dev/ipmi0"
)

func main() {
	os.Exit(dispatch(os.Args[1:]))
}

func dispatch(args []string) int {
	cmd, rest := splitCommand(args)
	switch cmd {
	case "restore":
		return runRestore(rest)
	case "version":
		fmt.Println(version)
		return 0
	case "install":
		return runInstall(rest, false, os.Stdout)
	case "uninstall":
		return runInstall(rest, true, os.Stdout)
	default:
		return runDaemonCmd(rest)
	}
}

func runDaemonCmd(args []string) int {
	fs := flag.NewFlagSet("niflheimd", flag.ContinueOnError)
	configPath := fs.String("config", defaultConfigPath, "path to the YAML configuration")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "niflheimd: unknown argument %q (commands: %s)\n", fs.Arg(0), strings.Join(subcommands, ", "))
		return 2
	}

	if *showVersion {
		fmt.Println(version)
		return 0
	}
	if err := serve(*configPath); err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	return 0
}

// serve does all the fallible setup before any fan command is sent.
func serve(configPath string) error {
	cfg, err := config.Load(configPath)
	if err != nil {
		return err
	}
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid configuration: %w", err)
	}
	if _, err := logger.InitLogger(cfg.System.LogLevel, cfg.System.LogFile); err != nil {
		return fmt.Errorf("init logger: %w", err)
	}
	warnDeprecated(cfg)

	if err := checkWatchdog(cfg.System.TickIntervalSeconds, os.Getenv("WATCHDOG_USEC")); err != nil {
		return err
	}

	lock, err := daemon.AcquireLock(lockPath)
	if err != nil {
		return err
	}
	defer daemon.ReleaseLock(lock)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	return runDaemon(ctx, cfg, configPath)
}

func runDaemon(ctx context.Context, cfg *config.Config, configPath string) error {
	reg, err := startMetrics(ctx, cfg.Metrics)
	if err != nil {
		return err
	}
	dev, err := openipmi.Open(ipmiDevice)
	if err != nil {
		return err
	}
	defer dev.Close()

	// No pacing while starting: the SDR scan reads many records and the BMC is not
	// driving the fans yet. The configured interval applies once the sensors are built.
	bus := ipmibus.New(dev, 0)
	defer bus.Close()

	fan, err := fanctl.Detect(ctx, bus, cfg.IPMI.Vendor)
	if err != nil {
		return err
	}
	deps, err := buildDeps(ctx, cfg, hwmonRoot, bus, fan)
	if err != nil {
		return err
	}
	bus.SetMinInterval(time.Duration(cfg.IPMI.MinCommandIntervalMS) * time.Millisecond)

	deps.Metrics = reg
	reloads := make(chan daemon.Reload, 1)
	deps.Reloads = reloads
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)
	go func() {
		defer failsafe.Guard(fan)
		watchReloads(ctx, hup, configPath, cfg, bus, reloads, reg)
	}()

	slog.Info("niflheimd starting", "version", version, "dry_run", cfg.System.DryRun)
	return daemon.Run(ctx, deps)
}

// checkPrivate refuses a secret file that "other" can read.
func checkPrivate(key, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("%s: %w", key, err)
	}
	if info.Mode().Perm()&0o007 != 0 {
		return fmt.Errorf("%s %s is readable by everyone: chmod 640 it", key, path)
	}
	return nil
}

// loadTLS builds the server's TLS settings, or returns nil when TLS is off.
// With a client CA, scrapers must present a certificate it signed.
// shortcut: files are read once at startup, so a renewed certificate needs a
// restart; upgrade with a GetCertificate that rereads them.
func loadTLS(cfg config.MetricsConfig) (*tls.Config, error) {
	if cfg.TLSCertFile == "" {
		return nil, nil
	}
	if err := checkPrivate("metrics.tls_key_file", cfg.TLSKeyFile); err != nil {
		return nil, err
	}
	cert, err := tls.LoadX509KeyPair(cfg.TLSCertFile, cfg.TLSKeyFile)
	if err != nil {
		return nil, fmt.Errorf("metrics TLS certificate: %w", err)
	}
	tc := &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{cert}}
	if cfg.TLSClientCAFile != "" {
		pem, err := os.ReadFile(cfg.TLSClientCAFile)
		if err != nil {
			return nil, fmt.Errorf("metrics.tls_client_ca_file: %w", err)
		}
		tc.ClientCAs = x509.NewCertPool()
		if !tc.ClientCAs.AppendCertsFromPEM(pem) {
			return nil, fmt.Errorf("metrics.tls_client_ca_file %s holds no PEM certificate", cfg.TLSClientCAFile)
		}
		tc.ClientAuth = tls.RequireAndVerifyClientCert
	}
	return tc, nil
}

// readToken returns the bearer token in path. The file must not be readable by
// "other": the token is the only thing between the network and the metrics.
func readToken(path string) (string, error) {
	if err := checkPrivate("metrics.token_file", path); err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", fmt.Errorf("metrics.token_file: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if len(token) < 16 {
		return "", fmt.Errorf("metrics.token_file %s: the token must be at least 16 characters", path)
	}
	return token, nil
}

// startMetrics binds listen and serves /metrics until ctx is done. An empty
// listen disables the endpoint and returns a nil registry, which records nothing.
func startMetrics(ctx context.Context, cfg config.MetricsConfig) (*metrics.Registry, error) {
	if cfg.Listen == "" {
		return nil, nil
	}
	var token string
	if cfg.TokenFile != "" {
		var err error
		if token, err = readToken(cfg.TokenFile); err != nil {
			return nil, err
		}
	}
	tlsCfg, err := loadTLS(cfg)
	if err != nil {
		return nil, err
	}
	ln, err := metrics.Listen(cfg.Listen)
	if err != nil {
		return nil, err
	}
	reg := metrics.New()
	reg.Gauge("niflheimd_build_info", "Always 1; the version is a label.", 1, "version", version)
	reg.Gauge("niflheimd_start_time_seconds", "Unix time the process started.", float64(time.Now().Unix()))
	go reg.Serve(ctx, ln, token, tlsCfg)
	slog.Info("metrics endpoint listening", "addr", ln.Addr().String(), "tls", tlsCfg != nil, "mtls", cfg.TLSClientCAFile != "", "token", token != "")
	return reg, nil
}

func warnDeprecated(cfg *config.Config) {
	if keys := cfg.Deprecated(); len(keys) > 0 {
		slog.Warn("these settings do nothing and can be removed", "keys", keys)
	}
}

// checkWatchdog compares the tick, which is when systemd is petted, with the
// watchdog period systemd passes in WATCHDOG_USEC (empty without one).
func checkWatchdog(tickSeconds int, watchdogUSec string) error {
	if watchdogUSec == "" {
		return nil
	}
	usec, err := strconv.ParseInt(watchdogUSec, 10, 64)
	if err != nil {
		return fmt.Errorf("parse WATCHDOG_USEC: %w", err)
	}
	if limit := time.Duration(usec) * time.Microsecond / 2; time.Duration(tickSeconds)*time.Second > limit {
		return fmt.Errorf("system.tick_interval_seconds (%d) must be at most half the systemd watchdog period (%s)", tickSeconds, 2*limit)
	}
	return nil
}
