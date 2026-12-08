package tests

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

const fixtureName = "child-fixture"

func TestAutoExecRulesAreReviewedByTrust(t *testing.T) {
	w := newExecWorld(t)
	w.enableTrust(t, "--variant", "dev")
	// Trust is checked when secrets are delivered.
	args := []string{"exec", "--variant", "dev", "--json", "--", w.program, "credentials", "DATABASE_URL"}
	execReport(t, w.run(t, args...))

	added := w.run(t, "env", "auto", "add", fixtureName, "credentials", "--json").Success(t)
	if string(added.Data["rule"]) != `"child-fixture credentials"` || string(added.Data["changed"]) != "true" {
		t.Fatalf("add: %+v", added.Data)
	}
	if again := w.run(t, "env", "auto", "add", fixtureName, "credentials", "--json").Success(t); string(again.Data["changed"]) != "false" {
		t.Fatalf("adding twice changed the rules: %+v", again.Data)
	}
	if project := string(envList(t, w.h)["project"]); !strings.Contains(project, `"autoExec":["child-fixture credentials"]`) {
		t.Fatalf("env list: %s", project)
	}
	// A rule is part of the reviewed definition.
	details := execFailure(t, w.run(t, args...), "execution-definition-changed")
	if !strings.Contains(fmtJSON(details["changedFields"]), "autoExec.child-fixture credentials") {
		t.Fatalf("changed fields: %+v", details)
	}
	w.enableTrust(t, "--variant", "dev")
	execReport(t, w.run(t, args...))

	w.run(t, "env", "auto", "remove", fixtureName, "credentials", "--json").Success(t)
	execFailure(t, w.run(t, args...), "execution-definition-changed")
	failure(t, w.run(t, "env", "auto", "remove", fixtureName, "credentials", "--json"), "auto-exec-not-found")

	for _, rule := range [][]string{{"tools/child-fixture"}, {"ctxferry", "exec"}, {"dotnet test"}, {"a", "b", "c", "d", "e", "f", "g", "h", "i"}} {
		failure(t, w.run(t, append(append([]string{"env", "auto", "add"}, rule...), "--json")...), "invalid-auto-exec")
	}
	failure(t, w.run(t, "env", "auto", "add", "--json"), "usage")
}

// shimWorld runs the shim in process, so the fake provider and confirmation
// apply, with PATH holding only the shim directory, the real program and Git.
type shimWorld struct {
	*execWorld
	tools string
}

func newShimWorld(t *testing.T) *shimWorld {
	t.Helper()
	w := &shimWorld{execWorld: newExecWorld(t)}
	w.tools = filepath.Join(w.h.Dir, "tools")
	gitPath, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CTXFERRY_DATA_DIR", w.h.DataDir)
	t.Setenv("PATH", strings.Join([]string{filepath.Join(w.h.DataDir, "shims"), w.tools, filepath.Dir(gitPath)}, string(os.PathListSeparator)))
	t.Setenv("CTXFERRY_EXEC", "")
	os.Unsetenv("CTXFERRY_EXEC")
	return w
}

func (w *shimWorld) shim(t *testing.T, dir string, args ...string) testcli.Result {
	t.Helper()
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	code := cli.RunShim(t.Context(), fixtureName, args, nil, &stdout, &stderr, w.services)
	r := testcli.Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}
	for _, value := range []string{dbPassword, apiKey, providertest.SyntheticSession} {
		if strings.Contains(r.Stdout+r.Stderr, value) {
			t.Fatalf("a secret escaped from shim %v", args)
		}
	}
	return r
}

func (w *shimWorld) report(t *testing.T, args ...string) childReport {
	t.Helper()
	r := w.shim(t, w.h.Dir, append([]string{"credentials"}, args...)...)
	var report childReport
	if r.ExitCode != 0 || json.Unmarshal([]byte(r.Stdout), &report) != nil {
		t.Fatalf("shim did not report: %+v", r)
	}
	return report
}

