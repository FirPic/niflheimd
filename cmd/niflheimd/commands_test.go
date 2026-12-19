package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestSplitCommand(t *testing.T) {
	cases := []struct {
		args     []string
		wantCmd  string
		wantRest []string
	}{
		{nil, "run", nil},
		{[]string{"-config", "x"}, "run", []string{"-config", "x"}},
		{[]string{"restore", "-vendor", "dell"}, "restore", []string{"-vendor", "dell"}},
		{[]string{"install"}, "install", []string{}},
		{[]string{"bogus"}, "run", []string{"bogus"}},
	}
	for _, c := range cases {
		cmd, rest := splitCommand(c.args)
		if cmd != c.wantCmd || !slices.Equal(rest, c.wantRest) {
			t.Errorf("splitCommand(%v) = %q, %v; want %q, %v", c.args, cmd, rest, c.wantCmd, c.wantRest)
		}
	}
}

func TestRunRestore_NoConfigNeeded(t *testing.T) {
	if code := runRestore([]string{"-device", "/nonexistent/ipmi0"}); code != 1 {
		t.Errorf("exit code = %d, want 1 when the device cannot be opened", code)
	}
}

func TestRestoreAuto_ErrorNamesTheDevice(t *testing.T) {
	err := restoreAuto("/nonexistent/ipmi0", "")
	if err == nil || !strings.Contains(err.Error(), "/nonexistent/ipmi0") {
		t.Errorf("err = %v, want it to name the device", err)
	}
}

func TestRestoreVendor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("ipmi:\n  vendor: dell\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := restoreVendor("", path); got != "dell" {
		t.Errorf("from config: %q, want dell", got)
	}
	if got := restoreVendor("other", path); got != "other" {
		t.Errorf("flag must win: %q, want other", got)
	}
}

func TestRunDaemonCmd_RejectsLeftoverArguments(t *testing.T) {
	if code := runDaemonCmd([]string{"status"}); code != 2 {
		t.Errorf("exit code = %d, want 2 for an unknown command", code)
	}
}

func TestCheckWatchdog(t *testing.T) {
	cases := []struct {
		tick, bmc int
		usec      string
		wantErr   bool
	}{
		{5, 0, "", false},
		{5, 0, "30000000", false},
		{15, 0, "30000000", false},
		{16, 0, "30000000", true},
		{5, 0, "soon", true},
		{5, 60, "30000000", false}, // systemd recovers a hung daemon first
		{5, 59, "30000000", true},  // the BMC would power the host down before it can
		{5, 15, "", false},         // not under systemd's watchdog: nothing to compare
	}
	for _, c := range cases {
		err := checkWatchdog(c.tick, c.bmc, c.usec)
		if (err != nil) != c.wantErr {
			t.Errorf("checkWatchdog(%d, %d, %q) = %v, wantErr %v", c.tick, c.bmc, c.usec, err, c.wantErr)
		}
	}
}

func TestDispatch_ExitCodes(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty.yaml")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		want int
	}{
		{"version command", []string{"version"}, 0},
		{"version flag", []string{"-version"}, 0},
		{"unknown flag", []string{"-nope"}, 2},
		{"missing configuration", []string{"-config", "/nonexistent/config.yaml"}, 1},
		{"invalid configuration", []string{"-config", empty}, 1},
	}
	for _, c := range cases {
		if got := dispatch(c.args); got != c.want {
			t.Errorf("%s: dispatch(%v) = %d, want %d", c.name, c.args, got, c.want)
		}
	}
}

// Upgrading and rolling back replace a root-owned binary: they must refuse
// before touching the network or the disk.
func TestDispatch_UpgradeAndRollbackNeedRoot(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("running as root")
	}
	for _, cmd := range []string{"upgrade", "rollback"} {
		if got := dispatch([]string{cmd}); got != 1 {
			t.Errorf("dispatch(%q) = %d, want 1", cmd, got)
		}
	}
}
