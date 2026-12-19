package disk

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type rig struct {
	sys    string
	statP  string
	tempP  string
	now    time.Time
	sensor *Sensor
	reads  int
	writes int
	rSect  int
	wSect  int
}

func newRig(t *testing.T, idleAfter time.Duration) *rig {
	t.Helper()
	r := &rig{sys: t.TempDir(), now: time.Unix(1_000_000, 0)}
	writeDisk(t, r.sys, "sda", "ATA     ", "WDC", "host0/target0:0:0/0:0:0:0")
	devDir := filepath.Join(r.sys, "devices", "host0/target0:0:0/0:0:0:0")

	chip := filepath.Join(r.sys, "class", "hwmon", "hwmon0")
	if err := os.MkdirAll(chip, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(chip, "name"), []byte("drivetemp\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(devDir, filepath.Join(chip, "device")); err != nil {
		t.Fatal(err)
	}
	r.tempP = filepath.Join(chip, "temp1_input")
	r.statP = filepath.Join(r.sys, "block", "sda", "stat")
	r.setTemp(t, 38000)
	r.setCounters(t, 0, 0, 0, 0)

	s, err := New(Config{SysRoot: r.sys, Name: "sda", Curve: "disk", IdleAfter: idleAfter, Now: func() time.Time { return r.now }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	r.sensor = s
	return r
}

func (r *rig) setTemp(t *testing.T, milli int) {
	t.Helper()
	if err := os.WriteFile(r.tempP, []byte(fmt.Sprintf("%d\n", milli)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) setCounters(t *testing.T, reads, writes, rSect, wSect int) {
	t.Helper()
	line := fmt.Sprintf("%d 0 %d 0 %d 0 %d 0 0 0 0 0 0 0 0 0 0\n", reads, rSect, writes, wSect)
	if err := os.WriteFile(r.statP, []byte(line), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r *rig) poll(t *testing.T, advance time.Duration) int {
	t.Helper()
	r.now = r.now.Add(advance)
	got, err := r.sensor.Poll(context.Background())
	if err != nil {
		t.Fatalf("Poll: %v", err)
	}
	return got
}

func TestSensor_Names(t *testing.T) {
	r := newRig(t, time.Minute)
	if r.sensor.Name() != "disk_sda" || r.sensor.CurveName() != "disk" {
		t.Errorf("Name/CurveName = %q/%q, want disk_sda/disk", r.sensor.Name(), r.sensor.CurveName())
	}
}

func TestPoll_FirstPollReadsTemperature(t *testing.T) {
	r := newRig(t, time.Minute)
	if got := r.poll(t, 0); got != 38 {
		t.Errorf("first Poll = %d, want 38", got)
	}
}

func TestPoll_HoldsValueWhenIdle(t *testing.T) {
	r := newRig(t, time.Minute)
	r.poll(t, 0)
	r.setTemp(t, 50000)

	if got := r.poll(t, 2*time.Minute); got != 38 {
		t.Errorf("idle Poll = %d, want the held 38 (the temperature file must not be read)", got)
	}
}

func TestPoll_ReadsAgainOnActivity(t *testing.T) {
	r := newRig(t, time.Minute)
	r.poll(t, 0)
	r.poll(t, 5*time.Minute)
	r.setTemp(t, 47000)
	r.setCounters(t, 10, 5, 80, 40)

	if got := r.poll(t, 5*time.Second); got != 47 {
		t.Errorf("Poll after activity = %d, want 47", got)
	}
}

func TestPoll_ReadsWhileRecentlyActive(t *testing.T) {
	r := newRig(t, time.Minute)
	r.poll(t, 0)
	r.setCounters(t, 10, 0, 80, 0)
	r.poll(t, 5*time.Second)
	r.setTemp(t, 44000)

	if got := r.poll(t, 5*time.Second); got != 44 {
		t.Errorf("Poll within IdleAfter of the last activity = %d, want 44", got)
	}
}

func TestActivity_Rates(t *testing.T) {
	r := newRig(t, time.Minute)
	r.poll(t, 0)
	r.setCounters(t, 100, 50, 2048, 1024)
	r.poll(t, 2*time.Second)

	a := r.sensor.Activity()
	if a.ReadIOPS != 50 || a.WriteIOPS != 25 || a.ReadBytesPerSec != 524288 || a.WriteBytesPerSec != 262144 || !a.Active {
		t.Errorf("Activity = %+v, want 50/25 IOPS, 524288/262144 B/s, active", a)
	}
}

func TestPoll_CounterWentBackwards(t *testing.T) {
	r := newRig(t, time.Minute)
	r.setCounters(t, 100, 100, 100, 100)
	r.poll(t, 0)
	r.setCounters(t, 10, 100, 100, 100)

	r.now = r.now.Add(time.Second)
	if _, err := r.sensor.Poll(context.Background()); err != nil {
		t.Fatalf("Poll after a counter reset: %v", err)
	}
	if a := r.sensor.Activity(); a.Active {
		t.Errorf("Activity = %+v, want no activity after a counter reset", a)
	}

	// The baseline was reset: the next poll compares against the new values.
	r.setCounters(t, 20, 100, 100, 100)
	r.now = r.now.Add(time.Second)
	if _, err := r.sensor.Poll(context.Background()); err != nil {
		t.Errorf("Poll after the baseline reset: %v", err)
	}
}

func TestPoll_StatUnreadable(t *testing.T) {
	r := newRig(t, time.Minute)
	if err := os.Remove(r.statP); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sensor.Poll(context.Background()); err == nil {
		t.Error("expected an error for an unreadable stat file, got nil")
	}
}

func TestNew_NoDrivetempChip(t *testing.T) {
	sys := t.TempDir()
	writeDisk(t, sys, "sda", "ATA     ", "WDC", "host0/target0:0:0/0:0:0:0")
	if err := os.MkdirAll(filepath.Join(sys, "class", "hwmon"), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := New(Config{SysRoot: sys, Name: "sda", Curve: "disk", IdleAfter: time.Minute, Now: time.Now})
	if err == nil || !strings.Contains(err.Error(), "drivetemp") {
		t.Errorf("err = %v, want it to mention drivetemp", err)
	}
}

func TestPoll_ZeroIdleAfterAlwaysReads(t *testing.T) {
	r := newRig(t, 0)
	r.poll(t, 0)
	r.setTemp(t, 51000)
	if got := r.poll(t, time.Hour); got != 51 {
		t.Errorf("Poll with IdleAfter 0 = %d, want 51 (gating disabled)", got)
	}
}

// hwmonN numbers move on module reloads and hotplug.
func TestPoll_FollowsARenumberedChip(t *testing.T) {
	r := newRig(t, 0)
	r.poll(t, 0)

	chip := filepath.Dir(r.tempP)
	moved := filepath.Join(filepath.Dir(chip), "hwmon7")
	if err := os.Rename(chip, moved); err != nil {
		t.Fatal(err)
	}
	// Another device's chip takes over the old number.
	if err := os.MkdirAll(chip, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"name": "nvme\n", "temp1_input": "90000\n"} {
		if err := os.WriteFile(filepath.Join(chip, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.tempP = filepath.Join(moved, "temp1_input")
	r.setTemp(t, 41000)

	if got := r.poll(t, time.Second); got != 41 {
		t.Errorf("Poll = %d, want 41 from the renumbered chip", got)
	}
}

func TestSensor_SASReadsThroughSCSI(t *testing.T) {
	sys := t.TempDir()
	writeDisk(t, sys, "sda", "SEAGATE ", "ST1000NX0453", "host0/target0:0:0/0:0:0:0")
	if err := os.WriteFile(filepath.Join(sys, "block", "sda", "stat"), []byte("0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked string
	s, err := New(Config{SysRoot: sys, DevRoot: "/r", Name: "sda", Kind: SAS, Now: time.Now,
		ReadSCSI: func(path string) (int, error) { asked = path; return 28, nil }})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if got, err := s.Poll(context.Background()); err != nil || got != 28 || asked != "/r/dev/sda" {
		t.Errorf("Poll = %d, %v (read %q); want 28 from /r/dev/sda", got, err, asked)
	}

	_, err = New(Config{SysRoot: sys, Name: "sda", Kind: SAS,
		ReadSCSI: func(string) (int, error) { return 0, fmt.Errorf("boom") }})
	if err == nil {
		t.Error("New with an unreadable SAS disk: expected an error")
	}
}
