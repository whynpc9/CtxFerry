package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"runtime"
	"slices"
	"strings"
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

// ContextDoc is the local metadata of one document. Everything in it is
// agent-visible: secrets belong in SecretBindings.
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
	Name             string  `json:"name"`
	Title            string  `json:"title"`
	UpdatedAt        string  `json:"updatedAt"`
	Policy           Policy  `json:"policy"`
	Summary          *string `json:"summary,omitempty"`
	// Overlay marks a private AGENTS.md fragment that context inject
	// delivers at session start (ADR 0003); other documents are references.
	Overlay bool    `json:"overlay,omitempty"`
	Body    *string `json:"body,omitempty"`
}

// Context scopes: the workspace (global), a Project tag, the Project, or this
// device (local-only, never synchronized).
const (
	scopeGlobal  = "global"
	scopeTag     = "tag"
	scopeProject = "project"
	scopeDevice  = "device"
)

// ScopeName is the user-facing name of a record scope: global, tag:<name>,
// project or device.
func ScopeName(s Scope) string {
	switch s.Kind {
	case "workspace":
		return scopeGlobal
	case "tag":
		return "tag:" + s.ID
	}
	return s.Kind
}

// validPolicy accepts the disclosure values written before ADR 0002; every
// document is now read as full.
func validPolicy(p Policy) bool {
	return (p.Storage == "local-only" || p.Storage == "shared") && slices.Contains([]string{"full", "summary", "reference", "local-tool"}, p.AgentDisclosure)
}

type Environment struct {
	DeviceID string           `json:"deviceId"`
	Name     string           `json:"name,omitempty"`
	OS       string           `json:"os"`
	Arch     string           `json:"arch"`
	Tags     []string         `json:"tags"`
	CWD      string           `json:"cwd"`
	Branch   string           `json:"branch,omitempty"`
	Variant  *SelectedVariant `json:"variant,omitempty"`
}

// Topology is the Project's local checkouts and its links to other Projects.
type Topology struct {
	Checkouts []string     `json:"checkouts"`
	Links     []LinkStatus `json:"links"`
}

// ExecutionIndex is what exec delivers in this Project: the names of its
// base env entries and its variants (env list shows the templates).
type ExecutionIndex struct {
	Env      []string       `json:"env"`
	Variants []VariantEntry `json:"variants,omitempty"`
	// VariantsOmitted counts variants left off a crowded page; env list
	// shows them all.
	VariantsOmitted int `json:"variantsOmitted,omitempty"`
	// EnvOmitted counts base env names left off a page that cannot hold
	// them all; env list shows them.
	EnvOmitted int `json:"envOmitted,omitempty"`
}

// ContextEntry is a bounded document index entry.
type ContextEntry struct {
	Name    string  `json:"name"`
	Scope   string  `json:"scope"`
	Title   string  `json:"title"`
	Summary *string `json:"summary,omitempty"`
	Local   bool    `json:"local,omitempty"`
	Overlay bool    `json:"overlay,omitempty"`
	key     string
}

type ContextResult struct {
	Project     Project         `json:"project"`
	Environment *Environment    `json:"environment,omitempty"`
	Topology    *Topology       `json:"topology,omitempty"`
	Execution   *ExecutionIndex `json:"execution,omitempty"`
	// Devices are the workspace's other devices, for work this one cannot do.
	Devices     []DeviceSummary `json:"devices,omitempty"`
	Resources   []ResourceEntry `json:"resources,omitempty"`
	Documents   []ContextEntry  `json:"documents"`
	Document    *ContextDoc     `json:"document,omitempty"`
	LastSyncAt  *string         `json:"lastSyncAt,omitempty"`
	Truncated   bool            `json:"truncated"`
	NextCursor  string          `json:"nextCursor,omitempty"`
	resourceKey []string
}

