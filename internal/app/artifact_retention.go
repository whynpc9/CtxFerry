package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

type ArtifactDeleteResult struct {
	Artifact Artifact `json:"artifact"`
	Warning  string   `json:"warning,omitempty"`
}

// DeleteArtifact withdraws an artifact. An unpublished one disappears; a
// published one gets a tombstone, its site pages are removed, and its blobs
// become garbage for artifact gc.
func (a App) DeleteArtifact(ctx context.Context, selector, cwd, ref string) (ArtifactDeleteResult, error) {
	var out ArtifactDeleteResult
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	rows, err := projectArtifacts(ctx, db, resolution.Project.ID, false)
	if err != nil {
		return out, err
	}
	row, err := resolveArtifactRef(rows, ref)
	if err != nil {
		return out, err
	}
	out.Artifact, out.Warning, err = a.deleteArtifact(ctx, db, resolution.Project.ID, row)
	return out, err
}

func (a App) deleteArtifact(ctx context.Context, db *sql.DB, projectID string, row artifactRow) (Artifact, string, error) {
	view, err := a.readArtifact(ctx, db, projectID, row.env.ID)
	if err != nil {
		return view, "", err
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		if err := requireNoConflict(ctx, c, row.env.ID); err != nil {
			return false, err
		}
		var raw []byte
		if err := c.QueryRowContext(ctx, "SELECT metadata FROM records WHERE id=?", row.env.ID).Scan(&raw); err != nil {
			return false, err
		}
		r, err := decodeRecord(raw)
		if err != nil {
			return false, err
		}
		if r.Policy.Storage == "local-only" {
			for _, stmt := range []string{"DELETE FROM artifact_pins WHERE artifact_id=?", "DELETE FROM artifact_uploads WHERE artifact_id=?", "DELETE FROM records WHERE id=?"} {
				if _, err := c.ExecContext(ctx, stmt, row.env.ID); err != nil {
					return false, err
				}
			}
			return false, nil
		}
		env := r.publishedEnvelope
		env.Deleted = true
		if err := newRevision(ctx, c, &env); err != nil {
			return false, err
		}
		return true, saveEnvelope(ctx, c, env)
	})
	view.State = "deleted"
	view.URL = ""
	if err != nil || row.spec.Site == "" {
		return view, "", err
	}
	s, err := a.openArtifactStore(ctx, db)
	if err == nil && s.spec.Site != nil {
		err = s.removeSite(ctx, row.env.ID)
		if err == nil {
			err = a.refreshSiteListings(ctx, db, s)
		}
	}
	if err != nil {
		return view, "the artifact is deleted, but its site pages remain until artifact gc can reach the store: " + Classify(err).Message, nil
	}
	return view, "", nil
}

// parseAge reads a duration such as 30d, 12h or 90m.
func parseAge(raw string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(raw, "d"); ok {
		d, err := time.ParseDuration(days + "h")
		return d * 24, err
	}
	return time.ParseDuration(raw)
}

// ArtifactPrunePreview lists what prune would delete and the token that
// confirms exactly that set.
type ArtifactPrunePreview struct {
	Kind      string     `json:"kind"`
	OlderThan string     `json:"olderThan"`
	Artifacts []Artifact `json:"artifacts"`
	Bytes     int64      `json:"bytes"`
	Preview   string     `json:"preview"`
	State     string     `json:"state"` // preview or deleted
	Warnings  []string   `json:"warnings,omitempty"`
}

