//go:build unix

package main

import "syscall"

// replaceProcess runs a shim's real program in place of this process, so it
// keeps the terminal, signals and exit status exactly.
func replaceProcess(program string, argv, env []string) error {
	return syscall.Exec(program, argv, env)
}