// ContextScope is a parsed context --scope.
type ContextScope struct {
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

func (s ContextScope) String() string {
	if s.Name != "" {
		return s.Kind + ":" + s.Name
	}
	return s.Kind
}

// ParseContextScope reads a context --scope: project, tag:<name>, global or device.
func ParseContextScope(raw string) (ContextScope, error) {
	if raw == "" {
		return ContextScope{Kind: scopeProject}, nil
	}
	kind, name, named := strings.Cut(raw, ":")
	switch {
	case (kind == scopeGlobal || kind == scopeProject || kind == scopeDevice) && !named:
		return ContextScope{Kind: kind}, nil
	case kind == scopeTag && named && tagToken.MatchString(name) && len(name) <= 63:
		return ContextScope{kind, name}, nil
	}
	return ContextScope{}, Fail("usage", "choose --scope project, tag:<name>, global or device")
}

// contextScope resolves a parsed scope to a record scope. Only the project
// scope needs a resolved Project.
func contextScope(ctx context.Context, db *sql.DB, a App, selector, cwd string, s ContextScope) (Scope, Project, string, error) {
	var workspace string
	if err := db.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Scope{}, Project{}, "", store.ErrNotInitialized
		}
		return Scope{}, Project{}, "", err
	}
	switch s.Kind {
	case scopeGlobal:
		return Scope{"workspace", workspace}, Project{}, workspace, nil
	case scopeTag:
		return Scope{"tag", s.Name}, Project{}, workspace, nil
	case scopeDevice:
		dev, err := readDevice(ctx, db)
		if err != nil {
			return Scope{}, Project{}, workspace, err
		}
		return Scope{"device", dev.ID}, Project{}, workspace, nil
	}
	r, err := resolveProject(ctx, db, selector, cwd)
	if err != nil {
		return Scope{}, Project{}, workspace, err
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		return Scope{}, Project{}, workspace, err
	}
	return Scope{"project", r.Project.ID}, *r.Project, workspace, nil
}

// ContextInput is context put: an upsert by name within one scope. Nil Title
// or Summary keeps the current value (the name and no summary on creation).
// Documents in the device scope stay on this device and never sync.
type ContextInput struct {
	Name  string
	Scope ContextScope
	// Overlay sets whether the document is a private AGENTS.md overlay; nil
	// keeps the current value (false on creation).
	Overlay    *bool
	Title      *string
	Summary    *string
	Body       string
	IfRevision string
	// CreateOnly refuses a name already used in the scope with
	// document-exists instead of replacing that document.
	CreateOnly bool
}

type ContextReceipt struct {
	Document ContextDoc `json:"document"`
	Created  bool       `json:"created"`
	Changed  bool       `json:"changed"`
}