// PruneArtifacts deletes the Project's artifacts of a kind older than a
// retention period, after a preview.
func (a App) PruneArtifacts(ctx context.Context, selector, cwd, kind, olderThan, confirm string) (ArtifactPrunePreview, error) {
	out := ArtifactPrunePreview{Kind: kind, OlderThan: olderThan, Artifacts: []Artifact{}, State: "preview"}
	age, err := parseAge(olderThan)
	if err != nil || age <= 0 {
		return out, Fail("usage", "--older-than takes a duration such as 30d or 12h")
	}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	rows, err := projectArtifacts(ctx, db, resolution.Project.ID, false)
	if err != nil {
		return out, err
	}
	cutoff := time.Now().Add(-age)
	var targets []artifactRow
	var ids []string
	for _, row := range rows {
		created, err := time.Parse(time.RFC3339Nano, row.spec.CreatedAt)
		if err != nil || row.spec.Kind != kind || !created.Before(cutoff) {
			continue
		}
		targets = append(targets, row)
		ids = append(ids, row.env.ID+"@"+row.env.Revision)
		out.Bytes += row.spec.Tree.Bytes
	}
	sort.Strings(ids)
	token, _ := json.Marshal(append([]string{resolution.Project.ID, kind}, ids...))
	out.Preview = digest(token)[:32]
	runs, err := projectRuns(ctx, db, resolution.Project.ID)
	if err != nil {
		return out, err
	}
	for _, row := range targets {
		out.Artifacts = append(out.Artifacts, row.view("", runs))
	}
	if confirm == "" {
		return out, nil
	}
	if confirm != out.Preview {
		return out, Fail("stale-preview", "the artifacts to prune changed; inspect a new preview")
	}
	for i, row := range targets {
		view, warning, err := a.deleteArtifact(ctx, db, resolution.Project.ID, row)
		if err != nil {
			return out, err
		}
		out.Artifacts[i] = view
		if warning != "" {
			out.Warnings = append(out.Warnings, row.spec.Name+": "+warning)
		}
	}
	out.State = "deleted"
	return out, nil
}

// ArtifactGCResult reports reclaimed storage.
type ArtifactGCResult struct {
	Blobs     int   `json:"blobs"`
	Bytes     int64 `json:"bytes"`
	SitePages int   `json:"sitePages"`
	DryRun    bool  `json:"dryRun"`
	// Kept counts unreferenced blobs younger than the grace period.
	Kept int `json:"kept"`
}

// gcGrace protects blobs another device uploaded but has not published yet.
const gcGrace = 7 * 24 * time.Hour

// CollectArtifactGarbage deletes blobs and site pages that no live artifact
// in the Workspace references.
func (a App) CollectArtifactGarbage(ctx context.Context, dryRun bool) (ArtifactGCResult, error) {
	out := ArtifactGCResult{DryRun: dryRun}
	// The reference set must include every artifact other devices published:
	// a stale catalog would make their blobs look unreferenced. Without sync,
	// no other device can publish into this Workspace.
	if _, err := a.Sync(ctx); err != nil && Classify(err).Code != "sync-disabled" {
		e := Classify(err)
		return out, &Error{Code: e.Code, Message: "artifact gc needs a successful sync round first; " + e.Message}
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	s, err := a.openArtifactStore(ctx, db)
	if err != nil {
		return out, err
	}
	f := &fetcher{app: a, db: db, store: s}
	referenced := map[string]bool{}
	pages := map[string]bool{}
	projects, err := listProjects(ctx, db, true)
	if err != nil {
		return out, err
	}
	for _, p := range projects.Projects {
		rows, err := projectArtifacts(ctx, db, p.ID, false)
		if err != nil {
			return out, err
		}
		for _, row := range rows {
			if row.spec.Site != "" {
				pages[row.env.ID] = true
			}
			if row.spec.Tree.Object != "" {
				referenced[row.spec.Tree.Object] = true
			}
			tree, err := f.tree(ctx, row)
			if err != nil {
				return out, &Error{Code: Classify(err).Code, Message: "artifact gc needs every live tree manifest; " + row.spec.Name + ": " + Classify(err).Message}
			}
			for _, file := range tree.Files {
				referenced[plainBlobKey(file.SHA256)] = true
				if file.Object != "" {
					referenced[file.Object] = true
				}
			}
		}
	}
	cutoff := time.Now().Add(-gcGrace)
	err = s.client.List(ctx, s.spec.Bucket, "blobs/", func(o objectInfo) error {
		if referenced[o.Key] {
			return nil
		}
		if o.LastModified.After(cutoff) {
			out.Kept++
			return nil
		}
		out.Blobs++
		out.Bytes += o.Size
		if dryRun {
			return nil
		}
		return s.client.Delete(ctx, s.spec.Bucket, o.Key)
	})
	if err != nil {
		return out, storeFailure(err, "list the blob bucket")
	}
	if s.spec.Site == nil {
		return out, nil
	}
	err = s.client.List(ctx, s.spec.Site.Bucket, "r/", func(o objectInfo) error {
		id, _, _ := strings.Cut(strings.TrimPrefix(o.Key, "r/"), "/")
		if pages[id] || o.LastModified.After(cutoff) {
			return nil
		}
		out.SitePages++
		if dryRun {
			return nil
		}
		return s.client.Delete(ctx, s.spec.Site.Bucket, o.Key)
	})
	if err != nil {
		return out, storeFailure(err, "list the site bucket")
	}
	return out, nil
}
