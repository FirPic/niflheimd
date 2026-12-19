# How to arm the BMC watchdog

If the operating system freezes while the fans are in manual mode, nothing in
this software hands them back: the BMC's own thermal protection is the last
resort. Set `failsafe.bmc_watchdog_seconds` to add a safety net. The daemon
then arms the BMC's IPMI watchdog timer before taking manual control and
restarts it after every fan speed it writes. If nothing restarts it in time,
the BMC **powers the host down**. It is off by default (`0`).

**Not tested on real hardware yet.** Try it on a machine you can reach
physically, and check that the expiry shows in the BMC's event log.

## Constraints

- It must be at least 3 times `system.tick_interval_seconds`, at most 6553, and
  under systemd at least twice the unit's `WatchdogSec` (60 with the shipped
  unit): a hung daemon is meant to be killed and restored by systemd first, the
  BMC timer is for a frozen OS. Needs a restart to change.
- It is armed when the daemon takes manual control, so never in dry-run.
- Whenever the service stops, `niflheimd restore` stops the timer once the
  fans are back in automatic mode, so `systemctl stop`, `upgrade` and restarts
  never power the host down.
- A timer set by anything else (the kernel's `ipmi_watchdog` module, for
  example) is never touched, and the daemon refuses to take manual control (and
  exits) if one is running.

## What it cannot do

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
