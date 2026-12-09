//go:build !windows

package main

import "path/filepath"

// documentsDir is the Documents folder; only Windows profiles use it.
func documentsDir(home string) string { return filepath.Join(home, "Documents") }
