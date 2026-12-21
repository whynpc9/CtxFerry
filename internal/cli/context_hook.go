package cli

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"time"
)

// hookOutput is text a harness parses, printed exactly as it is.
type hookOutput string

const (
	hookEventLimit = 1 << 20
	hookEventWait  = 2 * time.Second
)

// hookDirectory is the directory a session hook is about: the workspace the
// harness names, else fallback, the directory it started the hook in. Cursor
// runs user hooks in ~/.cursor, so the fallback alone would miss the Project.
func hookDirectory(format string, stdin io.Reader, fallback string) string {
	candidates := []string{}
	if format == "cursor" {
		candidates = append(candidates, os.Getenv("CURSOR_PROJECT_DIR"))
	}
	if !isDirectory(candidates...) {
		event := readHookEvent(stdin)
		candidates = append(append(candidates, event.CWD), event.WorkspaceRoots...)
	}
	for _, dir := range candidates {
		if isDirectory(dir) {
			return dir
		}
	}
	return fallback
}

func isDirectory(paths ...string) bool {
	for _, path := range paths {
		if info, err := os.Stat(path); filepath.IsAbs(path) && err == nil && info.IsDir() {
			return true
		}
	}
	return false
}

type hookEvent struct {
	CWD            string   `json:"cwd"`
	WorkspaceRoots []string `json:"workspace_roots"`
}

// readHookEvent reads the event a harness writes to a hook's stdin. It never
// waits for a person at a terminal, nor long for a pipe nobody closes.
func readHookEvent(stdin io.Reader) hookEvent {
	if f, ok := stdin.(*os.File); ok {
		if info, err := f.Stat(); err != nil || info.Mode()&os.ModeCharDevice != 0 {
			return hookEvent{}
		}
	}
	read := make(chan hookEvent, 1)
	go func() {
		var event hookEvent
		if json.NewDecoder(io.LimitReader(stdin, hookEventLimit)).Decode(&event) != nil {
			event = hookEvent{}
		}
		read <- event
	}()
	select {
	case event := <-read:
		return event
	case <-time.After(hookEventWait):
		return hookEvent{}
	}
}