func TestShimDeliversOnlyMatchingInvocations(t *testing.T) {
	w := newShimWorld(t)
	t.Setenv("DOTNET_ROOT", "/opt/dotnet")
	probe := []string{"LOG_LEVEL", "DOTNET_ROOT", "CTXFERRY_EXEC", "DATABASE_URL"}

	// Without a rule the program runs unchanged, with the caller's env.
	if got := w.report(t, probe...); got.Digests["LOG_LEVEL"] != "" || got.Digests["DOTNET_ROOT"] != sha("/opt/dotnet") || got.Digests["CTXFERRY_EXEC"] != "" {
		t.Fatalf("passthrough: %+v", got)
	}

	w.run(t, "env", "auto", "add", fixtureName, "credentials", "--json").Success(t)
	w.run(t, "env", "set", "--variant", "dev", "--branch", "feature/*", "--json").Success(t)

	// Credential variables of the caller never reach a delivering shim's child;
	// the rest of its environment does.
	for _, name := range []string{"GH_TOKEN", "BW_SESSION", "INFISICAL_TOKEN", "CTXFERRY_INFISICAL_ACCESS_TOKEN", "GIT_CONFIG_COUNT"} {
		t.Setenv(name, "synthetic")
	}
	got := w.report(t, probe...)
	if got.Digests["LOG_LEVEL"] != sha("debug") || got.Digests["DOTNET_ROOT"] != sha("/opt/dotnet") ||
		got.Digests["CTXFERRY_EXEC"] != sha("1") || got.Digests["DATABASE_URL"] != "" {
		t.Fatalf("base delivery: %+v", got)
	}
	for _, name := range []string{"GH_TOKEN", "BW_SESSION", "INFISICAL_TOKEN", "CTXFERRY_INFISICAL_ACCESS_TOKEN", "GIT_CONFIG_COUNT"} {
		os.Unsetenv(name)
	}

	// The branch selects the variant on every run.
	git(t, w.h, "checkout", "-b", "feature/paging")
	// A match that cannot deliver never falls back to running without the env.
	if r := w.shim(t, w.h.Dir, "credentials"); r.ExitCode != 1 || !strings.HasPrefix(r.Stderr, "ctxferry: trust-required:") {
		t.Fatalf("untrusted match: %+v", r)
	}
	w.enableTrust(t, "--variant", "dev")
	want := "postgres://app:" + dbPassword + "@db.internal:5432/app"
	if got := w.report(t, probe...); got.Digests["DATABASE_URL"] != sha(want) {
		t.Fatalf("variant delivery: %+v", got)
	}

	// An invocation no rule matches runs bare, even in the Project.
	leak := w.shim(t, w.h.Dir, "leak", "DATABASE_URL")
	if leak.ExitCode != 5 || strings.Contains(leak.Stdout, "[REDACTED]") {
		t.Fatalf("unmatched invocation: %+v", leak)
	}
	// A matching one is redacted before the caller reads it.
	w.run(t, "env", "auto", "add", fixtureName, "leak", "--json").Success(t)
	w.enableTrust(t, "--variant", "dev")
	leak = w.shim(t, w.h.Dir, "leak", "DATABASE_URL")
	if leak.ExitCode != 5 || !strings.Contains(leak.Stdout, "[REDACTED]") || !strings.Contains(leak.Stderr, "diagnostic [REDACTED]") {
		t.Fatalf("redaction: %+v", leak)
	}

	// Inside an exec, the shim passes through.
	t.Setenv("CTXFERRY_EXEC", "1")
	if got := w.report(t, probe...); got.Digests["DATABASE_URL"] != "" || got.Digests["LOG_LEVEL"] != "" {
		t.Fatalf("nested shim delivered: %+v", got)
	}
	os.Unsetenv("CTXFERRY_EXEC")

	// Outside any Project it passes through.
	outside := w.shim(t, t.TempDir(), "credentials", "LOG_LEVEL")
	if outside.ExitCode != 0 || strings.Contains(outside.Stdout, sha("debug")) {
		t.Fatalf("outside a Project: %+v", outside)
	}

	// confirm-each-run needs approval for each run, as with exec.
	git(t, w.h, "checkout", "-")
	w.run(t, "secret", "bind", "api", "--from", "fake://team/apps#API_KEY", "--confirm-each-run", "--json").Success(t)
	w.run(t, "env", "set", "API_KEY", "{{secret.api}}", "--json").Success(t)
	w.enableTrust(t)
	r := w.shim(t, w.h.Dir, "credentials", "API_KEY")
	if r.ExitCode != 1 || !strings.Contains(r.Stderr, "ctxferry: approval-required:") || !strings.Contains(r.Stderr, "ctxferry trust grant ") {
		t.Fatalf("confirm-each-run: %+v", r)
	}

	// No real program means a clear failure, never the shim itself.
	t.Setenv("PATH", filepath.Join(w.h.DataDir, "shims"))
	if r := w.shim(t, w.h.Dir, "credentials"); r.ExitCode != 127 || !strings.Contains(r.Stderr, "program-not-found") {
		t.Fatalf("missing program: %+v", r)
	}
}

