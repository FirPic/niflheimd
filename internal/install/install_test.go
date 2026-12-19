package install

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/FirPic/niflheimd/deploy"
)

type fakeSys struct{ calls []string }

func (f *fakeSys) EnsureUser(name string) error { f.calls = append(f.calls, "user "+name); return nil }
func (f *fakeSys) Run(name string, args ...string) error {
	f.calls = append(f.calls, name+" "+strings.Join(args, " "))
	return nil
}
func (f *fakeSys) ChownRoot(path, group string) error {
	f.calls = append(f.calls, "chown root:"+group+" "+path)
	return nil
}

func fakeExecutable(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "niflheimd-src")
	if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func options(t *testing.T, root string, sys *fakeSys) (Options, *bytes.Buffer) {
	t.Helper()
	var out bytes.Buffer
	return Options{
		Root:       root,
		Executable: fakeExecutable(t, "binary v1"),
		Out:        &out,
		Sys:        sys,
		Geteuid:    func() int { return 0 },
	}, &out
}

func mode(t *testing.T, path string) os.FileMode {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	return info.Mode().Perm()
}

func TestInstall_WritesFiles(t *testing.T) {
	root := t.TempDir()
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}

	want := map[string]os.FileMode{
		"usr/local/bin/niflheimd":                 0o755,
		"etc/niflheimd/config.yaml":               0o640,
		"etc/systemd/system/niflheimd.service":    0o644,
		"etc/udev/rules.d/99-niflheim-ipmi.rules": 0o644,
	}
	for rel, m := range want {
		if got := mode(t, filepath.Join(root, rel)); got != m {
			t.Errorf("%s mode = %v, want %v", rel, got, m)
		}
	}
	if got := mode(t, filepath.Join(root, "etc/niflheimd")); got != 0o750 {
		t.Errorf("config dir mode = %v, want 0750", got)
	}

	bin, _ := os.ReadFile(filepath.Join(root, "usr/local/bin/niflheimd"))
	unit, _ := os.ReadFile(filepath.Join(root, "etc/systemd/system/niflheimd.service"))
	if string(bin) != "binary v1" || !bytes.Equal(unit, deploy.Service) {
		t.Error("installed binary or unit does not match the sources")
	}
}

func TestInstall_PreservesExistingConfig(t *testing.T) {
	root := t.TempDir()
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("first Install: %v", err)
	}
	cfg := filepath.Join(root, "etc/niflheimd/config.yaml")
	if err := os.WriteFile(cfg, []byte("my settings"), 0o640); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(root, "etc/systemd/system/niflheimd.service")
	if err := os.WriteFile(unit, []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Install(o); err != nil {
		t.Fatalf("second Install: %v", err)
	}
	if got, _ := os.ReadFile(cfg); string(got) != "my settings" {
		t.Errorf("config = %q, want it untouched", got)
	}
	if got, _ := os.ReadFile(unit); !bytes.Equal(got, deploy.Service) {
		t.Error("unit was not refreshed")
	}
}

func TestInstall_NonRootRefused(t *testing.T) {
	sys := &fakeSys{}
	o, out := options(t, "/", sys)
	o.Geteuid = func() int { return 1000 }

	err := Install(o)
	if err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("err = %v, want an error mentioning root", err)
	}
	if len(sys.calls) != 0 || out.Len() != 0 {
		t.Errorf("calls = %v, output = %q; want nothing done before the check", sys.calls, out.String())
	}
}

func TestInstall_StagingRootRunsNoSystemCommands(t *testing.T) {
	sys := &fakeSys{}
	o, _ := options(t, t.TempDir(), sys)
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if len(sys.calls) != 0 {
		t.Errorf("system calls = %v, want none for a staging root", sys.calls)
	}
}

func TestInstall_DryRunWritesNothing(t *testing.T) {
	root := t.TempDir()
	o, out := options(t, root, &fakeSys{})
	o.DryRun = true
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if entries, _ := os.ReadDir(root); len(entries) != 0 {
		t.Errorf("dry-run created %d entries in the root", len(entries))
	}
	for _, rel := range []string{"usr/local/bin/niflheimd", "etc/niflheimd/config.yaml", "niflheimd.service", "99-niflheim-ipmi.rules"} {
		if !strings.Contains(out.String(), rel) {
			t.Errorf("output does not mention %s:\n%s", rel, out.String())
		}
	}
}

func TestInstall_SameFileNotTruncated(t *testing.T) {
	root := t.TempDir()
	dest := filepath.Join(root, "usr/local/bin/niflheimd")
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dest, []byte("installed binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	o, _ := options(t, root, &fakeSys{})
	o.Executable = dest

	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "installed binary" {
		t.Errorf("binary = %q, want it untouched", got)
	}
}

func TestUninstall_KeepsConfig(t *testing.T) {
	root := t.TempDir()
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}

	for i := 0; i < 2; i++ {
		if err := Uninstall(o); err != nil {
			t.Fatalf("Uninstall #%d: %v", i+1, err)
		}
	}
	for _, rel := range []string{"usr/local/bin/niflheimd", "etc/systemd/system/niflheimd.service", "etc/udev/rules.d/99-niflheim-ipmi.rules"} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Errorf("%s still exists after Uninstall", rel)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "etc/niflheimd/config.yaml")); err != nil {
		t.Errorf("config was removed: %v", err)
	}
}

