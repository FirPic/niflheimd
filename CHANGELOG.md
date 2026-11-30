# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Added
- `niflheimd` daemon: hwmon sensors (the hottest of all chips sharing a name,
  so every CPU socket counts), curve arbitration with hysteresis, and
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
- `niflheimd restore` subcommand (replaces the separate restore executable). It
  takes `ipmi.vendor` from the configuration and falls back to detection.
- Chassis exhaust temperature read from the BMC's SDR over IPMI.
- Disk temperatures through the kernel's `drivetemp` module, with automatic
  detection per disk, idle-aware reads that avoid waking sleeping disks, and
  per-disk IOPS and throughput counters.

- Unknown configuration keys, unknown log levels and inconsistent timings are
  rejected. `ipmi_watchdog_timeout_seconds` and `control_socket` are obsolete:
  accepted with a warning.

### Changed
- `install.sh` is replaced by `niflheimd install`.
- The unit has no capability left, a tighter sandbox and a bounded number of
  restarts. The configuration belongs to `root`; `log_file` must live under
  `/var/log/niflheimd`.
- The daemon no longer shells out to `ipmitool`, `smartctl` or `sensors`.

### Known limitations
- Disks behind a RAID controller cannot be read; NVMe drives are not
  supported yet.
- The IOPS and throughput figures are only logged at debug level for now.
