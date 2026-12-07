package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/providertest"
	"github.com/whynpc9/CtxFerry/internal/store"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

const (
	dbPassword = "ctxferry-synthetic-db-password"
	apiKey     = "ctxferry-synthetic-api-key"
)

// childFixture builds the program exec runs in these tests.
func childFixture(t *testing.T) string {
	t.Helper()
	name := "child-fixture"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(t.TempDir(), name)
	if out, err := exec.Command("go", "build", "-o", path, "./testdata/task").CombinedOutput(); err != nil {
		t.Fatalf("build child fixture: %v\n%s", err, out)
	}
	return path
}

func installChild(t *testing.T, dir, fixture string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "tools"), 0700); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tools", filepath.Base(fixture)), raw, 0700); err != nil {
		t.Fatal(err)
	}
	return "tools/" + filepath.Base(fixture)
}

type execEvent struct {
	Type, Data, Encoding, Origin, Project, Profile string
	ExitCode                                       *int
	Truncated                                      *bool
	Error                                          *struct {
		Code, Origin, Message string
		Details               map[string]any
	}
}

func execEvents(t *testing.T, r testcli.Result) []execEvent {
	t.Helper()
	if len(r.Stdout) > 64*1024 || !strings.HasSuffix(r.Stdout, "\n") {
		t.Fatalf("invalid JSONL transport: exit %d, stdout %q, stderr %q", r.ExitCode, r.Stdout, r.Stderr)
	}
	var events []execEvent
	for _, line := range strings.Split(strings.TrimSuffix(r.Stdout, "\n"), "\n") {
		var event execEvent
		if len(line)+1 > 8*1024 || json.Unmarshal([]byte(line), &event) != nil {
			t.Fatalf("invalid or oversized JSONL event: %q", line)
		}
		if event.Encoding == "base64" {
			raw, err := base64.StdEncoding.DecodeString(event.Data)
			if err != nil {
				t.Fatal(err)
			}
			event.Data = string(raw)
		}
		events = append(events, event)
	}
	if last := events[len(events)-1]; last.Type != "result" || last.Truncated == nil {
		t.Fatalf("stream does not end in a result: %+v", events)
	}
	return events
}

func execStdout(events []execEvent) string {
	var out strings.Builder
	for _, e := range events {
		if e.Type == "stdout" {
			out.WriteString(e.Data)
		}
	}
	return out.String()
}

// execFailure asserts a control-plane failure and returns its details.
func execFailure(t *testing.T, r testcli.Result, code string) map[string]any {
	t.Helper()
	events := execEvents(t, r)
	last := events[len(events)-1]
	if r.ExitCode == 0 || last.Origin != "control-plane" || last.Error == nil || last.Error.Code != code {
		t.Fatalf("expected %s: %+v", code, r)
	}
	return last.Error.Details
}

type childReport struct {
	Names   []string
	Digests map[string]string
}

func execReport(t *testing.T, r testcli.Result) childReport {
	t.Helper()
	events := execEvents(t, r)
	last := events[len(events)-1]
	var report childReport
	if r.ExitCode != 0 || last.Origin != "child" || last.ExitCode == nil || *last.ExitCode != 0 ||
		json.Unmarshal([]byte(execStdout(events)), &report) != nil {
		t.Fatalf("child did not report: %+v", r)
	}
	return report
}

func sha(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

// execWorld is one device with a fake provider, run in process so tests can
// supply the provider and the interactive confirmation.
type execWorld struct {
	h        *testcli.Harness
	services cli.Services
	program  string
	fake     *providertest.Fake
}

func (w *execWorld) run(t *testing.T, args ...string) testcli.Result {
	t.Helper()
	return w.runIn(t, w.h.Dir, args...)
}

func (w *execWorld) runIn(t *testing.T, dir string, args ...string) testcli.Result {
	t.Helper()
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	code := cli.RunWithServices(t.Context(), append([]string{"--data-dir", w.h.DataDir}, args...), &stdout, &stderr, w.services)
	r := testcli.Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}
	for _, value := range []string{dbPassword, apiKey, providertest.SyntheticSession} {
		if strings.Contains(r.Stdout+r.Stderr, value) {
			t.Fatalf("a secret escaped into output of %v", args)
		}
	}
	return r
}

