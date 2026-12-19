package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeReleases struct {
	tag      string
	fetchErr error
	fetched  bool
}

func (f *fakeReleases) Latest(context.Context) (string, error) { return f.tag, nil }

func (f *fakeReleases) Fetch(_ context.Context, _, dir string) (string, error) {
	f.fetched = true
	return filepath.Join(dir, "niflheimd"), f.fetchErr
}

// recorder answers `version` with ver and records every command.
type recorder struct {
	ver   string
	calls []string
	fail  string
	// failOnce makes only the first match fail, so the rollback can succeed.
	failOnce bool
	// inactiveAfterRestart makes is-active fail once try-restart has run.
	inactiveAfterRestart bool
	restarted            bool
}

func (r *recorder) run(name string, args ...string) (string, error) {
	cmd := filepath.Base(name) + " " + strings.Join(args, " ")
	r.calls = append(r.calls, cmd)
	if r.fail != "" && strings.Contains(cmd, r.fail) {
		if r.failOnce {
			r.fail = ""
		}
		return "", errors.New("boom")
	}
	if strings.Contains(cmd, "try-restart") {
		r.restarted = true
	}
	if r.inactiveAfterRestart && r.restarted && strings.Contains(cmd, "is-active") {
		r.inactiveAfterRestart = false
		return "", errors.New("inactive")
	}
	if len(args) > 0 && args[0] == "version" {
		return r.ver + "\n", nil
	}
	return "", nil
}

func TestCheckUpdate(t *testing.T) {
	var out bytes.Buffer
	tag, err := checkUpdate(context.Background(), &fakeReleases{tag: "v1.1.0"}, "v1.0.0", &out)
	if err != nil || tag != "v1.1.0" || !strings.Contains(out.String(), "upgrade") {
		t.Errorf("tag=%q err=%v out=%q", tag, err, out.String())
	}
	out.Reset()
	if tag, _ := checkUpdate(context.Background(), &fakeReleases{tag: "v1.0.0"}, "v1.0.0", &out); tag != "" {
		t.Errorf("tag = %q for an up-to-date install", tag)
	}
	if _, err := checkUpdate(context.Background(), &fakeReleases{tag: "v1.0.0"}, "dev", &out); err == nil {
		t.Error("a dev build must not be compared")
	}
}

func TestUpgrade_Installs(t *testing.T) {
	rec := &recorder{ver: "v1.1.0"}
	bin := fakeBinary(t)
	if err := upgrade(context.Background(), &fakeReleases{tag: "v1.1.0"}, "v1.0.0", bin, 0, rec.run, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	want := "niflheimd version|systemctl is-active --quiet niflheimd.service|niflheimd install|systemctl try-restart niflheimd.service|systemctl is-active --quiet niflheimd.service"
	if got := strings.Join(rec.calls, "|"); got != want {
		t.Errorf("calls = %s, want %s", got, want)
	}
	if _, err := os.Stat(bin + ".prev"); err != nil {
		t.Errorf("previous binary not kept: %v", err)
	}
}

// fakeBinary is an installed binary in a directory the test owns.
func fakeBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "niflheimd")
	if err := os.WriteFile(bin, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestUpgrade_StopsBeforeInstalling(t *testing.T) {
	tests := map[string]struct {
		rel *fakeReleases
		rec *recorder
	}{
		"up to date":         {&fakeReleases{tag: "v1.0.0"}, &recorder{}},
		"verification fails": {&fakeReleases{tag: "v1.1.0", fetchErr: errors.New("bad signature")}, &recorder{}},
		"replayed old build": {&fakeReleases{tag: "v1.1.0"}, &recorder{ver: "v0.9.0"}},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			err := upgrade(context.Background(), tc.rel, "v1.0.0", fakeBinary(t), 0, tc.rec.run, &bytes.Buffer{})
			if name != "up to date" && err == nil {
				t.Error("upgrade succeeded")
			}
			for _, c := range tc.rec.calls {
				if strings.Contains(c, "install") || strings.Contains(c, "systemctl") {
					t.Errorf("ran %q", c)
				}
			}
		})
	}
}

func TestUpgrade_RollsBack(t *testing.T) {
	tests := map[string]string{
		"install fails": "niflheimd install",
		"restart fails": "try-restart",
	}
	for name, fail := range tests {
		t.Run(name, func(t *testing.T) {
			rec := &recorder{ver: "v1.1.0", fail: fail, failOnce: true}
			bin := fakeBinary(t)
			err := upgrade(context.Background(), &fakeReleases{tag: "v1.1.0"}, "v1.0.0", bin, 0, rec.run, &bytes.Buffer{})
			if err == nil || !strings.Contains(err.Error(), "rolled back") {
				t.Fatalf("err = %v", err)
			}
			// the last two calls reinstall the kept binary and restart onto it
			n := len(rec.calls)
			if got := rec.calls[n-2] + "|" + rec.calls[n-1]; got != "niflheimd.prev install|systemctl try-restart niflheimd.service" {
				t.Errorf("rollback calls = %s", got)
			}
		})
	}
}

func TestUpgrade_RollsBackWhenServiceDies(t *testing.T) {
	rec := &recorder{ver: "v1.1.0", inactiveAfterRestart: true}
	err := upgrade(context.Background(), &fakeReleases{tag: "v1.1.0"}, "v1.0.0", fakeBinary(t), 0, rec.run, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "rolled back") {
		t.Fatalf("err = %v", err)
	}
}

func TestCheckUpgradable(t *testing.T) {
	exe := func() (string, error) { return os.Args[0], nil }
	if err := checkUpgradable(1000, exe); err == nil || !strings.Contains(err.Error(), "root") {
		t.Errorf("non-root: %v", err)
	}
	if err := checkUpgradable(0, exe); err == nil {
		t.Error("a binary outside /usr/local/bin was accepted")
	}
}
