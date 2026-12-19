# Configuration reference

niflheimd is configured with one YAML file, `/etc/niflheimd/config.yaml` by
default (`niflheimd -config PATH` to change it). A complete, commented example
is in [`deploy/config.yaml.example`](../../deploy/config.yaml.example); it is
the one `niflheimd install` writes. The core of it is a list of sensors, each
pointing at a named curve. A hwmon sensor reads every chip with the given name
and keeps the hottest (one `coretemp` per CPU socket):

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

## Sections

| Section | Purpose | More |
| --- | --- | --- |
| `system` | Tick interval, hysteresis, log level, dry-run | [How it works](../explanation/how-it-works.md) |
| `startup` | Stabilization delay before manual mode | [How it works](../explanation/how-it-works.md#startup-and-shutdown) |
| `failsafe` | Silent-sensor timeout, optional BMC watchdog | [BMC watchdog](../how-to/bmc-watchdog.md) |
| `ipmi` | Command pacing, vendor override | [Supported hardware](../../README.md#supported-hardware) |
| `sensors.hwmon` | CPU and board sensors | below |
| `sensors.local_disks` | ATA and SAS disks | [Disks](../how-to/disks.md) |
| `sensors.chassis_exhaust` | An IPMI sensor from the BMC's SDR | below |
| `curves` | Temperature to fan speed, per curve | below |
| `metrics` | Optional Prometheus endpoint | [Metrics](../how-to/expose-metrics.md) |

`sensors.chassis_exhaust` looks `sensor_name` up in the BMC's SDR and reports
it under the sensor name `chassis_exhaust`.

## Validation

The daemon refuses to start on an unknown key, an unknown log level, or
inconsistent values:

- every sensor needs a `curve` that exists and a `poll_seconds` below
  `failsafe.watchdog_timeout_seconds`;
- a curve's steps must not decrease, and its `hard_limit_celsius` must exceed
  its highest step;
- at least one sensor and one curve are required.

## Reloading

Send `SIGHUP` (`systemctl reload niflheimd`) to reload curves (and their hard
limits), hysteresis, log level, dry-run and the IPMI command interval without a
restart. An invalid file changes nothing, and so does one that removes or
renames a curve a sensor uses (that needs a restart). Any other change is
logged as needing a restart.
