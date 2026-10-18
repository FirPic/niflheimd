package main

import (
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
