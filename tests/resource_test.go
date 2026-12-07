package tests

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/cli"
	"github.com/whynpc9/CtxFerry/internal/store"
	"github.com/whynpc9/CtxFerry/internal/testcli"
)

// addResource adds a named Resource; storage local-only adds it with --local.
func addResource(t *testing.T, h *testcli.Harness, name, purpose, storage string, extra ...string) testcli.Result {
	t.Helper()
	args := []string{"resource", "add", name, "--purpose", purpose, "--json"}
	if storage == "local-only" {
		args = append(args, "--local")
	}
	return h.Run(t, append(args, extra...)...)
}

func resourceString(t *testing.T, r testcli.Response, key string) string {
	t.Helper()
	var value string
	if err := json.Unmarshal(r.Data[key], &value); err != nil {
		var nested struct{ Resource map[string]any }
		raw, _ := json.Marshal(r.Data)
		if json.Unmarshal(raw, &nested) == nil && nested.Resource != nil {
			if v, ok := nested.Resource[key].(string); ok {
				return v
			}
		}
		t.Fatal(key, err, r.Data)
	}
	return value
}

func TestResourceEndpointsAndOverridesAcrossDevices(t *testing.T) {
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote := syncHarness(t, &metadata)
	bind := func(h *testcli.Harness) {
		t.Helper()
		h.Run(t, "project", "bind", ".", "--project", "checkout", "--json").Success(t)
	}
	putDoc(t, a, "existing-notes", "older document").Success(t)
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b := joinDevice(t, a, true)
	bind(b)
	b.Run(t, "sync", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	originalHead := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")

	for _, endpoint := range []string{"postgres://user:secret@db.example.com:5432", "http://user:secret@db.example.com/",
		"mysql://db.example.com/app?password=secret", "https://api.example.com/v1#secret", "file:///etc/app.db"} {
		r := addResource(t, a, "rejected", "invalid endpoint", "shared", "--endpoint", endpoint)
		failure(t, r, "invalid-endpoint")
		if strings.Contains(r.Stdout+r.Stderr, "user:secret") {
			t.Fatal("rejected credentials echoed")
		}
	}
	local := addResource(t, a, "private-local-service", "local development", "local-only", "--endpoint", "tcp://127.0.0.1:7000").Success(t)
	server := addResource(t, a, "mysql", "Local MySQL", "shared", "--endpoint", "mysql://root@127.0.0.1:3306", "--attr", "charset=utf8mb4").Success(t)
	registered := addResource(t, a, "sakila", "Sample database", "shared", "--parent", "mysql", "--endpoint", "sakila").Success(t)
	resource := obj(t, registered, "resource")
	id := resource["id"].(string)
	if resource["endpoint"] != "/sakila" || resource["parentId"] != resourceString(t, server, "id") {
		t.Fatal(registered)
	}
	inspect := func(h *testcli.Harness, name string) map[string]any {
		t.Helper()
		return obj(t, h.Run(t, "resource", "inspect", name, "--json").Success(t), "endpoint")
	}
	if e := inspect(a, "sakila"); e["status"] != "resolved" || e["source"] != "parent" || e["uri"] != "mysql://root@127.0.0.1:3306/sakila" {
		t.Fatal(e)
	}
	// This device reaches the server through a forwarded port.
	a.Run(t, "resource", "override", "mysql", "mysql://root@127.0.0.1:13306", "--json").Success(t)
	if e := inspect(a, "sakila"); e["source"] != "parent-override" || e["uri"] != "mysql://root@127.0.0.1:13306/sakila" {
		t.Fatal(e)
	}
	failure(t, a.Run(t, "resource", "override", "mysql", "mysql://root:pw@127.0.0.1:13306", "--json"), "invalid-endpoint")
	failure(t, a.Run(t, "resource", "override", "mysql", "--clear", "mysql://x@y", "--json"), "usage")
	if list := a.Run(t, "resource", "list", "--json").Success(t); !strings.Contains(string(list.Data["resources"]), "Sample database") {
		t.Fatal(list)
	}

	a.Run(t, "sync", "--json").Success(t)
	head := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	path := "records/" + id[:2] + "/" + id + ".json"
	diff := strings.Fields(git(t, a, "--git-dir", remote, "diff", "--name-only", originalHead, head))
	if len(diff) != 2 || !slices.Contains(diff, path) {
		t.Fatal("unexpected published changes", diff)
	}
	for _, p := range diff {
		raw := git(t, a, "--git-dir", remote, "show", head+":"+p)
		for _, sentinel := range []string{"13306", "private-local-service", resourceString(t, local, "id"), "override"} {
			if strings.Contains(raw, sentinel) {
				t.Fatal("device-local data published", sentinel)
			}
		}
	}
	raw := git(t, a, "--git-dir", remote, "show", head+":"+path)
	b.Run(t, "sync", "--json").Success(t)
	failure(t, b.Run(t, "resource", "inspect", "private-local-service", "--json"), "resource-not-found")
	if e := inspect(b, "sakila"); e["source"] != "parent" || e["uri"] != "mysql://root@127.0.0.1:3306/sakila" {
		t.Fatal("another device's override applied", e)
	}
	a.Run(t, "resource", "override", "mysql", "--clear", "--json").Success(t)
	if e := inspect(a, "sakila"); e["source"] != "parent" {
		t.Fatal(e)
	}
	a.Run(t, "sync", "--json").Success(t)
	if got := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1"); got != head {
		t.Fatal("an override change published a commit", got)
	}

	// A shared Resource must reference a live Project in the same snapshot.
	catalog := filepath.Join(t.TempDir(), "catalog")
	git(t, a, "clone", "--branch", "ctxferry-v1", remote, catalog)
	var record map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &record); err != nil {
		t.Fatal(err)
	}
	record["scope"] = json.RawMessage(`{"kind":"project","id":"00000000-0000-4000-8000-000000000001"}`)
	orphan, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(catalog, filepath.FromSlash(path)), orphan, 0600); err != nil {
		t.Fatal(err)
	}
	git(t, a, "-C", catalog, "add", "--", path)
	git(t, a, "-C", catalog, "commit", "-m", "Orphan Resource")
	git(t, a, "-C", catalog, "push", "origin", "ctxferry-v1")
	before := inspect(b, "sakila")
	failure(t, b.Run(t, "sync", "--json"), "incomplete")
	if !reflect.DeepEqual(before, inspect(b, "sakila")) {
		t.Fatal("invalid snapshot changed the installed Resource")
	}
}