func newExecWorld(t *testing.T) *execWorld {
	t.Helper()
	h := gitHarness(t)
	p := provider.Profile{Provider: "fake", Name: "team", Method: "machine"}
	at := func(key string) providertest.Reference {
		return providertest.Reference{Profile: p, Locator: provider.Locator{ProjectID: "backend", Environment: "sandbox", Path: "/apps", Key: key}}
	}
	fake := &providertest.Fake{
		Entries: map[providertest.Reference]string{at("DB_PASSWORD"): dbPassword, at("API_KEY"): apiKey},
		Methods: []provider.MethodCapabilities{{Method: "machine", MachineAuth: true}},
	}
	w := &execWorld{h: h, fake: fake, services: cli.Services{Providers: provider.Services{
		Adapters: map[string]provider.Adapter{"fake": fake}, Credentials: &providertest.MemoryStore{}}}}
	w.program = installChild(t, h.Dir, childFixture(t))
	bind(t, h, "--slug", "app")
	for _, args := range [][]string{
		{"provider", "add", "team", "--provider", "fake", "--method", "machine", "--backend-project", "backend", "--environment", "sandbox"},
		{"provider", "login", "team"},
		{"resource", "add", "db", "--endpoint", "tcp://db.internal:5432", "--attr", "database=app", "--purpose", "Integration database"},
		{"secret", "bind", "password", "--from", "fake://team/apps#DB_PASSWORD", "--resource", "db"},
		{"secret", "bind", "api", "--from", "fake://team/apps#API_KEY"},
		{"profile", "create", "dev"},
		{"profile", "env", "set", "DATABASE_URL", "postgres://app:{{secret.db:password}}@{{res.db.endpoint}}/{{res.db.attr.database}}", "--profile", "dev"},
		{"config", "set", "env.LOG_LEVEL", "debug"},
	} {
		w.run(t, append(args, "--json")...).Success(t)
	}
	return w
}

func (w *execWorld) enableTrust(t *testing.T, flags ...string) {
	t.Helper()
	preview := w.run(t, append([]string{"trust", "preview", "--json"}, flags...)...).Success(t)
	var token string
	if err := json.Unmarshal(preview.Data["preview"], &token); err != nil || token == "" {
		t.Fatalf("preview token: %s", preview.Data["preview"])
	}
	w.run(t, append([]string{"trust", "enable", "--preview", token, "--json"}, flags...)...).Success(t)
}

