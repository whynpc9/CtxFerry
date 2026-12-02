package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

const MetadataLimit = 256 * 1024
const BodyLimit = 1024 * 1024

type Scope struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type Policy struct {
	Storage         string `json:"storage"`
	AgentDisclosure string `json:"agentDisclosure"`
}
type ContextDoc struct {
	Deleted          bool    `json:"deleted,omitempty"`
	SchemaVersion    int     `json:"schemaVersion"`
	ID               string  `json:"id"`
	Kind             string  `json:"kind"`
	WorkspaceID      string  `json:"workspaceId"`
	Scope            Scope   `json:"scope"`
	Revision         string  `json:"revision"`
	PreviousRevision string  `json:"previousRevision"`
	OperationID      string  `json:"operationId"`
	DeviceID         string  `json:"deviceId"`
	Title            string  `json:"title"`
	Purpose          string  `json:"purpose"`
	Source           string  `json:"source"`
	UpdatedAt        string  `json:"updatedAt"`
	ObservedAt       *string `json:"observedAt"`
	ValidUntil       string  `json:"validUntil,omitempty"`
	Freshness        string  `json:"freshness"`
	Policy           Policy  `json:"policy"`
	Summary          *string `json:"summary,omitempty"`
	Body             *string `json:"body,omitempty"`
}
type PutContext struct {
	ID, IfRevision, Title, Purpose, Source, Summary, Body, Storage, Disclosure, ValidUntil string
}
type ContextResult struct {
	Project     Project           `json:"project"`
	Source      string            `json:"source"`
	UpdatedAt   string            `json:"updatedAt"`
	ObservedAt  *string           `json:"observedAt"`
	Revision    *string           `json:"revision"`
	Freshness   string            `json:"freshness"`
	LastSyncAt  *string           `json:"lastSyncAt"`
	Document    *ContextDoc       `json:"document,omitempty"`
	Documents   []ContextDoc      `json:"documents"`
	Resources   []ResourcePurpose `json:"resources,omitempty"`
	Tasks       []TaskEntry       `json:"tasks,omitempty"`
	Summary     *string           `json:"summary"`
	Environment *Environment      `json:"environment,omitempty"`
	Profile     *SelectedProfile  `json:"profile,omitempty"`
	resolution  *Resolution
	Truncated   bool   `json:"truncated"`
	NextCursor  string `json:"nextCursor,omitempty"`
}
type Environment struct {
	DeviceID string `json:"deviceId"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	CWD      string `json:"cwd"`
}

// project inspect and context operations use the same resolution seam.
func (a App) contextProject(ctx context.Context, selector, cwd string) (ContextResult, error) {
	p, e := a.InspectProject(ctx, selector, cwd)
	return ContextResult{Project: p.Project, Source: "local-store", UpdatedAt: p.Project.CreatedAt, Freshness: "unknown", resolution: p.Resolution}, e
}
func validPolicy(p Policy) bool {
	return (p.Storage == "local-only" || p.Storage == "shared") && (p.AgentDisclosure == "full" || p.AgentDisclosure == "summary" || p.AgentDisclosure == "reference" || p.AgentDisclosure == "local-tool")
}

// projectDoc is the sole disclosure projection. Never derive summaries from bodies.
func projectDoc(d ContextDoc, body bool) (ContextDoc, error) {
	if d.SchemaVersion != 1 {
		return ContextDoc{}, Fail("unsupported-schema", "unsupported context record schema")
	}
	if !validPolicy(d.Policy) {
		return ContextDoc{}, Fail("invalid-policy", "unknown context policy; refusing disclosure")
	}
	if d.Policy.AgentDisclosure != "full" || !body {
		d.Body = nil
	}
	if d.Policy.AgentDisclosure == "reference" || d.Policy.AgentDisclosure == "local-tool" {
		d.Summary = nil
	}
	d.Freshness = "unknown"
	if d.ValidUntil != "" {
		expiry, e := time.Parse(time.RFC3339, d.ValidUntil)
		if e != nil {
			return ContextDoc{}, Fail("invalid-record", "invalid freshness timestamp")
		}
		if time.Now().After(expiry) {
			d.Freshness = "stale"
		}
	}
	return d, nil
}
func (a App) PutContext(ctx context.Context, selector, cwd string, in PutContext) (ContextResult, error) {

	release, lockErr := a.syncOwner(ctx)
	if lockErr != nil {
		return ContextResult{}, lockErr
	}
	defer release()
	r, e := a.contextProject(ctx, selector, cwd)
	if e != nil {
		return r, e
	}
	if strings.TrimSpace(in.Title) == "" || strings.TrimSpace(in.Purpose) == "" || strings.TrimSpace(in.Source) == "" {
		return r, Fail("invalid-document", "title, purpose and source are required")
	}
	if !validPolicy(Policy{in.Storage, in.Disclosure}) {
		return r, Fail("invalid-policy", "choose storage local-only/shared and disclosure full/summary/reference/local-tool")
	}
	if !utf8.ValidString(in.Body) || !utf8.ValidString(in.Title+in.Purpose+in.Source+in.Summary) {
		return r, Fail("invalid-document", "document must be UTF-8")
	}
	if len(in.Body) > BodyLimit {
		return r, Fail("size-limit", fmt.Sprintf("Markdown body exceeds %d bytes", BodyLimit))
	}
	if in.ValidUntil != "" {
		if _, e = time.Parse(time.RFC3339, in.ValidUntil); e != nil {
			return r, Fail("invalid-document", "valid-until must be RFC3339")
		}
	}
	if (in.ID == "") != (in.IfRevision == "") {
		return r, Fail("usage", "replacement requires document UUID and --if-revision; creation accepts neither")
	}
	if in.ID != "" {
		if _, e = uuid.Parse(in.ID); e != nil {
			return r, Fail("usage", "document ID must be a UUID")
		}
	}
	db, e := store.Open(ctx, a.DataDir, false)
	if e != nil {
		return r, e
	}
	defer db.Close()
	e = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		var doc ContextDoc
		shared, err := writeContext(ctx, c, r.Project.ID, in, &doc)
		if err != nil {
			return false, err
		}
		r.Document = &doc
		r.UpdatedAt = doc.UpdatedAt
		return shared, nil
	})
	return r, e
}

// writeContext persists a validated document and projects a metadata-only
// receipt. It reports whether the old or new version is shared, so a write that
// stays local-only does not touch the sync outbox.
func writeContext(ctx context.Context, c *sql.Conn, projectID string, in PutContext, receipt *ContextDoc) (shared bool, err error) {
	shared = in.Storage == "shared"
	id := in.ID
	previous := ""
	if id != "" {
		var raw string
		err := c.QueryRowContext(ctx, "SELECT metadata FROM records WHERE id=? AND project_id=? AND kind='context'", id, projectID).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return false, Fail("document-not-found", "document not found in this project")
		}
		if err != nil {
			return false, err
		}
		var old ContextDoc
		if err = decodeContext(raw, &old); err != nil {
			return false, err
		}
		if _, err = projectDoc(old, false); err != nil {
			return false, err
		}
		if old.Deleted {
			return false, Fail("record-deleted", "use context restore to restore a tombstone")
		}
		if err = requireNoConflict(ctx, c, id); err != nil {
			return false, err
		}
		shared = shared || old.Policy.Storage == "shared"
		previous = old.Revision
		if previous != in.IfRevision {
			return false, Fail("revision-conflict", "document changed; read its current revision before replacing")
		}
	} else {
		var err error
		id, err = newID()
		if err != nil {
			return false, err
		}
	}
	revision, err := newID()
	if err != nil {
		return false, err
	}
	operation, err := newID()
	if err != nil {
		return false, err
	}
	d := ContextDoc{SchemaVersion: 1, ID: id, Kind: "context", Scope: Scope{"project", projectID}, Revision: revision, PreviousRevision: previous, OperationID: operation, Title: in.Title, Purpose: in.Purpose, Source: in.Source, UpdatedAt: now(), ValidUntil: in.ValidUntil, Freshness: "unknown", Policy: Policy{in.Storage, in.Disclosure}, Summary: &in.Summary}
	if err = c.QueryRowContext(ctx, "SELECT id FROM workspace WHERE singleton=1").Scan(&d.WorkspaceID); err != nil {
		return false, err
	}
	if err = c.QueryRowContext(ctx, "SELECT id FROM device WHERE singleton=1").Scan(&d.DeviceID); err != nil {
		return false, err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return false, err
	}
	if len(raw) > MetadataLimit {
		return false, Fail("size-limit", fmt.Sprintf("structured context record exceeds %d bytes (excluding Markdown body)", MetadataLimit))
	}
	if in.Purpose == "project-summary" {
		var count int
		if err = c.QueryRowContext(ctx, `SELECT count(*) FROM records WHERE project_id=? AND kind='context' AND id<>? AND coalesce(json_extract(metadata,'$.deleted'),0)=0 AND json_extract(metadata,'$.purpose')='project-summary'`, projectID, id).Scan(&count); err != nil {
			return false, err
		}
		if count > 0 {
			return false, Fail("summary-conflict", "project already has a project-summary document")
		}
	}
	if _, err = c.ExecContext(ctx, `INSERT INTO records VALUES(?,?,'context',?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata`, id, projectID, string(raw)); err != nil {
		return false, err
	}
	if _, err = c.ExecContext(ctx, `INSERT INTO context_bodies VALUES(?,?) ON CONFLICT(record_id) DO UPDATE SET body=excluded.body`, id, in.Body); err != nil {
		return false, err
	}
	d.Body = &in.Body
	visible, err := projectDoc(d, true)
	if err != nil {
		return false, err
	}
	if err = indexDoc(ctx, c, d); err != nil {
		return false, err
	}
	// Receipts contain metadata only, even for full disclosure.
	visible.Body = nil
	visible.Summary = nil
	*receipt = visible
	return shared, nil
}

func (a App) QueryContext(ctx context.Context, selector, cwd, mode, arg, cursor string) (ContextResult, error) {
	r, e := a.contextProject(ctx, selector, cwd)
	if e != nil {
		return r, e
	}
	db, e := store.Open(ctx, a.DataDir, false)
	if e != nil {
		return r, e
	}
	defer db.Close()
	var stamp string
	if err := db.QueryRowContext(ctx, "SELECT last_sync_at FROM sync_state").Scan(&stamp); err != nil && err != sql.ErrNoRows {
		return r, err
	}
	if stamp != "" {
		r.LastSyncAt = &stamp
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		return r, err
	}
	if mode == "show" {
		var did string
		if e = db.QueryRowContext(ctx, "SELECT id FROM device WHERE singleton=1").Scan(&did); e != nil {
			return r, e
		}
		r.Environment = &Environment{did, runtime.GOOS, runtime.GOARCH, cwd}
		loc, err := configurationAt(ctx, db, *r.resolution)
		if err != nil {
			return r, err
		}
		r.Profile, err = selectedProfile(ctx, db, loc)
		if err != nil {
			return r, err
		}
	}
	if mode == "get" && !validUUID(arg) {
		if arg, e = contextRef(ctx, db, r.Project.ID, arg); e != nil {
			return r, e
		}
	}
	bodyColumn := "''"
	if mode == "get" {
		bodyColumn = "b.body"
	}
	query := `SELECT r.kind,r.metadata,` + bodyColumn + ` FROM records r LEFT JOIN context_bodies b ON b.record_id=r.id WHERE r.project_id=? AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0`
	if mode == "show" {
		query += " AND (r.kind IN ('resource','task') OR (r.kind='context' AND b.record_id IS NOT NULL))"
	} else if mode == "get" {
		query += " AND r.kind='context' AND b.record_id IS NOT NULL"
	}
	args := []any{r.Project.ID}
	switch mode {
	case "get":
		query += " AND r.id=?"
		args = append(args, arg)
	case "show":
	case "search":
		if len(arg) > 1024 || strings.TrimSpace(arg) == "" {
			return r, Fail("usage", "search requires 1 to 1024 bytes of keywords")
		}
		terms := strings.Fields(arg)
		fts := make([]string, 0, len(terms))
		for _, term := range terms {
			fts = append(fts, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
		}
		query += ` AND ((r.kind='context' AND b.record_id IS NOT NULL AND r.id IN
			(SELECT id FROM context_fts WHERE context_fts MATCH ? AND project_id=?)) OR (r.kind='task'`
		args = append(args, strings.Join(fts, " AND "), r.Project.ID)
		for _, term := range terms {
			query += ` AND instr(json_extract(r.metadata,'$.payload.name'),?)>0`
			args = append(args, strings.ToLower(term))
		}
		query += "))"
	default:
		return r, Fail("usage", "unknown context query")
	}
	if mode != "get" {
		query += " AND r.id>?"
		args = append(args, cursor)
	}
	query += " ORDER BY r.id LIMIT 101"
	rows, e := db.QueryContext(ctx, query, args...)
	if e != nil {
		return r, e
	}
	defer rows.Close()
	r.Documents = []ContextDoc{}
	lastID := ""
	for rows.Next() {
		if len(r.Documents)+len(r.Resources)+len(r.Tasks) == 100 {
			r.Truncated = true
			r.NextCursor = lastID
			break
		}
		var kind, raw, body string
		if e = rows.Scan(&kind, &raw, &body); e != nil {
			return r, e
		}
		if kind == "task" {
			record, err := decodeRecord([]byte(raw))
			if err != nil {
				return r, err
			}
			r.Tasks = append(r.Tasks, TaskEntry{ID: record.ID, Name: record.Task.Name, Purpose: shortText(record.Task.Purpose, 160)})
			lastID = record.ID
			continue
		}
		if kind == "resource" {
			record, err := resourceRecord([]byte(raw))
			if err != nil {
				return r, err
			}
			r.Resources = append(r.Resources, ResourcePurpose{
				ID: record.ID, Identity: shortText(record.Resource.Identity, 160), Purpose: shortText(record.Resource.Purpose, 160),
			})
			lastID = record.ID
			continue
		}
		var d ContextDoc
		if e = decodeContext(raw, &d); e != nil {
			return r, e
		}
		d.Body = &body
		d, e = projectDoc(d, mode == "get")
		if e != nil {
			return r, e
		}
		if mode == "get" {
			r.Document = &d
			r.Documents = nil
			r.UpdatedAt = d.UpdatedAt
			continue
		}
		// Index entries are bounded metadata; get retrieves full approved fields.
		d.Title = shortText(d.Title, 160)
		d.Purpose = shortText(d.Purpose, 160)
		d.Source = shortText(d.Source, 160)
		if d.Summary != nil {
			s := shortText(*d.Summary, 512)
			d.Summary = &s
		}
		r.Documents = append(r.Documents, d)
		lastID = d.ID
	}
	if e = rows.Err(); e != nil {
		return r, e
	}
	rows.Close()
	if mode == "get" && r.Document == nil {
		return r, Fail("document-not-found", "document not found in this project")
	}
	if mode == "show" {
		var raw string
		e = db.QueryRowContext(ctx, `SELECT metadata FROM records WHERE project_id=? AND kind='context' AND coalesce(json_extract(metadata,'$.deleted'),0)=0 AND json_extract(metadata,'$.purpose')='project-summary'`, r.Project.ID).Scan(&raw)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return r, e
		}
		if e == nil {
			var d ContextDoc
			if e = decodeContext(raw, &d); e != nil {
				return r, e
			}
			d, e = projectDoc(d, false)
			if e != nil {
				return r, e
			}
			if d.Summary != nil {
				s := shortText(*d.Summary, 512)
				r.Summary = &s
			}
		}
	}
	return r, nil
}

// contextRef resolves a document title that names exactly one live document.
func contextRef(ctx context.Context, db rowQuerier, projectID, title string) (string, error) {
	var id sql.NullString
	var n int
	err := db.QueryRowContext(ctx, `SELECT min(r.id),count(*) FROM records r JOIN context_bodies b ON b.record_id=r.id
		WHERE r.project_id=? AND r.kind='context' AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0
		AND json_extract(r.metadata,'$.title')=?`, projectID, title).Scan(&id, &n)
	switch {
	case err != nil:
		return "", err
	case n == 0:
		return "", Fail("document-not-found", "document not found in this project")
	case n > 1:
		return "", Fail("ambiguous-document", "multiple documents have this title; use the UUID from context show")
	}
	return id.String, nil
}

func shortText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}

// Unknown fields are rejected rather than silently discarded on replacement.
func decodeContext(raw string, d *ContextDoc) error {
	dec := json.NewDecoder(bytes.NewBufferString(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(d); err != nil {
		return Fail("unsupported-schema", "context record contains unsupported fields or invalid data")
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return Fail("invalid-record", "context record is not a single object")
	}
	return nil
}

func requireSubscription(ctx context.Context, db rowQuerier, projectID string) error {
	var subscribed int
	err := db.QueryRowContext(ctx, "SELECT subscribed FROM project_subscriptions WHERE project_id=?", projectID).Scan(&subscribed)
	if err == sql.ErrNoRows {
		return nil
	}
	if err == nil && subscribed == 0 {
		return Fail("not-subscribed", "subscribe to this Project to query its context")
	}
	return err
}