func (a App) PutContext(ctx context.Context, selector, cwd string, in ContextInput) (ContextReceipt, error) {
	var out ContextReceipt
	if !validDocName(in.Name) {
		return out, Fail("invalid-document", "document name must be a lowercase slug of at most 63 characters")
	}
	if _, err := uuid.Parse(in.Name); err == nil {
		return out, Fail("invalid-document", "a document name cannot be a UUID, which selects a document by ID")
	}
	if in.Title != nil && !fieldText(*in.Title) {
		return out, Fail("invalid-document", "title must be one line of plain text of at most 1024 bytes, without tabs or other control characters")
	}
	if in.Summary != nil && !plainText(*in.Summary, 4096) {
		return out, Fail("invalid-document", "summary must be plain text of at most 4096 bytes")
	}
	if !utf8.ValidString(in.Body) {
		return out, Fail("invalid-document", "document must be UTF-8")
	}
	if len(in.Body) > BodyLimit {
		return out, Fail("size-limit", fmt.Sprintf("Markdown body exceeds %d bytes", BodyLimit))
	}
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	scope, _, workspace, err := contextScope(ctx, db, a, selector, cwd, in.Scope)
	if err != nil {
		return out, err
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		local := in.Scope.Kind == scopeDevice
		storage := "shared"
		if local {
			storage = "local-only"
		}
		existing, body, err := findContext(ctx, c, scope, in.Name)
		if err != nil && Classify(err).Code != "document-not-found" {
			return false, err
		}
		d := ContextDoc{SchemaVersion: 1, Kind: "context", WorkspaceID: workspace, Scope: scope, Name: in.Name,
			Title: in.Name, Policy: Policy{storage, "full"}, Summary: in.Summary}
		if in.Title != nil {
			d.Title = *in.Title
		}
		if in.Overlay != nil {
			d.Overlay = *in.Overlay
		}
		shared := !local
		if existing != nil && in.CreateOnly {
			return false, &Error{Code: "document-exists", Message: "a document named " + in.Name + " already exists in this scope; open it to edit",
				Details: map[string]any{"revision": existing.Revision, "overlay": existing.Overlay}}
		}
		if existing != nil {
			if err := requireNoConflict(ctx, c, existing.ID); err != nil {
				return false, err
			}
			if in.IfRevision != "" && in.IfRevision != existing.Revision {
				return false, &Error{Code: "revision-conflict", Message: "document changed; read its current revision before replacing",
					Details: map[string]string{"revision": existing.Revision}}
			}
			if in.Title == nil {
				d.Title = existing.Title
			}
			if in.Summary == nil {
				d.Summary = existing.Summary
			}
			if in.Overlay == nil {
				d.Overlay = existing.Overlay
			}
			// A document kept local-only before the device scope existed
			// (--local in another scope) stays local-only: an edit must never
			// publish its body.
			if existing.Policy.Storage == "local-only" {
				storage = "local-only"
				d.Policy.Storage, shared = storage, false
			}
			same := d.Title == existing.Title && body == in.Body && existing.Policy.Storage == storage && d.Overlay == existing.Overlay &&
				(d.Summary == nil) == (existing.Summary == nil) && (d.Summary == nil || *d.Summary == *existing.Summary)
			if same {
				out.Document = *existing
				return false, nil
			}
			d.ID, d.PreviousRevision = existing.ID, existing.Revision
			shared = shared || existing.Policy.Storage == "shared"
		} else {
			if in.IfRevision != "" {
				return false, Fail("document-not-found", "no document "+in.Name+" exists in this scope")
			}
			d.ID, out.Created = uuid.NewString(), true
		}
		d.Revision, d.OperationID, d.UpdatedAt = uuid.NewString(), uuid.NewString(), now()
		if err := c.QueryRowContext(ctx, "SELECT id FROM device WHERE singleton=1").Scan(&d.DeviceID); err != nil {
			return false, err
		}
		raw, err := json.Marshal(d)
		if err != nil {
			return false, err
		}
		if len(raw) > MetadataLimit {
			return false, Fail("size-limit", "document metadata exceeds 256 KiB")
		}
		if _, err = c.ExecContext(ctx, `INSERT INTO records VALUES(?,?,'context',?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata`, d.ID, scopeProjectID(scope), string(raw)); err != nil {
			return false, err
		}
		if _, err = c.ExecContext(ctx, `INSERT INTO context_bodies VALUES(?,?) ON CONFLICT(record_id) DO UPDATE SET body=excluded.body`, d.ID, in.Body); err != nil {
			return false, err
		}
		d.Body = &in.Body
		if err := indexDoc(ctx, c, d); err != nil {
			return false, err
		}
		d.Body = nil
		out.Document, out.Changed = d, true
		return shared, nil
	})
	return out, err
}

// findContext returns the live document with this name in exactly this scope.
// A document UUID is accepted in place of the name; a UUID-shaped name (from
// a legacy title) still matches when no document has that ID.
func findContext(ctx context.Context, q projectReader, scope Scope, name string) (*ContextDoc, string, error) {
	match := "json_extract(r.metadata,'$.name')=?1"
	if _, err := uuid.Parse(name); err == nil {
		match = `(r.id=?1 OR json_extract(r.metadata,'$.name')=?1 AND NOT EXISTS(SELECT 1 FROM records x WHERE x.id=?1 AND x.kind='context'
			AND json_extract(x.metadata,'$.scope.kind')=?2 AND json_extract(x.metadata,'$.scope.id')=?3
			AND coalesce(json_extract(x.metadata,'$.deleted'),0)=0 AND ` + live("x.id") + `))`
	}
	rows, err := q.QueryContext(ctx, `SELECT r.metadata,coalesce(b.body,'') FROM records r LEFT JOIN context_bodies b ON b.record_id=r.id
		WHERE r.kind='context' AND json_extract(r.metadata,'$.scope.kind')=?2 AND json_extract(r.metadata,'$.scope.id')=?3
		AND `+match+` AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0 AND `+live("r.id"), name, scope.Kind, scope.ID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	var found []ContextDoc
	var body string
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw, &body); err != nil {
			return nil, "", err
		}
		var d ContextDoc
		if err := decodeContext(raw, &d); err != nil {
			return nil, "", err
		}
		found = append(found, d)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	switch len(found) {
	case 0:
		return nil, "", Fail("document-not-found", "no document "+name+" in scope "+ScopeName(scope))
	case 1:
		return &found[0], body, nil
	}
	return nil, "", Fail("ambiguous-document", "several documents are named "+name+" in scope "+ScopeName(scope)+"; synced copies collided, rename one")
}

