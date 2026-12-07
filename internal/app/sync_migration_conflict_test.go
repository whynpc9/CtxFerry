package app

import (
	"bytes"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Two devices that migrate one published record get the same revision, but
// may fold different legacy data into it.
func TestSameRevisionWithDifferentContentConflicts(t *testing.T) {
	const id, project = "0a1b2c3d-0000-4000-8000-000000000001", "0a1b2c3d-0000-4000-8000-000000000002"
	record := func(device string, endpoints ...string) []byte {
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: "resource", WorkspaceID: "0a1b2c3d-0000-4000-8000-000000000003",
			Scope: Scope{"project", project}, Revision: "0a1b2c3d-0000-4000-8000-0000000000a1", PreviousRevision: "0a1b2c3d-0000-4000-8000-0000000000a0",
			OperationID: "0a1b2c3d-0000-4000-8000-0000000000a2", Policy: Policy{"shared", "full"},
			Payload: ResourceSpec{Identity: "db", Endpoints: endpoints, Tags: []string{}, Attributes: map[string]string{}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		b, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	base := record("0a1b2c3d-0000-4000-8000-0000000000d0", "tcp://old.internal:5432")
	path := recordPath(id)

	// The same content stamped by another device is already published.
	remote := map[string][]byte{path: record("0a1b2c3d-0000-4000-8000-0000000000d1", "tcp://db.internal:5432")}
	ops := []operation{{id: id, base: base, proposed: record("0a1b2c3d-0000-4000-8000-0000000000d2", "tcp://db.internal:5432"), op: "op"}}
	merged, _, conflicts, _, err := planOperations(remote, nil, ops)
	if err != nil || conflicts[id] || !bytes.Equal(merged[path], remote[path]) {
		t.Fatalf("same content: conflicts %v, err %v, kept remote %v", conflicts, err, bytes.Equal(merged[path], remote[path]))
	}

	// Different content under the same revision must not overwrite either.
	ops[0].proposed = record("0a1b2c3d-0000-4000-8000-0000000000d2", "tcp://other.internal:5432")
	merged, _, conflicts, _, err = planOperations(remote, nil, ops)
	if err != nil || !conflicts[id] || !bytes.Equal(merged[path], remote[path]) {
		t.Fatalf("different content: conflicts %v, err %v", conflicts, err)
	}
}

// Two devices that create one document name concurrently publish only the
// first; the second creation is held instead of publishing a duplicate.
func TestConcurrentDocumentCreationsDoNotPublishDuplicates(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	second := joinWorkspace(t, remote)
	putShared(t, first, "runbook", "", "from first")
	putShared(t, second, "runbook", "", "from second")
	if r, err := first.Sync(t.Context()); err != nil || r.State != "synced" {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	r, err := second.Sync(t.Context())
	if err != nil || r.State != "pending" || r.Pending != 1 {
		t.Fatalf("second sync must hold its creation: %+v %v", r, err)
	}
	named := 0
	for path, b := range remote.commits[remote.heads["main"]].files {
		if rec, err := decodeRecord(b); err == nil && strings.HasPrefix(path, "records/") && rec.Kind == "context" && rec.Value.Name == "runbook" {
			named++
		}
	}
	if named != 1 {
		t.Fatalf("published %d documents named runbook", named)
	}
}

func TestConcurrentSecretBindingsDoNotPublishDuplicates(t *testing.T) {
	ctx := t.Context()
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	if _, err := first.AddProvider(ctx, "vault", NamedProvider{Provider: "infisical", Method: "token"}); err != nil {
		t.Fatal(err)
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("publish provider: %+v %v", r, err)
	}
	second := joinWorkspace(t, remote)
	for _, a := range []App{first, second} {
		in := SecretBindInput{Alias: "api", From: "infisical://vault/team/dev#API_KEY"}
		if _, err := a.BindSecret(ctx, "shared", "", in); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	r, err := second.Sync(ctx)
	if err != nil || r.State != "pending" || r.Pending != 1 {
		t.Fatalf("second sync must hold its binding: %+v %v", r, err)
	}
	bound := 0
	for path, b := range remote.commits[remote.heads["main"]].files {
		if rec, err := decodeRecord(b); err == nil && strings.HasPrefix(path, "records/") && rec.Kind == secretBindingKind && rec.SecretBinding.Alias == "api" {
			bound++
		}
	}
	if bound != 1 {
		t.Fatalf("published %d bindings for the alias api", bound)
	}
}

// Converted legacy aliases can already share one alias in a published
// snapshot. That snapshot stays valid, and editing one of them adds no new
// collision, so the edit is not held.
func TestPublishedDuplicateBindingsStayEditable(t *testing.T) {
	ctx := t.Context()
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	if _, err := first.AddProvider(ctx, "vault", NamedProvider{Provider: "infisical", Method: "token"}); err != nil {
		t.Fatal(err)
	}
	bound, err := first.BindSecret(ctx, "shared", "", SecretBindInput{Alias: "api", From: "infisical://vault/team/dev#API_KEY"})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("publish binding: %+v %v", r, err)
	}
	head := remote.heads["main"]
	files := maps.Clone(remote.commits[head].files)
	var duplicate map[string]any
	if err := json.Unmarshal(files[recordPath(bound.Binding.ID)], &duplicate); err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	duplicate["id"], duplicate["revision"], duplicate["operationId"] = id, uuid.NewString(), uuid.NewString()
	raw, _ := json.Marshal(duplicate)
	files[recordPath(id)] = raw
	staged, err := remote.Stage(ctx, files, head)
	if err != nil {
		t.Fatal(err)
	}
	remote.heads["main"] = staged
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("a snapshot with duplicate legacy aliases: %+v %v", r, err)
	}
	if _, err := first.BindSecret(ctx, "shared", "", SecretBindInput{Alias: "api", From: "infisical://vault/team/dev#OTHER_KEY"}); err != nil {
		t.Fatal(err)
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" || r.Pending != 0 {
		t.Fatalf("editing a published duplicate must publish: %+v %v", r, err)
	}
}

// A Profile template names a Resource. When this device's definition of
// that Resource is held, the Profile that names it is held with it rather
// than published against another device's Resource.
func TestHeldResourceHoldsTheProfileNamingIt(t *testing.T) {
	ctx := t.Context()
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	second := joinWorkspace(t, remote)
	for i, a := range []App{first, second} {
		in := ResourceInput{Name: "db", Purpose: "Database", Endpoints: []string{"tcp://db" + string(rune('a'+i)) + ".internal:5432"}}
		if _, err := a.AddResource(ctx, "shared", "", in); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := second.ChangeProfile(ctx, "shared", "", "dev", ProfileChange{Create: true, SetEnv: map[string]string{"DATABASE_URL": "{{res.db.url}}"}}); err != nil {
		t.Fatal(err)
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	if r, err := second.Sync(ctx); err != nil || r.State != "pending" {
		t.Fatalf("second sync must hold its Resource: %+v %v", r, err)
	}
	for path, b := range remote.commits[remote.heads["main"]].files {
		if rec, err := decodeRecord(b); err == nil && strings.HasPrefix(path, "records/") && rec.Kind == "configuration" && len(rec.Config.Env) > 0 {
			t.Fatalf("the Profile naming the held Resource was published: %s", b)
		}
	}
}

// A checkout is identified by remote and subdir. Two devices that give one
// pair to different Projects concurrently publish only the first.
func TestConcurrentProjectsDoNotShareARemote(t *testing.T) {
	ctx := t.Context()
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	second := joinWorkspace(t, remote)
	for _, x := range []struct {
		a    App
		slug string
	}{{first, "alpha"}, {second, "beta"}} {
		if _, err := x.a.BindProject(ctx, t.TempDir(), x.slug); err != nil {
			t.Fatal(err)
		}
		if _, err := x.a.ChangeProject(ctx, x.slug, "", ProjectChange{AddRemote: "https://github.com/team/app.git"}); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := first.Sync(ctx); err != nil || r.State != "synced" {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	r, err := second.Sync(ctx)
	if err != nil || r.State != "pending" {
		t.Fatalf("second sync must hold its Project: %+v %v", r, err)
	}
	using := 0
	for path, b := range remote.commits[remote.heads["main"]].files {
		if rec, err := decodeRecord(b); err == nil && strings.HasPrefix(path, "records/") && rec.Kind == "project" && slices.Contains(rec.Project.Remotes, "github.com/team/app") {
			using++
		}
	}
	if using != 1 {
		t.Fatalf("%d published Projects use the remote", using)
	}
}
