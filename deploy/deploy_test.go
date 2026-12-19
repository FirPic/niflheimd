package deploy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FirPic/niflheimd/internal/config"
)

func TestEmbeddedFilesPresent(t *testing.T) {
	for name, data := range map[string][]byte{"Service": Service, "UdevRule": UdevRule, "ExampleConfig": ExampleConfig} {
		if len(data) == 0 {
			t.Errorf("%s is empty", name)
		}
	}
}

func TestServiceUnit(t *testing.T) {
	unit := string(Service)
	for _, want := range []string{
		"ExecStart=/usr/local/bin/niflheimd",
		"ExecStopPost=/usr/local/bin/niflheimd restore",
		"ExecReload=/bin/kill -HUP $MAINPID",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit does not contain %q", want)
		}
	}
	if strings.Contains(unit, "niflheimd-restore") {
		t.Error("unit still references the removed niflheimd-restore binary")
	}
}

func TestUdevRule(t *testing.T) {
	rule := string(UdevRule)
	if !strings.Contains(rule, `KERNEL=="ipmi0"`) || !strings.Contains(rule, `GROUP="niflheim"`) {
		t.Errorf("udev rule = %q, want it to match ipmi0 and set group niflheim", rule)
	}
}

func TestExampleConfigLoads(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, ExampleConfig, 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("example config does not validate: %v", err)
	}
}

func TestServiceUnit_BoundsRestarts(t *testing.T) {
	unit, _, _ := strings.Cut(string(Service), "[Service]")
	for _, want := range []string{"StartLimitIntervalSec=10min", "StartLimitBurst=3"} {
		if !strings.Contains(unit, want) {
			t.Errorf("[Unit] does not contain %q", want)
		}
	}
}

func TestServiceUnit_Sandbox(t *testing.T) {
	unit := string(Service)
	for _, want := range []string{
		"CapabilityBoundingSet=\n",
		"ProtectSystem=strict",
		"DevicePolicy=closed",
		"DeviceAllow=char-ipmidev rw",
		"DeviceAllow=block-sd r",
		"RestrictAddressFamilies=AF_UNIX",
		"SystemCallFilter=@system-service",
		"UMask=0077",
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit does not contain %q", want)
		}
	}
	if strings.Contains(unit, "CAP_SYS") {
		t.Error("unit still grants a capability")
	}
}

func TestEmbeddedFilesMatchNames(t *testing.T) {
	unit := string(Service)
	for _, want := range []string{
		"ExecStart=" + BinaryPath,
		"User=" + ServiceUser,
		"Group=" + ServiceUser,
		"RuntimeDirectory=" + filepath.Base(RuntimeDir),
	} {
		if !strings.Contains(unit, want) {
			t.Errorf("unit does not contain %q", want)
		}
	}
	if !strings.Contains(string(UdevRule), `GROUP="`+ServiceUser+`"`) {
		t.Errorf("udev rule does not use group %s", ServiceUser)
	}
}
