package install

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"strconv"
)

// System is what the installer needs from the operating system.
type System interface {
	// EnsureUser creates the system group and user name if they are missing.
	EnsureUser(name string) error
	Run(name string, args ...string) error
	// ChownRoot sets root:group on path itself, never on a link target.
	ChownRoot(path, group string) error
}

type realSystem struct{}

// RealSystem returns the System backed by the host's tools.
func RealSystem() System { return realSystem{} }

func (realSystem) EnsureUser(name string) error {
	if _, err := user.LookupGroup(name); err != nil {
		if err := run("groupadd", "--system", name); err != nil {
			return err
		}
	}
	if _, err := user.Lookup(name); err != nil {
		return run("useradd", "--system", "--gid", name, "--no-create-home", "--shell", "/usr/sbin/nologin", name)
	}
	return nil
}

func (realSystem) Run(name string, args ...string) error { return run(name, args...) }

func (realSystem) ChownRoot(path, group string) error {
	g, err := user.LookupGroup(group)
	if err != nil {
		return err
	}
	gid, err := strconv.Atoi(g.Gid)
	if err != nil {
		return err
	}
	return os.Lchown(path, 0, gid)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, out)
	}
	return nil
}
