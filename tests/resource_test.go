package tests

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/cli"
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

func TestResourceRoutesAndObservationsAcrossDevices(t *testing.T) {
	var metadata atomic.Value
	metadata.Store(privateMetadata)
	a, remote := syncHarness(t, &metadata)
	bind := func(h *testcli.Harness) {
		t.Helper()
		h.Run(t, "project", "bind", ".", "--project", "checkout", "--json").Success(t)
	}
	putDoc(t, a, "existing-notes", "older document").Success(t)
	a.Run(t, "device", "tag", "add", "dev-vpn", "--json").Success(t)
	enableSync(t, a)
	a.Run(t, "sync", "init", "--preview", previewSync(t, a), "--json").Success(t)
	b := joinDevice(t, a, true)
	bind(b)
	b.Run(t, "context", "get", "existing-notes", "--json").Success(t)
	b.Run(t, "device", "tag", "add", "dev-vpn", "--json").Success(t)
	b.Run(t, "sync", "--json").Success(t)
	a.Run(t, "sync", "--json").Success(t)
	originalHead := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")

	listener, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	address := listener.Addr().String()
	for _, endpoint := range []string{address, "127.0.0.1.:5432", "[::ffff:127.0.0.1]:5432", "localhost:5432", "postgres://user:secret@db.example.com:5432", "http://user:secret@db.example.com/"} {
		r := addResource(t, a, "rejected", "invalid endpoint", "shared", "--endpoint", endpoint)
		failure(t, r, "invalid-endpoint")
		if strings.Contains(r.Stdout+r.Stderr, "user:secret") {
			t.Fatal("rejected credentials echoed")
		}
	}
	local := addResource(t, a, "private-local-service", "local development", "local-only", "--endpoint", address).Success(t)
	registered := addResource(t, a, "test-db", "Run integration tests", "shared", "--endpoint", "db.example.invalid:5432",
		"--requires-tag", "dev-vpn", "--tag", "postgres", "--attr", "database=app").Success(t)
	configID := fieldID(t, setConfig(t, a, "project", "agent.timeout", "30", "--json"))
	resource := obj(t, registered, "resource")
	id := resource["id"].(string)
	if !reflect.DeepEqual(resource["endpoints"], []any{"tcp://db.example.invalid:5432"}) ||
		!reflect.DeepEqual(resource["requiresTags"], []any{"dev-vpn"}) || !reflect.DeepEqual(resource["attributes"], map[string]any{"database": "app"}) {
		t.Fatal(registered)
	}
	inspect := func(h *testcli.Harness) testcli.Response {
		t.Helper()
		return h.Run(t, "resource", "inspect", "test-db", "--json").Success(t)
	}
	setRoute := func(h *testcli.Harness, args ...string) {
		t.Helper()
		res := h.Run(t, append([]string{"resource", "route", "test-db", "--json"}, args...)...).Success(t)
		if route := obj(t, res, "route"); route["status"] != "resolved" || len(args) == 1 && route["source"] != "device-local" {
			t.Fatal(route)
		}
	}
	if list := a.Run(t, "resource", "list", "--tag", "postgres", "--json").Success(t); !strings.Contains(string(list.Data["resources"]), "Run integration tests") ||
		strings.Contains(string(list.Data["resources"]), "local development") {
		t.Fatal(list)
	}
	if route := obj(t, inspect(a), "route"); route["status"] != "resolved" || route["endpoint"] != "tcp://db.example.invalid:5432" {
		t.Fatal(route)
	}
	setRoute(a, address)
	before := inspect(a)
	if string(before.Data["observations"]) != "[]" {
		t.Fatal(before)
	}
	show := a.Run(t, "context", "show", "--json").Success(t)
	if res := string(show.Data["resources"]); !strings.Contains(res, "Run integration tests") || strings.Contains(res, address) {
		t.Fatal(show)
	}
	// The listener starts open before the read commands. No connection should
	// be queued until an explicit check.
	if err := listener.SetDeadline(time.Now().Add(20 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	conn, err := listener.Accept()
	if err == nil {
		conn.Close()
		t.Fatal("a read or route change connected to the service")
	}
	if timeout, ok := err.(net.Error); !ok || !timeout.Timeout() {
		t.Fatal(err)
	}
	check := func(h *testcli.Harness, status, scopeKind string) testcli.Response {
		t.Helper()
		r := h.Run(t, "resource", "check", "test-db", "--json").Success(t)
		scope := obj(t, r, "scope")
		if resourceString(t, r, "status") != status || resourceString(t, r, "tool") != "tcp-connect" || string(r.Data["serviceVerified"]) != "false" ||
			resourceString(t, r, "resourceId") != id || scope["kind"] != scopeKind || scope["target"] != address ||
			scope["os"] != runtime.GOOS || scope["arch"] != runtime.GOARCH || scope["resourceRevision"] != resource["revision"] {
			t.Fatal(r)
		}
		if _, err := time.Parse(time.RFC3339Nano, resourceString(t, r, "observedAt")); err != nil {
			t.Fatal(err)
		}
		return r
	}
	first := check(a, "reachable", "service-endpoint")
	a.Run(t, "sync", "--json").Success(t)
	head := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1")
	path := "records/" + id[:2] + "/" + id + ".json"
	configPath := "records/" + configID[:2] + "/" + configID + ".json"
	diff := strings.Fields(git(t, a, "--git-dir", remote, "diff", "--name-only", originalHead, head))
	if len(diff) != 2 || !slices.Contains(diff, path) || !slices.Contains(diff, configPath) {
		t.Fatal("unexpected published changes", diff)
	}
	raw := git(t, a, "--git-dir", remote, "show", head+":"+path)
	for _, sentinel := range []string{address, "private-local-service", resourceString(t, local, "id"), resourceString(t, first, "id"), "tcp-connect", "observations", "proxy"} {
		if strings.Contains(raw, sentinel) {
			t.Fatal("device-local data published", sentinel)
		}
	}
	b.Run(t, "sync", "--json").Success(t)
	effectiveField(t, explain(t, b), "agent.timeout", "project", float64(30))
	failure(t, b.Run(t, "resource", "inspect", "private-local-service", "--json"), "resource-not-found")
	onB := inspect(b)
	if obj(t, onB, "route")["status"] != "resolved" || string(onB.Data["observations"]) != "[]" ||
		!reflect.DeepEqual(obj(t, before, "resource"), obj(t, onB, "resource")) {
		t.Fatal(onB)
	}
	// A device without the required tag cannot use the Resource.
	c := joinDevice(t, a, true)
	bind(c)
	detail := c.Run(t, "resource", "inspect", "test-db", "--json").Success(t)
	if route := obj(t, detail, "route"); route["status"] != "device-tag-missing" || !reflect.DeepEqual(route["missingTags"], []any{"dev-vpn"}) {
		t.Fatal(detail)
	}
	failure(t, c.Run(t, "resource", "check", "test-db", "--json"), "device-tag-missing")
	setRoute(b, "--proxy", address)
	second := check(b, "reachable", "proxy-endpoint")
	if resourceString(t, first, "deviceId") == resourceString(t, second, "deviceId") {
		t.Fatal("simulated Devices share an identity")
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	third := check(a, "unreachable", "service-endpoint")
	for _, h := range []*testcli.Harness{b, a} {
		h.Run(t, "sync", "--json").Success(t)
	}
	if got := git(t, a, "--git-dir", remote, "rev-parse", "ctxferry-v1"); got != head {
		t.Fatal("local checks or route facts published a commit", got)
	}
	for _, tc := range []struct {
		h    *testcli.Harness
		want []testcli.Response
	}{{a, []testcli.Response{third, first}}, {b, []testcli.Response{second}}} {
		detail := inspect(tc.h)
		if !reflect.DeepEqual(obj(t, before, "resource"), obj(t, detail, "resource")) {
			t.Fatal("check changed Resource intent", detail)
		}
		var history []map[string]json.RawMessage
		if err := json.Unmarshal(detail.Data["observations"], &history); err != nil || len(history) != len(tc.want) {
			t.Fatalf("wrong history: %s (%v)", detail.Data["observations"], err)
		}
		for i, want := range tc.want {
			if !reflect.DeepEqual(history[i], want.Data) {
				t.Fatal("recorded observation differs from check result", history[i], want)
			}
		}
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
	failure(t, b.Run(t, "sync", "--json"), "incomplete")
	if !reflect.DeepEqual(obj(t, onB, "resource"), obj(t, inspect(b), "resource")) {
		t.Fatal("invalid snapshot changed the installed Resource")
	}
}

func TestResourceRouteConditions(t *testing.T) {
	h := contextHarness(t)
	for _, tc := range []struct {
		name, want string
		args       []string
	}{
		{"gated", "device-tag-missing", []string{"--requires-tag", "no-such-tag"}},
		{"unrouted", "route-missing", nil},
		{"twin", "route-ambiguous", []string{"--endpoint", "localhost:1", "--endpoint", "localhost:2"}},
	} {
		addResource(t, h, tc.name, "Check route conditions", "local-only", tc.args...).Success(t)
		inspected := h.Run(t, "resource", "inspect", tc.name, "--json").Success(t)
		if obj(t, inspected, "route")["status"] != tc.want || string(inspected.Data["observations"]) != "[]" {
			t.Fatal(inspected)
		}
		failure(t, h.Run(t, "resource", "check", tc.name, "--json"), tc.want)
	}
	// A device-local route resolves an ambiguous Resource.
	h.Run(t, "resource", "route", "twin", "localhost:2", "--json").Success(t)
	if route := obj(t, h.Run(t, "resource", "inspect", "twin", "--json").Success(t), "route"); route["status"] != "resolved" {
		t.Fatal(route)
	}
}

func TestResourceHierarchyAndTypedEndpoints(t *testing.T) {
	h := contextHarness(t)
	addResource(t, h, "pg", "Postgres server", "shared", "--endpoint", "tcp://db.example.com:5432").Success(t)
	child := addResource(t, h, "app-db", "Application database", "shared", "--parent", "pg", "--attr", "database=app").Success(t)
	if obj(t, child, "resource")["parentId"] == "" {
		t.Fatal(child)
	}
	// A child without endpoints inherits its parent's route.
	detail := h.Run(t, "resource", "inspect", "app-db", "--json").Success(t)
	if route := obj(t, detail, "route"); route["status"] != "resolved" || route["endpoint"] != "tcp://db.example.com:5432" ||
		obj(t, detail, "parent")["identity"] != "pg" {
		t.Fatal(detail)
	}
	// No grandchildren, and the parent must exist.
	failure(t, addResource(t, h, "deep", "x", "shared", "--parent", "app-db"), "invalid-resource")
	failure(t, addResource(t, h, "orphan", "x", "shared", "--parent", "absent"), "resource-not-found")
	for _, endpoint := range []string{"https://api.example.com/v1", "unix:///var/run/docker.sock", "file://fixtures/data.json", "local-tcp://127.0.0.1:8080"} {
		addResource(t, h, "typed", "typed endpoint", "shared", "--endpoint", endpoint).Success(t)
	}
	failure(t, addResource(t, h, "bad", "x", "shared", "--endpoint", "local-tcp://db.example.com:1"), "invalid-endpoint")
	failure(t, addResource(t, h, "bad", "x", "shared", "--endpoint", "file:///etc/passwd"), "invalid-endpoint")
	failure(t, addResource(t, h, "bad", "x", "shared", "--attr", "password=postgres://u:hunter2@db/x"), "secret-detected")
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

// A checkout-relative endpoint is probed in the Project's checkout, never in
// the caller's working directory.
func TestCheckResolvesRelativeEndpointsInTheCheckout(t *testing.T) {
	h := contextHarness(t)
	checkout := h.Dir
	addResource(t, h, "fixture", "SQLite fixture", "shared", "--endpoint", "file://fixtures/db.sqlite").Success(t)
	slug := obj(t, h.Run(t, "project", "inspect", "--json").Success(t), "project")["slug"].(string)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(outside, "fixtures"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "fixtures", "db.sqlite"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	h.Dir = outside
	check := func() string {
		t.Helper()
		return resourceString(t, h.Run(t, "resource", "check", "fixture", "--project", slug, "--json").Success(t), "status")
	}
	if status := check(); status != "unreachable" {
		t.Fatalf("an unrelated file in the working directory was probed: %s", status)
	}
	if err := os.MkdirAll(filepath.Join(checkout, "fixtures"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkout, "fixtures", "db.sqlite"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if status := check(); status != "reachable" {
		t.Fatalf("the checkout's fixture was not probed: %s", status)
	}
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
