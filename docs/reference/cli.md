# Command line reference

| Command | What it does |
| --- | --- |
| `niflheimd` / `niflheimd run` | Run the daemon (`-config` selects the file) |
| `niflheimd restore` | Hand fan control back to the BMC; run by systemd after the service stops. Takes `ipmi.vendor` from the configuration (`-config`, `-vendor`). It writes to the BMC even when `dry_run` is set: asking for automatic mode is harmless |
| `niflheimd install` | Install the binary, unit, udev rule, kernel modules and a default configuration (`sudo`). Never overwrites an existing configuration |
| `niflheimd install -dry-run` | Show what `install` would do without doing it (`-root DIR` installs under another root, to stage a package) |
| `niflheimd uninstall` | Stop and disable the service, remove the unit, SAS drop-in, udev rule, modules file and binary; keeps the configuration and the user |
| `niflheimd update` | Check whether a newer release exists (changes nothing) |
| `niflheimd upgrade` | Download the latest release, verify it, install it and restart the service (`sudo`; only for the binary installed by `niflheimd install`) |
| `niflheimd rollback` | Go back to the binary the last `upgrade` replaced (`upgrade` does it by itself if the install fails or the service does not stay up) |
| `niflheimd version` | Print the version |

## What `install` does

It creates the `niflheim` system user, loads the kernel modules it needs now
and at boot (`drivetemp`, `ipmi_si`, `ipmi_devintf`; a module that fails to
load is only reported), adds the udev rule for `/dev/ipmi0`, copies itself to
`/usr/local/bin`, and writes the systemd unit and a default configuration in
`/etc/niflheimd/config.yaml`. When it finds a SAS disk it also adds a drop-in
for raw disk access, see [Disks](../how-to/disks.md). Run it again after
changing hardware.

## Verifying a download

Pre-built binaries, checksums and build provenance are attached to each
[release](https://github.com/FirPic/niflheimd/releases):

```sh
sha256sum --check --ignore-missing SHA256SUMS
gh attestation verify niflheimd-linux-amd64 --repo FirPic/niflheimd   # public repository only
```

`upgrade` checks the downloaded binary against the release's `SHA256SUMS` and
its reported version before running anything. The checksums are not signed.
