//go:build !unix

package main

// replaceProcess is unavailable: the shim runs the program as a child.
var replaceProcess func(program string, argv, env []string) error
