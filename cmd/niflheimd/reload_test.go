package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/FirPic/niflheimd/internal/config"
	"github.com/FirPic/niflheimd/internal/daemon"
)

func yamlConfig(tick, step int, extra string) string {
	return fmt.Sprintf(`
system:
  tick_interval_seconds: %d
  hysteresis_pwm_percent: 4
  log_level: "info"
startup:
  stabilization_delay_seconds: 30
failsafe:
  watchdog_timeout_seconds: 15
  ipmi_watchdog_timeout_seconds: 30
ipmi:
  min_command_interval_ms: 250
sensors:
  hwmon:
    - name: "cpu_package"
      chip: "coretemp"
      poll_seconds: 1
      moving_average_window: 5
      curve: "cpu"
%s
curves:
  cpu:
    hard_limit_celsius: 80
    steps:
      40: %d
      70: 60
control_socket:
  path: "/run/niflheimd/control.sock"
`, tick, extra, step)
}

func writeConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func loadCurrent(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

func TestLoadReload_Valid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	current := loadCurrent(t, path)

	writeConfig(t, path, yamlConfig(5, 25, ""))
	next, restart, err := loadReload(path, current)
	if err != nil {
		t.Fatalf("loadReload: %v", err)
	}
	if next.Curves["cpu"].Steps[40] != 25 || len(restart) != 0 {
		t.Errorf("step = %d, restart = %v; want 25 and no restart keys", next.Curves["cpu"].Steps[40], restart)
	}
}

func TestLoadReload_RestartKeys(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	current := loadCurrent(t, path)

	writeConfig(t, path, yamlConfig(10, 20, ""))
	_, restart, err := loadReload(path, current)
	if err != nil || !slices.Equal(restart, []string{"system.tick_interval_seconds"}) {
		t.Errorf("restart = %v, err = %v; want [system.tick_interval_seconds]", restart, err)
	}
}

func TestLoadReload_Invalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	current := loadCurrent(t, path)

	bad := map[string]string{
		"syntax":     "system: [unclosed",
		"validation": strings.Replace(yamlConfig(5, 20, ""), "hard_limit_celsius: 80", "hard_limit_celsius: 10", 1),
	}
	for name, content := range bad {
		writeConfig(t, path, content)
		if _, _, err := loadReload(path, current); err == nil {
			t.Errorf("%s: expected an error, got nil", name)
		}
	}
}

type fakeBus struct{ interval chan time.Duration }

func (f fakeBus) SetMinInterval(d time.Duration) { f.interval <- d }

func startWatcher(t *testing.T, path string, current *config.Config) (chan os.Signal, chan daemon.Reload, fakeBus) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	hup := make(chan os.Signal, 4)
	out := make(chan daemon.Reload, 1)
	bus := fakeBus{interval: make(chan time.Duration, 8)}
	go watchReloads(ctx, hup, path, current, bus, out, nil)
	return hup, out, bus
}

func TestWatchReloads_AppliesAndDropsInvalid(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	hup, out, bus := startWatcher(t, path, loadCurrent(t, path))

	writeConfig(t, path, yamlConfig(5, 25, ""))
	hup <- syscallHUP{}
	select {
	case r := <-out:
		if r.Curves["cpu"].Steps[40] != 25 {
			t.Errorf("reload step = %d, want 25", r.Curves["cpu"].Steps[40])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("no reload received")
	}
	if d := <-bus.interval; d != 250*time.Millisecond {
		t.Errorf("bus interval = %v, want 250ms", d)
	}

	writeConfig(t, path, "system: [unclosed")
	hup <- syscallHUP{}
	select {
	case r := <-out:
		t.Fatalf("an invalid file produced a reload: %+v", r)
	case <-time.After(200 * time.Millisecond):
	}
}

func TestWatchReloads_LatestWins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	hup, out, bus := startWatcher(t, path, loadCurrent(t, path))

	writeConfig(t, path, yamlConfig(5, 25, ""))
	hup <- syscallHUP{}
	<-bus.interval
	writeConfig(t, path, yamlConfig(5, 30, ""))
	hup <- syscallHUP{}
	<-bus.interval

	// The 25 may still be queued when the second reload has only reached the bus:
	// it is dropped as soon as the 30 replaces it, so read until the latest shows up.
	deadline := time.After(2 * time.Second)
	for {
		select {
		case r := <-out:
			if r.Curves["cpu"].Steps[40] == 30 {
				return
			}
		case <-deadline:
			t.Fatal("the latest reload (30) never arrived")
		}
	}
}

// syscallHUP is a stand-in os.Signal for tests.
type syscallHUP struct{}

func (syscallHUP) String() string { return "hangup" }
func (syscallHUP) Signal()        {}

// Running sensors keep their curve name until a restart.
func TestLoadReload_CurveInUseCannotDisappear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeConfig(t, path, yamlConfig(5, 20, ""))
	current := loadCurrent(t, path)

	renamed := strings.NewReplacer(`curve: "cpu"`, `curve: "processor"`, "\n  cpu:\n", "\n  processor:\n").Replace(yamlConfig(5, 20, ""))
	writeConfig(t, path, renamed)
	if _, _, err := loadReload(path, current); err == nil || !strings.Contains(err.Error(), "cpu") {
		t.Errorf("err = %v, want it to name the curve still in use", err)
	}
}
