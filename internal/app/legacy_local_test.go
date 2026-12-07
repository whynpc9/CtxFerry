package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// v14Local builds a v14 catalog whose device kept per-checkout local overrides.
func v14Local(t *testing.T, payloads ...string) string {
	t.Helper()
	const device, project = "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'8b2a1c3e-0000-4000-8000-000000000003','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%[1]s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%[2]s','api','2026-01-01T00:00:00Z');`, device, project)
	for i, values := range payloads {
		data += fmt.Sprintf(`
INSERT INTO local_configurations VALUES('%s','%s','/checkout/%d','{"values":%s,"updatedAt":"2026-01-0%dT00:00:00Z","revision":"8b2a1c3e-0000-4000-8000-00000000001%d"}');`,
			device, project, i, values, i+1, i)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestV15KeepsLocalOverrides(t *testing.T) {
	root := v14Local(t, `{"workflow.test":"go test","env.LOG_LEVEL":"debug"}`, `{"workflow.test":"go test","agent.model":"fast"}`)
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	v, found, err := loadLocalConfiguration(t.Context(), db, "8b2a1c3e-0000-4000-8000-000000000001")
	if err != nil || !found {
		t.Fatalf("local configuration: %v %v", found, err)
	}
	want := map[string]string{"workflow.test": `"go test"`, "env.LOG_LEVEL": `"debug"`, "agent.model": `"fast"`}
	if len(v.Values) != len(want) {
		t.Fatalf("values: %s", v.Values)
	}
	for key, raw := range want {
		if !sameJSON(v.Values[key], json.RawMessage(raw)) {
			t.Fatalf("%s: %s", key, v.Values[key])
		}
	}
	if v.UpdatedAt != "2026-01-02T00:00:00Z" {
		t.Fatalf("updatedAt: %s", v.UpdatedAt)
	}
}

func TestV15RefusesConflictingLocalOverrides(t *testing.T) {
	root := v14Local(t, `{"workflow.test":"go test"}`, `{"workflow.test":"make test"}`)
	if db, err := store.Open(t.Context(), root, false); !errors.Is(err, store.ErrMigrationRequired) {
		if db != nil {
			db.Close()
		}
		t.Fatalf("conflicting overrides: %v", err)
	}
}

func TestLegacyDocNamesDoNotCollide(t *testing.T) {
	a := legacyDocName("Setup guide", "0a1b2c3d-0000-4000-8000-000000000001")
	b := legacyDocName("Setup-guide", "9f8e7d6c-0000-4000-8000-000000000002")
	if a != "setup-guide-0a1b2c3d" || b != "setup-guide-9f8e7d6c" {
		t.Fatalf("names: %s %s", a, b)
	}
	long := legacyDocName(strings.Repeat("word ", 30), "0a1b2c3d-0000-4000-8000-000000000001")
	for _, name := range []string{a, b, long, legacyDocName("???", "0a1b2c3d-0000-4000-8000-000000000001")} {
		if !validDocName(name) {
			t.Errorf("invalid name %q", name)
		}
	}
}

// Two documents whose titles slug alike stay addressable after the upgrade.
func TestV15MigratedDocumentsStayAddressable(t *testing.T) {
	const workspace, device, project = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%[1]s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%[2]s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%[3]s','api','2026-01-01T00:00:00Z');`, workspace, device, project)
	ids := map[string]string{"0a1b2c3d-0000-4000-8000-000000000001": "Setup guide", "9f8e7d6c-0000-4000-8000-000000000002": "Setup-guide\tv2"}
	// The old writer accepted summaries up to the metadata limit.
	long := strings.Repeat("s", 5000)
	for id, title := range ids {
		raw, _ := json.Marshal(legacyContext{SchemaVersion: 1, ID: id, Kind: "context", WorkspaceID: workspace, Scope: Scope{"project", project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000000a1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000a2", DeviceID: device,
			Title: title, UpdatedAt: "2026-01-01T00:00:00Z", Freshness: "current", Policy: Policy{"shared", "full"}, Summary: &long})
		data += fmt.Sprintf("\nINSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','context','%s');\nINSERT INTO context_bodies VALUES('%s','body of %s');",
			id, project, raw, id, title)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for id, title := range ids {
		d, body, err := findContext(t.Context(), db, Scope{"project", project}, legacyDocName(title, id))
		if err != nil || d.ID != id || body != "body of "+title {
			t.Fatalf("%s: %+v %q %v", title, d, body, err)
		}
		// The converted record passes the rules snapshot validation applies.
		if !fieldText(d.Title) || d.Summary == nil || !plainText(*d.Summary, 4096) {
			t.Fatalf("unpublishable migrated document: %q, summary %d bytes", d.Title, len(*d.Summary))
		}
	}
}

func TestLegacyTitleAndSummaryFitCurrentRules(t *testing.T) {
	for _, title := range []string{"Setup\tguide", "a\nb", "\x01", strings.Repeat("界", 400)} {
		if got := legacyTitle(title); !fieldText(got) {
			t.Errorf("legacyTitle(%q) = %q", title, got)
		}
	}
	if legacyTitle("Setup\tguide") != "Setup guide" || legacyTitle("Runbook") != "Runbook" {
		t.Error("legacyTitle must keep valid titles and join whitespace")
	}
	for _, summary := range []string{strings.Repeat("界", 2000), "ok\x00\n", string([]byte{0xff}) + "x"} {
		if got := legacySummary(&summary); !plainText(*got, 4096) {
			t.Errorf("legacySummary(%q) not plain text of at most 4096 bytes", summary[:min(len(summary), 20)])
		}
	}
	if keep := "line\n\tindent"; *legacySummary(&keep) != keep {
		t.Error("legacySummary changed a valid summary")
	}
}

func TestLegacySlugStaysWithin63Bytes(t *testing.T) {
	for _, in := range []string{strings.Repeat("a", 62) + " b", strings.Repeat("a", 63) + "b", strings.Repeat("ab ", 40), strings.Repeat("a", 61) + " bc"} {
		if got := legacySlug(in); len(got) > 63 || !resourceName.MatchString(got) {
			t.Errorf("legacySlug(%q) = %q (%d bytes)", in, got, len(got))
		}
	}
	if got := legacySlug(strings.Repeat("a", 61) + " b"); got != strings.Repeat("a", 61)+"-b" {
		t.Errorf("a separator that fits was dropped: %q", got)
	}
}

// v14Profile builds a v14 catalog whose Profile maps n Task credential
// requirements to one SecretBinding.
func v14Profile(t *testing.T, n int) string {
	t.Helper()
	const workspace, device, project = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	const binding, task = "8b2a1c3e-0000-4000-8000-0000000000b1", "8b2a1c3e-0000-4000-8000-0000000000c1"
	env := publishedEnvelope{SchemaVersion: 1, ID: binding, Kind: secretBindingKind, WorkspaceID: workspace, Scope: Scope{"project", project},
		Revision: "8b2a1c3e-0000-4000-8000-0000000000b2", OperationID: "8b2a1c3e-0000-4000-8000-0000000000b3", Policy: Policy{"shared", "reference"},
		Payload: map[string]any{"alias": "api", "resourceId": "", "purpose": "API", "providerProfile": map[string]string{"provider": "infisical", "name": "team", "method": "personal"},
			"locator": map[string]string{"projectId": "backend", "environment": "dev", "path": "/", "key": "API_KEY"}}}
	env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
	bindingRaw, _ := json.Marshal(env)
	var reqs, mappings []map[string]string
	for i := range n {
		name := fmt.Sprintf("req%d", i)
		reqs = append(reqs, map[string]string{"name": name, "env": fmt.Sprintf("KEY_%d", i)})
		mappings = append(mappings, map[string]string{"taskId": task, "requirement": name, "bindingId": binding})
	}
	taskRaw, _ := json.Marshal(map[string]any{"payload": map[string]any{"credentialRequirements": reqs}})
	configRaw, _ := json.Marshal(map[string]any{"profile": "dev", "values": map[string]any{}, "updatedAt": "2026-01-01T00:00:00Z",
		"revision": "8b2a1c3e-0000-4000-8000-0000000000e1", "secretMappings": mappings})
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%s','api','2026-01-01T00:00:00Z');
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','%s','%s');
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','task','%s');
INSERT INTO configurations VALUES('8b2a1c3e-0000-4000-8000-0000000000e2','%s','%s');`,
		workspace, device, project, binding, project, secretBindingKind, bindingRaw, task, project, taskRaw, project, configRaw)
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestV15ConvertsTaskMappingsWithinProfileLimits(t *testing.T) {
	db, err := store.Open(t.Context(), v14Profile(t, 3), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var raw string
	if err := db.QueryRow("SELECT payload FROM configurations WHERE id='8b2a1c3e-0000-4000-8000-0000000000e2'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var v configuration
	if err := json.Unmarshal([]byte(raw), &v); err != nil || len(v.Env) != 3 || v.Env["KEY_0"] != "{{secret.api}}" {
		t.Fatalf("converted Profile env: %s %v", raw, err)
	}
}

func TestV15RefusesProfilesBeyondTheEnvLimit(t *testing.T) {
	db, err := store.Open(t.Context(), v14Profile(t, 129), false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("129 mapped variables: %v", err)
	}
}

// Distinct legacy identities that slug alike stay distinct, and a valid one
// keeps its name.
func TestV15KeepsLegacyResourceNamesDistinct(t *testing.T) {
	const workspace, device, project = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%s','api','2026-01-01T00:00:00Z');`, workspace, device, project)
	ids := map[string]string{"0a1b2c3d-0000-4000-8000-000000000001": "db.dev", "9f8e7d6c-0000-4000-8000-000000000002": "db-dev"}
	for id, identity := range ids {
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: "resource", WorkspaceID: workspace, Scope: Scope{"project", project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000000a1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000a2", Policy: Policy{"shared", "full"},
			Payload: legacyResource{Identity: identity, Kind: "postgres", Stage: "dev", Purpose: "Database", Endpoints: []string{"db.internal:5432"}, Platforms: []string{}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		raw, _ := json.Marshal(env)
		data += fmt.Sprintf("\nINSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','resource','%s');", id, project, raw)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	resources, err := projectResources(t.Context(), db, project)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, r := range resources {
		names[r.ID] = r.Identity
	}
	if names["0a1b2c3d-0000-4000-8000-000000000001"] != "db-dev-0a1b2c3d" || names["9f8e7d6c-0000-4000-8000-000000000002"] != "db-dev" {
		t.Fatalf("migrated names: %v", names)
	}
	for _, name := range []string{"db-dev", "db-dev-0a1b2c3d"} {
		if _, err := findResource(resources, name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

// v14Memberships builds a v14 Project with one membership per subdirectory,
// each in its own repository.
func v14Memberships(t *testing.T, subdirs ...string) string {
	t.Helper()
	data := `INSERT INTO workspace(singleton,id,created_at) VALUES(1,'8b2a1c3e-0000-4000-8000-000000000003','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'8b2a1c3e-0000-4000-8000-000000000001','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('8b2a1c3e-0000-4000-8000-000000000002','api','2026-01-01T00:00:00Z');`
	for i, subdir := range subdirs {
		data += fmt.Sprintf(`
INSERT INTO repositories VALUES('repo-%[1]d','2026-01-01T00:00:00Z');
INSERT INTO repository_aliases VALUES('repo-%[1]d','github.com/team/repo%[1]d');
INSERT INTO memberships VALUES('membership-%[1]d','8b2a1c3e-0000-4000-8000-000000000002','repo-%[1]d','%[2]s');`, i, subdir)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestV15KeepsASubdirectoryMembershipsShare(t *testing.T) {
	db, err := store.Open(t.Context(), v14Memberships(t, "src", "src"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var subdir, remotes string
	if err := db.QueryRow("SELECT subdir,remotes FROM projects").Scan(&subdir, &remotes); err != nil {
		t.Fatal(err)
	}
	if subdir != "src" || !strings.Contains(remotes, "repo0") || !strings.Contains(remotes, "repo1") {
		t.Fatalf("migrated Project: subdir %q, remotes %s", subdir, remotes)
	}
}

func TestV15RefusesMembershipsWithDifferentSubdirectories(t *testing.T) {
	db, err := store.Open(t.Context(), v14Memberships(t, "src", "."), false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("memberships at src and the root: %v", err)
	}
}
