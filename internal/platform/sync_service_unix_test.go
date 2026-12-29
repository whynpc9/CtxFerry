//go:build !windows

package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUninstallSyncServiceTargetsOnlySelectedJob(t *testing.T) {
	for _, tc := range []struct{ manager, commands string }{
		{"systemd", "--user disable --now fixture\n--user daemon-reload\n"},
		{"launchd", "print gui/test/fixture\nbootout gui/test/fixture\n"},
		{"task-scheduler", "/End /TN fixture\n/Query /TN fixture\n/Delete /TN fixture /F\n"},
	} {
		t.Run(tc.manager, func(t *testing.T) {
			dir := t.TempDir()
			s := userSyncService{manager: tc.manager, id: "fixture", target: "gui/test", path: filepath.Join(dir, "job"), tool: filepath.Join(dir, "manager")}
			log := filepath.Join(dir, "log")
			t.Setenv("TEST_LOG", log)
			if err := os.WriteFile(s.tool, []byte("#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$TEST_LOG\"\n"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(s.path, nil, 0600); err != nil {
				t.Fatal(err)
			}
			if err := s.uninstall(t.Context(), SyncService{Installed: true, Running: true}); err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(log); err != nil || string(got) != tc.commands {
				t.Fatalf("commands %q, %v", got, err)
			}
			if _, err := os.Stat(s.path); os.IsNotExist(err) != (tc.manager != "task-scheduler") {
				t.Fatal("unexpected job file state", err)
			}
		})
	}
}
