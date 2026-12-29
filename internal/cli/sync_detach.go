package cli

import (
	"os"
	"os/exec"
)

// No parent context, terminal or pipes. os/exec connects all three nil
// streams to os.DevNull so a shell can observe EOF as soon as we exit.
func startDetachedSync(dir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "sync", "serve", "--until-idle", "--data-dir", dir)
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