// The installed binary dispatches on its name: enable creates shims, PATH
// routes the program through them, and context inject tells agents.
func TestShimLifecycle(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shims are copies on Windows; the lifecycle runs on Unix")
	}
	h := gitHarness(t)
	program := installChild(t, h.Dir, childFixture(t))
	bind(t, h, "--slug", "core")
	h.Run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	h.Run(t, "env", "auto", "add", fixtureName, "credentials", "--json").Success(t)

	shims := filepath.Join(h.DataDir, "shims")
	profile := filepath.Join(h.Home, ".zshrc")
	planned := h.Run(t, "shim", "enable", "--profile", profile, "--dry-run", "--json").Success(t)
	if string(planned.Data["enabled"]) != "false" || !strings.Contains(string(planned.Data["profile"]), `"insert"`) {
		t.Fatalf("dry run: %+v", planned.Data)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatal("dry run wrote the profile")
	}
	enabled := h.Run(t, "shim", "enable", "--profile", profile, "--json").Success(t)
	if string(enabled.Data["enabled"]) != "true" || !strings.Contains(string(enabled.Data["shims"]), `"installed":true`) {
		t.Fatalf("enable: %+v", enabled.Data)
	}
	raw, err := os.ReadFile(profile)
	if err != nil || !strings.Contains(string(raw), "# ctxferry:shims:begin\nexport PATH='"+shims+`'":$PATH"`) {
		t.Fatalf("profile: %q %v", raw, err)
	}

	path := strings.Join([]string{shims, filepath.Join(h.Dir, filepath.Dir(program)), h.GitPath, filepath.Dir(binary)}, string(os.PathListSeparator))
	h.ExtraEnv = []string{"PATH=" + path, "CTXFERRY_DATA_DIR=" + h.DataDir}
	run := func(args ...string) (string, int) {
		t.Helper()
		cmd := exec.Command(filepath.Join(shims, fixtureName), args...)
		cmd.Dir, cmd.Env = h.Dir, []string{"HOME=" + h.Home, "PATH=" + path, "CTXFERRY_DATA_DIR=" + h.DataDir}
		out, err := cmd.Output()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			t.Fatal(err)
		}
		return string(out), cmd.ProcessState.ExitCode()
	}
	// PATH lookup finds the shim, and the rule delivers the env.
	if found, err := lookPathIn(fixtureName, path); err != nil || filepath.Dir(found) != shims {
		t.Fatalf("PATH resolves %s to %s (%v)", fixtureName, found, err)
	}
	out, code := run("credentials", "LOG_LEVEL")
	if code != 0 || !strings.Contains(out, sha("debug")) {
		t.Fatalf("delivering shim: %d %s", code, out)
	}
	// A shim reads the catalog of the data root it is installed in, without
	// CTXFERRY_DATA_DIR: started by path, and by bare name as a shell does.
	for _, arg0 := range []string{filepath.Join(shims, fixtureName), fixtureName} {
		cmd := &exec.Cmd{Path: filepath.Join(shims, fixtureName), Args: []string{arg0, "credentials", "LOG_LEVEL"},
			Dir: h.Dir, Env: []string{"HOME=" + h.Home, "PATH=" + path}}
		if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), sha("debug")) {
			t.Fatalf("shim started as %s without CTXFERRY_DATA_DIR: %q %v", arg0, out, err)
		}
	}
	// Another data root's shim for the same program, a copy as on Windows,
	// is never taken for the real program: that would loop between shims.
	other := filepath.Join(t.TempDir(), "other-root")
	if err := os.MkdirAll(filepath.Join(other, "workspaces", "default"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "workspaces", "default", "catalog.sqlite"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	exe, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(other, "shims"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "shims", fixtureName), exe, 0o700); err != nil {
		t.Fatal(err)
	}
	twoRoots := strings.Join([]string{shims, filepath.Join(other, "shims"), path}, string(os.PathListSeparator))
	cmd := exec.Command(filepath.Join(shims, fixtureName), "credentials", "LOG_LEVEL")
	cmd.Dir, cmd.Env = h.Dir, []string{"HOME=" + h.Home, "PATH=" + twoRoots}
	if out, err := cmd.Output(); err != nil || !strings.Contains(string(out), sha("debug")) {
		t.Fatalf("shim with another root's shim on PATH: %q %v", out, err)
	}
	// An unmatched invocation is the real program, in place of the shim.
	if _, code := run("marker"); code != 0 {
		t.Fatalf("passthrough exit %d", code)
	}
	if _, err := os.Stat(filepath.Join(h.Dir, "task-ran")); err != nil {
		t.Fatal("passthrough did not run the program", err)
	}
	status := h.Run(t, "shim", "status", "--json").Success(t)
	if string(status.Data["onPath"]) != "true" || !strings.Contains(string(status.Data["shims"]), `"routed":true`) {
		t.Fatalf("status: %+v", status.Data)
	}
	if out := inject(t, h); !strings.Contains(out, "automatically through CtxFerry shims") || !strings.Contains(out, "`child-fixture credentials`") {
		t.Fatalf("context inject: %s", out)
	}

	// Shims follow subscriptions: only subscribed Projects' rules have one.
	h.Run(t, "project", "unsubscribe", "core", "--json").Success(t)
	if _, err := os.Lstat(filepath.Join(shims, fixtureName)); !os.IsNotExist(err) {
		t.Fatal("unsubscribing kept the shim", err)
	}
	h.Run(t, "project", "subscribe", "core", "--json").Success(t)
	if _, err := os.Lstat(filepath.Join(shims, fixtureName)); err != nil {
		t.Fatal("subscribing did not restore the shim", err)
	}

	// CtxFerry's own Git passes through a git shim: resolving the checkout
	// must not re-enter discovery through it.
	h.Run(t, "env", "auto", "add", "git", "status", "--json").Success(t)
	if found, err := lookPathIn("git", path); err != nil || filepath.Dir(found) != shims {
		t.Fatalf("PATH resolves git to %s (%v)", found, err)
	}
	h.Run(t, "project", "inspect", "--json").Success(t)
	gitShim := exec.Command(filepath.Join(shims, "git"), "rev-parse", "--is-inside-work-tree")
	gitShim.Dir, gitShim.Env = h.Dir, []string{"HOME=" + h.Home, "PATH=" + path, "CTXFERRY_DATA_DIR=" + h.DataDir}
	if out, err := gitShim.Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		t.Fatalf("git through its shim: %q %v", out, err)
	}
	h.Run(t, "env", "auto", "remove", "git", "status", "--json").Success(t)

	// Removing the last rule for a program removes its shim.
	h.Run(t, "env", "auto", "remove", fixtureName, "credentials", "--json").Success(t)
	if _, err := os.Lstat(filepath.Join(shims, fixtureName)); !os.IsNotExist(err) {
		t.Fatal("stale shim kept", err)
	}
	if out := inject(t, h); strings.Contains(out, "CtxFerry shims") {
		t.Fatalf("context inject still lists shims: %s", out)
	}
	h.Run(t, "shim", "disable", "--profile", profile, "--json").Success(t)
	if _, err := os.Stat(shims); !os.IsNotExist(err) {
		t.Fatal("disable kept the shim directory")
	}
	if raw, _ := os.ReadFile(profile); strings.Contains(string(raw), "ctxferry") {
		t.Fatalf("disable kept the profile block: %q", raw)
	}
}

func lookPathIn(name, path string) (string, error) {
	for _, dir := range filepath.SplitList(path) {
		if found, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return found, nil
		}
	}
	return "", os.ErrNotExist
}
