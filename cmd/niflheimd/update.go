package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/FirPic/niflheimd/deploy"
	"github.com/FirPic/niflheimd/internal/update"
)

// settleTime is how long a restarted service gets to prove it stays up.
const settleTime = 5 * time.Second

// releases is what update and upgrade need from the release host.
type releases interface {
	Latest(ctx context.Context) (string, error)
	Fetch(ctx context.Context, tag, dir string) (string, error)
}

// run executes a program and returns its stdout; stderr goes to the user.
type runner func(name string, args ...string) (string, error)

func execRun(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	return string(out), err
}

// runUpdate implements `niflheimd update`: it only looks, like apt update.
func runUpdate(out io.Writer) int {
	if _, err := checkUpdate(context.Background(), update.New(), version, out); err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	return 0
}

// checkUpdate prints the state and returns the tag to upgrade to, or "".
func checkUpdate(ctx context.Context, r releases, current string, out io.Writer) (string, error) {
	tag, err := r.Latest(ctx)
	if err != nil {
		return "", err
	}
	newer, err := update.Newer(tag, current)
	if err != nil {
		return "", err
	}
	if !newer {
		fmt.Fprintf(out, "niflheimd %s is up to date\n", current)
		return "", nil
	}
	fmt.Fprintf(out, "niflheimd %s is available (installed: %s); run: sudo niflheimd upgrade\n", tag, current)
	return tag, nil
}

// runUpgrade implements `niflheimd upgrade`.
func runUpgrade(out io.Writer) int {
	if err := checkUpgradable(os.Geteuid(), os.Executable); err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	if err := upgrade(context.Background(), update.New(), version, deploy.BinaryPath, settleTime, execRun, out); err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	return 0
}

// checkUpgradable refuses what upgrade would get wrong: not being root, and
// replacing a binary it does not own (a package manager's, a build in $HOME).
func checkUpgradable(euid int, executable func() (string, error)) error {
	if euid != 0 {
		return errors.New("upgrading requires root; re-run with sudo")
	}
	exe, err := executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	if exe != deploy.BinaryPath {
		return fmt.Errorf("%s is not the installed binary (%s): upgrade it with its package manager", exe, deploy.BinaryPath)
	}
	return nil
}

// upgrade installs the latest release. The download is verified before it is
// run; its own `install` then puts it, its unit and rules in place (keeping
// the configuration) and the running service is restarted onto it.
func upgrade(ctx context.Context, r releases, current, binary string, settle time.Duration, run runner, out io.Writer) error {
	tag, err := checkUpdate(ctx, r, current, io.Discard)
	if err != nil || tag == "" {
		if err == nil {
			fmt.Fprintf(out, "niflheimd %s is up to date\n", current)
		}
		return err
	}
	dir, err := os.MkdirTemp("", "niflheimd-upgrade-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	fmt.Fprintf(out, "=> download and verify %s\n", tag)
	path, err := r.Fetch(ctx, tag, dir)
	if err != nil {
		return err
	}
	// A validly signed older release served under a newer tag would be a downgrade.
	if got, err := run(path, "version"); err != nil || strings.TrimSpace(got) != tag {
		return fmt.Errorf("downloaded binary reports version %q, expected %s", strings.TrimSpace(got), tag)
	}
	wasActive := isActive(run)
	// install replaces the binary through a rename, so this link keeps the old one.
	prev := binary + ".prev"
	_ = os.Remove(prev)
	if err := os.Link(binary, prev); err != nil {
		return fmt.Errorf("keep the current binary for rollback: %w", err)
	}

	fail := func(err error) error {
		fmt.Fprintf(out, "=> %v: rolling back to %s\n", err, current)
		if rbErr := restore(run, prev, out); rbErr != nil {
			return fmt.Errorf("%w; rollback failed too: %v (previous binary kept at %s)", err, rbErr, prev)
		}
		return fmt.Errorf("%w; rolled back to %s", err, current)
	}
	installed, err := run(path, "install")
	fmt.Fprint(out, installed)
	if err != nil {
		return fail(fmt.Errorf("install %s: %w", tag, err))
	}
	fmt.Fprintf(out, "=> systemctl try-restart %s\n", deploy.UnitName)
	if _, err := run("systemctl", "try-restart", deploy.UnitName); err != nil {
		return fail(fmt.Errorf("restart: %w", err))
	}
	// A unit that was running must still be, a few seconds in.
	if wasActive {
		time.Sleep(settle)
		if !isActive(run) {
			return fail(errors.New("service is not running after the upgrade"))
		}
	}
	fmt.Fprintf(out, "Upgraded to %s (previous binary kept: niflheimd rollback).\n", tag)
	return nil
}

func isActive(run runner) bool {
	_, err := run("systemctl", "is-active", "--quiet", deploy.UnitName)
	return err == nil
}

// restore reinstalls the binary kept by upgrade, with its own unit and rules,
// and restarts the service onto it.
func restore(run runner, prev string, out io.Writer) error {
	installed, err := run(prev, "install")
	fmt.Fprint(out, installed)
	if err != nil {
		return err
	}
	_, err = run("systemctl", "try-restart", deploy.UnitName)
	return err
}

// runRollback implements `niflheimd rollback`: back to the binary the last
// upgrade replaced.
func runRollback(out io.Writer) int {
	prev := deploy.BinaryPath + ".prev"
	err := checkUpgradable(os.Geteuid(), os.Executable)
	if err == nil {
		_, err = os.Stat(prev)
	}
	if err == nil {
		err = restore(execRun, prev, out)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	fmt.Fprintln(out, "Rolled back.")
	return 0
}
