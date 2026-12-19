# Metrics reference

Served on `/metrics` when `metrics.listen` is set; see
[Expose metrics](../how-to/expose-metrics.md) to enable and secure it.
Hardware temperatures that `node_exporter` already exposes are not duplicated.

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

Sensor names: the `name` of a hwmon sensor, `chassis_exhaust`, and
`disk_<kernel name>` (`disk_sda`) for disks.
