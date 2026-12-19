// Command niflheimd drives server fans from temperatures over local IPMI.
package main

import (
	"context"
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
	"github.com/FirPic/niflheimd/internal/bmcwatchdog"
	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
	"github.com/FirPic/niflheimd/internal/failsafe"
	"github.com/FirPic/niflheimd/internal/fanctl"
	"github.com/FirPic/niflheimd/internal/ipmibus"
	"github.com/FirPic/niflheimd/internal/ipmibus/openipmi"
	"github.com/FirPic/niflheimd/internal/logger"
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
	case "update":
		return runUpdate(os.Stdout)
	case "upgrade":
		return runUpgrade(os.Stdout)
	case "rollback":
		return runRollback(os.Stdout)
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
	logger.InitLogger(cfg.System.LogLevel)

	if err := checkWatchdog(cfg.System.TickIntervalSeconds, cfg.Failsafe.BMCWatchdogSeconds, os.Getenv("WATCHDOG_USEC")); err != nil {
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
	if s := cfg.Failsafe.BMCWatchdogSeconds; s > 0 {
		fan = bmcwatchdog.Wrap(fan, bus, time.Duration(s)*time.Second)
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

// checkWatchdog compares the tick, which is when systemd is petted, with the
// watchdog period systemd passes in WATCHDOG_USEC (empty without one). The BMC
// watchdog, when on, must outlast two such periods: systemd gets the first
// chance to kill a hung daemon and run restore, which stops the BMC timer.
func checkWatchdog(tickSeconds, bmcSeconds int, watchdogUSec string) error {
	if watchdogUSec == "" {
		return nil
	}
	usec, err := strconv.ParseInt(watchdogUSec, 10, 64)
	if err != nil {
		return fmt.Errorf("parse WATCHDOG_USEC: %w", err)
	}
	period := time.Duration(usec) * time.Microsecond
	if time.Duration(tickSeconds)*time.Second > period/2 {
		return fmt.Errorf("system.tick_interval_seconds (%d) must be at most half the systemd watchdog period (%s)", tickSeconds, period)
	}
	if bmcSeconds > 0 && time.Duration(bmcSeconds)*time.Second < 2*period {
		return fmt.Errorf("failsafe.bmc_watchdog_seconds (%d) must be at least twice the systemd watchdog period (%s): systemd must get the first chance to recover a hung daemon", bmcSeconds, period)
	}
	return nil
}
