package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

const (
	v16Run      = "8b2a1c3e-0000-4000-8000-0000000001a1"
	v16Artifact = "8b2a1c3e-0000-4000-8000-0000000001a2"
	v16Peer     = "8b2a1c3e-0000-4000-8000-0000000001a3"
	v16Outbox   = "8b2a1c3e-0000-4000-8000-0000000001a4"
)

// TestV18ConvertsRegistrationsIntoLocalBundles upgrades a catalog with one
// local registration and old-format synced records.
func TestV18ConvertsRegistrationsIntoLocalBundles(t *testing.T) {
	body := []byte(`{"passed": 12, "failed": 0}`)
	hash := digest(body)
	provenance, _ := json.Marshal(v16Provenance{ID: v16Run, DeviceID: v15Device, CreatedAt: "2026-02-01T10:00:00Z", OS: "linux", Arch: "amd64",
		Revision: "0123456789abcdef0123456789abcdef01234567", Profile: "none", Command: []string{"go", "test", "./..."}, ExitCode: 1, Summary: "nightly"})
	payload, _ := json.Marshal(map[string]any{"name": "results.json", "type": "application/json", "size": len(body), "sha256": hash,
		"storage": "local-only", "location": "objects/sha256/" + hash})
	// An old-format record another device published, and one waiting in the outbox.
	retired := func(id string) []byte {
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: artifactKind, WorkspaceID: v15Workspace, Scope: Scope{"project", v15Project},
			Revision: "8b2a1c3e-0000-4000-8000-0000000001b1", OperationID: "8b2a1c3e-0000-4000-8000-0000000001b2", Policy: Policy{"shared", "full"},
			Payload: map[string]any{"run": map[string]any{"id": v16Run}, "payload": map[string]any{"name": "old.json"}}}
		raw, _ := json.Marshal(env)
		return raw
	}
	data := fmt.Sprintf(`INSERT INTO workspace(singleton,id,created_at) VALUES(1,'%s','2026-01-01T00:00:00Z');
INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,'%s','laptop','linux','amd64','2026-01-01T00:00:00Z');
INSERT INTO projects(id,slug,created_at,tags) VALUES('%s','api','2026-01-01T00:00:00Z','[]');
INSERT INTO artifact_runs VALUES('%s','%s','%s');
INSERT INTO artifacts VALUES('%s','%s','2026-02-01T10:00:01Z','%s','%s');
INSERT INTO records(id,project_id,kind,metadata) VALUES('%s','%s','artifact','%s');
INSERT INTO sync_outbox VALUES('%s',NULL,X'%x','8b2a1c3e-0000-4000-8000-0000000001b3','epoch');`,
		v15Workspace, v15Device, v15Project, v16Run, v15Project, provenance, v16Artifact, v16Run, hash, payload,
		v16Peer, v15Project, retired(v16Peer), v16Outbox, retired(v16Outbox))
	root := t.TempDir()
	if err := store.CreateLegacy(t.Context(), root, 17, data); err != nil {
		t.Fatal(err)
	}
	a := App{DataDir: root}
	if err := os.MkdirAll(a.cacheDir(), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(a.cacheDir(), hash), body, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := t.Context()

	var retiredRows int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM records WHERE id IN (?,?)", v16Peer, v16Outbox).Scan(&retiredRows); err != nil || retiredRows != 0 {
		t.Fatalf("retired records remain: %d %v", retiredRows, err)
	}
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sync_outbox").Scan(&retiredRows); err != nil || retiredRows != 0 {
		t.Fatalf("retired outbox entries remain: %d %v", retiredRows, err)
	}
	rows, err := projectArtifacts(ctx, db, v15Project, true)
	if err != nil || len(rows) != 1 {
		t.Fatalf("artifacts: %+v %v", rows, err)
	}
	row := rows[0]
	if row.env.ID != legacyV18ID(v16Artifact) || row.env.Policy.Storage != "local-only" || row.state != "local" ||
		row.spec.Kind != ArtifactResult || row.spec.Name != "results" || row.spec.Tree.Files != 1 || row.spec.Tree.Bytes != int64(len(body)) {
		t.Fatalf("migrated artifact: %+v", row)
	}
	runs, err := projectRuns(ctx, db, v15Project)
	if err != nil {
		t.Fatal(err)
	}
	run, ok := runs[row.spec.RunID]
	if !ok || run.ExitCode == nil || *run.ExitCode != 1 || run.Summary != "nightly" || run.Variant != "" || run.Revision == "" || !run.LocalOnly {
		t.Fatalf("migrated run: %+v", runs)
	}
	// The tree manifest is cached and both blobs are pinned, so the local
	// bundle survives cache eviction until it is pushed.
	manifest, err := os.ReadFile(filepath.Join(a.cacheDir(), row.spec.Tree.SHA256))
	if err != nil {
		t.Fatal(err)
	}
	tree, err := decodeTree(manifest, row.spec.Tree, false)
	if err != nil || len(tree.Files) != 1 || tree.Files[0].Path != "results.json" || tree.Files[0].SHA256 != hash {
		t.Fatalf("tree: %+v %v", tree, err)
	}
	var pins int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM artifact_pins WHERE artifact_id=?", row.env.ID).Scan(&pins); err != nil || pins != 2 {
		t.Fatalf("pins: %d %v", pins, err)
	}
	for _, table := range []string{"artifacts", "artifact_runs", "artifact_observations"} {
		var n int
		if err := db.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name=?", table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("table %s remains", table)
		}
	}
}
