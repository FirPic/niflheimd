package main

import "slices"

var subcommands = []string{"run", "restore", "install", "uninstall", "update", "upgrade", "rollback", "version"}

// splitCommand picks the subcommand from args (program name excluded). Without
// a known first word it returns "run" and all of args.
func splitCommand(args []string) (string, []string) {
	if len(args) > 0 && slices.Contains(subcommands, args[0]) {
		return args[0], args[1:]
	}
	return "run", args
}
