package main

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
	"github.com/FirPic/niflheimd/internal/sensor/disk"
)

// diskSpecs builds the disk temperature sensors. Without a devices list every
// detectable disk is used, the others are skipped with a warning and none at
// all is an error; a
// device listed explicitly must be readable or the daemon refuses to start.
func diskSpecs(cfg config.LocalDisksSensorConfig, sysRoot, devRoot string) ([]daemon.SensorSpec, error) {
	if !cfg.Enabled() {
		return nil, nil
	}
	if len(cfg.Devices) == 0 {
		return autoDiskSpecs(cfg, sysRoot, devRoot)
	}

	var specs []daemon.SensorSpec
	for _, dev := range cfg.Devices {
		spec, err := explicitDiskSpec(cfg, dev, sysRoot, devRoot)
		if err != nil {
			return nil, err
		}
		specs = append(specs, spec)
	}
	return specs, nil
}

func autoDiskSpecs(cfg config.LocalDisksSensorConfig, sysRoot, devRoot string) ([]daemon.SensorSpec, error) {
	names, err := disk.List(sysRoot)
	if err != nil {
		return nil, err
	}

	var specs []daemon.SensorSpec
	for _, name := range names {
		spec, err := autoDiskSpec(cfg, sysRoot, devRoot, name)
		if err != nil {
			slog.Warn("disk skipped, no temperature for it", "disk", name, "reason", err)
			continue
		}
		specs = append(specs, spec)
	}
	// Running on without them would leave the disks silently unwatched.
	if len(specs) == 0 {
		return nil, fmt.Errorf("sensors.local_disks: no disk temperature is readable; remove the section " +
			"if the disks are behind a RAID controller, otherwise try: modprobe drivetemp")
	}
	return specs, nil
}

func autoDiskSpec(cfg config.LocalDisksSensorConfig, sysRoot, devRoot, name string) (daemon.SensorSpec, error) {
	kind, err := disk.Detect(sysRoot, name)
	if err != nil {
		return daemon.SensorSpec{}, err
	}
	switch kind {
	case disk.RAID:
		return daemon.SensorSpec{}, fmt.Errorf("behind a RAID controller, the physical disk is not visible")
	case disk.Unknown:
		// Some HBAs hide the SAS transport in sysfs: ask the disk itself.
		if spec, err := newDiskSpec(cfg, sysRoot, devRoot, name, disk.SAS); err == nil {
			return spec, nil
		}
		return daemon.SensorSpec{}, fmt.Errorf("kind not recognised and it does not answer SCSI LOG SENSE; declare its type under sensors.local_disks.devices")
	}
	return newDiskSpec(cfg, sysRoot, devRoot, name, kind)
}

func explicitDiskSpec(cfg config.LocalDisksSensorConfig, dev config.DiskDeviceConfig, sysRoot, devRoot string) (daemon.SensorSpec, error) {
	name, err := disk.KernelName(devRoot, dev.Path)
	if err != nil {
		return daemon.SensorSpec{}, fmt.Errorf("sensors.local_disks device %q: %w", dev.Path, err)
	}

	kind := disk.Kind(dev.Type)
	if dev.Type == "" || dev.Type == "auto" {
		if kind, err = disk.Detect(sysRoot, name); err != nil {
			return daemon.SensorSpec{}, fmt.Errorf("sensors.local_disks device %q: %w", dev.Path, err)
		}
	}
	switch kind {
	case disk.RAID:
		return daemon.SensorSpec{}, fmt.Errorf("sensors.local_disks device %q is behind a RAID controller: its temperature cannot be read; remove it", dev.Path)
	case disk.Unknown:
		return daemon.SensorSpec{}, fmt.Errorf("sensors.local_disks device %q: kind not recognised; set its type to ata or sas", dev.Path)
	}

	spec, err := newDiskSpec(cfg, sysRoot, devRoot, name, kind)
	if err != nil {
		return daemon.SensorSpec{}, fmt.Errorf("sensors.local_disks device %q: %w", dev.Path, err)
	}
	return spec, nil
}

func newDiskSpec(cfg config.LocalDisksSensorConfig, sysRoot, devRoot, name string, kind disk.Kind) (daemon.SensorSpec, error) {
	s, err := disk.New(disk.Config{
		SysRoot:   sysRoot,
		Name:      name,
		Curve:     cfg.Curve,
		IdleAfter: time.Duration(cfg.IdleAfterSeconds) * time.Second,
		Now:       time.Now,
		Kind:      kind,
		DevRoot:   devRoot,
	})
	if err != nil {
		return daemon.SensorSpec{}, err
	}
	return daemon.SensorSpec{
		Sensor:   s,
		Interval: time.Duration(cfg.PollSeconds) * time.Second,
		Window:   1,
	}, nil
}
