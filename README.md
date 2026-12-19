# niflheimd

[![CI](https://github.com/FirPic/niflheimd/actions/workflows/ci.yml/badge.svg)](https://github.com/FirPic/niflheimd/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/FirPic/niflheimd?include_prereleases)](https://github.com/FirPic/niflheimd/releases)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL%20v3-blue.svg)](LICENSE)

A fan controller for servers with a BMC. It reads real temperatures, maps
them to fan speeds through curves you define, and talks to the BMC over the
local IPMI device. At the first sign of trouble it hands control back to the
BMC.

> **Warning:** this software controls your server's fans. A wrong
> configuration can cause overheating and hardware damage. The fail-safe
> reduces the risk, it does not remove it. **No warranties whatsoever.**
> Test under load, watch your temperatures, and use it at your own risk.

## Table of contents

- [Features](#features)
- [How it works](#how-it-works)
- [Supported hardware](#supported-hardware)
- [Installation](#installation)
- [Configuration](#configuration)
- [Building](#building)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

## Features

- **Local IPMI only.** Talks to `/dev/ipmi0` directly. No `ipmitool`, no
  vendor utility, no network access unless you enable the metrics endpoint.
- **Several temperature sources.** CPU and board sensors through hwmon,
  disks through the kernel's `drivetemp` module, chassis exhaust through an
  IPMI sensor.
- **One curve per source.** Each curve maps temperatures to a fan speed and
  has its own hard limit. The highest resulting speed wins.
- **No flapping.** Moving averages and asymmetric hysteresis keep the fans
  from oscillating.
- **Fail-safe by design.** A sensor that goes silent, a temperature past its
  hard limit, or any doubt returns the fans to the BMC's automatic mode. An
  optional [BMC watchdog](#bmc-watchdog) powers the host down if the OS itself
  freezes.
- **Dry-run mode.** Runs the whole pipeline and logs what it would have sent,
  without writing to the BMC.
- **Least privilege.** Runs as a dedicated system user under systemd.

## How it works

```
 hwmon sensors ─┐
 disks (sysfs) ─┼─► aggregator ─► control loop ─► IPMI bus ─► BMC
 IPMI exhaust ──┘   (hard limits,   (curves, max,   (one queue,
                     dead sensors)   hysteresis)     fail-safe first)
```

Each source runs in its own goroutine and pushes readings to a single
aggregator, which owns all state and raises an emergency the moment a hard
limit is crossed or a sensor stops answering. A periodic control loop turns
the latest readings into a fan speed. Every command to the BMC goes through
one queue with a minimum delay between commands, and fail-safe commands jump
the queue.

## Supported hardware

| Vendor | Status |
| --- | --- |
| Dell PowerEdge | Supported |
| HPE, Supermicro | Not supported |

Fan commands are vendor-specific, even over standard IPMI. A vendor is added
only once a contributor can test it on real hardware, because a wrong
command can leave the fans misconfigured. On a vendor it does not know, the
daemon refuses to start and never sends a fan command.

Linux only.

### BMC watchdog

If the operating system freezes while the fans are in manual mode, nothing in
this software hands them back: the BMC's own thermal protection is the last
resort. Set `failsafe.bmc_watchdog_seconds` to add a safety net. The daemon
then arms the BMC's IPMI watchdog timer before taking manual control and
restarts it after every fan speed it writes. If nothing restarts it in time,
the BMC **powers the host down**. It is off by default (`0`).

- The timer cannot give the fans back to the BMC: its actions only act on the
  host. Power down does not put the fans back in automatic mode, and the BMC
  keeps the last manual speed while the host is off (expect that, it has not
  been verified). Power down is chosen because a host that is off stops
  producing heat, whatever the fans do afterwards.
- There is no pre-timeout: the BMC powers the host down directly at expiry. A
  pre-timeout sends the host an interrupt a few seconds before, but nothing
  niflheimd runs could use it. With a frozen OS no process can handle it; with a
  live OS, systemd (`WatchdogSec`) and `ExecStopPost` restore already cover the
  case. A kernel handler (NMI, `panic_on_unrecovered_nmi`) would not put the
  fans back in automatic mode either.
- It must be at least 3 times `system.tick_interval_seconds`, at most 6553, and
  under systemd at least twice the unit's `WatchdogSec` (60 with the shipped
  unit): a hung daemon is meant to be killed and restored by systemd first, the
  BMC timer is for a frozen OS. Needs a restart to change.
- Whenever the service stops, `niflheimd restore` stops the timer once the
  fans are back in automatic mode, so `systemctl stop`, `upgrade` and restarts
  never power the host down. A timer set by anything else (the kernel's
  `ipmi_watchdog` module, for example) is never touched, and the daemon
  refuses to start if one is running.
- **Not tested on real hardware yet.** Try it on a machine you can reach
  physically, and check that the expiry shows in the BMC's event log.

### Limits to know

- A curve holds its last step until the hard limit, then hands the fans to the
  BMC: it does not ramp to 100 % on its own. Add steps if you want it to.
- An idle disk keeps its last temperature: neither the curve nor the hard limit
  sees it warm up until it is used again.

### Disks

ATA disk temperatures come from the kernel's `drivetemp` module (`modprobe
drivetemp`); SAS disk temperatures are read from the disk itself with the SCSI
LOG SENSE temperature page. That needs read access to the raw disks, which the
unit does not grant by default: `niflheimd install` adds a drop-in
(`niflheimd.service.d/sas-disks.conf`: `SupplementaryGroups=disk`,
`DeviceAllow=block-sd r`) only when it finds a SAS disk, and removes it when none
is left. Run it again after adding a SAS disk. Each
disk is detected automatically, or you can declare its type
under `sensors.local_disks.devices`. To avoid waking sleeping disks, the daemon
reads a disk's temperature only while the disk is in use (judged from the
kernel's I/O counters, which never touch the disk) and keeps the last value
after `idle_after_seconds` without I/O. A disk is read once at startup.

Disks behind a RAID controller (for example a PERC virtual disk) hide the
physical drives: their temperature cannot be read and they are skipped, or
rejected if you listed them explicitly. Put the controller in HBA mode to
monitor them. If `local_disks` is set and no disk can be read, the daemon
refuses to start: remove the section if that is expected.

## Installation

Pre-built binaries, checksums and build provenance are attached to each
[release](https://github.com/FirPic/niflheimd/releases), or
[build from source](#building). To check a download:

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify niflheimd-linux-amd64 --repo FirPic/niflheimd   # public repository only
```

The binary installs itself: it creates the `niflheim` system user, the udev
rule for `/dev/ipmi0`, the systemd unit and a default configuration, and never
overwrites an existing configuration.

```sh
sudo ./niflheimd install
sudo $EDITOR /etc/niflheimd/config.yaml
sudo systemctl enable --now niflheimd.service
```

Other commands:

| Command | What it does |
| --- | --- |
| `niflheimd` / `niflheimd run` | Run the daemon (`-config` selects the file) |
| `niflheimd restore` | Hand fan control back to the BMC; run by systemd after the service stops. Takes `ipmi.vendor` from the configuration (`-config`, `-vendor`). It writes to the BMC even when `dry_run` is set: asking for automatic mode is harmless |
| `niflheimd install -dry-run` | Show what `install` would do without doing it |
| `niflheimd update` | Check whether a newer release exists (changes nothing) |
| `niflheimd upgrade` | Download the latest release, verify it, install it and restart the service (`sudo`; only for the binary installed by `niflheimd install`) |
| `niflheimd rollback` | Go back to the binary the last `upgrade` replaced (`upgrade` does it by itself if the install fails or the service does not stay up) |
| `niflheimd uninstall` | Remove the unit, rule and binary; keeps the configuration and the user |
| `niflheimd version` | Print the version |

Send `SIGHUP` (`systemctl reload niflheimd`) to reload curves, hysteresis, log
level, dry-run and the IPMI command interval without a restart.

## Configuration

niflheimd is configured with a YAML file. A complete example is in
[`deploy/config.yaml.example`](deploy/config.yaml.example). The core of it is a list of
sensors, each pointing at a named curve. A hwmon sensor reads every chip with
the given name and keeps the hottest (one `coretemp` per CPU socket):

```yaml
sensors:
  hwmon:
    - name: "cpu_package"
      chip: "coretemp"
      poll_seconds: 1
      moving_average_window: 5
      curve: "cpu"

curves:
  cpu:
    hard_limit_celsius: 80
    steps:       # temperature °C: fan speed %
      40: 20
      55: 30
      70: 60
```

### Metrics

Set `metrics.listen` (for example `127.0.0.1:9877`) to serve Prometheus metrics
on `/metrics`; it is off by default and needs a restart to change. Hardware
temperatures that `node_exporter` already exposes are not duplicated.

Hardening: only `GET` and `HEAD` on `/metrics`, with request timeouts and a
header size cap. The unit allows loopback traffic only. An address other than
loopback is refused at startup unless TLS is on (`tls_cert_file` and
`tls_key_file`) and scrapers prove who they are with `metrics.token_file` or
`tls_client_ca_file`. With a token, scrapers must send
`Authorization: Bearer <token>` (Prometheus: `authorization.credentials_file`).
The file must be `chmod 640`, hold 16 characters or more, and live outside `/home`.
Exposing it on a VLAN also means adding that network to `IPAddressAllow` in a
drop-in (`sudo systemctl edit niflheimd`): `niflheimd install` rewrites the unit
itself, so a change made there is lost on upgrade.

TLS (Go standard library, TLS 1.2 minimum) is on once `tls_cert_file` and
`tls_key_file` are set; the key must not be readable by others. Adding
`tls_client_ca_file` makes scrapers present a certificate signed by that CA
(mutual TLS), which replaces the token as the proof of identity. Certificates
are read at startup: renewing one needs a restart.

```yaml
metrics:
  listen: "10.20.0.5:9877"
  token_file: "/etc/niflheimd/metrics.token"   # or tls_client_ca_file
  tls_cert_file: "/etc/niflheimd/metrics.crt"
  tls_key_file: "/etc/niflheimd/metrics.key"
```

Prometheus side: `scheme: https`, `tls_config.ca_file`, and for mutual TLS
`cert_file` and `key_file`.

| Metric | Labels | Meaning |
|---|---|---|
| `niflheimd_sensor_temperature_celsius` | `sensor`, `curve` | Moving average that drives the curves |
| `niflheimd_sensor_last_reading_timestamp_seconds` | `sensor` | Unix time of the last reading |
| `niflheimd_sensor_poll_errors_total` | `sensor` | Failed polls |
| `niflheimd_curve_pwm_percent` | `curve` | Speed each curve asks for, before arbitration |
| `niflheimd_curve_hard_limit_celsius` | `curve` | Emergency threshold |
| `niflheimd_fan_pwm_percent` | | Arbitrated speed (computed only, in dry-run) |
| `niflheimd_dry_run` | | 1 when fans are not driven |
| `niflheimd_config_reloads_total` | `result` | SIGHUP reloads, `ok` or `error` |
| `niflheimd_build_info` | `version` | Always 1 |
| `niflheimd_start_time_seconds` | | Process start; a jump means a restart |

## Building

You need a recent Go toolchain (see `go.mod`).

```sh
make build    # binary in build/
make test     # go test -race ./...
make cover    # same, with the total coverage; profile in build/cover.out
make vet
make lint     # staticcheck
```

## Contributing

Bug reports and pull requests are welcome. Before opening a pull request,
make sure `gofmt -l .`, `make vet`, `make lint` and `make test` are clean.

To add support for a vendor, open an issue first and say which hardware you
can test it on.

## Security

Please report vulnerabilities privately, through a GitHub security advisory
on this repository, rather than in a public issue.

## License

niflheimd is licensed under the [GNU AGPL v3.0](LICENSE).
