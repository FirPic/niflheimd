// Package deploy embeds the files `niflheimd install` puts on the system.
package deploy

import _ "embed"

// Service is the systemd unit.
//
//go:embed niflheimd.service
var Service []byte

// UdevRule gives the niflheim group access to /dev/ipmi0.
//
//go:embed 99-niflheim-ipmi.rules
var UdevRule []byte

// Modules lists the kernel modules to load at boot, in modules-load.d format.
//
//go:embed niflheimd-modules.conf
var Modules []byte

// ExampleConfig is the commented example configuration.
//
//go:embed config.yaml.example
var ExampleConfig []byte

// SASDisksDropIn lets the service read SAS disks; install adds it only when one is present.
//
//go:embed sas-disks.conf
var SASDisksDropIn []byte