func TestResourceWithoutEndpoint(t *testing.T) {
	h := contextHarness(t)
	addResource(t, h, "api", "Upstream API", "local-only").Success(t)
	if e := obj(t, h.Run(t, "resource", "inspect", "api", "--json").Success(t), "endpoint"); e["status"] != "missing" {
		t.Fatal(e)
	}
	h.Run(t, "resource", "override", "api", "https://api.example.com", "--json").Success(t)
	if e := obj(t, h.Run(t, "resource", "inspect", "api", "--json").Success(t), "endpoint"); e["status"] != "resolved" || e["source"] != "override" {
		t.Fatal(e)
	}
	// The retired commands and flags are gone.
	for _, args := range [][]string{{"resource", "check", "api"}, {"resource", "route", "api", "x:1"}, {"resource", "list", "--tag", "x"},
		{"resource", "add", "x", "--requires-tag", "vpn"}} {
		failure(t, h.Run(t, append(args, "--json")...), "usage")
	}
}

func TestResourceHierarchyAndTypedEndpoints(t *testing.T) {
	h := contextHarness(t)
	addResource(t, h, "pg", "Postgres server", "shared", "--endpoint", "postgres://app@db.example.com").Success(t)
	child := addResource(t, h, "app-db", "Application database", "shared", "--parent", "pg", "--attr", "database=app").Success(t)
	if obj(t, child, "resource")["parentId"] == "" {
		t.Fatal(child)
	}
	// A child without an endpoint inherits its parent's; default ports fill in.
	detail := h.Run(t, "resource", "inspect", "app-db", "--json").Success(t)
	if e := obj(t, detail, "endpoint"); e["status"] != "resolved" || e["uri"] != "postgres://app@db.example.com" ||
		obj(t, detail, "parent")["identity"] != "pg" {
		t.Fatal(detail)
	}
	// No grandchildren, and the parent must exist.
	failure(t, addResource(t, h, "deep", "x", "shared", "--parent", "app-db"), "invalid-resource")
	failure(t, addResource(t, h, "orphan", "x", "shared", "--parent", "absent"), "resource-not-found")
	for _, endpoint := range []string{"https://api.example.com/v1", "unix:///var/run/docker.sock", "file://fixtures/data.json", "sqlite://fixtures/app.db",
		"local-tcp://127.0.0.1:8080", "dm://SYSDBA@10.0.0.5:5236", "redis://cache.internal", "localhost:5432"} {
		addResource(t, h, "typed", "typed endpoint", "shared", "--endpoint", endpoint).Success(t)
	}
	addResource(t, h, "tcp", "raw", "shared", "--endpoint", "tcp://db.example.com:1").Success(t)
	failure(t, addResource(t, h, "bad", "x", "shared", "--parent", "tcp", "--endpoint", "/app"), "invalid-endpoint")
	failure(t, addResource(t, h, "bad", "x", "shared", "--endpoint", "/app"), "invalid-endpoint")
	failure(t, addResource(t, h, "bad", "x", "shared", "--endpoint", "file:///etc/passwd"), "invalid-endpoint")
	failure(t, addResource(t, h, "bad", "x", "shared", "--attr", "password=postgres://u:hunter2@db/x"), "secret-detected")
}

