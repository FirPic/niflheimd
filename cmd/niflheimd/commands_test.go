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
		tick    int
		usec    string
		wantErr bool
	}{
		{5, "", false},
		{5, "30000000", false},
		{15, "30000000", false},
		{16, "30000000", true},
	}
	for _, c := range cases {
		err := checkWatchdog(c.tick, c.usec)
		if (err != nil) != c.wantErr {
			t.Errorf("checkWatchdog(%d, %q) = %v, wantErr %v", c.tick, c.usec, err, c.wantErr)
		}
	}
}
