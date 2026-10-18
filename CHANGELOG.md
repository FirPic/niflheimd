# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added
- `niflheimd` daemon: hwmon sensors, curve arbitration with hysteresis, and
  fan control over local IPMI, with a stabilization phase before manual mode.
- Fail-safe: the BMC's automatic mode is restored on errors, emergencies,
  signals and panics, and by `niflheimd restore` (run by systemd after the
  service stops, whatever the reason).
- Vendor detection from the BMC manufacturer ID. Dell is the only supported
  vendor.
- `sd_notify` support (`READY`, `WATCHDOG`, `STOPPING`).
- Dry-run mode.
- Configuration reload on SIGHUP (curves, hysteresis, log level, dry-run, IPMI
  command interval); other changes are reported as needing a restart.
- `niflheimd install` and `niflheimd uninstall`, with the unit, udev rule and
  example configuration embedded in the binary.
- `niflheimd restore` subcommand (replaces the separate restore executable).
- Chassis exhaust temperature read from the BMC's SDR over IPMI.

### Changed
- `install.sh` is replaced by `niflheimd install`.
- The daemon no longer shells out to `ipmitool`, `smartctl` or `sensors`.

### Known limitations
- Disk sensors are not implemented yet: the daemon refuses to start if
  `local_disks` is configured.
