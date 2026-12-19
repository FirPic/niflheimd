# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.1.0] - 2026-12-19

### Added
- `failsafe.bmc_watchdog_seconds` (off by default): arms the BMC's IPMI watchdog
  while the fans are in manual mode, so a frozen OS ends with the host powered
  down instead of stale fan speeds. `niflheimd restore` stops it once the fans are
  back in automatic mode. Not tested on real hardware yet.
- Release binaries carry a build provenance attestation (public repository only)
  (`gh attestation verify`).
- `make lint` (staticcheck, also in CI) and `make cover`.

### Fixed
- `niflheimd uninstall -dry-run` no longer removes the empty drop-in directory.

### Changed
- The release workflow only runs for `vMAJOR.MINOR.PATCH` tags, and builds with
  the exact Go version of `go.mod`.

## [1.0.1] - 2026-12-19

### Added
- `niflheimd update` and `niflheimd upgrade`. `upgrade` checks the downloaded
  binary against the release's `SHA256SUMS` and its reported version before
  running anything. The checksums are not signed yet.
  A failed install or a service that does not stay up rolls back to the previous
  binary (kept as `niflheimd.prev`); `niflheimd rollback` does it by hand.
- Optional Prometheus endpoint (`metrics.listen`): sensor temperatures, fan and
  per-curve PWM, hard limits, poll errors, reloads. The unit now allows
  loopback TCP. Any other address requires HTTPS
  (`metrics.tls_cert_file`, `metrics.tls_key_file`) and a bearer token
  (`metrics.token_file`) or client certificates (mutual TLS).
- SAS disk temperatures through SCSI LOG SENSE, including SAS disks whose
  transport sysfs hides (some HBAs).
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

### Changed
- Upgrading: unknown keys now stop the daemon at start. A configuration written
  for the earlier schema must drop `max_concurrent_checks` and rename
  `protocol` to `type`.
- `expected_chips` on a hwmon sensor refuses to start when a chip is missing.
- The daemon refuses to start when `local_disks` is set and no disk can be read,
  and rejects unknown command line arguments.
- The hard limit is checked against the raw measurement, so a spike now trips it.
- Unknown configuration keys, unknown log levels and inconsistent timings are
  rejected, including the obsolete `ipmi_watchdog_timeout_seconds`, `control_socket`
  and `system.log_file` (logs go to the journal).
- `install.sh` is replaced by `niflheimd install`.
- The unit has no capability left, a tighter sandbox and a bounded number of
  restarts. The configuration belongs to `root`. The unit no longer grants
  raw disk access: `niflheimd install` adds a drop-in (`sas-disks.conf`) only
  when a SAS disk is present. `udevadm trigger` is limited to the
  ipmi subsystem, and the build requires Go 1.26.12 or later.
- The daemon no longer shells out to `ipmitool`, `smartctl` or `sensors`.

### Known limitations
- Disks behind a RAID controller cannot be read; NVMe drives are not
  supported yet.
- The IOPS and throughput figures are only logged at debug level for now.
