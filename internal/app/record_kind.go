package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"unicode/utf8"
)

// recordKind is the seam each published Record kind plugs into. Snapshot
// decoding, validation, installation, export, dependency planning and
// deferred-record retention iterate recordKinds instead of switching on a
// kind name, so a new kind is one entry in this table.
type recordKind struct {
	name string
	// table holds the installed local projection. A baseline record that is
	// absent from it was deferred, not deleted.
	table string
	// decode fills the kind's typed payload. A nil decode reads recordPayload.
	decode func(r *remoteRecord, payload json.RawMessage, fields map[string]json.RawMessage) error
	// detailedDecodeErrors reports decode failures as an incomplete record of this kind.
	detailedDecodeErrors bool
	// validate checks one record within a snapshot.
	validate func(r remoteRecord, s *snapshotCheck) error
	// references reports whether r's typed references resolve to live records.
	references func(r remoteRecord, records map[string]remoteRecord) bool
	// dependencies are the record IDs, besides a Project scope, that r needs.
	dependencies func(r remoteRecord) []string
	// uniqueKey names a workspace-wide uniqueness constraint r participates
	// in; a snapshot holding two live records with one key is invalid.
	uniqueKey func(r remoteRecord) string
	// heldKeys name further uniqueness constraints that a published snapshot
	// may already break (data from before the constraint existed). Sync
	// still holds a pending record that would add a collision.
	heldKeys func(r remoteRecord) []string
	// mergeEqual lets two devices make the same edit: a pending record that
	// leaves the state another device already published is no conflict.
	mergeEqual bool
	// install writes the local projection of r.
	install func(ctx context.Context, c *sql.Conn, files map[string][]byte, r remoteRecord) error
	// exportIdentity tracks the exported revision in export_identities.
	exportIdentity bool
	// export adds every shared record of this kind to the snapshot.
	export func(x *snapshotExport) error
}

// recordKinds is in installation order: a kind only depends on earlier kinds.
// It is assigned in init because exporters consult the registry themselves.
var recordKinds []recordKind

func init() {
	recordKinds = []recordKind{
		projectKind, deviceRecordKind, providerKind, artifactStoreRecordKind, contextKind,
		resourceKind, secretBindingRecordKind, runRecordKind, artifactRecordKind, skillPinRecordKind, skillGroupRecordKind,
		pluginRecordKind, pluginScopeRecordKind,
	}
}

// retiredKinds were removed by ADR 0002 (repository, membership, task) and
// ADR 0003 (configuration). Their records are dropped from fetched
// snapshots, so the next publication removes them from the remote.
var retiredKinds = []string{"repository", "membership", "task", "configuration"}

func lookupKind(name string) (recordKind, bool) {
	for _, k := range recordKinds {
		if k.name == name {
			return k, true
		}
	}
	return recordKind{}, false
}

func registeredKinds(table string) []string {
	var names []string
	for _, k := range recordKinds {
		if k.table == table {
			names = append(names, k.name)
		}
	}
	return names
}

func uniquenessKey(r remoteRecord) string {
	if k, ok := lookupKind(r.Kind); ok && k.uniqueKey != nil {
		return k.uniqueKey(r)
	}
	return ""
}

// heldUniquenessKeys returns r's heldKeys.
func heldUniquenessKeys(r remoteRecord) []string {
	if k, ok := lookupKind(r.Kind); ok && k.heldKeys != nil {
		return k.heldKeys(r)
	}
	return nil
}

// uniquenessKeys returns every uniqueness key the sync planner enforces for r.
func uniquenessKeys(r remoteRecord) []string {
	keys := heldUniquenessKeys(r)
	if key := uniquenessKey(r); key != "" {
		keys = append(keys, key)
	}
	return keys
}

// snapshotCheck carries cross-record state while a snapshot is validated.
type snapshotCheck struct {
	workspace workspaceFormat
	files     map[string][]byte
}

func invalidCatalog() error {
	return Fail("incomplete", "catalog hash or reference validation failed")
}

