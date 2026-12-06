package tests

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/testcli"
)

func setConfig(t *testing.T, h *testcli.Harness, scope, key, value string, flags ...string) testcli.Response {
	t.Helper()
	return h.Run(t, append([]string{"config", "set", key, value, "--scope", scope, "--json"}, flags...)...).Success(t)
}

func explain(t *testing.T, h *testcli.Harness, flags ...string) testcli.Response {
	t.Helper()
	return h.Run(t, append([]string{"config", "show", "--json"}, flags...)...).Success(t)
}

type effectiveEntry struct {
	Key        string
	Value      any
	Origin     map[string]any
	Overridden []map[string]any
}

func effectiveField(t *testing.T, result testcli.Response, key, scope string, want any) map[string]any {
	t.Helper()
	var values []effectiveEntry
	if err := json.Unmarshal(result.Data["values"], &values); err != nil {
		t.Fatal(err)
	}
	for _, entry := range values {
		if entry.Key != key {
			continue
		}
		storage := "shared"
		if scope == "local" {
			storage = "local-only"
		}
		if !reflect.DeepEqual(entry.Value, want) || entry.Origin["scope"] != scope || entry.Origin["storage"] != storage ||
			storage == "shared" && (entry.Origin["revision"] == "" || entry.Origin["revision"] == nil) {
			t.Fatalf("unexpected effective value for %s: %+v", key, entry)
		}
		return entry.Origin
	}
	t.Fatalf("missing %s: %s", key, result.Data["values"])
	return nil
}

func fieldID(t *testing.T, response testcli.Response) string {
	t.Helper()
	var id string
	if err := json.Unmarshal(response.Data["id"], &id); err != nil || id == "" {
		t.Fatal("missing configuration ID", response)
	}
	return id
}

func TestConfigurationScopesAndOrigins(t *testing.T) {
	h := contextHarness(t)
	if empty := explain(t, h); string(empty.Data["values"]) != "[]" {
		t.Fatal(empty)
	}
	setConfig(t, h, "global", "agent.model", "global-model")
	setConfig(t, h, "global", "workflow.review", "always")
	effectiveField(t, explain(t, h), "agent.model", "global", "global-model")

	// A tag scope applies to Projects with the tag.
	setConfig(t, h, "tag:backend", "agent.model", "backend-model")
	effectiveField(t, explain(t, h), "agent.model", "global", "global-model")
	h.Run(t, "project", "tag", "add", "backend", "--json").Success(t)
	effectiveField(t, explain(t, h), "agent.model", "tag:backend", "backend-model")
	setConfig(t, h, "project", "agent.model", "project-model")
	effectiveField(t, explain(t, h), "agent.model", "project", "project-model")

	// Profile scope applies when the Profile is active.
	h.Run(t, "profile", "create", "development", "--json").Success(t)
	setConfig(t, h, "profile:development", "agent.model", "profile-model")
	effectiveField(t, explain(t, h), "agent.model", "project", "project-model")
	effectiveField(t, explain(t, h, "--profile", "development"), "agent.model", "profile:development", "profile-model")
	h.Run(t, "profile", "select", "development", "--json").Success(t)
	selected := explain(t, h, "--explain")
	effectiveField(t, selected, "agent.model", "profile:development", "profile-model")
	var values []effectiveEntry
	if err := json.Unmarshal(selected.Data["values"], &values); err != nil {
		t.Fatal(err)
	}
	for _, v := range values {
		if v.Key == "agent.model" && len(v.Overridden) != 3 {
			t.Fatalf("--explain lists the overridden scopes: %+v", v)
		}
	}

	// The local scope is this device's override and never leaves it.
	local := setConfig(t, h, "local", "agent.model", "local-model")
	if string(local.Data["storage"]) != `"local-only"` {
		t.Fatal(local)
	}
	current := explain(t, h)
	effectiveField(t, current, "agent.model", "local", "local-model")
	effectiveField(t, current, "workflow.review", "global", "always")

	for _, step := range []struct{ unset, winner, value string }{
		{"local", "profile:development", "profile-model"}, {"profile:development", "project", "project-model"},
		{"project", "tag:backend", "backend-model"}, {"tag:backend", "global", "global-model"},
	} {
		h.Run(t, "config", "unset", "agent.model", "--scope", step.unset, "--json").Success(t)
		effectiveField(t, explain(t, h), "agent.model", step.winner, step.value)
	}

	// Two tags that disagree are ambiguous until a higher scope decides.
	h.Run(t, "project", "tag", "add", "frontend", "--json").Success(t)
	setConfig(t, h, "tag:backend", "agent.reviewer", "a")
	setConfig(t, h, "tag:frontend", "agent.reviewer", "b")
	failure(t, h.Run(t, "config", "show", "--json"), "ambiguous-config")
	setConfig(t, h, "project", "agent.reviewer", "c")
	effectiveField(t, explain(t, h), "agent.reviewer", "project", "c")

	// --json stores structured values; plain values are strings.
	setConfig(t, h, "project", "workflow.checks", `["lint","test"]`, "--json")
	// Without --json even a numeric-looking value stays a string.
	h.Run(t, "config", "set", "workflow.retries", "3", "--scope", "project")
	current = explain(t, h)
	effectiveField(t, current, "workflow.checks", "project", []any{"lint", "test"})
	effectiveField(t, current, "workflow.retries", "project", "3")

	// context show carries the effective preferences.
	show := h.Run(t, "context", "show", "--json").Success(t)
	if !strings.Contains(string(show.Data["preferences"]), "workflow.checks") {
		t.Fatal(show.Data["preferences"])
	}
}