// Every attribute fits its own limit, but JSON escapes each "<" as \u003c,
// so the encoded record would exceed what a published record may hold.
func TestResourceAddRefusesARecordTooLargeToPublish(t *testing.T) {
	h := contextHarness(t)
	var args []string
	for i := range 64 {
		args = append(args, "--attr", "k"+string(rune('a'+i%26))+string(rune('a'+i/26))+"="+strings.Repeat("<", 1024))
	}
	// This fixture exceeds the Windows process command-line limit.
	t.Chdir(h.Dir)
	var stdout, stderr bytes.Buffer
	wide := append([]string{"--data-dir", h.DataDir, "resource", "add", "wide", "--purpose", "Too wide to publish", "--json"}, args...)
	code := cli.RunWithServices(t.Context(), wide, &stdout, &stderr, cli.Services{})
	failure(t, testcli.Result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: code}, "size-limit")
	if r := h.Run(t, "resource", "inspect", "wide", "--json"); r.ExitCode == 0 {
		t.Fatal("the oversized Resource was stored")
	}
	addResource(t, h, "narrow", "Fits", "shared", args[:8]...).Success(t)
}

// textField returns the rest of the first line that starts with prefix.
func textField(text, prefix string) string {
	for _, line := range strings.SplitAfter(text, "\n") {
		if rest, ok := strings.CutPrefix(line, prefix); ok {
			return rest
		}
	}
	return ""
}

// A parent with a path-only child keeps a service URI endpoint, shared or
// overridden on this device, so the child still resolves.
func TestParentEndpointKeepsPathOnlyChildrenResolvable(t *testing.T) {
	h := contextHarness(t)
	addResource(t, h, "dm", "Dameng", "shared", "--endpoint", "dm://SYSDBA@10.0.0.5:5236").Success(t)
	addResource(t, h, "biz", "Business schema", "shared", "--parent", "dm", "--endpoint", "/DMR_BIZ").Success(t)
	failure(t, addResource(t, h, "dm", "Dameng", "shared", "--endpoint", "tcp://localhost:13306"), "invalid-endpoint")
	failure(t, h.Run(t, "resource", "override", "dm", "tcp://localhost:13306", "--json"), "invalid-endpoint")
	h.Run(t, "resource", "override", "dm", "dm://SYSDBA@127.0.0.1:15236", "--json").Success(t)
	h.Run(t, "resource", "list", "--json").Success(t)
}

// A new path-only child joins the parent's endpoint on this device, which an
// override replaces; a child another device's override cannot take is
// reported on that Resource instead of failing every Resource read.
func TestPathOnlyChildRespectsTheParentOverride(t *testing.T) {
	h := contextHarness(t)
	addResource(t, h, "dm", "Dameng", "shared", "--endpoint", "dm://SYSDBA@10.0.0.5:5236").Success(t)
	h.Run(t, "resource", "override", "dm", "tcp://localhost:13306", "--json").Success(t)
	failure(t, addResource(t, h, "biz", "Business schema", "shared", "--parent", "dm", "--endpoint", "/DMR_BIZ"), "invalid-endpoint")
	h.Run(t, "resource", "override", "dm", "--clear", "--json").Success(t)
	addResource(t, h, "biz", "Business schema", "shared", "--parent", "dm", "--endpoint", "/DMR_BIZ").Success(t)

	// As if another device's override reached this one first.
	parent := obj(t, h.Run(t, "resource", "inspect", "dm", "--json").Success(t), "resource")["id"].(string)
	db, err := sql.Open("sqlite", store.Path(h.DataDir))
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO resource_overrides(resource_id,device_id,endpoint) SELECT ?,id,'tcp://localhost:13306' FROM device`, parent)
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	h.Run(t, "resource", "list", "--json").Success(t)
	endpoint := obj(t, h.Run(t, "resource", "inspect", "biz", "--json").Success(t), "endpoint")
	if endpoint["status"] != "invalid" || endpoint["problem"] == "" || endpoint["uri"] != nil {
		t.Fatalf("endpoint of a child the parent override cannot take: %v", endpoint)
	}
	// The agent landing page lists no endpoint for it either.
	var index []struct{ Identity, Endpoint string }
	if err := json.Unmarshal(h.Run(t, "context", "show", "--json").Success(t).Data["resources"], &index); err != nil {
		t.Fatal(err)
	}
	for _, r := range index {
		if r.Identity == "biz" && r.Endpoint != "" {
			t.Fatalf("context show lists an unusable endpoint: %+v", r)
		}
	}
}