func workspaceScope(r remoteRecord, s *snapshotCheck) bool {
	return r.Scope == (Scope{"workspace", s.workspace.WorkspaceID})
}

func liveRecord(records map[string]remoteRecord, id, kind string) bool {
	r, ok := records[id]
	return ok && r.Kind == kind && !r.Deleted
}

func installEnvelope(ctx context.Context, c *sql.Conn, _ map[string][]byte, r remoteRecord) error {
	b, err := json.Marshal(r.publishedEnvelope)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata", r.ID, scopeProjectID(r.Scope), r.Kind, string(b))
	return err
}

// scopeProject is the records.project_id of a scope: NULL outside a Project.
func scopeProjectID(s Scope) any {
	if s.Kind == "project" {
		return s.ID
	}
	return nil
}

func noInvalidDependencies(r remoteRecord, records map[string]remoteRecord) bool {
	return len(invalidDependencies(r, records)) == 0
}

// invalidDependencies checks the relationships, not only the existence, of a
// record's live dependencies. The planner uses these IDs to hold pending
// operations that broke them.
func invalidDependencies(r remoteRecord, records map[string]remoteRecord) []string {
	var invalid []string
	switch r.Kind {
	case secretBindingKind:
		if id := r.SecretBinding.ResourceID; id != "" {
			resource := records[id]
			if resource.Kind != "resource" || resource.Deleted || resource.Policy.Storage != "shared" || resource.Scope != r.Scope {
				invalid = append(invalid, id)
			}
		}
	case "resource":
		if id := r.Resource.ParentID; id != "" {
			parent := records[id]
			if parent.Kind != "resource" || parent.Deleted || parent.Policy.Storage != "shared" || parent.Scope != r.Scope || parent.Resource.ParentID != "" {
				invalid = append(invalid, id)
			}
		}
	}
	return invalid
}

var projectKind = recordKind{
	name:  "project",
	table: "projects",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return decodeProject(payload, &r.Project, &r.legacyProject, &r.legacyEnv)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		p := r.Project
		if p.ID != r.ID || !workspaceScope(r, s) || validateProject(p) != nil || !validTimestamp(p.CreatedAt) {
			return invalidCatalog()
		}
		return nil
	},
	uniqueKey: func(r remoteRecord) string { return "slug:" + r.Project.Slug },
	// A checkout is identified by remote and subdir, so two Projects must not
	// share a pair. Projects converted from before ADR 0002 may already.
	heldKeys: func(r remoteRecord) []string {
		keys := make([]string, 0, len(r.Project.Remotes))
		for _, remote := range r.Project.Remotes {
			keys = append(keys, "remote:"+remote+"\x00"+r.Project.Subdir)
		}
		return keys
	},
	install: func(ctx context.Context, c *sql.Conn, _ map[string][]byte, r remoteRecord) error {
		if r.legacyProject {
			// A record published before ADR 0002 carries no topology; keep
			// what this device folded from its retired memberships.
			_, err := c.ExecContext(ctx, "INSERT INTO projects(id,slug,created_at) VALUES(?,?,?) ON CONFLICT(id) DO UPDATE SET slug=excluded.slug", r.ID, r.Project.Slug, r.Project.CreatedAt)
			return err
		}
		p := r.Project
		if r.legacyEnv {
			// A record published before ADR 0003 carries no env; keep what
			// this device folded from its retired Profiles.
			if local, err := selectProject(ctx, c, r.ID); err == nil {
				p.Env, p.Variants = local.Env, local.Variants
			} else if !errors.Is(err, sql.ErrNoRows) && Classify(err).Code != "project-not-found" {
				return err
			}
		}
		return saveProject(ctx, c, p)
	},
	exportIdentity: true,
	export: func(x *snapshotExport) error {
		list, err := listProjects(x.ctx, x.conn, true)
		if err != nil {
			return err
		}
		for _, p := range list.Projects {
			x.projects[p.ID] = true
			if err = x.add(p.ID, "project", Scope{"workspace", x.conf.WorkspaceID}, p.payload(), nil); err != nil {
				return err
			}
		}
		return nil
	},
}