func TestConfigurationErrors(t *testing.T) {
	h := contextHarness(t)
	for _, tc := range []struct{ key, value, scope, code string }{
		{"Parallelism", "1", "project", "unknown-config-field"},
		{"parallelism", "1", "project", "unknown-config-field"},
		{"*", "1", "project", "unknown-config-field"},
		{"env.CTXFERRY_DATA_DIR", "x", "project", "invalid-config"},
		{"env.lower-case", "x", "project", "invalid-config"},
		{"provider.team", "x", "project", "invalid-config"},
		{"env.DATABASE_URL", "postgres://app:hunter2@db.example.com/app", "project", "secret-detected"},
		{"agent.token", "xoxb-1234567890-abcdefghij", "global", "secret-detected"},
		{"agent.model", "x", "workspace", "usage"},
		{"agent.model", "x", "profile", "usage"},
	} {
		t.Run(tc.key+"/"+tc.scope, func(t *testing.T) {
			r := h.Run(t, "config", "set", tc.key, tc.value, "--scope", tc.scope, "--json")
			failure(t, r, tc.code)
			if strings.Contains(r.Stdout+r.Stderr, "hunter2") {
				t.Fatal("rejected secret echoed")
			}
		})
	}
	failure(t, h.Run(t, "config", "unset", "*", "--scope=local", "--json"), "unknown-config-field")
	failure(t, h.Run(t, "profile", "select", "missing", "--json"), "profile-not-found")
	failure(t, h.Run(t, "config", "show", "--profile=missing", "--json"), "profile-not-found")
	// env.* values reach exec literally, so a template is not rendered.
	setConfig(t, h, "project", "env.GREETING", "{{secret.x}}")
}