func TestExecRendersProfileEnvironmentAndRedactsSecrets(t *testing.T) {
	for name, value := range map[string]string{"GH_TOKEN": "synthetic", "BW_SESSION": "synthetic", "DATABASE_URL": "caller-value"} {
		t.Setenv(name, value)
	}
	w := newExecWorld(t)
	report := []string{"exec", "--profile", "dev", "--json", "--", w.program, "credentials", "DATABASE_URL", "LOG_LEVEL"}

	// Secret delivery needs this device's trust for the Profile.
	details := execFailure(t, w.run(t, report...), "trust-required")
	if details == nil {
		t.Fatal("trust-required carries no details")
	}
	w.enableTrust(t, "--profile", "dev")
	got := execReport(t, w.run(t, report...))
	want := "postgres://app:" + dbPassword + "@db.internal:5432/app"
	if got.Digests["DATABASE_URL"] != sha(want) || got.Digests["LOG_LEVEL"] != sha("debug") {
		t.Fatalf("rendered environment: %+v", got)
	}
	for _, name := range got.Names {
		if name == "GH_TOKEN" || name == "BW_SESSION" {
			t.Fatalf("caller credential %s reached the child", name)
		}
	}

	// A hostile child printing its secret sees it redacted in every stream.
	leak := w.run(t, "exec", "--profile", "dev", "--", w.program, "leak", "DATABASE_URL")
	if leak.ExitCode != 5 || !strings.Contains(leak.Stdout, "[REDACTED]") || !strings.Contains(leak.Stderr, "diagnostic [REDACTED]") {
		t.Fatalf("leak run: %+v", leak)
	}

	// --use exports a Resource and a binding for this invocation only.
	use := execReport(t, w.run(t, "exec", "--profile", "dev", "--use", "pg=db:password", "--json", "--",
		w.program, "credentials", "CTXFERRY_USE_PG_HOST", "CTXFERRY_USE_PG_PORT", "CTXFERRY_USE_PG_ATTR_DATABASE", "CTXFERRY_USE_PG_SECRET"))
	if use.Digests["CTXFERRY_USE_PG_HOST"] != sha("db.internal") || use.Digests["CTXFERRY_USE_PG_PORT"] != sha("5432") ||
		use.Digests["CTXFERRY_USE_PG_ATTR_DATABASE"] != sha("app") || use.Digests["CTXFERRY_USE_PG_SECRET"] != sha(dbPassword) {
		t.Fatalf("--use environment: %+v", use)
	}

	// Without secrets, exec needs no trust: the default Profile is empty.
	plain := execReport(t, w.run(t, "exec", "--json", "--", w.program, "credentials", "LOG_LEVEL", "DATABASE_URL"))
	if plain.Digests["LOG_LEVEL"] != sha("debug") || plain.Digests["DATABASE_URL"] != "" {
		t.Fatalf("default Profile environment: %+v", plain)
	}

	// A change to what the Profile delivers needs a new review.
	w.run(t, "profile", "env", "set", "API_KEY", "{{secret.api}}", "--profile", "dev", "--json").Success(t)
	failure := execFailure(t, w.run(t, report...), "execution-definition-changed")
	if failure["state"] != "execution-definition-changed" {
		t.Fatalf("details: %+v", failure)
	}
	review := w.run(t, "trust", "preview", "--profile", "dev", "--json").Success(t)
	if !strings.Contains(string(review.Data["changes"]), "API_KEY") {
		t.Fatalf("preview does not show the env change: %s", review.Data["changes"])
	}
	w.enableTrust(t, "--profile", "dev")
	execReport(t, w.run(t, report...))

	status := w.run(t, "secret", "status", "--profile", "dev", "--json").Success(t)
	if string(status.Data["ready"]) != "true" {
		t.Fatalf("secret status: %+v", status.Data)
	}
}

func TestExecConfirmEachRunNeedsApproval(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "secret", "bind", "api", "--from", "fake://team/apps#API_KEY", "--confirm-each-run", "--json").Success(t)
	w.run(t, "profile", "env", "set", "API_KEY", "{{secret.api}}", "--profile", "dev", "--json").Success(t)
	w.run(t, "profile", "select", "dev", "--json").Success(t)
	w.enableTrust(t)
	args := []string{"exec", "--json", "--", w.program, "credentials", "API_KEY"}

	details := execFailure(t, w.run(t, args...), "approval-required")
	token, _ := details["token"].(string)
	if token == "" {
		t.Fatalf("approval-required names no token: %+v", details)
	}
	w.run(t, "trust", "grant", token, "--json").Success(t)
	if got := execReport(t, w.run(t, args...)); got.Digests["API_KEY"] != sha(apiKey) {
		t.Fatalf("granted run: %+v", got)
	}
	// A default grant covers one run.
	execFailure(t, w.run(t, args...), "approval-required")
	failureResult := w.run(t, "trust", "grant", token, "--ttl", "2h", "--json")
	failure(t, failureResult, "usage")
	w.run(t, "trust", "grant", token, "--ttl", "10m", "--json").Success(t)
	execReport(t, w.run(t, args...))
	execReport(t, w.run(t, args...))

	// An interactive confirmation replaces the grant.
	asked := 0
	w.services.Confirm = func(c app.ExecConfirmation) bool {
		asked++
		return len(c.Bindings) == 1 && c.Bindings[0].Ref == "api" && slices.Contains(c.Command, "credentials")
	}
	execReport(t, w.run(t, args...))
	w.services.Confirm = func(app.ExecConfirmation) bool { asked++; return false }
	execFailure(t, w.run(t, args...), "approval-denied")
	if asked != 2 {
		t.Fatalf("confirmation asked %d times", asked)
	}
}