var deviceRecordKind = recordKind{
	name:  deviceKind,
	table: "devices",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.Device)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		if r.Device.ID != r.ID || !workspaceScope(r, s) || !validDeviceSummary(r.Device) {
			return invalidCatalog()
		}
		return nil
	},
	install: func(ctx context.Context, c *sql.Conn, _ map[string][]byte, r remoteRecord) error {
		d := r.Device
		tags, _ := json.Marshal(d.Tags)
		_, err := c.ExecContext(ctx, `INSERT INTO devices VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET
			name=excluded.name,os=excluded.os,arch=excluded.arch,tags=excluded.tags,updated_at=excluded.updated_at`,
			d.ID, d.Name, d.OS, d.Arch, string(tags), d.UpdatedAt)
		return err
	},
	exportIdentity: true,
	export: func(x *snapshotExport) error {
		devices, err := readDeviceSummaries(x.ctx, x.conn)
		if err != nil {
			return err
		}
		for _, d := range devices {
			if !validDeviceSummary(d) {
				return Fail("invalid-record", "invalid device summary")
			}
			if err = x.add(d.ID, deviceKind, Scope{"workspace", x.conf.WorkspaceID}, d, nil); err != nil {
				return err
			}
		}
		return nil
	},
}

// validRecordScope reports a workspace, tag or Project scope.
func validRecordScope(scope Scope, workspace string) bool {
	switch scope.Kind {
	case "workspace":
		return scope.ID == workspace
	case "tag":
		return len(scope.ID) <= 63 && tagToken.MatchString(scope.ID)
	case "project":
		return validUUID(scope.ID)
	}
	return false
}

var contextKind = recordKind{
	name:  "context",
	table: "records",
	// Documents are addressed by name within a scope, so two devices that
	// create one name concurrently publish only the first; the other is held.
	uniqueKey: func(r remoteRecord) string {
		return "context:" + r.Scope.Kind + ":" + r.Scope.ID + ":" + r.Value.Name
	},
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return decodeContextPayload(r.ID, payload, &r.Value)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		v := r.Value
		if !validRecordScope(r.Scope, s.workspace.WorkspaceID) || !validDocName(v.Name) || !fieldText(v.Title) || v.Body == nil ||
			v.Summary != nil && !plainText(*v.Summary, 4096) {
			return invalidCatalog()
		}
		b, ok := s.files["objects/"+v.Body.SHA256]
		if !ok || len(b) > BodyLimit || v.Body.Type != "text/markdown" || v.Body.Size != len(b) || digest(b) != v.Body.SHA256 || !utf8.Valid(b) {
			return invalidCatalog()
		}
		return nil
	},
	install: func(ctx context.Context, c *sql.Conn, files map[string][]byte, r remoteRecord) error {
		v := r.Value
		d := ContextDoc{Deleted: r.Deleted, SchemaVersion: 1, ID: r.ID, Kind: r.Kind, WorkspaceID: r.WorkspaceID, Scope: r.Scope,
			Revision: r.Revision, PreviousRevision: r.PreviousRevision, OperationID: r.OperationID, DeviceID: r.Provenance.DeviceID,
			UpdatedAt: r.Provenance.UpdatedAt, Name: v.Name, Title: v.Title, Summary: v.Summary, Overlay: v.Overlay, Policy: Policy{"shared", "full"}}
		b, _ := json.Marshal(d)
		if _, err := c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,'context',?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata", r.ID, scopeProjectID(r.Scope), string(b)); err != nil {
			return err
		}
		body := string(files["objects/"+v.Body.SHA256])
		if _, err := c.ExecContext(ctx, "INSERT INTO context_bodies VALUES(?,?) ON CONFLICT(record_id) DO UPDATE SET body=excluded.body", r.ID, body); err != nil {
			return err
		}
		d.Body = &body
		return indexDoc(ctx, c, d)
	},
	export: func(x *snapshotExport) error {
		return x.eachRecord("context", func(id, pid, raw string, body sql.NullString) error {
			var d ContextDoc
			if err := decodeContext(raw, &d); err != nil {
				return err
			}
			if d.SchemaVersion != 1 || !validPolicy(d.Policy) {
				return Fail("invalid-policy", "unsupported record schema or policy blocks export")
			}
			if d.Policy.Storage == "local-only" {
				return nil
			}
			projectOK := d.Scope.Kind != "project" || d.Scope.ID == pid && x.projects[pid]
			if d.ID != id || d.Kind != "context" || !validRecordScope(d.Scope, x.conf.WorkspaceID) || !projectOK ||
				d.WorkspaceID != x.conf.WorkspaceID || !body.Valid || len(raw) > MetadataLimit || len(body.String) > BodyLimit {
				return Fail("invalid-reference", "shared context has invalid metadata, object or scope dependency")
			}
			data := []byte(body.String)
			hash := digest(data)
			x.files["objects/"+hash] = data
			payload := map[string]any{"name": d.Name, "title": d.Title, "summary": d.Summary,
				"body": map[string]any{"type": "text/markdown", "size": len(data), "sha256": hash}}
			if d.Overlay {
				payload["overlay"] = true
			}
			return x.add(id, "context", d.Scope, payload, &d)
		})
	},
}

