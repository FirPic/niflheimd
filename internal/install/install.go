// Package install puts niflheimd on a system and removes it again.
package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/FirPic/niflheimd/deploy"
)

const (
	serviceUser = "niflheim"
	unitName    = "niflheimd.service"
)

// Options controls an install or uninstall run.
type Options struct {
	// Root is the target filesystem root; "/" installs for real.
	Root       string
	Executable string
	DryRun     bool
	Out        io.Writer
	Sys        System
	Geteuid    func() int
}

type paths struct{ binary, unit, rule, modules, configDir, config string }

func (o Options) paths() paths {
	at := func(rel string) string { return filepath.Join(o.Root, rel) }
	return paths{
		binary:    at("usr/local/bin/niflheimd"),
		unit:      at("etc/systemd/system/" + unitName),
		rule:      at("etc/udev/rules.d/99-niflheim-ipmi.rules"),
		modules:   at("etc/modules-load.d/niflheimd.conf"),
		configDir: at("etc/niflheimd"),
		config:    at("etc/niflheimd/config.yaml"),
	}
}

// live reports whether the run targets the real system: only then do users,
// ownership, udev and systemd come into play.
func (o Options) live() bool { return filepath.Clean(o.Root) == "/" }

func (o Options) say(format string, args ...any) {
	fmt.Fprintf(o.Out, format+"\n", args...)
}

// do announces an action and runs it, unless this is a dry run.
func (o Options) do(desc string, fn func() error) error {
	o.say("=> %s", desc)
	if o.DryRun {
		return nil
	}
	return fn()
}

// Install writes the binary, unit, udev rule and a default configuration.
func Install(o Options) error {
	if o.live() && o.Geteuid() != 0 {
		return errors.New("installing to / requires root; re-run with sudo")
	}
	p := o.paths()

	steps := []func() error{
		func() error { return o.ensureUser() },
		func() error { return o.writeFile(p.modules, deploy.Modules, 0o644) },
		func() error { return o.loadModules() },
		func() error { return o.writeFile(p.rule, deploy.UdevRule, 0o644) },
		func() error { return o.systemRun("udevadm", "control", "--reload-rules") },
		func() error { return o.systemRun("udevadm", "trigger") },
		func() error { return o.installBinary(p.binary) },
		func() error { return o.installConfig(p) },
		func() error { return o.writeFile(p.unit, deploy.Service, 0o644) },
		func() error { return o.systemRun("systemctl", "daemon-reload") },
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}

	if o.DryRun {
		o.say("\nDry run: nothing was changed.")
		return nil
	}
	o.say("\nInstalled. Next steps:")
	o.say("  1. Review %s", p.config)
	o.say("  2. systemctl enable --now %s", unitName)
	o.say("  3. journalctl -fu %s", unitName)
	return nil
}

// Uninstall removes what Install added, except the configuration and the user.
func Uninstall(o Options) error {
	if o.live() && o.Geteuid() != 0 {
		return errors.New("uninstalling from / requires root; re-run with sudo")
	}
	p := o.paths()

	if o.live() {
		_ = o.systemRun("systemctl", "disable", "--now", unitName)
	}
	for _, path := range []string{p.unit, p.rule, p.modules, p.binary} {
		if err := o.remove(path); err != nil {
			return err
		}
	}
	for _, cmd := range [][]string{{"systemctl", "daemon-reload"}, {"udevadm", "control", "--reload-rules"}} {
		if err := o.systemRun(cmd[0], cmd[1:]...); err != nil {
			return err
		}
	}

	o.say("\nKept %s and the %q user.", p.configDir, serviceUser)
	return nil
}

func (o Options) ensureUser() error {
	if !o.live() {
		return nil
	}
	return o.do("ensure system user "+serviceUser, func() error { return o.Sys.EnsureUser(serviceUser) })
}

func (o Options) systemRun(name string, args ...string) error {
	if !o.live() {
		return nil
	}
	desc := name
	for _, a := range args {
		desc += " " + a
	}
	return o.do(desc, func() error { return o.Sys.Run(name, args...) })
}

func (o Options) writeFile(path string, data []byte, perm os.FileMode) error {
	return o.do(fmt.Sprintf("write %s (%04o)", path, perm), func() error {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		return writeAtomic(path, data, perm)
	})
}

// writeAtomic replaces path through a rename, so a running binary is never
// truncated in place.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	tmp := path + ".new"
	if err := os.WriteFile(tmp, data, perm); err != nil {
		return err
	}
	if err := os.Chmod(tmp, perm); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (o Options) installBinary(dest string) error {
	if sameFile(o.Executable, dest) {
		o.say("=> %s is already in place", dest)
		return nil
	}
	return o.do(fmt.Sprintf("copy %s to %s (0755)", o.Executable, dest), func() error {
		data, err := os.ReadFile(o.Executable)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		return writeAtomic(dest, data, 0o755)
	})
}

func sameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

// installConfig writes the default configuration unless one exists. The
// directory is taken over first, so nothing is written where another user can
// plant a link.
func (o Options) installConfig(p paths) error {
	err := o.do(fmt.Sprintf("create %s (0750)", p.configDir), func() error {
		if err := os.MkdirAll(p.configDir, 0o750); err != nil {
			return err
		}
		return os.Chmod(p.configDir, 0o750)
	})
	if err != nil {
		return err
	}
	if err := o.protect(p.configDir); err != nil {
		return err
	}

	if _, statErr := os.Lstat(p.config); statErr == nil {
		o.say("=> %s exists, keeping it", p.config)
	} else if err := o.writeFile(p.config, deploy.ExampleConfig, 0o640); err != nil {
		return err
	}
	return o.protect(p.config)
}

// protect gives path to root, readable by the service group.
func (o Options) protect(path string) error {
	if !o.live() {
		return nil
	}
	return o.do("chown root:"+serviceUser+" "+path, func() error { return o.Sys.ChownRoot(path, serviceUser) })
}

func (o Options) remove(path string) error {
	return o.do("remove "+path, func() error {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	})
}

// loadModules loads the modules now. A failure is only reported: a module may
// be missing from a kernel the daemon can still partly run on, and the daemon
// refuses to start if something it needs is absent.
func (o Options) loadModules() error {
	for _, module := range moduleNames(deploy.Modules) {
		if err := o.systemRun("modprobe", module); err != nil {
			o.say("warning: %v", err)
		}
	}
	return nil
}

// moduleNames reads the modules-load.d format: one name per line, # comments.
func moduleNames(conf []byte) []string {
	var names []string
	for _, line := range strings.Split(string(conf), "\n") {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			names = append(names, line)
		}
	}
	return names
}