func TestExecResolvesProfileAndCheckoutFromTheWorkingDirectory(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "profile", "create", "release", "--json").Success(t)
	w.run(t, "profile", "branch", "set", "release/*", "--profile", "release", "--json").Success(t)
	w.run(t, "profile", "env", "set", "STAGE", "release", "--profile", "release", "--json").Success(t)
	git(t, w.h, "add", "-A")
	git(t, w.h, "commit", "-m", "tools")

	active := func(dir string) map[string]any {
		t.Helper()
		r := w.runIn(t, dir, "context", "show", "--json").Success(t)
		var env struct{ Profile map[string]any }
		if err := json.Unmarshal(r.Data["environment"], &env); err != nil {
			t.Fatalf("environment: %s", r.Data["environment"])
		}
		return env.Profile
	}
	// No Profile is selected, matches the branch or is named default.
	if p := active(w.h.Dir); p != nil {
		t.Fatalf("default resolution: %+v", p)
	}
	w.run(t, "profile", "create", "default", "--json").Success(t)
	if p := active(w.h.Dir); p["name"] != "default" || p["origin"] != "default" {
		t.Fatalf("default resolution: %+v", p)
	}
	// A worktree of the bound clone resolves to the same Project without a binding.
	tree := filepath.Join(t.TempDir(), "release")
	git(t, w.h, "worktree", "add", "-b", "release/1", tree)
	if p := active(tree); p["name"] != "release" || p["origin"] != "branch" {
		t.Fatalf("branch resolution: %+v", p)
	}
	got := execReport(t, w.runIn(t, tree, "exec", "--json", "--", w.program, "credentials", "STAGE"))
	if got.Digests["STAGE"] != sha("release") {
		t.Fatalf("worktree exec: %+v", got)
	}
	// A worktree nested inside the bound checkout is its own checkout: its
	// branch selects the Profile, not the enclosing checkout's.
	nested := filepath.Join(w.h.Dir, ".worktrees", "release-2")
	git(t, w.h, "worktree", "add", "-b", "release/2", nested)
	if p := active(nested); p["name"] != "release" || p["origin"] != "branch" {
		t.Fatalf("nested worktree resolution: %+v", p)
	}
	got = execReport(t, w.runIn(t, nested, "exec", "--json", "--", w.program, "credentials", "STAGE"))
	if got.Digests["STAGE"] != sha("release") {
		t.Fatalf("nested worktree exec: %+v", got)
	}
	w.runIn(t, tree, "profile", "select", "dev", "--json").Success(t)
	if p := active(tree); p["name"] != "dev" || p["origin"] != "selection" {
		t.Fatalf("selection: %+v", p)
	}
	// Trust is per repository: enabling it in one worktree covers the others.
	w.enableTrust(t, "--profile", "dev")
	execReport(t, w.runIn(t, tree, "exec", "--json", "--", w.program, "credentials", "DATABASE_URL"))

	// Two Profiles matching one branch are ambiguous.
	w.run(t, "profile", "create", "hotfix", "--json").Success(t)
	w.run(t, "profile", "branch", "set", "release/*", "--profile", "hotfix", "--json").Success(t)
	w.runIn(t, tree, "profile", "clear", "--json").Success(t)
	execFailure(t, w.runIn(t, tree, "exec", "--json", "--", w.program, "credentials"), "ambiguous-profile")
}