var providerKind = recordKind{
	name:  "provider",
	table: "providers",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.Provider)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		if !workspaceScope(r, s) || !validProviderRecord(s.workspace.WorkspaceID, r.ID, r.Provider) {
			return invalidCatalog()
		}
		return nil
	},
	uniqueKey: func(r remoteRecord) string { return "provider:" + r.Provider.Name },
	install: func(ctx context.Context, c *sql.Conn, _ map[string][]byte, r remoteRecord) error {
		if r.Deleted {
			_, err := c.ExecContext(ctx, "DELETE FROM providers WHERE id=?", r.ID)
			return err
		}
		return saveProvider(ctx, c, r.Provider)
	},
	exportIdentity: true,
	export: func(x *snapshotExport) error {
		providers, err := readProviders(x.ctx, x.conn)
		if err != nil {
			return err
		}
		for _, p := range providers {
			if !validProviderRecord(x.conf.WorkspaceID, p.ID, p) {
				return Fail("invalid-reference", "a named provider has an invalid identity")
			}
			if err = x.add(p.ID, "provider", Scope{"workspace", x.conf.WorkspaceID}, p, nil); err != nil {
				return err
			}
		}
		return nil
	},
}

// Resource and SecretBinding records are stored as published envelopes,
// optionally local-only, in the generic records table.
func exportEnvelopeKind(kind, disclosure string, validate func(remoteRecord) error) func(x *snapshotExport) error {
	sharedOnly := kind == secretBindingKind
	return func(x *snapshotExport) error {
		return x.eachRecord(kind, func(id, pid, raw string, body sql.NullString) error {
			r, err := decodeRecord([]byte(raw))
			if err != nil {
				return err
			}
			if r.Kind != kind || r.Scope.Kind != "project" || !validPolicy(r.Policy) || r.Policy.AgentDisclosure != disclosure ||
				sharedOnly && r.Policy.Storage != "shared" {
				return Fail("invalid-record", "invalid "+kind+" record scope or policy")
			}
			if err = validate(r); err != nil {
				return err
			}
			if r.Policy.Storage == "local-only" {
				return nil
			}
			if !validUUID(r.ID) || r.ID != id || r.Scope.ID != pid || !x.projects[pid] || r.WorkspaceID != x.conf.WorkspaceID || body.Valid {
				return Fail("invalid-reference", "shared "+kind+" has an invalid Project dependency")
			}
			if _, exists := x.files[recordPath(id)]; exists {
				return Fail("record-collision", "shared "+kind+" ID collides with another record")
			}
			if err = x.addJSON(recordPath(id), r.publishedEnvelope); err != nil {
				return err
			}
			x.ops = append(x.ops, r.OperationID)
			return nil
		})
	}
}

