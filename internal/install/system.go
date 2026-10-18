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
	Chown(path, user string) error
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

func (realSystem) Chown(path, username string) error {
	u, err := user.Lookup(username)
	if err != nil {
		return err
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	return os.Chown(path, uid, gid)
}

func run(name string, args ...string) error {
	out, err := exec.Command(name, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s %v: %w: %s", name, args, err, out)
	}
	return nil
}