func TestInstall_LoadsKernelModulesAtBoot(t *testing.T) {
	root := t.TempDir()
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	conf := filepath.Join(root, "etc/modules-load.d/niflheimd.conf")
	if got, err := os.ReadFile(conf); err != nil || !bytes.Equal(got, deploy.Modules) {
		t.Fatalf("modules file: %v", err)
	}
	if got := moduleNames(deploy.Modules); !slices.Equal(got, []string{"drivetemp", "ipmi_si", "ipmi_devintf"}) {
		t.Errorf("modules = %v", got)
	}
	if err := Uninstall(o); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	if _, err := os.Stat(conf); !os.IsNotExist(err) {
		t.Error("modules file still exists after Uninstall")
	}
}

// The daemon only reads its configuration: root owns it, the group reads it.
func TestChownConfig_GivesRootOwnership(t *testing.T) {
	sys := &fakeSys{}
	o, _ := options(t, "/", sys)
	if err := o.protect("/etc/niflheimd"); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sys.calls, []string{"chown root:niflheim /etc/niflheimd"}) {
		t.Errorf("calls = %v", sys.calls)
	}
}

// addDisk fakes a disk in the sysfs of root; end_device in the path makes it SAS.
func addDisk(t *testing.T, root, name, vendor string, sas bool) {
	t.Helper()
	bus := "host0/target0:0:0/0:0:0:0"
	if sas {
		bus = "host0/port-0:0/end_device-0:0/target0:0:0/0:0:0:0"
	}
	dev := filepath.Join(root, "sys/devices", bus)
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dev, "vendor"), []byte(vendor+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	blk := filepath.Join(root, "sys/block", name)
	if err := os.MkdirAll(blk, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dev, filepath.Join(blk, "device")); err != nil {
		t.Fatal(err)
	}
}

func TestInstall_DiskAccessOnlyForSASDisks(t *testing.T) {
	dropIn := "etc/systemd/system/niflheimd.service.d/sas-disks.conf"

	root := t.TempDir()
	addDisk(t, root, "sda", "ATA", false)
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, dropIn)); !os.IsNotExist(err) {
		t.Errorf("ATA disks only: drop-in stat err = %v, want it absent", err)
	}

	addDisk(t, root, "sdb", "SEAGATE", true)
	if err := Install(o); err != nil {
		t.Fatalf("Install with a SAS disk: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, dropIn))
	if err != nil || !bytes.Equal(got, deploy.SASDisksDropIn) {
		t.Fatalf("SAS disk: drop-in = %q, %v; want the embedded drop-in", got, err)
	}

	if err := os.RemoveAll(filepath.Join(root, "sys/block/sdb")); err != nil {
		t.Fatal(err)
	}
	if err := Install(o); err != nil {
		t.Fatalf("Install after removing the SAS disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, dropIn)); !os.IsNotExist(err) {
		t.Errorf("no SAS disk left: drop-in stat err = %v, want it removed", err)
	}
}

func TestUninstall_NonRootRefused(t *testing.T) {
	sys := &fakeSys{}
	o, out := options(t, "/", sys)
	o.Geteuid = func() int { return 1000 }

	if err := Uninstall(o); err == nil || !strings.Contains(err.Error(), "root") {
		t.Fatalf("err = %v, want an error mentioning root", err)
	}
	if len(sys.calls) != 0 || out.Len() != 0 {
		t.Errorf("calls = %v, output = %q; want nothing done before the check", sys.calls, out.String())
	}
}

func TestUninstall_DryRunRemovesNothing(t *testing.T) {
	root := t.TempDir()
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err != nil {
		t.Fatalf("Install: %v", err)
	}
	dropInDir := filepath.Join(root, "etc/systemd/system/niflheimd.service.d")
	if err := os.MkdirAll(dropInDir, 0o755); err != nil {
		t.Fatal(err)
	}

	o.DryRun = true
	if err := Uninstall(o); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	for _, rel := range []string{"usr/local/bin/niflheimd", "etc/systemd/system/niflheimd.service", "etc/systemd/system/niflheimd.service.d"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("dry-run removed %s: %v", rel, err)
		}
	}
}

func TestInstall_FailsWhenTheRootIsNotADirectory(t *testing.T) {
	root := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(root, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	o, _ := options(t, root, &fakeSys{})
	if err := Install(o); err == nil {
		t.Fatal("want an error when nothing can be written")
	}
}
