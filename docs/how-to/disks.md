# How to monitor disk temperatures

ATA disk temperatures come from the kernel's `drivetemp` module (`modprobe
drivetemp`; `niflheimd install` loads it at boot). SAS disk temperatures are
read from the disk itself with the SCSI LOG SENSE temperature page. That needs
read access to the raw disks, which the unit does not grant by default:
`niflheimd install` adds a drop-in (`niflheimd.service.d/sas-disks.conf`:
`SupplementaryGroups=disk`, `DeviceAllow=block-sd r`) only when it finds a SAS
disk, and removes it when none is left. Run it again after adding a SAS disk.

## Configuration

Each disk is detected automatically, or you can declare its type under
`sensors.local_disks.devices` (`auto`, `ata`, `sas` or `raid`):

```yaml
sensors:
  local_disks:
    poll_seconds: 5
    curve: "disk"
    idle_after_seconds: 600
    devices:    # optional
      - path: "/dev/disk/by-id/wwn-0x5000cca01a2b3c4d"
        type: "auto"
```

## Sleeping disks

To avoid waking sleeping disks, the daemon reads a disk's temperature only
while the disk is in use (judged from the kernel's I/O counters, which never
touch the disk) and keeps the last value after `idle_after_seconds` (600 by
default) without I/O. The first poll of a disk always reads it. Because of
this, neither the curve nor the hard limit sees an idle disk warm up until it
is used again.

## What is not supported

- Only `sd*` devices are considered: NVMe drives are not supported yet.
- Disks behind a RAID controller (for example a PERC virtual disk) hide the
  physical drives: their temperature cannot be read and they are skipped, or
  rejected if you listed them explicitly. Put the controller in HBA mode to
  monitor them.
- If `local_disks` is set and no disk can be read, the daemon refuses to
  start: remove the section if that is expected.

Each disk is a sensor named `disk_<kernel name>` (`disk_sda`).