// visibleScopes are the scopes a Project's agent reads, most specific first.
func visibleScopes(workspace, device string, p Project) []Scope {
	scopes := []Scope{}
	if device != "" {
		scopes = append(scopes, Scope{"device", device})
	}
	if p.ID != "" {
		scopes = append(scopes, Scope{"project", p.ID})
	}
	for _, tag := range p.Tags {
		scopes = append(scopes, Scope{"tag", tag})
	}
	return append(scopes, Scope{"workspace", workspace})
}

func scopeKey(s Scope) string { return s.Kind + ":" + s.ID }

// contextLocation resolves the Project whose context an agent reads. Outside
// any Project only global and device documents are visible.
type contextLocation struct {
	workspace  string
	device     string
	project    Project
	resolution *Resolution
}

func (a App) openContext(ctx context.Context, selector, cwd string) (*sql.DB, contextLocation, error) {
	var loc contextLocation
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, loc, err
	}
	fail := func(err error) (*sql.DB, contextLocation, error) {
		db.Close()
		return nil, loc, err
	}
	if err := db.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&loc.workspace); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fail(store.ErrNotInitialized)
		}
		return fail(err)
	}
	r, err := resolveProject(ctx, db, selector, cwd)
	loc.resolution = &r
	loc.device = r.Device.ID
	if err != nil {
		return fail(err)
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		return fail(err)
	}
	loc.project = *r.Project
	return db, loc, nil
}

// GetContext reads one document by name: from the given scope, or the most
// specific visible scope that has it.
func (a App) GetContext(ctx context.Context, selector, cwd, name, scope string) (ContextResult, error) {
	out := ContextResult{Documents: nil}
	parsed, err := ParseContextScope(scope)
	if err != nil {
		return out, err
	}
	var db *sql.DB
	var scopes []Scope
	if scope != "" && parsed.Kind != scopeProject {
		// An explicit global, tag or device scope is read from the Workspace
		// and needs no Project; one is reported when it resolves.
		if db, err = store.Open(ctx, a.DataDir, false); err != nil {
			return out, err
		}
		defer db.Close()
		sc, _, _, err := contextScope(ctx, db, a, selector, cwd, parsed)
		if err != nil {
			return out, err
		}
		scopes = []Scope{sc}
		if r, err := resolveProject(ctx, db, selector, cwd); err == nil && requireSubscription(ctx, db, r.Project.ID) == nil {
			out.Project = *r.Project
		}
	} else {
		var loc contextLocation
		if db, loc, err = a.openContext(ctx, selector, cwd); err != nil {
			return out, err
		}
		defer db.Close()
		out.Project = loc.project
		if scope != "" {
			scopes = []Scope{{"project", loc.project.ID}}
		} else {
			scopes = visibleScopes(loc.workspace, loc.device, loc.project)
		}
	}
	lookup := func(sc Scope) (*ContextDoc, error) {
		d, body, err := findContext(ctx, db, sc, name)
		if err != nil && Classify(err).Code == "document-not-found" {
			return nil, nil
		}
		if d != nil {
			d.Body = &body
		}
		return d, err
	}
	var tagged []*ContextDoc
	for _, sc := range scopes {
		d, err := lookup(sc)
		if err != nil {
			return out, err
		}
		if d == nil {
			continue
		}
		if sc.Kind != "tag" {
			if len(tagged) == 0 {
				out.Document = d
				return out, nil
			}
			break
		}
		tagged = append(tagged, d)
	}
	switch len(tagged) {
	case 0:
		return out, Fail("document-not-found", "no document "+name+" is visible here")
	case 1:
		out.Document = tagged[0]
		return out, nil
	}
	names := []string{}
	for _, d := range tagged {
		names = append(names, ScopeName(d.Scope))
	}
	return out, &Error{Code: "ambiguous-document", Message: "several Project tags have a document named " + name + "; pass --scope",
		Details: map[string]any{"scopes": names}}
}

