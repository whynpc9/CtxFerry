package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// v14Row is a local override kept before ADR 0002: Project index, checkout
// ("" for the whole Project) and values.
type v14Row struct {
	project  int
	checkout string
	values   string
}

const v14Device = "8b2a1c3e-0000-4000-8000-000000000001"

func v14Project(i int) string { return fmt.Sprintf("8b2a1c3e-0000-4000-8000-00000000000%d", i+2) }

// v14Local builds a v14 catalog with the given number of Projects whose
// device kept the given local overrides.
func v14Local(t *testing.T, projects int, rows ...v14Row) string {
	t.Helper()
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'8b2a1c3e-0000-4000-8000-0000000000ff','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');`, v14Device)
	for i := range projects {
		data += fmt.Sprintf("\nINSERT INTO projects(id,slug,created_at) VALUES('%s','api%d','2026-01-01T00:00:00Z');", v14Project(i), i)
	}
	for i, r := range rows {
		data += fmt.Sprintf(`
INSERT INTO local_configurations VALUES('%s','%s','%s','{"values":%s,"updatedAt":"2026-01-0%dT00:00:00Z","revision":"8b2a1c3e-0000-4000-8000-00000000001%d"}');`,
			v14Device, v14Project(r.project), r.checkout, r.values, i+1, i)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	return root
}

// Local preferences survive both upgrades as a local overlay document. The
// device-local env value has no synced home in v16; the document lists it.
func TestV16KeepsLocalPreferencesAsALocalOverlay(t *testing.T) {
	root := v14Local(t, 2,
		v14Row{0, "", `{"workflow.test":"go test","env.LOG_LEVEL":"debug","agent.model":"fast"}`},
		v14Row{0, "/checkout/0", `{"workflow.test":"go test"}`},
		v14Row{1, "", `{"workflow.test":"go test","env.LOG_LEVEL":"debug","agent.model":"fast"}`})
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	d, body, err := findContext(t.Context(), db, Scope{"workspace", "8b2a1c3e-0000-4000-8000-0000000000ff"}, "local-preferences")
	if err != nil {
		t.Fatal(err)
	}
	if !d.Overlay || d.Policy.Storage != "local-only" || d.UpdatedAt != "2026-01-03T00:00:00Z" {
		t.Fatalf("document: %+v", d)
	}
	for _, want := range []string{"- `workflow.test`: go test", "- `agent.model`: fast", "- `LOG_LEVEL` = `debug`"} {
		if !strings.Contains(body, want) {
			t.Fatalf("body lacks %q:\n%s", want, body)
		}
	}
	for _, id := range []string{v14Project(0), v14Project(1)} {
		if p, err := selectProject(t.Context(), db, id); err != nil || len(p.Env) != 0 {
			t.Fatalf("local env reached a synced Project: %+v %v", p.Env, err)
		}
	}
}

// An override promoted to the device-wide local scope must not reach a
// Project or checkout it did not apply to before.
func TestV15RefusesLocalOverridesThatWouldSpread(t *testing.T) {
	for name, tc := range map[string]struct {
		projects int
		rows     []v14Row
	}{
		"different values": {1, []v14Row{{0, "", `{"workflow.test":"go test"}`}, {0, "/checkout/0", `{"workflow.test":"make test"}`}}},
		"one checkout":     {1, []v14Row{{0, "/checkout/0", `{"env.DB_HOST":"localhost"}`}}},
		"one Project":      {2, []v14Row{{0, "", `{"env.DB_HOST":"localhost"}`}}},
		"key missing in B": {2, []v14Row{{0, "", `{"env.DB_HOST":"localhost","agent.model":"fast"}`}, {1, "", `{"agent.model":"fast"}`}}},
	} {
		db, err := store.Open(t.Context(), v14Local(t, tc.projects, tc.rows...), false)
		if db != nil {
			db.Close()
		}
		if !errors.Is(err, store.ErrMigrationRequired) {
			t.Errorf("%s: %v", name, err)
		}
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
	return v14ProfileBindings(t, n, "api")
}

// v14ProfileBindings builds a v14 Profile whose task maps n requirements onto
// one standalone SecretBinding per alias, in turn. Binding i has the ID
// 8b2a1c3e-0000-4000-8000-0000000000b<i+1>.
func v14ProfileBindings(t *testing.T, n int, aliases ...string) string {
	t.Helper()
	const workspace, device, project = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	const task = "8b2a1c3e-0000-4000-8000-0000000000c1"
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%s','api','2026-01-01T00:00:00Z');`, workspace, device, project)
	var bindings []string
	for i, alias := range aliases {
		binding := fmt.Sprintf("8b2a1c3e-0000-4000-8000-0000000000b%d", i+1)
		bindings = append(bindings, binding)
		env := publishedEnvelope{SchemaVersion: 1, ID: binding, Kind: secretBindingKind, WorkspaceID: workspace, Scope: Scope{"project", project},
			Revision: fmt.Sprintf("8b2a1c3e-0000-4000-8000-0000000001b%d", i+1), OperationID: fmt.Sprintf("8b2a1c3e-0000-4000-8000-0000000002b%d", i+1), Policy: Policy{"shared", "reference"},
			Payload: map[string]any{"alias": alias, "resourceId": "", "purpose": "API", "providerProfile": map[string]string{"provider": "infisical", "name": "team", "method": "personal"},
				"locator": map[string]string{"projectId": "backend", "environment": "dev", "path": "/", "key": "API_KEY"}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		raw, _ := json.Marshal(env)
		data += fmt.Sprintf("\nINSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','%s','%s');", binding, project, secretBindingKind, raw)
	}
	var reqs, mappings []map[string]string
	for i := range n {
		name := fmt.Sprintf("req%d", i)
		reqs = append(reqs, map[string]string{"name": name, "env": fmt.Sprintf("KEY_%d", i)})
		mappings = append(mappings, map[string]string{"taskId": task, "requirement": name, "bindingId": bindings[i%len(bindings)]})
	}
	taskRaw, _ := json.Marshal(map[string]any{"payload": map[string]any{"credentialRequirements": reqs}})
	configRaw, _ := json.Marshal(map[string]any{"profile": "dev", "values": map[string]any{}, "updatedAt": "2026-01-01T00:00:00Z",
		"revision": "8b2a1c3e-0000-4000-8000-0000000000e1", "secretMappings": mappings})
	data += fmt.Sprintf(`
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','task','%s');
INSERT INTO configurations VALUES('8b2a1c3e-0000-4000-8000-0000000000e2','%s','%s');`, task, project, taskRaw, project, configRaw)
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	return root
}

// "db.password" was a valid alias before ADR 0002 and slugs to the still
// valid "db-password". Both keep resolving after the upgrade, each to its own
// binding.
func TestV15KeepsLegacyAliasesDistinct(t *testing.T) {
	db, err := store.Open(t.Context(), v14ProfileBindings(t, 2, "db.password", "db-password"), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := selectProject(t.Context(), db, "8b2a1c3e-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	if env := p.Variants["dev"].Env; env["KEY_0"] != "{{secret.db-password-8b2a1c3e}}" || env["KEY_1"] != "{{secret.db-password}}" {
		t.Fatalf("converted variant env: %v", env)
	}
	bindings, err := projectBindings(t.Context(), db, "8b2a1c3e-0000-4000-8000-000000000002")
	if err != nil {
		t.Fatal(err)
	}
	for alias, id := range map[string]string{"db-password-8b2a1c3e": "8b2a1c3e-0000-4000-8000-0000000000b1", "db-password": "8b2a1c3e-0000-4000-8000-0000000000b2"} {
		if b, err := findBinding(bindings, nil, "", alias); err != nil || b.ID != id {
			t.Fatalf("%s: %+v %v", alias, b, err)
		}
	}
}

func TestV15ConvertsTaskMappingsWithinProfileLimits(t *testing.T) {
	db, err := store.Open(t.Context(), v14Profile(t, 3), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := selectProject(t.Context(), db, "8b2a1c3e-0000-4000-8000-000000000002")
	if env := p.Variants["dev"].Env; err != nil || len(env) != 3 || env["KEY_0"] != "{{secret.api}}" {
		t.Fatalf("converted variant env: %v %v", env, err)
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

func TestV15RefusesAnUnportableSubdirectory(t *testing.T) {
	db, err := store.Open(t.Context(), v14Memberships(t, "services/api:v2"), false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("membership at services/api:v2: %v", err)
	}
}

func TestV15RefusesMoreRemotesThanAProjectHolds(t *testing.T) {
	subdirs := make([]string, 33)
	for i := range subdirs {
		subdirs[i] = "src"
	}
	db, err := store.Open(t.Context(), v14Memberships(t, subdirs[:32]...), false)
	if err != nil {
		t.Fatalf("32 remotes: %v", err)
	}
	db.Close()
	db, err = store.Open(t.Context(), v14Memberships(t, subdirs...), false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("33 remotes: %v", err)
	}
}

// A legacy Resource allowed on any of several platforms; required tags must
// all match, so the upgrade cannot keep that restriction and stops instead.
func TestV15RefusesSeveralLegacyPlatforms(t *testing.T) {
	const workspace, device, project, id = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002", "0a1b2c3d-0000-4000-8000-000000000001"
	for platforms, ok := range map[string]bool{`["linux/amd64"]`: true, `["linux/amd64","darwin/arm64"]`: false} {
		var list []string
		_ = json.Unmarshal([]byte(platforms), &list)
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: "resource", WorkspaceID: workspace, Scope: Scope{"project", project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000000a1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000a2", Policy: Policy{"shared", "full"},
			Payload: legacyResource{Identity: "db", Kind: "postgres", Stage: "dev", Purpose: "Database", Endpoints: []string{"db.internal:5432"}, Platforms: list}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		raw, _ := json.Marshal(env)
		data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%s','api','2026-01-01T00:00:00Z');
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','resource','%s');`, workspace, device, project, id, project, raw)
		root := t.TempDir()
		if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
			t.Fatal(err)
		}
		db, err := store.Open(t.Context(), root, false)
		if !ok {
			if db != nil {
				db.Close()
			}
			if !errors.Is(err, store.ErrMigrationRequired) {
				t.Fatalf("platforms %s: %v", platforms, err)
			}
			var spec ResourceSpec
			payload, _ := json.Marshal(env.Payload)
			if err := decodeResourceSpec(id, payload, &spec, false); Classify(err).Code != "migration-required" {
				t.Fatalf("published Resource with platforms %s: %v", platforms, err)
			}
			if err := decodeResourceSpec(id, payload, &spec, true); err != nil || spec.Identity != "db" {
				t.Fatalf("deleted Resource with platforms %s: %+v %v", platforms, spec, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("platforms %s: %v", platforms, err)
		}
		resources, err := projectResources(t.Context(), db, project)
		db.Close()
		if err != nil || len(resources) != 1 || resources[0].Endpoint != "tcp://db.internal:5432" {
			t.Fatalf("one platform: %+v %v", resources, err)
		}
	}
}

// Before ADR 0002 two live Resources of one Project could share an identity,
// told apart only by UUID; a name now addresses a Resource.
func TestV15RefusesDuplicateLegacyResourceIdentities(t *testing.T) {
	const workspace, device, project = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-000000000001", "8b2a1c3e-0000-4000-8000-000000000002"
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at) VALUES('%s','api','2026-01-01T00:00:00Z');`, workspace, device, project)
	for _, id := range []string{"0a1b2c3d-0000-4000-8000-000000000001", "9f8e7d6c-0000-4000-8000-000000000002"} {
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: "resource", WorkspaceID: workspace, Scope: Scope{"project", project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000000a1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000a2", Policy: Policy{"shared", "full"},
			Payload: legacyResource{Identity: "db", Kind: "postgres", Stage: "dev", Purpose: "Database", Endpoints: []string{"db.internal:5432"}, Platforms: []string{}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		raw, _ := json.Marshal(env)
		data += fmt.Sprintf("\nINSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','resource','%s');", id, project, raw)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 14, data); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("two Resources named db: %v", err)
	}
}
