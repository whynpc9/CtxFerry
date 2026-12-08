package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

func init() { store.Migrations[17] = migrateV17 }

// v16Provenance is the run provenance an artifact registration recorded
// before ADR 0005.
type v16Provenance struct {
	ID          string   `json:"id"`
	DeviceID    string   `json:"deviceId"`
	CreatedAt   string   `json:"createdAt"`
	OS          string   `json:"os"`
	Arch        string   `json:"arch"`
	Revision    string   `json:"sourceRevision"`
	Dirty       bool     `json:"dirty"`
	Profile     string   `json:"profile"`
	Inputs      []string `json:"inputs"`
	Command     []string `json:"command"`
	ExitCode    int      `json:"exitCode"`
	Summary     string   `json:"summary"`
	Completed   []string `json:"completed"`
	Uncompleted []string `json:"uncompleted"`
}

type v16Payload struct {
	Name   string `json:"name"`
	Type   string `json:"type"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// legacyV17ID derives a stable ID, so an interrupted upgrade that runs
// again writes the same records.
func legacyV17ID(old string) string {
	return uuid.NewSHA1(legacyNamespace, []byte("ctxferry-v17/"+old)).String()
}

// migrateV17 turns each artifact registered on this device into a local
// bundle of one file and its run into a local run record. Nothing is
// uploaded until the user pushes them. Records of the retired format,
// including those of other devices, leave the catalog and its sync state;
// their payloads stay in the sync repository's history.
func migrateV17(ctx context.Context, c *sql.Conn) error {
	var workspace string
	err := c.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	retired, err := queryStrings(ctx, c, "SELECT id FROM records WHERE kind=?", artifactKind)
	if err != nil {
		return err
	}
	for _, id := range retired {
		if err := requireNoConflict(ctx, c, id); err != nil {
			return store.ErrMigrationRequired
		}
	}
	for _, query := range []string{"SELECT id,data FROM sync_tombstones", "SELECT id,proposed FROM sync_outbox"} {
		rows, err := c.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return err
			}
			if retiredArtifactRecord(raw) {
				retired = append(retired, id)
			}
		}
		rows.Close()
	}
	runs := map[string]v16Provenance{}
	runProject := map[string]string{}
	rows, err := c.QueryContext(ctx, "SELECT id,project_id,provenance FROM artifact_runs")
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, project string
		var raw []byte
		if err := rows.Scan(&id, &project, &raw); err != nil {
			rows.Close()
			return err
		}
		var p v16Provenance
		if json.Unmarshal(raw, &p) == nil {
			runs[id], runProject[id] = p, project
		}
	}
	rows.Close()
	type registration struct {
		id, run, created, sha string
		payload               v16Payload
	}
	var registrations []registration
	rows, err = c.QueryContext(ctx, "SELECT id,run_id,created_at,sha256,payload FROM artifacts ORDER BY rowid")
	if err != nil {
		return err
	}
	for rows.Next() {
		var r registration
		var raw []byte
		if err := rows.Scan(&r.id, &r.run, &r.created, &r.sha, &raw); err != nil {
			rows.Close()
			return err
		}
		if json.Unmarshal(raw, &r.payload) == nil {
			registrations = append(registrations, r)
		}
	}
	rows.Close()
	for _, id := range retired {
		for _, table := range []string{"sync_outbox", "sync_conflicts", "sync_tombstones", "sync_blocked", "export_identities"} {
			if _, err := c.ExecContext(ctx, "DELETE FROM "+table+" WHERE id=?", id); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(ctx, "DELETE FROM sync_baselines WHERE path=?", recordPath(id)); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "DELETE FROM records WHERE id=? AND kind=?", id, artifactKind); err != nil {
			return err
		}
	}
	root, err := migrationDataRoot(ctx, c)
	if err != nil {
		return err
	}
	migratedRuns := map[string]string{}
	for _, r := range registrations {
		p, ok := runs[r.run]
		project := runProject[r.run]
		if !ok || !validUUID(p.DeviceID) || !validArtifactHash(r.sha) {
			continue
		}
		runID, ok := migratedRuns[r.run]
		if !ok {
			runID = legacyV17ID(r.run)
			exit := p.ExitCode
			spec := RunSpec{Label: "", Summary: p.Summary, Command: p.Command, ExitCode: &exit, Inputs: []string{}, Dirty: p.Dirty,
				StartedAt: p.CreatedAt, FinishedAt: p.CreatedAt, DeviceID: p.DeviceID, OS: p.OS, Arch: p.Arch}
			if p.Profile != "none" {
				spec.Variant = p.Profile
			}
			if commitHash.MatchString(p.Revision) {
				spec.Revision = p.Revision
			}
			spec.Inputs = nil
			if !validRunSpec(spec) {
				continue
			}
			env := publishedEnvelope{ID: runID, Kind: runKind, Scope: Scope{"project", project}, Policy: Policy{"local-only", "full"}, Payload: spec}
			if err := newRevision(ctx, c, &env); err != nil {
				return err
			}
			if err := saveEnvelope(ctx, c, env); err != nil {
				return err
			}
			migratedRuns[r.run] = runID
		}
		path := r.payload.Name
		if !portablePath(path) {
			path = "payload"
		}
		tree := artifactTree{Format: 1, Files: []artifactFile{{Path: path, Size: r.payload.Size, SHA256: r.sha, Type: r.payload.Type}}}
		manifest, _ := json.Marshal(tree)
		treeHash := digest(manifest)
		cache := filepath.Join(root, "artifacts", "objects", "sha256")
		if err := os.MkdirAll(cache, 0700); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(cache, treeHash), manifest, 0600); err != nil {
			return err
		}
		kind, entry := ArtifactResult, ""
		if isPage(path) {
			kind, entry = ArtifactReport, path
		}
		spec := ArtifactSpec{Kind: kind, Name: artifactNameFor(path), RunID: runID, Entry: entry,
			Tree: ArtifactTreeRef{SHA256: treeHash, Files: 1, Bytes: r.payload.Size}, CreatedAt: r.created, DeviceID: p.DeviceID}
		if _, err := time.Parse(time.RFC3339Nano, spec.CreatedAt); err != nil {
			spec.CreatedAt = now()
		}
		id := legacyV17ID(r.id)
		if !validArtifactSpec(id, spec, false) {
			continue
		}
		env := publishedEnvelope{ID: id, Kind: artifactKind, Scope: Scope{"project", project}, Policy: Policy{"local-only", "full"}, Payload: spec}
		if err := newRevision(ctx, c, &env); err != nil {
			return err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return err
		}
		for _, stmt := range []struct {
			query string
			args  []any
		}{
			{"INSERT OR IGNORE INTO artifact_uploads(artifact_id,state) VALUES(?,'local')", []any{id}},
			{"INSERT OR IGNORE INTO artifact_pins(artifact_id,sha256) VALUES(?,?)", []any{id, r.sha}},
			{"INSERT OR IGNORE INTO artifact_pins(artifact_id,sha256) VALUES(?,?)", []any{id, treeHash}},
		} {
			if _, err := c.ExecContext(ctx, stmt.query, stmt.args...); err != nil {
				return err
			}
		}
	}
	return nil
}

// migrationDataRoot is the application data directory of the catalog being
// upgraded: the cache lives beside the catalog.
func migrationDataRoot(ctx context.Context, c *sql.Conn) (string, error) {
	var file string
	rows, err := c.QueryContext(ctx, "PRAGMA database_list")
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var seq int
		var name string
		if err := rows.Scan(&seq, &name, &file); err != nil {
			return "", err
		}
		if name == "main" {
			break
		}
	}
	// <root>/workspaces/default/catalog.sqlite; the cache is under
	// <root>/workspaces/default/artifacts.
	return filepath.Dir(file), nil
}