func TestConfigurationSyncAcrossDevices(t *testing.T) {
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote := syncHarness(t, &metadata)
	legacy := obj(t, putDoc(t, a, "legacy", "legacy body").Success(t), "document")
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b := joinDevice(t, a, true)
	b.Run(t, "project", "bind", ".", "--project", "checkout", "--json").Success(t)
	if string(explain(t, b).Data["values"]) != "[]" {
		t.Fatal("new catalog has configuration")
	}

	setConfig(t, a, "global", "agent.model", "shared-model")
	projectID := fieldID(t, setConfig(t, a, "project", "agent.timeout", "30", "--json"))
	a.Run(t, "profile", "create", "development", "--json").Success(t)
	setConfig(t, a, "profile:development", "agent.model", "profile-model")
	a.Run(t, "profile", "select", "development", "--json").Success(t)
	setConfig(t, a, "local", "agent.sentinel", "local-sentinel")

	a.Run(t, "sync", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	remoteHead := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	paths := strings.Fields(git(t, a, "--git-dir", remote, "ls-tree", "-r", "--name-only", remoteHead, "records"))
	configs := 0
	for _, path := range paths {
		record := git(t, a, "--git-dir", remote, "show", remoteHead+":"+path)
		if strings.Contains(record, "local-sentinel") {
			t.Fatal("local override left the device", record)
		}
		var envelope struct{ Kind string }
		if err := json.Unmarshal([]byte(record), &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.Kind == "configuration" {
			configs++
		}
	}
	if configs != 3 {
		t.Fatal("expected global, project and Profile configuration in the remote snapshot", configs, paths)
	}

	joined := explain(t, b)
	if strings.Contains(string(joined.Data["values"]), "local-sentinel") {
		t.Fatal("received another device's local settings", joined)
	}
	effectiveField(t, joined, "agent.model", "global", "shared-model")
	effectiveField(t, joined, "agent.timeout", "project", float64(30))
	effectiveField(t, explain(t, a), "agent.sentinel", "local", "local-sentinel")
	b.Run(t, "profile", "select", "development", "--json").Success(t)
	effectiveField(t, explain(t, b), "agent.model", "profile:development", "profile-model")
	setConfig(t, b, "local", "agent.model", "b-model")
	effectiveField(t, explain(t, b), "agent.model", "local", "b-model")
	b.Run(t, "config", "unset", "agent.model", "--scope=local", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	if got := git(t, b, "--git-dir", remote, "rev-parse", "ctxferry-v1"); got != remoteHead {
		t.Fatal("local-only selection or derived view published", got)
	}
	if got := getShared(t, b, "legacy"); got["revision"] != legacy["revision"] || got["body"] != "legacy body" {
		t.Fatal("existing record changed", got)
	}

	setConfig(t, a, "project", "agent.timeout", "31", "--json")
	setConfig(t, b, "project", "agent.timeout", "32", "--json")
	a.Run(t, "sync", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	token := conflictToken(t, b, projectID)
	detail := b.Run(t, "sync", "conflicts", projectID, "--json").Success(t)
	for side, want := range map[string]float64{"base": 30, "local": 32, "remote": 31} {
		values := obj(t, detail, side)["payload"].(map[string]any)["values"].(map[string]any)
		if values["agent.timeout"] != want {
			t.Fatal(side, values)
		}
	}
	failure(t, b.Run(t, "config", "show", "--json"), "conflict-unresolved")
	failure(t, b.Run(t, "config", "set", "agent.timeout", "33", "--scope=project", "--json"), "conflict-unresolved")
	b.Run(t, "sync", "resolve", projectID, "--take=local", "--if-conflict", token, "--json").Success(t)
	resolved := effectiveField(t, explain(t, b), "agent.timeout", "project", float64(32))
	b.Run(t, "sync", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	if got := effectiveField(t, explain(t, a), "agent.timeout", "project", float64(32)); !reflect.DeepEqual(resolved, got) {
		t.Fatal("configuration provenance did not converge", resolved, got)
	}

	before := b.Run(t, "sync", "status", "--json").Success(t)
	catalog := filepath.Join(t.TempDir(), "catalog")
	git(t, a, "clone", "--branch", "ctxferry-v1", remote, catalog)
	path := "records/" + projectID[:2] + "/" + projectID + ".json"
	original := git(t, a, "-C", catalog, "show", "HEAD:"+path)
	ambiguous := strings.Replace(original, `"agent.timeout":`, `"agent.timeout": 5, "agent.timeout":`, 1)
	if ambiguous == original {
		t.Fatal("missing field in fixture")
	}
	if err := os.WriteFile(filepath.Join(catalog, path), []byte(ambiguous), 0600); err != nil {
		t.Fatal(err)
	}
	git(t, a, "-C", catalog, "add", "--", path)
	git(t, a, "-C", catalog, "commit", "-m", "Introduce ambiguous configuration fixture")
	git(t, a, "-C", catalog, "push", "origin", "ctxferry-v1")
	invalid := b.Run(t, "sync", "--json")
	failure(t, invalid, "incomplete")
	if !strings.Contains(invalid.Stderr, "multiple candidates") {
		t.Fatal(invalid)
	}
	after := b.Run(t, "sync", "status", "--json").Success(t)
	if string(after.Data["head"]) != string(before.Data["head"]) || string(after.Data["state"]) != `"incomplete"` {
		t.Fatal("invalid configuration advanced the baseline", after)
	}
	effectiveField(t, explain(t, b), "agent.timeout", "project", float64(32))
}
