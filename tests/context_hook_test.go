package tests

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/testcli"
)

// A session hook may start outside the workspace; the harness then names it
// in the event on stdin or in its environment.
func TestInjectForSessionHookFindsTheWorkspace(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", "--json").Success(t)
	h.Run(t, "context", "put", "rules", "--overlay", "--body", "PROJECT-RULE", "--json").Success(t)
	checkout, elsewhere := h.Dir, t.TempDir()
	run := func(stdin string, env []string, args ...string) string {
		t.Helper()
		cmd := h.Command(context.Background(), append([]string{"context", "inject"}, args...)...)
		cmd.Dir, cmd.Stdin = elsewhere, strings.NewReader(stdin)
		cmd.Env = append(cmd.Env, env...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return string(out)
	}
	event, _ := json.Marshal(map[string]any{"cwd": checkout})
	roots, _ := json.Marshal(map[string]any{"workspace_roots": []string{checkout}})
	for name, got := range map[string]string{
		"gemini event":  run(string(event), nil, "--format", "gemini-cli"),
		"copilot event": run(string(event), nil, "--format", "copilot-cli"),
		"cursor event":  run(string(roots), nil, "--format", "cursor"),
		"cursor env":    run("", []string{"CURSOR_PROJECT_DIR=" + checkout}, "--format", "cursor"),
	} {
		if !json.Valid([]byte(got)) || !strings.Contains(got, "PROJECT-RULE") {
			t.Errorf("%s: %q", name, got)
		}
	}
	if got := run("", nil, "--dir", checkout); !strings.Contains(got, "PROJECT-RULE") {
		t.Errorf("--dir: %q", got)
	}
	// Nothing applies here, and a useless event falls back to the directory.
	missing, _ := json.Marshal(map[string]any{"cwd": filepath.Join(elsewhere, "missing")})
	for _, stdin := range []string{"", "not json", string(missing)} {
		if got := run(stdin, nil, "--format", "cursor"); got != "{}\n" {
			t.Errorf("stdin %q: %q", stdin, got)
		}
	}
	failure(t, h.Run(t, "context", "inject", "--format", "cursor", "--json"), "usage")
	failure(t, h.Run(t, "context", "inject", "--format", "xml", "--json"), "usage")
}

// exec gives its child a neutral environment, which must still say that an
// agent is calling.
func TestExecDoesNotHideTheAgent(t *testing.T) {
	h := testcli.New(t, binary)
	h.Run(t, "init", "--json").Success(t)
	h.Run(t, "project", "bind", "--json").Success(t)
	grant := []string{"exec", "--", binary, "--data-dir", h.DataDir, "trust", "grant", "token", "--json"}
	if got := h.Run(t, grant...); strings.Contains(got.Stdout, "human-required") {
		t.Fatalf("a person was refused: %s", got.Stdout)
	}
	h.ExtraEnv = append(h.ExtraEnv, "PI_CODING_AGENT=true")
	if got := h.Run(t, grant...); !strings.Contains(got.Stdout+got.Stderr, "human-required") || !strings.Contains(got.Stdout+got.Stderr, "Pi") {
		t.Fatalf("an agent approved itself through exec: %s %s", got.Stdout, got.Stderr)
	}
}
