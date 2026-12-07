package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const (
	v15Workspace = "8b2a1c3e-0000-4000-8000-0000000000ff"
	v15Device    = "8b2a1c3e-0000-4000-8000-000000000001"
	v15Project   = "8b2a1c3e-0000-4000-8000-000000000002"
	v15Resource  = "8b2a1c3e-0000-4000-8000-0000000000a1"
)

// v15Config is one configurations row: project "" is global or a tag.
type v15Row struct {
	id, project string
	payload     map[string]any
}

func v15Payload(extra map[string]any, values map[string]any) map[string]any {
	p := map[string]any{"values": values, "updatedAt": "2026-01-01T00:00:00Z", "revision": "8b2a1c3e-0000-4000-8000-0000000000e0"}
	maps.Copy(p, extra)
	return p
}

// v15Catalog builds a schema v15 catalog with the Project tagged backend, one
// Resource with the endpoints given and a route on this device, and the
// configuration rows given.
func v15Catalog(t *testing.T, endpoints []string, local map[string]any, rows ...v15Row) string {
	t.Helper()
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at,tags) VALUES('%s','api','2026-01-01T00:00:00Z','["backend"]');`, v15Workspace, v15Device, v15Project)
	env := publishedEnvelope{SchemaVersion: 1, ID: v15Resource, Kind: "resource", WorkspaceID: v15Workspace, Scope: Scope{"project", v15Project},
		Revision: "8b2a1c3e-0000-4000-8000-0000000000b1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000b2", Policy: Policy{"shared", "full"},
		Payload: resourceSpecV15{Identity: "db", Purpose: "Database", Endpoints: endpoints, Tags: []string{"pg"}, RequiresTags: []string{"vpn"}, Attributes: map[string]string{}}}
	env.Provenance.DeviceID, env.Provenance.UpdatedAt = v15Device, "2026-01-01T00:00:00Z"
	raw, _ := json.Marshal(env)
	data += fmt.Sprintf(`
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','resource','%s');
INSERT INTO resource_routes VALUES('%s','%s','tcp://127.0.0.1:15432','');
INSERT INTO export_identities VALUES('%s','8b2a1c3e-0000-4000-8000-0000000000c1','8b2a1c3e-0000-4000-8000-0000000000c2','old-fingerprint','');`,
		v15Resource, v15Project, raw, v15Resource, v15Device, v15Project)
	for _, r := range rows {
		payload, _ := json.Marshal(r.payload)
		project := "NULL"
		if r.project != "" {
			project = "'" + r.project + "'"
		}
		data += fmt.Sprintf("\nINSERT INTO configurations VALUES('%s',%s,'%s');", r.id, project, payload)
	}
	if local != nil {
		payload, _ := json.Marshal(v15Payload(nil, local))
		data += fmt.Sprintf("\nINSERT INTO local_configurations VALUES('%s','%s');", v15Device, payload)
	}
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 15, data); err != nil {
		t.Fatal(err)
	}
	return root
}

func v15Rows() []v15Row {
	return []v15Row{
		{"8b2a1c3e-0000-4000-8000-0000000000d1", "", v15Payload(nil, map[string]any{
			"provider.team": map[string]any{"provider": "infisical", "method": "personal", "projectId": "backend", "environment": "dev"},
			"agent.model":   "fast", "env.REGION": "eu", "env.LOG": "warn"})},
		{"8b2a1c3e-0000-4000-8000-0000000000d2", "", v15Payload(map[string]any{"tag": "backend"}, map[string]any{"env.LOG": "info"})},
		{"8b2a1c3e-0000-4000-8000-0000000000d3", v15Project, v15Payload(nil, map[string]any{"env.REGION": "ap", "workflow.test": "go test ./..."})},
		{"8b2a1c3e-0000-4000-8000-0000000000d4", v15Project, v15Payload(map[string]any{"profile": "default", "env": map[string]string{"API_KEY": "{{secret.api}}"}}, map[string]any{})},
		{"8b2a1c3e-0000-4000-8000-0000000000d5", v15Project, v15Payload(map[string]any{"profile": "dameng", "branchPatterns": []string{"dameng/*"},
			"env": map[string]string{"DB_URL": "{{res.db.url}}"}}, map[string]any{"env.MODE": "dm", "agent.reviewer": "careful"})},
	}
}

func TestV16ConvertsConfigurationProfilesAndResources(t *testing.T) {
	db, err := store.Open(t.Context(), v15Catalog(t, []string{"tcp://db.internal:5432"}, map[string]any{"workflow.local": "yes"}, v15Rows()...), false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()

	providers, err := readProviders(ctx, db)
	if err != nil || len(providers) != 1 || providers[0].Name != "team" || providers[0].ProjectID != "backend" || providers[0].ID != providerID(v15Workspace, "team") {
		t.Fatalf("providers: %+v %v", providers, err)
	}
	p, err := selectProject(ctx, db, v15Project)
	if err != nil {
		t.Fatal(err)
	}
	// Project scope beats the tag, the tag beats global, and the default
	// Profile's env joins the base env.
	if want := map[string]string{"REGION": "ap", "LOG": "info", "API_KEY": "{{secret.api}}"}; !reflect.DeepEqual(p.Env, want) {
		t.Fatalf("env: %v", p.Env)
	}
	if want := map[string]Variant{"dameng": {BranchPatterns: []string{"dameng/*"}, Env: map[string]string{"MODE": "dm", "DB_URL": "{{res.db.url}}"}}}; !reflect.DeepEqual(p.Variants, want) {
		t.Fatalf("variants: %+v", p.Variants)
	}

	docs := map[string]string{
		"workspace/preferences":      "- `agent.model`: fast",
		"project/preferences":        "- `workflow.test`: go test ./...",
		"project/preferences-dameng": "- `agent.reviewer`: careful",
		"device/local-preferences":   "- `workflow.local`: yes",
	}
	for ref, want := range docs {
		kind, name, _ := strings.Cut(ref, "/")
		scope := Scope{"workspace", v15Workspace}
		switch kind {
		case "project":
			scope = Scope{"project", v15Project}
		case "device":
			scope = Scope{"device", v15Device}
		}
		d, body, err := findContext(ctx, db, scope, name)
		if err != nil || !d.Overlay || !strings.Contains(body, want) {
			t.Fatalf("%s: %+v %q %v", ref, d, body, err)
		}
		if local := d.Policy.Storage == "local-only"; local != (name == "local-preferences") {
			t.Fatalf("%s storage: %s", ref, d.Policy.Storage)
		}
	}
	if n := countRows(t, db, "SELECT count(*) FROM context_fts"); n != len(docs) {
		t.Fatalf("search index holds %d documents", n)
	}

	resources, err := projectResources(ctx, db, v15Project)
	if err != nil || len(resources) != 1 || resources[0].Endpoint != "tcp://db.internal:5432" || resources[0].Revision == "8b2a1c3e-0000-4000-8000-0000000000b1" {
		t.Fatalf("resources: %+v %v", resources, err)
	}
	if override, err := readOverride(ctx, db, v15Device, v15Resource); err != nil || override != "tcp://127.0.0.1:15432" {
		t.Fatalf("override: %q %v", override, err)
	}
	for _, table := range []string{"configurations", "local_configurations", "profile_selections", "resource_routes", "resource_observations"} {
		if n := countRows(t, db, "SELECT count(*) FROM sqlite_master WHERE name=?", table); n != 0 {
			t.Fatalf("table %s survived", table)
		}
	}
}

// Devices that convert the same published data independently publish the
// same identities.
func TestV16ConversionIsDeterministic(t *testing.T) {
	identities := func() map[string][3]string {
		db, err := store.Open(t.Context(), v15Catalog(t, []string{"tcp://db.internal:5432"}, nil, v15Rows()...), false)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		out := map[string][3]string{}
		rows, err := db.Query("SELECT id,revision,previous_revision FROM export_identities")
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			var v [3]string
			if err := rows.Scan(&id, &v[0], &v[1]); err != nil {
				t.Fatal(err)
			}
			out[id] = v
		}
		var raw string
		if err := db.QueryRow("SELECT metadata FROM records WHERE id=?", v15Resource).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		var env publishedEnvelope
		_ = json.Unmarshal([]byte(raw), &env)
		out["resource"] = [3]string{env.Revision, env.PreviousRevision}
		return out
	}
	first, second := identities(), identities()
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("conversions differ:\n%v\n%v", first, second)
	}
	if p := first[v15Project]; p[0] == "8b2a1c3e-0000-4000-8000-0000000000c1" || p[1] != "8b2a1c3e-0000-4000-8000-0000000000c1" {
		t.Fatalf("the published Project did not move to a successor revision: %v", p)
	}
	if r := first["resource"]; r[1] != "8b2a1c3e-0000-4000-8000-0000000000b1" {
		t.Fatalf("the Resource revision: %v", r)
	}
}

func TestV16RefusesWhatItCannotConvert(t *testing.T) {
	rows := v15Rows()
	for name, tc := range map[string]struct {
		endpoints []string
		rows      []v15Row
	}{
		"several endpoints":                 {[]string{"tcp://a.internal:1", "tcp://b.internal:1"}, rows},
		"endpoint the current rules refuse": {[]string{"https://api.example.com/hook?access_token=example"}, rows},
		"literal that reads as a template": {[]string{"tcp://a.internal:1"}, append(rows[:0:0],
			v15Row{"8b2a1c3e-0000-4000-8000-0000000000d6", v15Project, v15Payload(nil, map[string]any{"env.GREETING": "{{secret.x}}"})})},
		"tags that disagree": {[]string{"tcp://a.internal:1"}, []v15Row{
			{"8b2a1c3e-0000-4000-8000-0000000000d7", "", v15Payload(map[string]any{"tag": "backend"}, map[string]any{"env.LOG": "info"})},
		}},
	} {
		root := v15Catalog(t, tc.endpoints, nil, tc.rows...)
		if name == "tags that disagree" {
			// A second tag on the Project sets LOG differently.
			db, err := sql.Open("sqlite", store.Path(root))
			if err != nil {
				t.Fatal(err)
			}
			payload, _ := json.Marshal(v15Payload(map[string]any{"tag": "payments"}, map[string]any{"env.LOG": "debug"}))
			_, err = db.Exec("UPDATE projects SET tags='[\"backend\",\"payments\"]'; INSERT INTO configurations VALUES('8b2a1c3e-0000-4000-8000-0000000000d8',NULL,?)", string(payload))
			db.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
		db, err := store.Open(t.Context(), root, false)
		if db != nil {
			db.Close()
		}
		if !errors.Is(err, store.ErrMigrationRequired) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func countRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Two long names that shorten to the same document name stay distinct.
func TestV16DisambiguatedNameKeepsItsSuffix(t *testing.T) {
	long := shortName("preferences-" + strings.Repeat("a", 60))
	a := disambiguatedName(long, "11111111-2222-4333-8444-555555555555")
	b := disambiguatedName(long, "99999999-2222-4333-8444-555555555555")
	if a == b || a == long || len(a) > 63 || !strings.HasSuffix(a, "-11111111") {
		t.Fatalf("disambiguated names: %q %q", a, b)
	}
	if got := disambiguatedName("preferences", "abcdef01-0000-4000-8000-000000000000"); got != "preferences-abcdef01" {
		t.Fatalf("short name: %q", got)
	}
}

// A workspace restore leaves a deleted Project's projection beside its
// tombstone, and a deleted configuration's tombstone without a row. The
// upgrade skips the first and drops the second, which would otherwise be
// republished in a retired shape.
func TestV16HandlesRestoredDeletions(t *testing.T) {
	const deletedProject, deletedConfig = "8b2a1c3e-0000-4000-8000-000000000003", "8b2a1c3e-0000-4000-8000-0000000000d9"
	root := v15Catalog(t, []string{"tcp://db.internal:5432"}, nil, v15Rows()...)
	raw, err := sql.Open("sqlite", store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	tombstone := func(id, kind string) string {
		b, _ := json.Marshal(map[string]any{"schemaVersion": 1, "id": id, "kind": kind, "workspaceId": v15Workspace, "deleted": true})
		return string(b)
	}
	_, err = raw.Exec(`INSERT INTO projects(id,slug,created_at,tags) VALUES(?,'gone','2026-01-01T00:00:00Z','["backend"]')`, deletedProject)
	if err == nil {
		_, err = raw.Exec(`INSERT INTO sync_tombstones VALUES(?,?), (?,?)`,
			deletedProject, tombstone(deletedProject, "project"), deletedConfig, tombstone(deletedConfig, "configuration"))
	}
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n := countRows(t, db, "SELECT count(*) FROM sync_tombstones WHERE id=?", deletedConfig); n != 0 {
		t.Fatal("the retired configuration tombstone survived")
	}
	if n := countRows(t, db, "SELECT count(*) FROM sync_tombstones WHERE id=?", deletedProject); n != 1 {
		t.Fatal("the Project tombstone was dropped")
	}
}

// A v15 Resource with several endpoints cannot be converted, but its
// tombstone, kept by a workspace restore, still decodes so sync continues.
func TestV16DecodesTombstonesOfSeveralEndpointResources(t *testing.T) {
	envelope := func(deleted bool) []byte {
		env := publishedEnvelope{SchemaVersion: 1, ID: v15Resource, Kind: "resource", WorkspaceID: v15Workspace, Scope: Scope{"project", v15Project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000000b1", OperationID: "8b2a1c3e-0000-4000-8000-0000000000b2", Policy: Policy{"shared", "full"}, Deleted: deleted,
			Payload: resourceSpecV15{Identity: "db", Purpose: "Database", Endpoints: []string{"tcp://a.internal:1", "tcp://b.internal:1"}, Attributes: map[string]string{}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = v15Device, "2026-01-01T00:00:00Z"
		b, _ := json.Marshal(env)
		return b
	}
	if _, err := decodeRecord(envelope(false)); Classify(err).Code != "migration-required" {
		t.Fatalf("live Resource with several endpoints: %v", err)
	}
	r, err := decodeRecord(envelope(true))
	if err != nil || r.Resource.Identity != "db" || r.Resource.Endpoint != "" {
		t.Fatalf("tombstone: %+v %v", r.Resource, err)
	}
}

// A configuration with an unresolved conflict stops the upgrade instead of
// converting one side and dropping the dispute.
func TestV16RefusesAConflictedConfiguration(t *testing.T) {
	rows := v15Rows()
	root := v15Catalog(t, []string{"tcp://db.internal:5432"}, nil, rows...)
	raw, err := sql.Open("sqlite", store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`INSERT INTO sync_conflicts(token,id,base,local,remote,head,active) VALUES('token',?,x'',x'7b7d',x'7b7d','head',1)`, rows[2].id)
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("upgrade with a conflicted configuration: %v", err)
	}
}

// A deleted Resource whose one endpoint was legal in v15 but is refused now
// loses that endpoint, in its record and its retained tombstone, instead of
// leaving an unexportable record behind a one-way upgrade.
func TestV16DropsRefusedEndpointsFromDeletedResources(t *testing.T) {
	const deleted = "8b2a1c3e-0000-4000-8000-0000000000a2"
	root := v15Catalog(t, []string{"tcp://db.internal:5432"}, nil, v15Rows()...)
	env := publishedEnvelope{SchemaVersion: 1, ID: deleted, Kind: "resource", WorkspaceID: v15Workspace, Scope: Scope{"project", v15Project},
		Revision: "8b2a1c3e-0000-4000-8000-0000000000b3", OperationID: "8b2a1c3e-0000-4000-8000-0000000000b4", Policy: Policy{"shared", "full"}, Deleted: true,
		Payload: resourceSpecV15{Identity: "hook", Purpose: "Webhook", Endpoints: []string{"https://api.example.com/hook?access_token=example"}, Attributes: map[string]string{}}}
	env.Provenance.DeviceID, env.Provenance.UpdatedAt = v15Device, "2026-01-01T00:00:00Z"
	b, _ := json.Marshal(env)
	raw, err := sql.Open("sqlite", store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`INSERT INTO records(id,project_id,kind,metadata) VALUES(?,?,'resource',?)`, deleted, v15Project, string(b))
	if err == nil {
		_, err = raw.Exec(`INSERT INTO sync_tombstones VALUES(?,?)`, deleted, b)
	}
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var record, tombstone []byte
	if err := db.QueryRow("SELECT metadata FROM records WHERE id=?", deleted).Scan(&record); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("SELECT data FROM sync_tombstones WHERE id=?", deleted).Scan(&tombstone); err != nil {
		t.Fatal(err)
	}
	if string(record) != string(tombstone) {
		t.Fatalf("the record and its tombstone diverged:\n%s\n%s", record, tombstone)
	}
	r, err := decodeRecord(tombstone)
	if err != nil || r.Resource.Endpoint != "" || validateResourceSpec(r.Resource, true) != nil {
		t.Fatalf("converted tombstone: %+v %v", r.Resource, err)
	}
}

// A Resource conflict retains both sides in the v15 shape; the upgrade stops
// until the older version resolves it, whether or not the projection fits.
func TestV16RefusesAConflictedResource(t *testing.T) {
	root := v15Catalog(t, []string{"tcp://db.internal:5432"}, nil, v15Rows()...)
	remote, _ := json.Marshal(map[string]any{"schemaVersion": 1, "id": v15Resource, "kind": "resource",
		"payload": map[string]any{"identity": "db", "endpoints": []string{"tcp://a.internal:1", "tcp://b.internal:1"}}})
	raw, err := sql.Open("sqlite", store.Path(root))
	if err != nil {
		t.Fatal(err)
	}
	_, err = raw.Exec(`INSERT INTO sync_conflicts(token,id,base,local,remote,head,active) VALUES('token',?,NULL,x'7b7d',?,'head',1)`, v15Resource, remote)
	raw.Close()
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if db != nil {
		db.Close()
	}
	if !errors.Is(err, store.ErrMigrationRequired) {
		t.Fatalf("upgrade with a conflicted Resource: %v", err)
	}
}
