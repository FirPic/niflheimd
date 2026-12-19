# How niflheimd works

```
 hwmon sensors ─┐
 disks (sysfs) ─┼─► aggregator ─► control loop ─► IPMI bus ─► BMC
 IPMI exhaust ──┘   (hard limits,   (curves, max,   (one queue,
                     dead sensors)   hysteresis)     fail-safe first)
```

## Pipeline

Each source runs in its own goroutine and pushes readings to a single
aggregator, which owns all state and raises an emergency the moment a reading
reaches its curve's hard limit (the raw measurement counts, not only its
moving average) or a sensor stays silent for more than
`failsafe.watchdog_timeout_seconds`.

Every `system.tick_interval_seconds`, the control loop keeps the hottest
reading per curve, interpolates each curve linearly (flat below its first step
and above its last), and takes the highest speed. Hysteresis is asymmetric: an
increase applies at once, a decrease only once it is at least
`system.hysteresis_pwm_percent` points.

Every command to the BMC goes through one queue with a minimum delay between
commands (`ipmi.min_command_interval_ms`), and fail-safe commands jump the
queue. Fan commands are vendor-specific and live behind one interface; Dell
PowerEdge is the only implementation.

## Startup and shutdown

At startup the BMC keeps control until `startup.stabilization_delay_seconds`
has passed and every sensor has reported. On an emergency, a fatal error or a
stop signal, the daemon hands the fans back to the BMC and exits. systemd
restarts it after 5 seconds, and stops trying after three starts in ten
minutes: the BMC then stays in charge until you fix the cause and run
`systemctl reset-failed niflheimd`.

`niflheimd restore` runs after the service stops for any reason (crash,
`SIGKILL`, systemd watchdog kill) and gives the fans back again. If the OS
itself freezes, see the optional [BMC watchdog](../how-to/bmc-watchdog.md).

## Limits to know

- A curve holds its last step until the hard limit, then hands the fans to the
  BMC: it does not ramp to 100 % on its own. Add steps if you want it to.
- An idle disk keeps its last temperature: neither the curve nor the hard limit
  sees it warm up until it is used again (see [Disks](../how-to/disks.md)).