func TestExecRefusesResourcesThisDeviceCannotReach(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "resource", "add", "vpn-db", "--endpoint", "tcp://10.20.0.5:5432", "--requires-tag", "corp-vpn", "--json").Success(t)
	w.run(t, "profile", "env", "set", "VPN_DB", "{{res.vpn-db.endpoint}}", "--profile", "dev", "--json").Success(t)
	args := []string{"exec", "--profile", "dev", "--json", "--", w.program, "credentials", "VPN_DB"}
	w.enableTrust(t, "--profile", "dev")
	details := execFailure(t, w.run(t, args...), "device-tag-missing")
	if !strings.Contains(fmtJSON(details), "corp-vpn") {
		t.Fatalf("details: %+v", details)
	}
	w.run(t, "device", "tag", "add", "corp-vpn", "--json").Success(t)
	if got := execReport(t, w.run(t, args...)); got.Digests["VPN_DB"] != sha("10.20.0.5:5432") {
		t.Fatalf("tagged device: %+v", got)
	}
	// A device-local route overrides the shared endpoint.
	w.run(t, "resource", "route", "vpn-db", "127.0.0.1:15432", "--json").Success(t)
	if got := execReport(t, w.run(t, args...)); got.Digests["VPN_DB"] != sha("127.0.0.1:15432") {
		t.Fatalf("routed device: %+v", got)
	}
}

func fmtJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// Interrupting exec while a provider read is pending stops cleanly.
func TestExecInterruptedDuringSecretResolution(t *testing.T) {
	w := newExecWorld(t)
	w.enableTrust(t, "--profile", "dev")
	started := make(chan struct{})
	w.services.Providers.Adapters = map[string]provider.Adapter{"fake": blockingResolve{w.fake, started}}
	ctx, cancel := context.WithCancel(t.Context())
	go func() { <-started; cancel() }()
	t.Chdir(w.h.Dir)
	var stdout, stderr bytes.Buffer
	code := cli.RunWithServices(ctx, []string{"--data-dir", w.h.DataDir, "exec", "--profile", "dev", "--json", "--", w.program, "marker"}, &stdout, &stderr, w.services)
	if code == 0 {
		t.Fatalf("interrupted exec succeeded: %s", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(w.h.Dir, "task-ran")); err == nil {
		t.Fatal("the child ran after an interrupted resolution")
	}
}

type blockingResolve struct {
	*providertest.Fake
	started chan struct{}
}

func (b blockingResolve) Resolve(ctx context.Context, _ provider.Profile, _ []byte, _ provider.Locator) ([]byte, error) {
	close(b.started)
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestExecParentAndChildTemplatesShareTheParentBinding(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "resource", "add", "app-db", "--parent", "db", "--attr", "database=app", "--json").Success(t)
	w.run(t, "profile", "env", "set", "A_PARENT", "{{secret.db:password}}", "--profile", "dev", "--json").Success(t)
	w.run(t, "profile", "env", "set", "Z_CHILD", "{{secret.app-db:password}}", "--profile", "dev", "--json").Success(t)
	w.enableTrust(t, "--profile", "dev")
	got := execReport(t, w.run(t, "exec", "--profile", "dev", "--json", "--", w.program, "credentials", "A_PARENT", "Z_CHILD"))
	if got.Digests["A_PARENT"] != sha(dbPassword) || got.Digests["Z_CHILD"] != sha(dbPassword) {
		t.Fatalf("inherited binding rendered: %+v", got)
	}
}

func TestTrustReviewsProfilesWithRuntimeAttachments(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "profile", "env", "set", "SOURCE_PASSWORD", "{{use.src.secret}}", "--profile", "dev", "--json").Success(t)
	w.enableTrust(t, "--profile", "dev")
	got := execReport(t, w.run(t, "exec", "--profile", "dev", "--use", "src=db:password", "--json", "--", w.program, "credentials", "SOURCE_PASSWORD"))
	if got.Digests["SOURCE_PASSWORD"] != sha(dbPassword) {
		t.Fatalf("runtime attachment rendered: %+v", got)
	}
	execFailure(t, w.run(t, "exec", "--profile", "dev", "--json", "--", w.program, "credentials", "SOURCE_PASSWORD"), "binding-missing")
}

