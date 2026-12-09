package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsDirectoryHandoff(t *testing.T) {
	checkout := filepath.Join(t.TempDir(), "Team's [checkout]")
	if err := os.Mkdir(checkout, 0700); err != nil {
		t.Fatal(err)
	}
	run := func(dir, command string) ([]byte, error) {
		return exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive",
			"-Command", cdCommand(dir, command)).Output()
	}
	out, err := run(checkout, "(Get-Location).Path")
	if err != nil || !strings.EqualFold(strings.TrimSpace(string(out)), checkout) {
		t.Fatalf("handoff ran in %q, want %q: %v", out, checkout, err)
	}
	out, err = run(filepath.Join(checkout, "missing"), "Write-Output 'unexpected'")
	if _, exited := err.(*exec.ExitError); err != nil && !exited {
		t.Fatal(err)
	}
	if len(out) > 0 {
		t.Fatalf("the command ran without changing directory: %q", out)
	}
}
