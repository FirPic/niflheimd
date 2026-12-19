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
- [Documentation](#documentation)
- [Building](#building)
- [Contributing](#contributing)
- [Security](#security)
- [License](#license)

## Features

- **Local IPMI only.** Talks to `/dev/ipmi0` directly. No `ipmitool`, no
  vendor utility. The daemon opens no network connection unless you enable the
  metrics endpoint (`update` and `upgrade` do contact GitHub).
- **Several temperature sources.** CPU and board sensors through hwmon,
  disks through the kernel's `drivetemp` module or SCSI LOG SENSE, chassis
  exhaust through an IPMI sensor.
- **One curve per source.** Each curve maps temperatures to a fan speed
  (linear between steps) and has its own hard limit. The highest resulting
  speed wins.
- **No flapping.** Moving averages and asymmetric hysteresis keep the fans
  from oscillating.
- **Fail-safe by design.** A sensor that goes silent, a temperature that
  reaches its hard limit, or any doubt returns the fans to the BMC's automatic
  mode. An optional [BMC watchdog](docs/how-to/bmc-watchdog.md) powers the host
  down if the OS itself freezes.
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

Sensors feed an aggregator that raises an emergency on a hard limit or a silent
sensor. A control loop turns the readings into one fan speed, and every command
goes through a single queue to the BMC. Details, startup and shutdown behaviour
and known limits: [How niflheimd works](docs/explanation/how-it-works.md).

## Supported hardware

| Vendor | Status |
| --- | --- |
| Dell PowerEdge | Supported |
| HPE, Supermicro | Not supported |

Fan commands are vendor-specific, even over standard IPMI. A vendor is added
only once a contributor can test it on real hardware, because a wrong
command can leave the fans misconfigured. On a vendor it does not know, the
daemon refuses to start and never sends a fan command. The vendor is detected
from the BMC's manufacturer ID; `ipmi.vendor` (for example `dell`) skips the
detection.

Linux only. Release binaries are built for amd64.

## Installation

Pre-built binaries, checksums and build provenance are attached to each
[release](https://github.com/FirPic/niflheimd/releases), or
[build from source](#building) ([how to verify a download](docs/reference/cli.md#verifying-a-download)).
The binary installs itself and never overwrites an existing configuration:

```sh
sudo ./niflheimd install
sudo $EDITOR /etc/niflheimd/config.yaml
sudo systemctl enable --now niflheimd.service
```

## Documentation

| | |
| --- | --- |
| Reference | [Configuration](docs/reference/configuration.md) · [Command line](docs/reference/cli.md) · [Metrics](docs/reference/metrics.md) |
| How-to | [Monitor disks](docs/how-to/disks.md) · [Expose Prometheus metrics](docs/how-to/expose-metrics.md) · [Arm the BMC watchdog](docs/how-to/bmc-watchdog.md) |
| Explanation | [How niflheimd works](docs/explanation/how-it-works.md) |

A complete commented configuration is in
[`deploy/config.yaml.example`](deploy/config.yaml.example). The history of
changes is in the [changelog](CHANGELOG.md).

## Building

You need a recent Go toolchain (see `go.mod`).

```sh
make build    # binary in build/
make test     # go test -race ./...
make cover    # same, with the total coverage; profile in build/cover.out
make vet
make lint     # staticcheck
```

`nix develop` (or direnv, with the provided `.envrc`) gives a shell with the
right Go toolchain.

## Contributing

Bug reports and pull requests are welcome, see [CONTRIBUTING.md](CONTRIBUTING.md).

## Security

Please report vulnerabilities privately, see [SECURITY.md](SECURITY.md).

## License

niflheimd is licensed under the [GNU AGPL v3.0](LICENSE).