func TestExecConfirmOnlyAttachmentNeedsNoPersistentTrust(t *testing.T) {
	w := newExecWorld(t)
	for _, args := range [][]string{
		{"secret", "bind", "password", "--from", "fake://team/apps#DB_PASSWORD", "--resource", "db", "--confirm-each-run"},
		{"secret", "bind", "api", "--from", "fake://team/apps#API_KEY", "--confirm-each-run"},
	} {
		w.run(t, append(args, "--json")...).Success(t)
	}
	args := []string{"exec", "--use", "pg=db:password", "--json", "--", w.program, "credentials", "CTXFERRY_USE_PG_SECRET"}
	details := execFailure(t, w.run(t, args...), "approval-required")
	token, _ := details["token"].(string)
	if token == "" {
		t.Fatalf("approval-required names no token: %+v", details)
	}
	w.run(t, "trust", "grant", token, "--json").Success(t)
	if got := execReport(t, w.run(t, args...)); got.Digests["CTXFERRY_USE_PG_SECRET"] != sha(dbPassword) {
		t.Fatalf("granted run: %+v", got)
	}
}

func TestImportEnvKeepsDistinctFieldsDistinct(t *testing.T) {
	w := newExecWorld(t)
	w.fake.Methods[0].CreateImport = true
	env := filepath.Join(t.TempDir(), "service.env")
	if err := os.WriteFile(env, []byte("A_B=first-value\nA__B=second-value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before := len(w.fake.Entries)
	imported := w.run(t, "secret", "import-env", env, "--from", "fake://team/imports", "--set-env", "--json").Success(t)
	var receipt struct {
		Imports []struct {
			Field   string
			Binding struct{ Alias string }
		}
	}
	if err := json.Unmarshal(imported.Data["imports"], &receipt.Imports); err != nil || len(receipt.Imports) != 2 ||
		receipt.Imports[0].Binding.Alias == receipt.Imports[1].Binding.Alias || len(w.fake.Entries) != before+2 {
		t.Fatalf("import: %s", imported.Data["imports"])
	}
	w.enableTrust(t)
	got := execReport(t, w.run(t, "exec", "--json", "--", w.program, "credentials", "A_B", "A__B"))
	if got.Digests["A_B"] != sha("first-value") || got.Digests["A__B"] != sha("second-value") {
		t.Fatalf("imported fields rendered: %+v", got)
	}
	// Fields whose aliases would still collide are refused before any
	// provider entry is created.
	clash := filepath.Join(t.TempDir(), "clash.env")
	if err := os.WriteFile(clash, []byte("_TOKEN=one\nTOKEN=two\n"), 0600); err != nil {
		t.Fatal(err)
	}
	before = len(w.fake.Entries)
	refused := w.run(t, "secret", "import-env", clash, "--from", "fake://team/clash", "--json")
	failure(t, refused, "usage")
	if !strings.Contains(refused.Stderr, "share the alias") {
		t.Fatalf("refusal is not the alias collision: %s", refused.Stderr)
	}
	if len(w.fake.Entries) != before {
		t.Fatal("a refused import created provider entries")
	}
}

func TestMonorepoProjectsKeepSeparateTrust(t *testing.T) {
	w := newExecWorld(t)
	dirs := map[string]string{}
	for _, slug := range []string{"svc-a", "svc-b"} {
		dir := filepath.Join(w.h.Dir, slug)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		dirs[slug] = dir
		w.run(t, "project", "bind", dir, "--slug", slug, "--json").Success(t)
		for _, args := range [][]string{
			{"resource", "add", "db", "--endpoint", "tcp://" + slug + ".internal:5432"},
			{"secret", "bind", "password", "--from", "fake://team/apps#DB_PASSWORD", "--resource", "db"},
		} {
			w.runIn(t, dir, append(args, "--json")...).Success(t)
		}
	}
	enable := func(dir string) {
		preview := w.runIn(t, dir, "trust", "preview", "--json").Success(t)
		var token string
		if err := json.Unmarshal(preview.Data["preview"], &token); err != nil || token == "" {
			t.Fatalf("preview token: %s", preview.Data["preview"])
		}
		w.runIn(t, dir, "trust", "enable", "--preview", token, "--json").Success(t)
	}
	enable(dirs["svc-a"])
	enable(dirs["svc-b"])
	for _, slug := range []string{"svc-a", "svc-b"} {
		got := execReport(t, w.runIn(t, dirs[slug], "exec", "--use", "pg=db:password", "--json", "--",
			filepath.Join(w.h.Dir, w.program), "credentials", "CTXFERRY_USE_PG_HOST", "CTXFERRY_USE_PG_SECRET"))
		if got.Digests["CTXFERRY_USE_PG_HOST"] != sha(slug+".internal") || got.Digests["CTXFERRY_USE_PG_SECRET"] != sha(dbPassword) {
			t.Fatalf("%s run: %+v", slug, got)
		}
	}
}

func TestExecAmbiguityOnlyCountsDeliveredValues(t *testing.T) {
	w := newExecWorld(t)
	for _, args := range [][]string{
		{"project", "tag", "add", "red", "blue"},
		{"config", "set", "env.REGION", "eu", "--scope", "tag:red"},
		{"config", "set", "env.REGION", "us", "--scope", "tag:blue"},
		{"config", "set", "workflow.review", "one", "--scope", "tag:red"},
		{"config", "set", "workflow.review", "two", "--scope", "tag:blue"},
	} {
		w.run(t, append(args, "--json")...).Success(t)
	}
	// The agent landing page shows no env.* values, so their ambiguity
	// cannot hide it; an ambiguous preference it shows still does.
	failure(t, w.run(t, "context", "show", "--json"), "ambiguous-config")
	w.run(t, "config", "unset", "workflow.review", "--scope", "tag:blue", "--json").Success(t)
	w.run(t, "context", "show", "--json").Success(t)
	// The default (empty) Profile delivers the ambiguous env value.
	execFailure(t, w.run(t, "exec", "--json", "--", w.program, "credentials", "REGION"), "ambiguous-config")
	// A Profile env entry decides it, and workflow.* never blocks exec.
	w.run(t, "profile", "env", "set", "REGION", "ap", "--profile", "dev", "--json").Success(t)
	w.enableTrust(t, "--profile", "dev")
	got := execReport(t, w.run(t, "exec", "--profile", "dev", "--json", "--", w.program, "credentials", "REGION"))
	if got.Digests["REGION"] != sha("ap") {
		t.Fatalf("Profile override: %+v", got)
	}
}

func TestExecUseRefusesCollidingExportedNames(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "resource", "add", "cache", "--endpoint", "tcp://cache.internal:6379", "--attr", "max-conns=10", "--attr", "max_conns=20",
		"--purpose", "Cache", "--json").Success(t)
	w.run(t, "resource", "add", "web", "--endpoint", "tcp://web.internal:80", "--attr", "x_url=a", "--purpose", "Web", "--json").Success(t)
	// Two attributes of one Resource fold to one variable.
	execFailure(t, w.run(t, "exec", "--use", "c=cache", "--json", "--", w.program, "credentials", "CTXFERRY_USE_C_ATTR_MAX_CONNS"), "usage")
	// An attribute of one --use key and a field of another meet at one name.
	execFailure(t, w.run(t, "exec", "--use", "a=web", "--use", "a_attr_x=db", "--json", "--", w.program, "credentials", "CTXFERRY_USE_A_ATTR_X_URL"), "usage")
	got := execReport(t, w.run(t, "exec", "--use", "a=web", "--json", "--", w.program, "credentials", "CTXFERRY_USE_A_ATTR_X_URL"))
	if got.Digests["CTXFERRY_USE_A_ATTR_X_URL"] != sha("a") {
		t.Fatalf("distinct exported names: %+v", got)
	}
}

// SecretBindings always sync, so the Resource they belong to stays synced.
func TestResourceWithBindingsStaysShared(t *testing.T) {
	w := newExecWorld(t)
	failure(t, w.run(t, "resource", "add", "db", "--endpoint", "tcp://db.internal:5432", "--attr", "database=app",
		"--purpose", "Integration database", "--local", "--json"), "invalid-resource")
	w.run(t, "resource", "add", "solo", "--endpoint", "tcp://solo.internal:1", "--purpose", "Unbound", "--json").Success(t)
	w.run(t, "resource", "add", "solo", "--endpoint", "tcp://solo.internal:1", "--purpose", "Unbound", "--local", "--json").Success(t)
}

// Profiles reach Windows devices, where names match without case.
func TestProfileEnvNamesDifferByMoreThanCase(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "profile", "env", "set", "DB_PASSWORD", "x", "--profile", "dev", "--json").Success(t)
	failure(t, w.run(t, "profile", "env", "set", "db_password", "y", "--profile", "dev", "--json"), "invalid-config")
}