// SearchContext finds documents in every visible scope by full-text search.
func (a App) SearchContext(ctx context.Context, selector, cwd, query, cursor string) (ContextResult, error) {
	out := ContextResult{Documents: []ContextEntry{}}
	if len(query) > 1024 || strings.TrimSpace(query) == "" {
		return out, Fail("usage", "search requires 1 to 1024 bytes of keywords")
	}
	db, loc, err := a.openContext(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	out.Project = loc.project
	terms := strings.Fields(query)
	fts := make([]string, 0, len(terms))
	for _, term := range terms {
		fts = append(fts, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
	}
	scopes := visibleScopes(loc.workspace, loc.device, loc.project)
	keys := make([]any, 0, len(scopes)+1)
	keys = append(keys, strings.Join(fts, " AND "))
	for _, s := range scopes {
		keys = append(keys, scopeKey(s))
	}
	rows, err := db.QueryContext(ctx, `SELECT id FROM context_fts WHERE context_fts MATCH ? AND scope IN (?`+strings.Repeat(",?", len(scopes)-1)+`)`, keys...)
	if err != nil {
		return out, err
	}
	ids, err := scanStrings(rows)
	if err != nil {
		return out, err
	}
	if len(ids) == 0 {
		return out, nil // contextEntries reads a nil filter as every document
	}
	entries, err := contextEntries(ctx, db, scopes, ids)
	if err != nil {
		return out, err
	}
	for _, e := range entries {
		if e.key <= cursor {
			continue
		}
		if len(out.Documents) == 100 {
			out.Truncated, out.NextCursor = true, out.Documents[99].key
			break
		}
		out.Documents = append(out.Documents, e)
	}
	return out, nil
}

func scanStrings(rows *sql.Rows) ([]string, error) {
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// contextEntries lists live documents in the scopes, optionally only the
// given IDs, as index entries ordered by their page key.
func contextEntries(ctx context.Context, q projectReader, scopes []Scope, only []string) ([]ContextEntry, error) {
	rank := map[string]int{}
	for i, s := range scopes {
		rank[scopeKey(s)] = i
	}
	rows, err := q.QueryContext(ctx, `SELECT r.metadata FROM records r JOIN context_bodies b ON b.record_id=r.id
		WHERE r.kind='context' AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0 AND `+live("r.id"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ContextEntry{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		var d ContextDoc
		if err := decodeContext(raw, &d); err != nil {
			return nil, err
		}
		r, visible := rank[scopeKey(d.Scope)]
		if !visible || only != nil && !slices.Contains(only, d.ID) {
			continue
		}
		e := ContextEntry{Name: d.Name, Scope: ScopeName(d.Scope), Title: shortText(d.Title, 160), Local: d.Policy.Storage == "local-only",
			Overlay: d.Overlay, key: fmt.Sprintf("d/%02d/%s/%s", r, d.Name, d.ID)}
		if d.Summary != nil {
			s := shortText(*d.Summary, 512)
			e.Summary = &s
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b ContextEntry) int { return strings.Compare(a.key, b.key) })
	return out, rows.Err()
}

// DeleteContext removes a document by name. A published document is deleted
// with a synced tombstone; an unpublished one is removed locally.
func (a App) DeleteContext(ctx context.Context, selector, cwd, name, scope, ifRevision string) (ContextReceipt, error) {
	var out ContextReceipt
	parsed, err := ParseContextScope(scope)
	if err != nil {
		return out, err
	}
	var s Scope
	if scope == "" {
		// Without --scope, delete the document context get shows: the most
		// specific visible scope that has it.
		visible, err := a.GetContext(ctx, selector, cwd, name, "")
		if err != nil {
			return out, err
		}
		s = visible.Document.Scope
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	if scope != "" {
		if s, _, _, err = contextScope(ctx, db, a, selector, cwd, parsed); err != nil {
			return out, err
		}
	}
	d, _, err := findContext(ctx, db, s, name)
	if err != nil {
		return out, err
	}
	if ifRevision != "" && ifRevision != d.Revision {
		return out, Fail("revision-conflict", "document changed; read its current revision before deleting")
	}
	published := func(q rowQuerier, id string) (bool, error) {
		var p bool
		err := q.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sync_baselines WHERE path=?)", recordPath(id)).Scan(&p)
		return p, err
	}
	shared, err := published(db, d.ID)
	if err != nil {
		return out, err
	}
	if !shared {
		// Sync cannot publish the document while this holds the sync lock, and
		// the write transaction re-reads it, so a newer revision or a
		// publication since the first read is never removed locally.
		release, err := a.syncOwner(ctx)
		if err != nil {
			return out, err
		}
		err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
			cur, _, err := findContext(ctx, c, s, name)
			if err != nil {
				return false, err
			}
			if cur.ID != d.ID || cur.Revision != d.Revision {
				return false, Fail("revision-conflict", "document changed; read its current revision before deleting")
			}
			if shared, err = published(c, d.ID); err != nil || shared {
				return false, err
			}
			for _, stmt := range []string{"DELETE FROM context_fts WHERE id=?", "DELETE FROM context_bodies WHERE record_id=?",
				"DELETE FROM sync_outbox WHERE id=?", "DELETE FROM records WHERE id=?"} {
				if _, err := c.ExecContext(ctx, stmt, d.ID); err != nil {
					return false, err
				}
			}
			return false, nil
		})
		release()
		if err != nil {
			return out, err
		}
	}
	out.Document, out.Changed = *d, true
	out.Document.Deleted = true
	if shared {
		_, err = a.ChangeDeletion(ctx, d.ID, d.Revision, "")
	}
	return out, err
}

// RestoreContext restores a deleted published document from history.
func (a App) RestoreContext(ctx context.Context, id, revision, commit string) (SyncResult, error) {
	return a.ChangeDeletion(ctx, id, revision, commit)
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
	if d.SchemaVersion != 1 || !validPolicy(d.Policy) {
		return Fail("unsupported-schema", "unsupported context record schema or policy")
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
		return Fail("not-subscribed", "subscribe to this Project to use its context")
	}
	return err
}

// indexDoc refreshes a document's full-text entry. Documents of Projects this
// device unsubscribed from are not indexed.
func indexDoc(ctx context.Context, c *sql.Conn, d ContextDoc) error {
	if _, err := c.ExecContext(ctx, "DELETE FROM context_fts WHERE id=?", d.ID); err != nil {
		return err
	}
	if d.Deleted {
		return nil
	}
	if d.Scope.Kind == "project" {
		if err := requireSubscription(ctx, c, d.Scope.ID); err != nil {
			if Classify(err).Code == "not-subscribed" {
				return nil
			}
			return err
		}
	}
	content := d.Name + " " + d.Title
	if d.Summary != nil {
		content += " " + *d.Summary
	}
	if d.Body != nil {
		content += " " + *d.Body
	}
	_, err := c.ExecContext(ctx, "INSERT INTO context_fts VALUES(?,?,?)", d.ID, scopeKey(d.Scope), content)
	return err
}

func reindex(ctx context.Context, c *sql.Conn) error {
	if _, err := c.ExecContext(ctx, "DELETE FROM context_fts"); err != nil {
		return err
	}
	rows, err := c.QueryContext(ctx, "SELECT r.metadata,b.body FROM records r JOIN context_bodies b ON b.record_id=r.id WHERE r.kind='context'")
	if err != nil {
		return err
	}
	docs := []ContextDoc{}
	for rows.Next() {
		var raw, body string
		if err = rows.Scan(&raw, &body); err != nil {
			rows.Close()
			return err
		}
		var d ContextDoc
		if err = decodeContext(raw, &d); err != nil {
			rows.Close()
			return err
		}
		d.Body = &body
		docs = append(docs, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, d := range docs {
		if err = indexDoc(ctx, c, d); err != nil {
			return err
		}
	}
	return nil
}

// ShowContext is the agent landing page. The first page carries the Project,
// environment, topology, execution index and peer devices; every page
// carries a slice of the document and Resource indexes.
func (a App) ShowContext(ctx context.Context, selector, cwd, variant, cursor string) (ContextResult, error) {
	out := ContextResult{Documents: []ContextEntry{}}
	db, loc, err := a.openContext(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	out.Project = loc.project
	// Templates are in env list; the page indexes their names.
	out.Project.Env, out.Project.Variants = nil, nil
	var stamp string
	if err := db.QueryRowContext(ctx, "SELECT last_sync_at FROM sync_state").Scan(&stamp); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	if stamp != "" {
		out.LastSyncAt = &stamp
	}
	here, err := locateAt(ctx, db, *loc.resolution, selector != "")
	if err != nil {
		return out, err
	}
	if cursor == "" {
		env := &Environment{DeviceID: here.device.ID, Name: here.device.Name, OS: runtime.GOOS, Arch: runtime.GOARCH,
			Tags: currentDeviceTags(here.device), CWD: cwd, Branch: here.branch}
		out.Environment = env
		if env.Variant, err = resolveVariant(here.project, variant, here.branch); err != nil && variant != "" {
			return out, err
		}
		topology := &Topology{Checkouts: []string{}}
		checkouts, err := projectCheckouts(ctx, db, here.device.ID, loc.project.ID)
		if err != nil {
			return out, err
		}
		for _, b := range checkouts {
			topology.Checkouts = append(topology.Checkouts, b.Path)
		}
		if topology.Links, err = projectTopology(ctx, db, here.device.ID, loc.project); err != nil {
			return out, err
		}
		out.Topology = topology
		out.Execution = &ExecutionIndex{Env: slices.Sorted(maps.Keys(here.project.Env)), Variants: variantEntries(here.project, false)}
		if len(out.Execution.Variants) == 0 {
			out.Execution.Variants = nil
		}
		if out.Devices, err = peerDevices(ctx, db, here.device.ID); err != nil {
			return out, err
		}
	}
	entries, err := contextEntries(ctx, db, visibleScopes(loc.workspace, loc.device, loc.project), nil)
	if err != nil {
		return out, err
	}
	resources, err := projectResources(ctx, db, loc.project.ID)
	if err != nil {
		return out, err
	}
	bindings, err := projectBindings(ctx, db, loc.project.ID)
	if err != nil {
		return out, err
	}
	// Documents ("d/...") page before Resources ("r/...").
	for _, e := range entries {
		if e.key <= cursor {
			continue
		}
		if len(out.Documents) == 100 {
			out.Truncated = true
			break
		}
		out.Documents = append(out.Documents, e)
	}
	// Resources page in the order of their cursor keys, which can differ
	// from name order ("db-admin/" sorts before "db/").
	resourceKey := func(r Resource) string { return "r/" + r.Identity + "/" + r.ID }
	paged := slices.Clone(resources)
	slices.SortFunc(paged, func(a, b Resource) int { return strings.Compare(resourceKey(a), resourceKey(b)) })
	for _, r := range paged {
		key := resourceKey(r)
		if key <= cursor || out.Truncated {
			continue
		}
		if len(out.Documents)+len(out.Resources) == 100 {
			out.Truncated = true
			break
		}
		v, err := viewResource(ctx, db, here.device.ID, resources, r)
		if err != nil {
			return out, err
		}
		entry := ResourceEntry{Identity: r.Identity, Endpoint: shortText(v.endpoint.URI, 256), Secrets: resourceSecrets(bindings, r), Purpose: shortText(r.Purpose, 160)}
		if v.parent != nil {
			entry.Parent = v.parent.Identity
		}
		out.Resources = append(out.Resources, entry)
		out.resourceKey = append(out.resourceKey, key)
	}
	if out.Truncated {
		out.NextCursor = out.lastKey()
	}
	return out, nil
}

// peerDevices lists the workspace's other devices.
func peerDevices(ctx context.Context, db projectReader, self string) ([]DeviceSummary, error) {
	devices, err := readDeviceSummaries(ctx, db)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(devices, func(d DeviceSummary) bool { return d.ID == self }), nil
}

// lastKey is the page key of the last index entry on the page.
func (r ContextResult) lastKey() string {
	if len(r.Resources) > 0 {
		return r.resourceKey[len(r.Resources)-1]
	}
	if len(r.Documents) > 0 {
		return r.Documents[len(r.Documents)-1].key
	}
	return ""
}