var resourceKind = recordKind{
	name:  "resource",
	table: "records",
	// Resources are addressed by name within their Project.
	uniqueKey: func(r remoteRecord) string { return "resource:" + r.Scope.ID + ":" + r.Resource.Identity },
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return decodeResourceSpec(r.ID, payload, &r.Resource, r.Deleted)
	},
	validate: func(r remoteRecord, _ *snapshotCheck) error {
		if r.Scope.Kind != "project" || r.Policy.AgentDisclosure != "full" || validateResourceSpec(r.Resource, true) != nil {
			return invalidCatalog()
		}
		return nil
	},
	references: noInvalidDependencies,
	dependencies: func(r remoteRecord) []string {
		if r.Resource.ParentID == "" {
			return nil
		}
		return []string{r.Resource.ParentID}
	},
	install: installEnvelope,
	export: exportEnvelopeKind("resource", "full", func(r remoteRecord) error {
		return validateResourceSpec(r.Resource, r.Policy.Storage == "shared")
	}),
}

var secretBindingRecordKind = recordKind{
	name:  secretBindingKind,
	table: "records",
	// An alias is addressed per Resource (or standalone) within a Project, so
	// two devices that bind one alias concurrently publish only the first.
	// Bindings published before ADR 0002 can already share one; findBinding
	// reports those as binding-conflict, so a snapshot holding them stays valid.
	heldKeys: func(r remoteRecord) []string {
		return []string{"secret-binding:" + r.Scope.ID + ":" + r.SecretBinding.ResourceID + ":" + r.SecretBinding.Alias}
	},
	decode: func(r *remoteRecord, payload json.RawMessage, fields map[string]json.RawMessage) error {
		for field, keys := range map[string][]string{
			"scope":      {"kind", "id"},
			"provenance": {"deviceId", "updatedAt"},
			"policy":     {"storage", "agentDisclosure"},
		} {
			if err := exactSecretFields(fields[field], keys...); err != nil {
				return err
			}
		}
		return decodeSecretBinding(r.ID, payload, &r.SecretBinding)
	},
	validate: func(r remoteRecord, _ *snapshotCheck) error {
		if r.Scope.Kind != "project" || r.Policy != (Policy{"shared", "reference"}) || validateSecretBinding(r.SecretBinding) != nil {
			return invalidCatalog()
		}
		return nil
	},
	references: noInvalidDependencies,
	dependencies: func(r remoteRecord) []string {
		if r.SecretBinding.ResourceID == "" {
			return nil
		}
		return []string{r.SecretBinding.ResourceID}
	},
	install: installEnvelope,
	export: exportEnvelopeKind(secretBindingKind, "reference", func(r remoteRecord) error {
		return validateSecretBinding(r.SecretBinding)
	}),
}

// exportArtifactKind publishes the shared records of an ADR 0005 kind. A
// local-only record is an artifact still waiting for its upload, or a run
// migrated from before ADR 0005 that none of its artifacts has published.
func exportArtifactKind(kind string, valid func(remoteRecord, string) bool) func(x *snapshotExport) error {
	return func(x *snapshotExport) error {
		return x.eachRecord(kind, func(id, pid, raw string, body sql.NullString) error {
			r, err := decodeRecord([]byte(raw))
			if err != nil {
				return err
			}
			if r.Policy.Storage == "local-only" {
				return nil
			}
			projectOK := r.Scope.Kind == "workspace" && pid == "" || r.Scope.Kind == "project" && r.Scope.ID == pid && x.projects[pid]
			if !validUUID(id) || r.ID != id || r.Kind != kind || !projectOK || r.WorkspaceID != x.conf.WorkspaceID ||
				r.Policy.Storage != "shared" || body.Valid || !valid(r, x.conf.WorkspaceID) {
				return Fail("invalid-reference", "shared "+kind+" has invalid metadata or Project dependency")
			}
			if _, exists := x.files[recordPath(id)]; exists {
				return Fail("record-collision", "shared "+kind+" ID collides with another record")
			}
			if err = x.addJSON(recordPath(id), r.publishedEnvelope); err != nil {
				return err
			}
			x.ops = append(x.ops, r.OperationID)
			return nil
		})
	}
}

