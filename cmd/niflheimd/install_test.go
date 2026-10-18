package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRunInstall_StagingRoot(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if code := runInstall([]string{"-root", dir}, false, &out); code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "etc/systemd/system/niflheimd.service")); err != nil {
		t.Errorf("unit not installed: %v", err)
	}
}

func TestRunInstall_DryRun(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if code := runInstall([]string{"-root", dir, "-dry-run"}, false, &out); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("dry-run created %d entries", len(entries))
	}
}

func TestRunInstall_Uninstall(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if code := runInstall([]string{"-root", dir}, false, &out); code != 0 {
		t.Fatalf("install exit code = %d", code)
	}
	if code := runInstall([]string{"-root", dir}, true, &out); code != 0 {
		t.Fatalf("uninstall exit code = %d", code)
	}
	if _, err := os.Stat(filepath.Join(dir, "etc/systemd/system/niflheimd.service")); !os.IsNotExist(err) {
		t.Errorf("unit still present after uninstall: %v", err)
	}
}

func TestRunInstall_BadFlag(t *testing.T) {
	if code := runInstall([]string{"-nonsense"}, false, &bytes.Buffer{}); code != 2 {
		t.Errorf("exit code = %d, want 2 for a bad flag", code)
	}
}
