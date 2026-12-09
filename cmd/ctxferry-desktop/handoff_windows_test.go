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
	const marker = "PowerShell handoff fixture"
	if err := os.WriteFile(filepath.Join(checkout, "marker.txt"), []byte(marker), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(dir, command string) ([]byte, error) {
		return exec.CommandContext(t.Context(), "powershell.exe", "-NoProfile", "-NonInteractive",
			"-Command", cdCommand(dir, command)).Output()
	}
	out, err := run(checkout, "Get-Content -LiteralPath 'marker.txt'")
	if err != nil || strings.TrimSpace(string(out)) != marker {
		t.Fatalf("handoff did not read the checkout marker: got %q, err %v", out, err)
	}
	out, err = run(filepath.Join(checkout, "missing"), "Write-Output 'unexpected'")
	if _, exited := err.(*exec.ExitError); err != nil && !exited {
		t.Fatal(err)
	}
	if len(out) > 0 {
		t.Fatalf("the command ran without changing directory: %q", out)
	}
}
