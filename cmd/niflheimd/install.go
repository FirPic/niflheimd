package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/FirPic/niflheimd/internal/install"
)

// runInstall implements `niflheimd install` and `niflheimd uninstall`.
func runInstall(args []string, uninstall bool, out io.Writer) int {
	name := "install"
	if uninstall {
		name = "uninstall"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", "/", "target filesystem root (use another directory to stage a package)")
	dryRun := fs.Bool("dry-run", false, "print what would be done without doing it")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	opts := install.Options{
		Root:       *root,
		Executable: exe,
		DryRun:     *dryRun,
		Out:        out,
		Sys:        install.RealSystem(),
		Geteuid:    os.Geteuid,
	}

	run := install.Install
	if uninstall {
		run = install.Uninstall
	}
	if err := run(opts); err != nil {
		fmt.Fprintln(os.Stderr, "niflheimd:", err)
		return 1
	}
	return 0
}