func validStoreRecord(r remoteRecord, workspace string) bool {
	return r.Scope == (Scope{"workspace", workspace}) && r.ID == artifactStoreID(workspace) && r.Policy == (Policy{"shared", "reference"}) &&
		validateArtifactStore(r.ArtifactStore) == nil
}

func validRunRecord(r remoteRecord, _ string) bool {
	return r.Scope.Kind == "project" && r.Policy == (Policy{"shared", "full"}) && validRunSpec(r.Run)
}

func validArtifactRecord(r remoteRecord, _ string) bool {
	return r.Scope.Kind == "project" && r.Policy == (Policy{"shared", "full"}) && validArtifactSpec(r.ID, r.Artifact, true)
}

var artifactStoreRecordKind = recordKind{
	name:  artifactStoreKind,
	table: "records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.ArtifactStore)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		if !validStoreRecord(r, s.workspace.WorkspaceID) {
			return invalidCatalog()
		}
		return nil
	},
	uniqueKey: func(remoteRecord) string { return artifactStoreKind },
	install:   installEnvelope,
	export:    exportArtifactKind(artifactStoreKind, validStoreRecord),
}

var runRecordKind = recordKind{
	name:  runKind,
	table: "records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.Run)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		if !validRunRecord(r, "") {
			return invalidCatalog()
		}
		return nil
	},
	install: installEnvelope,
	export:  exportArtifactKind(runKind, validRunRecord),
}

// Artifact records reference their run softly: a run is recorded when exec
// finishes, after artifacts captured during it.
var artifactRecordKind = recordKind{
	name:  artifactKind,
	table: "records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.Artifact)
	},
	validate: func(r remoteRecord, s *snapshotCheck) error {
		if !validArtifactRecord(r, "") {
			return invalidCatalog()
		}
		return nil
	},
	install: installEnvelope,
	export:  exportArtifactKind(artifactKind, validArtifactRecord),
}

func installSkillKind(ctx context.Context, c *sql.Conn, files map[string][]byte, r remoteRecord) error {
	for _, path := range r.skillObjects() {
		if _, err := c.ExecContext(ctx, "INSERT OR IGNORE INTO sync_objects VALUES(?,COALESCE(?,X''))", path, files[path]); err != nil {
			return err
		}
	}
	return installSkillRecord(ctx, c, r)
}

func validateSkillKind(r remoteRecord, s *snapshotCheck) error {
	if err := r.validateSkillRecord(s.workspace.WorkspaceID); err != nil {
		return err
	}
	if r.Kind != skillPinKind || r.SkillPin.SourceKind != "private" {
		return nil
	}
	_, err := privateSkillData(r.SkillPin, func(path string) ([]byte, error) {
		if data, ok := s.files[path]; ok {
			return data, nil
		}
		return nil, Fail("incomplete", "private Skill object is missing")
	})
	return err
}

var skillPinRecordKind = recordKind{
	name:  skillPinKind,
	table: "skill_records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.SkillPin)
	},
	validate: validateSkillKind,
	install:  installSkillKind,
	export:   func(x *snapshotExport) error { return x.exportSkillRecords(skillPinKind) },
}

var skillGroupRecordKind = recordKind{
	name:  skillGroupKind,
	table: "skill_records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.SkillGroup)
	},
	validate: validateSkillKind,
	references: func(r remoteRecord, records map[string]remoteRecord) bool {
		for _, id := range skillGroupDependencies(r) {
			if !liveRecord(records, id, skillPinKind) {
				return false
			}
		}
		return true
	},
	dependencies: skillGroupDependencies,
	install:      installSkillKind,
	export:       func(x *snapshotExport) error { return x.exportSkillRecords(skillGroupKind) },
}

func queryStrings(ctx context.Context, c *sql.Conn, query string, args ...any) ([]string, error) {
	rows, err := c.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
