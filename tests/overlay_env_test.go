package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func envList(t *testing.T, h *testcli.Harness, flags ...string) map[string]json.RawMessage {
	t.Helper()
	return h.Run(t, append([]string{"env", "list", "--json"}, flags...)...).Success(t).Data
}

func stringMap(t *testing.T, raw json.RawMessage) map[string]string {
	t.Helper()
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func inject(t *testing.T, h *testcli.Harness) string {
	t.Helper()
	r := h.Run(t, "context", "inject")
	if r.ExitCode != 0 {
		t.Fatalf("context inject: %+v", r)
	}
	return r.Stdout
}

func TestEnvAndVariants(t *testing.T) {
	h := gitHarness(t)
	bind(t, h, "--slug", "core")
	if env := envList(t, h); string(env["env"]) != "{}" || string(env["variants"]) != "[]" || string(env["active"]) != "null" {
		t.Fatal(env)
	}
	h.Run(t, "resource", "add", "mysql", "--endpoint", "mysql://root@127.0.0.1:3306", "--json").Success(t)
	h.Run(t, "resource", "add", "dm", "--endpoint", "dm://SYSDBA@10.0.0.5:5236", "--json").Success(t)
	h.Run(t, "env", "set", "NUGET_FEED_URL", "https://nuget.example.com/v3/index.json", "--json").Success(t)
	h.Run(t, "env", "set", "DB_URL", "{{res.mysql.url}}", "--json").Success(t)
	h.Run(t, "env", "set", "--variant", "dameng", "--branch", "dameng", "--branch", "dameng/*", "DB_URL", "{{res.dm.url}}", "--json").Success(t)

	env := envList(t, h)
	if base := stringMap(t, env["env"]); base["DB_URL"] != "{{res.mysql.url}}" || len(base) != 2 {
		t.Fatal(base)
	}
	if string(env["active"]) != "null" {
		t.Fatal("no variant matches the default branch", env["active"])
	}
	// The variant overrides DB_URL and inherits the rest.
	explicit := envList(t, h, "--variant", "dameng")
	if eff := stringMap(t, explicit["effective"]); eff["DB_URL"] != "{{res.dm.url}}" || eff["NUGET_FEED_URL"] == "" {
		t.Fatal(eff)
	}
	git(t, h, "checkout", "-b", "dameng/fix")
	branch := envList(t, h)
	if !strings.Contains(string(branch["active"]), `"origin":"branch"`) || stringMap(t, branch["effective"])["DB_URL"] != "{{res.dm.url}}" {
		t.Fatal(branch)
	}
	// Two matching variants fail closed until one is chosen.
	h.Run(t, "env", "set", "--variant", "fix", "--branch", "*/fix", "A", "b", "--json").Success(t)
	failure(t, h.Run(t, "env", "list", "--json"), "ambiguous-variant")
	envList(t, h, "--variant", "fix")
	h.Run(t, "env", "unset", "--variant", "fix", "--json").Success(t)
	envList(t, h)
	failure(t, h.Run(t, "env", "list", "--variant", "fix", "--json"), "variant-not-found")

	h.Run(t, "env", "unset", "NUGET_FEED_URL", "--json").Success(t)
	if base := stringMap(t, envList(t, h)["env"]); len(base) != 1 {
		t.Fatal(base)
	}
	for _, tc := range []struct {
		args []string
		code string
	}{
		{[]string{"env", "set", "CTXFERRY_DATA_DIR", "x"}, "invalid-env"},
		{[]string{"env", "set", "lower-case", "x"}, "invalid-env"},
		{[]string{"env", "set", "DATABASE_URL", "postgres://app:hunter2@db.example.com/app"}, "secret-detected"},
		{[]string{"env", "set", "BROKEN", "{{res.db.password}}"}, "invalid-template"},
		{[]string{"env", "set", "MISSING", "{{res.absent.url}}"}, "binding-missing"},
		{[]string{"env", "set", "--variant", "Bad Name", "A", "b"}, "invalid-variant"},
		{[]string{"env", "set", "--branch", "main", "A", "b"}, "usage"},
		{[]string{"env", "set", "A"}, "usage"},
		{[]string{"env", "unset"}, "usage"},
	} {
		r := h.Run(t, append(tc.args, "--json")...)
		failure(t, r, tc.code)
		if strings.Contains(r.Stdout+r.Stderr, "hunter2") {
			t.Fatal("rejected secret echoed")
		}
	}
	// The retired command groups are gone.
	failure(t, h.Run(t, "config", "show", "--json"), "usage")
	failure(t, h.Run(t, "profile", "list", "--json"), "usage")
}

func TestOverlayInjection(t *testing.T) {
	h := testcli.New(t, binary)
	// Before init there is nothing to inject, and nothing is created.
	if out := inject(t, h); out != "" {
		t.Fatalf("uninitialized: %q", out)
	}
	if _, err := os.Stat(h.DataDir); !os.IsNotExist(err) {
		t.Fatal("context inject created the data directory")
	}
	h.Run(t, "init", "--json").Success(t)
	if out := inject(t, h); out != "" {
		t.Fatalf("no overlays: %q", out)
	}
	putOverlay := func(name, body string, flags ...string) {
		t.Helper()
		h.Run(t, append([]string{"context", "put", name, "--overlay", "--body", body, "--json"}, flags...)...).Success(t)
	}
	putOverlay("habits", "Global habit.", "--scope", "global")
	putOverlay("mine", "Device habit.", "--scope", "device")
	// Outside a Project only global and device overlays apply.
	out := inject(t, h)
	if !strings.Contains(out, "Global habit.") || !strings.Contains(out, "Device habit.") || strings.Contains(out, "## CtxFerry") {
		t.Fatalf("outside a Project: %q", out)
	}

	h.Run(t, "project", "bind", ".", "--slug", "api", "--summary", "Billing API", "--json").Success(t)
	h.Run(t, "project", "tag", "add", "backend", "--json").Success(t)
	putOverlay("review", "Project rule.")
	putOverlay("style", "Tag rule.", "--scope", "tag:backend")
	putDoc(t, h, "runbook", "Reference only.").Success(t)
	h.Run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	out = inject(t, h)
	order := []string{"Global habit.", "Tag rule.", "Project rule.", "Device habit.", "## CtxFerry", "`api`", "LOG_LEVEL", "`runbook`"}
	last := -1
	for _, want := range order {
		i := strings.Index(out, want)
		if i <= last {
			t.Fatalf("%q missing or out of order in:\n%s", want, out)
		}
		last = i
	}
	if strings.Contains(out, "Reference only.") {
		t.Fatal("a reference document's body was injected")
	}
	// context show lists overlays without their bodies, and a document can
	// return to reference status.
	show := h.Run(t, "context", "show", "--json").Success(t)
	if !strings.Contains(string(show.Data["documents"]), `"overlay":true`) {
		t.Fatal(string(show.Data["documents"]))
	}
	h.Run(t, "context", "put", "review", "--overlay=false", "--body", "Project rule.", "--json").Success(t)
	if strings.Contains(inject(t, h), "Project rule.") {
		t.Fatal("--overlay=false kept the document in the overlay")
	}
	// A replacement without --overlay keeps the setting.
	h.Run(t, "context", "put", "style", "--body", "Tag rule v2.", "--scope", "tag:backend", "--json").Success(t)
	if !strings.Contains(inject(t, h), "Tag rule v2.") {
		t.Fatal("replacing a document dropped its overlay setting")
	}
	data := h.Run(t, "context", "inject", "--json").Success(t)
	var overlays []string
	if err := json.Unmarshal(data.Data["overlays"], &overlays); err != nil || len(overlays) != 3 || string(data.Data["project"]) != `"api"` {
		t.Fatal(data.Data)
	}
}

func TestEnvAndOverlaySyncAcrossDevices(t *testing.T) {
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote := syncHarness(t, &metadata)
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b := joinDevice(t, a, true)
	b.Run(t, "project", "bind", ".", "--project", "checkout", "--json").Success(t)

	a.Run(t, "env", "set", "LOG_LEVEL", "debug", "--json").Success(t)
	a.Run(t, "env", "set", "--variant", "ci", "--branch", "ci/*", "LOG_LEVEL", "warn", "--json").Success(t)
	a.Run(t, "context", "put", "habits", "--overlay", "--scope", "global", "--body", "Shared habit.", "--json").Success(t)
	a.Run(t, "context", "put", "private", "--overlay", "--scope", "device", "--body", "local-sentinel", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)

	head := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	for _, path := range strings.Fields(git(t, a, "--git-dir", remote, "ls-tree", "-r", "--name-only", head)) {
		if body := git(t, a, "--git-dir", remote, "show", head+":"+path); strings.Contains(body, "local-sentinel") {
			t.Fatal("a local overlay left the device", path)
		}
	}
	env := envList(t, b)
	if stringMap(t, env["env"])["LOG_LEVEL"] != "debug" || !strings.Contains(string(env["variants"]), `"ci/*"`) {
		t.Fatal(env)
	}
	if out := inject(t, b); !strings.Contains(out, "Shared habit.") || strings.Contains(out, "local-sentinel") {
		t.Fatal(out)
	}

	// Concurrent env edits conflict on the Project record.
	id := struct{ ID string }{field(t, a.Run(t, "project", "inspect", "--json").Success(t), "project")}
	a.Run(t, "env", "set", "LOG_LEVEL", "info", "--json").Success(t)
	b.Run(t, "env", "set", "LOG_LEVEL", "trace", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	token := conflictToken(t, b, id.ID)
	failure(t, b.Run(t, "env", "set", "LOG_LEVEL", "x", "--json"), "conflict-unresolved")
	b.Run(t, "sync", "resolve", id.ID, "--take=local", "--if-conflict", token, "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	if got := stringMap(t, envList(t, a)["env"])["LOG_LEVEL"]; got != "trace" {
		t.Fatal("resolved env did not converge", got)
	}

	// A published Project whose env names a variable twice is refused.
	catalog := filepath.Join(t.TempDir(), "catalog")
	git(t, a, "clone", "--branch", "ctxferry-v1", remote, catalog)
	path := "records/" + id.ID[:2] + "/" + id.ID + ".json"
	original := git(t, a, "-C", catalog, "show", "HEAD:"+path)
	ambiguous := strings.Replace(original, `"LOG_LEVEL":`, `"LOG_LEVEL": "a", "LOG_LEVEL":`, 1)
	if ambiguous == original {
		t.Fatal("missing field in fixture")
	}
	if err := os.WriteFile(filepath.Join(catalog, path), []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, a, "-C", catalog, "add", "--", path)
	git(t, a, "-C", catalog, "commit", "-m", "Introduce ambiguous env fixture")
	git(t, a, "-C", catalog, "push", "origin", "ctxferry-v1")
	failure(t, b.Run(t, "sync", "--json"), "incomplete")
	if got := stringMap(t, envList(t, b)["env"])["LOG_LEVEL"]; got != "trace" {
		t.Fatal("an invalid snapshot changed the env", got)
	}
}

func TestContextInjectAndShowSurfaceResourceSecretsAndVariantEnv(t *testing.T) {
	h := gitHarness(t)
	h.Run(t, "project", "bind", ".", "--slug", "unidmr", "--json").Success(t)
	h.Run(t, "provider", "add", "team", "--provider", "infisical", "--method", "universal-auth",
		"--backend-project", "proj-1", "--environment", "dev", "--json").Success(t)
	h.Run(t, "resource", "add", "dameng-dev", "--endpoint", "dm://dmr_app@10.0.1.50:5236", "--purpose", "Dameng server", "--json").Success(t)
	h.Run(t, "resource", "add", "dameng-biz", "--parent", "dameng-dev", "--endpoint", "/DMR_BIZ", "--purpose", "Business database", "--json").Success(t)
	h.Run(t, "resource", "add", "sqlite-sample", "--endpoint", "sqlite://fixtures/sample.db", "--purpose", "SQLite fixture", "--json").Success(t)
	h.Run(t, "secret", "bind", "app", "--resource", "dameng-dev", "--from", "infisical://team/dameng#APP_PW", "--purpose", "App DB", "--json").Success(t)
	h.Run(t, "secret", "bind", "admin", "--resource", "dameng-dev", "--from", "infisical://team/dameng#ADMIN_PW", "--confirm-each-run", "--purpose", "Admin DB", "--json").Success(t)

	h.Run(t, "secret", "bind", "token", "--from", "infisical://team/dameng#PROJECT_KEY", "--confirm-each-run", "--json").Success(t)
	addResource(t, h, "missing", "Local service", "local-only").Success(t)
	// No base env; only the dameng variant sets ConnectionStrings__Biz.
	h.Run(t, "env", "set", "--variant", "dameng", "--branch", "dameng/*",
		"ConnectionStrings__Biz", "Server={{res.dameng-biz.host}};Database={{res.dameng-biz.path}};Password={{secret.dameng-biz:app}}", "--json").Success(t)
	git(t, h, "checkout", "-b", "dameng/feature")

	out := inject(t, h)
	for _, want := range []string{
		"it delivers ConnectionStrings__Biz",
		"Variant `dameng` applies on this branch",
		"`dameng-biz` → `dm://dmr_app@10.0.1.50:5236/DMR_BIZ` (secrets: `admin` [confirm-each-run], `app`) — Business database",
		"`sqlite-sample` → `sqlite://fixtures/sample.db` — SQLite fixture",
		"`missing` → (no endpoint on this device)",
		"- Project secrets:\n  - `token` [confirm-each-run]",
		"already loaded for this session", "Do not run `context inject`, `context show`, `env list`, or `secret list` again",
		"Run `ctxferry secret status` only if exec reports authentication-required or secret-unavailable.",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("context inject missing %q:\n%s", want, out)
		}
	}

	h.Run(t, "resource", "override", "dameng-dev", "dm://app@localhost:15236", "--json").Success(t)
	if got := inject(t, h); !strings.Contains(got, "dm://app@localhost:15236/DMR_BIZ") || strings.Contains(got, "10.0.1.50") || strings.Contains(got, "PROJECT_KEY") {
		t.Fatalf("override or locator: %s", got)
	}

	show := h.Run(t, "context", "show", "--json").Success(t)
	resources := string(show.Data["resources"])
	if !strings.Contains(resources, `"alias":"admin","confirmEachRun":true`) || !strings.Contains(resources, `"alias":"app"`) {
		t.Fatalf("context show resources missing secret aliases: %s", resources)
	}
}

func TestExecWithoutDoubleDash(t *testing.T) {
	h := contextHarness(t)
	h.Run(t, "env", "set", "GREETING", "hello-no-dash", "--json").Success(t)
	h.Run(t, "env", "set", "--variant", "alt", "GREETING", "hello-variant", "--json").Success(t)
	if err := os.WriteFile(filepath.Join(h.Dir, "fixture-location"), []byte("root"), 0600); err != nil {
		t.Fatal(err)
	}
	child := childFixture(t)

	// Child --json passes through to the child without triggering ctxferry JSONL.
	r := h.Run(t, "exec", child, "inspect", "--json", "--", "--flag")
	if r.ExitCode != 17 {
		t.Fatalf("exec without -- failed: %+v", r)
	}
	if strings.Contains(r.Stdout, `"type":"start"`) {
		t.Fatalf("child --json mistakenly triggered ctxferry JSONL: %s", r.Stdout)
	}
	if !strings.Contains(r.Stdout, `["root","--json","--","--flag"]`) {
		t.Fatalf("unexpected child args: %s", r.Stdout)
	}

	// ctxferry --json and --variant before the program emit JSONL and deliver variant env.
	jr := h.Run(t, "exec", "--json", "--variant", "alt", child, "credentials", "GREETING")
	if jr.ExitCode != 0 {
		t.Fatalf("exec --json without -- failed: %+v", jr)
	}
	if !strings.Contains(jr.Stdout, `"type":"start"`) || !strings.Contains(jr.Stdout, `GREETING`) {
		t.Fatalf("unexpected JSONL output: %s", jr.Stdout)
	}
}