// A child inherits its parent's definition, so a disputed parent blocks it.
func TestExecRefusesAChildOfAConflictedParent(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "resource", "add", "app-db", "--parent", "db", "--purpose", "App database", "--json").Success(t)
	// The Profile references only the child, never the parent directly.
	w.run(t, "profile", "create", "child", "--json").Success(t)
	w.run(t, "profile", "env", "set", "APP_DB", "{{res.app-db.endpoint}}", "--profile", "child", "--json").Success(t)
	execReport(t, w.run(t, "exec", "--profile", "child", "--json", "--", w.program, "credentials", "APP_DB"))
	parent := obj(t, w.run(t, "resource", "inspect", "db", "--json").Success(t), "resource")["id"].(string)
	db, err := sql.Open("sqlite", store.Path(w.h.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO sync_conflicts(token,id,base,local,remote,head,active) VALUES('token',?,x'',x'7b7d',x'7b7d','head',1)`, parent); err != nil {
		t.Fatal(err)
	}
	db.Close()
	execFailure(t, w.run(t, "exec", "--profile", "child", "--json", "--", w.program, "credentials", "APP_DB"), "binding-conflict")
}

// Configuration env values are literal text. A Profile template with the
// same text delivers the credential instead, so the switch needs a review
// even though the env text and the reviewed bindings are unchanged.
func TestTrustReviewsLiteralToTemplateSwitch(t *testing.T) {
	w := newExecWorld(t)
	w.run(t, "config", "set", "env.TOKEN", "{{secret.api}}", "--json").Success(t)
	w.enableTrust(t, "--profile", "dev")
	report := []string{"exec", "--profile", "dev", "--json", "--", w.program, "credentials", "TOKEN"}
	if got := execReport(t, w.run(t, report...)); got.Digests["TOKEN"] != sha("{{secret.api}}") {
		t.Fatalf("literal TOKEN: %+v", got)
	}
	w.run(t, "profile", "env", "set", "TOKEN", "{{secret.api}}", "--profile", "dev", "--json").Success(t)
	execFailure(t, w.run(t, report...), "execution-definition-changed")
	review := w.run(t, "trust", "preview", "--profile", "dev", "--json").Success(t)
	if !strings.Contains(string(review.Data["changes"]), "literal.TOKEN") {
		t.Fatalf("preview does not show the literal change: %s", review.Data["changes"])
	}
	w.enableTrust(t, "--profile", "dev")
	if got := execReport(t, w.run(t, report...)); got.Digests["TOKEN"] != sha(apiKey) {
		t.Fatalf("templated TOKEN: %+v", got)
	}
}
