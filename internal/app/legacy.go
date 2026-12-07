package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"net"
	"net/netip"
	"reflect"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// ADR 0002 replaced the pre-v1 model. Records published before it are read in
// their old shape and converted with the same deterministic functions the
// one-time local migration uses, so devices that migrate independently arrive
// at identical records.

func init() { store.Migrations[15] = migrateV15 }

// legacyNamespace derives migrated revisions and operation IDs from the old
// ones: every device converting the same record publishes the same identity.
var legacyNamespace = uuid.MustParse("6f3c2d55-0a8e-4b8e-9d0e-7a0c1e2f0b15")

func legacyID(old string) string {
	if old == "" {
		return uuid.NewString()
	}
	return uuid.NewSHA1(legacyNamespace, []byte("ctxferry-v15/"+old)).String()
}

// legacySlug maps free text to a lowercase hyphenated slug of at most 63
// characters, valid as a name, alias or tag.
func legacySlug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			sep := dash && b.Len() > 0
			// Stop before a separator and character would pass 63 bytes.
			if sep && b.Len()+2 > 63 || b.Len()+1 > 63 {
				break
			}
			if sep {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
			continue
		}
		dash = true
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "x"
	}
	return out
}

// legacyDocName names a document published before ADR 0002, which had only a
// title. Titles need not be unique ("Setup guide", "Setup-guide"), so the name
// ends with the start of the document ID. It depends only on the record, so
// every device and every snapshot decode derives the same name.
func legacyDocName(title, id string) string {
	suffix := strings.ReplaceAll(id, "-", "")
	suffix = suffix[:min(8, len(suffix))]
	name := legacySlug(title)
	if name == "x" {
		return "doc-" + suffix
	}
	if len(name) > 54 {
		name = strings.TrimRight(name[:54], "-")
	}
	return name + "-" + suffix
}

// legacyResourceName names a Resource published before ADR 0002. An identity
// that is already a valid name keeps it (migrateRecords refuses two live
// Resources of one Project that share it). Any other identity is slugged and, because distinct
// identities ("db.dev", "DB_dev") can slug alike, ends with the start of its
// record ID, like legacyDocName. It depends only on the record, so every
// device derives the same name.
func legacyResourceName(identity, id string) string {
	return legacyIDName(identity, id, "resource")
}

// legacyAlias converts a SecretBinding alias published before ADR 0002 like
// legacyResourceName: a valid alias is kept, and any other is slugged with the
// start of its record ID, so "db.password" cannot become a second
// "db-password" on the same Resource.
func legacyAlias(alias, id string) string {
	return legacyIDName(alias, id, "secret")
}

func legacyIDName(value, id, fallback string) string {
	if resourceName.MatchString(value) {
		return value
	}
	suffix := strings.ReplaceAll(id, "-", "")
	suffix = suffix[:min(8, len(suffix))]
	name := legacySlug(value)
	if name == "x" {
		return fallback + "-" + suffix
	}
	if len(name) > 54 {
		name = strings.TrimRight(name[:54], "-")
	}
	return name + "-" + suffix
}

// legacyTitle fits a title published before ADR 0002 to the current rule: one
// line of at most 1024 bytes without control characters. Like legacyDocName it
// depends only on the record, so every device converts it alike.
func legacyTitle(title string) string {
	if fieldText(title) {
		return title
	}
	t := strings.Join(strings.FieldsFunc(title, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if t == "" {
		return "Untitled"
	}
	return shortText(t, 1000)
}

// legacySummary fits a summary published before ADR 0002, which allowed up to
// the metadata limit, to the current 4096-byte plain-text rule.
func legacySummary(summary *string) *string {
	if summary == nil || plainText(*summary, 4096) {
		return summary
	}
	s := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' || r == utf8.RuneError {
			return -1
		}
		return r
	}, strings.ToValidUTF8(*summary, ""))
	if len(s) > 4096 {
		s = shortText(s, 4090)
	}
	return &s
}

// decodeProject reads a Project payload. One published before ADR 0002 has
// only id, slug and createdAt (legacy), and one published before ADR 0003 has
// no env (legacyEnv).
func decodeProject(raw []byte, p *Project, legacy, legacyEnv *bool) error {
	fields, err := objectFields(raw)
	if err != nil || !distinctMembers(raw) {
		return Fail("incomplete", "invalid Project payload")
	}
	if _, ok := fields["remotes"]; ok {
		var wire projectPayload
		if err := strictJSON(raw, &wire); err != nil {
			return err
		}
		*p = Project(wire)
		_, hasEnv := fields["env"]
		*legacyEnv = !hasEnv
	} else {
		var old struct {
			ID        string `json:"id"`
			Slug      string `json:"slug"`
			CreatedAt string `json:"createdAt"`
		}
		if err := strictJSON(raw, &old); err != nil {
			return err
		}
		*p = Project{ID: old.ID, Slug: old.Slug, CreatedAt: old.CreatedAt}
		*legacy, *legacyEnv = true, true
	}
	p.normalize()
	return nil
}

// decodeContextPayload reads a ContextDoc payload. One published before ADR
// 0002 has purpose, source and freshness fields and no name.
func decodeContextPayload(id string, raw []byte, v *recordPayload) error {
	fields, err := objectFields(raw)
	if err != nil {
		return Fail("incomplete", "invalid context payload")
	}
	if _, ok := fields["name"]; ok {
		return strictJSON(raw, v)
	}
	var old struct {
		Title      string          `json:"title"`
		Purpose    string          `json:"purpose"`
		Source     string          `json:"source"`
		Summary    *string         `json:"summary"`
		ObservedAt *string         `json:"observedAt"`
		ValidUntil string          `json:"validUntil"`
		Body       *objectManifest `json:"body"`
	}
	if err := strictJSON(raw, &old); err != nil {
		return err
	}
	*v = recordPayload{Name: legacyDocName(old.Title, id), Title: legacyTitle(old.Title), Summary: legacySummary(old.Summary), Body: old.Body}
	return nil
}

func validDocName(name string) bool { return resourceName.MatchString(name) }

// legacyResource is a Resource payload published before ADR 0002.
type legacyResource struct {
	Identity  string   `json:"identity"`
	Kind      string   `json:"kind"`
	Stage     string   `json:"stage"`
	Purpose   string   `json:"purpose"`
	Endpoints []string `json:"endpoints"`
	Network   string   `json:"network,omitempty"`
	Platforms []string `json:"platforms"`
}

// convert folds kind and stage into tags, the network and a single platform
// into required device tags, and host:port into tcp:// (local-tcp:// for a
// loopback endpoint), as schema v15 (ADR 0002) did. Required tags must all
// match, so a list of several platforms (any one of them was enough) or a
// platform that is no valid tag cannot be represented; convert then reports
// false instead of dropping the restriction.
func (old legacyResource) convert(id string, shared bool) (resourceSpecV15, bool) {
	spec := resourceSpecV15{Identity: legacyResourceName(old.Identity, id), Purpose: old.Purpose, Endpoints: []string{},
		Tags: sortedSet([]string{legacySlug(old.Kind), legacySlug(old.Stage)}), Attributes: map[string]string{}}
	if !plainText(spec.Purpose, 1024) {
		spec.Purpose = shortText(spec.Purpose, 1000)
	}
	for _, endpoint := range old.Endpoints {
		uri, err := tcpEndpointV15("tcp", endpoint, shared)
		if err != nil {
			uri, err = tcpEndpointV15("local-tcp", endpoint, shared)
		}
		if err == nil && !slices.Contains(spec.Endpoints, uri) {
			spec.Endpoints = append(spec.Endpoints, uri)
		}
	}
	var requires []string
	if old.Network != "" {
		requires = append(requires, legacySlug(old.Network))
	}
	if platforms := sortedSet(old.Platforms); len(platforms) == 1 && capabilityTag.MatchString(platforms[0]) {
		requires = append(requires, platforms[0])
	} else if len(platforms) > 0 {
		return spec, false
	}
	if len(requires) > 0 {
		spec.RequiresTags = sortedSet(requires)
	}
	return spec, true
}

// tcpEndpointV15 normalizes host:port as schema v15 did: a shared tcp://
// endpoint needed a routable host and local-tcp:// a loopback one. Conversion
// must not depend on the build, so every device derives the same endpoints.
func tcpEndpointV15(scheme, hostport string, shared bool) (string, error) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil || !validPort(port) {
		return "", endpointFail("invalid host:port")
	}
	kind, err := hostKindV15(host)
	if err != nil {
		return "", err
	}
	if scheme == "local-tcp" && kind != "loopback" || scheme == "tcp" && shared && kind != "routable" {
		return "", endpointFail("host does not fit the scheme")
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return scheme + "://" + net.JoinHostPort(host, port), nil
}

// hostKindV15 classifies an endpoint host: loopback, device-local (link-local,
// single-label, .local, .localhost) or routable. It rejects invalid hosts.
func hostKindV15(host string) (string, error) {
	if host == "" {
		return "", endpointFail("endpoint host is required")
	}
	if addr, err := netip.ParseAddr(strings.TrimSuffix(host, ".")); err == nil {
		addr = addr.Unmap()
		switch {
		case addr.IsUnspecified() || addr.IsMulticast():
			return "", endpointFail("endpoint must identify one host")
		case addr.IsLoopback():
			return "loopback", nil
		case addr.IsLinkLocalUnicast() || addr.Zone() != "":
			return "device-local", nil
		}
		return "routable", nil
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if len(name) > 253 {
		return "", endpointFail("endpoint host is invalid")
	}
	for _, label := range strings.Split(name, ".") {
		if !hostLabel.MatchString(label) {
			return "", endpointFail("endpoint host is invalid")
		}
	}
	switch {
	case name == "localhost" || strings.HasSuffix(name, ".localhost"):
		return "loopback", nil
	case !strings.Contains(name, ".") || strings.HasSuffix(name, ".local"):
		return "device-local", nil
	}
	return "routable", nil
}

// resourceSpecV15 is a Resource payload of schema v15 (ADR 0002): several
// endpoints, descriptive tags and required device tags.
type resourceSpecV15 struct {
	Identity     string            `json:"identity"`
	ParentID     string            `json:"parentId,omitempty"`
	Purpose      string            `json:"purpose"`
	Endpoints    []string          `json:"endpoints"`
	RequiresTags []string          `json:"requiresTags,omitempty"`
	Tags         []string          `json:"tags"`
	Attributes   map[string]string `json:"attributes"`
}

// convert keeps the one endpoint ADR 0003 allows and drops tags and required
// device tags, which no longer gate anything. A Resource with several
// endpoints cannot be converted without choosing one: ok is false.
func (old resourceSpecV15) convert() (ResourceSpec, bool) {
	spec := ResourceSpec{Identity: old.Identity, ParentID: old.ParentID, Purpose: old.Purpose, Attributes: old.Attributes}
	if spec.Attributes == nil {
		spec.Attributes = map[string]string{}
	}
	switch len(old.Endpoints) {
	case 0:
	case 1:
		spec.Endpoint = old.Endpoints[0]
	default:
		return spec, false
	}
	return spec, true
}

func severalEndpoints(name string) error {
	return Fail("migration-required", "Resource "+name+" has several endpoints, and a Resource now has one; keep one with the CtxFerry version that published it (ctxferry resource add "+name+" --endpoint <uri>), then sync")
}

// decodeResourceSpec reads a Resource payload of any published shape: before
// ADR 0002 (kind and stage), schema v15 (endpoints) or current (endpoint).
// A deleted Resource's payload is never used again, so a tombstone of one
// that cannot be expressed now decodes without its endpoint instead of
// stopping sync.
func decodeResourceSpec(id string, raw []byte, spec *ResourceSpec, deleted bool) error {
	fields, err := objectFields(raw)
	if err != nil {
		return Fail("incomplete", "invalid Resource payload")
	}
	_, kind := fields["kind"]
	_, stage := fields["stage"]
	_, endpoints := fields["endpoints"]
	var v15 resourceSpecV15
	switch {
	case kind || stage:
		var old legacyResource
		if err := strictJSON(raw, &old); err != nil {
			return err
		}
		// Synced Resources were validated as shared; conversion keeps them valid.
		var ok bool
		if v15, ok = old.convert(id, true); !ok && !deleted {
			return Fail("migration-required", "Resource "+old.Identity+" is limited to several platforms, which Profile environments cannot express; narrow it to one platform with the CtxFerry version that published it, then sync")
		}
	case endpoints:
		if err := strictJSON(raw, &v15); err != nil {
			return err
		}
	default:
		if err := strictJSON(raw, spec); err != nil {
			return err
		}
		if spec.Attributes == nil {
			spec.Attributes = map[string]string{}
		}
		return nil
	}
	if deleted && len(v15.Endpoints) > 1 {
		v15.Endpoints = nil
	}
	converted, ok := v15.convert()
	if !ok {
		return severalEndpoints(v15.Identity)
	}
	*spec = converted
	if deleted {
		// An endpoint legal then but refused now, such as one with a token
		// query parameter, is dropped from a tombstone.
		if current, err := currentResourceSpec(converted, true); err == nil {
			*spec = current
		} else {
			spec.Endpoint = ""
		}
	}
	return nil
}

// legacyContext is a ContextDoc metadata row written before ADR 0002.
type legacyContext struct {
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

// legacyTask is the part of a retired Task the migration needs.
type legacyTask struct {
	CredentialRequirements []struct {
		Name         string `json:"name"`
		ResourceSlot string `json:"resourceSlot"`
		Env          string `json:"env"`
	} `json:"credentialRequirements"`
}

type legacySecretMapping struct {
	TaskID      string `json:"taskId"`
	Requirement string `json:"requirement"`
	BindingID   string `json:"bindingId"`
}

// migrateV15 converts local data to the ADR 0002 model inside the schema
// migration transaction. Synced records that change get the deterministic
// identity legacyID derives from their old revision and operation.
func migrateV15(ctx context.Context, c *sql.Conn) error {
	var initialized bool
	if err := c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM device)").Scan(&initialized); err != nil {
		return err
	}
	if initialized {
		if _, err := c.ExecContext(ctx, "INSERT OR IGNORE INTO devices SELECT id,name,os,arch,'[]',created_at FROM device"); err != nil {
			return err
		}
	}
	if err := migrateProjects(ctx, c); err != nil {
		return err
	}
	tasks, err := migrateRecords(ctx, c)
	if err != nil {
		return err
	}
	if err := migrateConfigurations(ctx, c, tasks); err != nil {
		return err
	}
	if err := migrateLocalConfigurations(ctx, c); err != nil {
		return err
	}
	retired, err := queryStrings(ctx, c, `SELECT id FROM repositories UNION SELECT id FROM memberships`)
	if err != nil {
		return err
	}
	for id := range tasks {
		retired = append(retired, id)
	}
	for _, id := range retired {
		for _, table := range []string{"sync_outbox", "sync_conflicts", "sync_tombstones", "sync_blocked", "export_identities"} {
			if _, err := c.ExecContext(ctx, "DELETE FROM "+table+" WHERE id=?", id); err != nil {
				return err
			}
		}
		if _, err := c.ExecContext(ctx, "DELETE FROM sync_baselines WHERE path=?", recordPath(id)); err != nil {
			return err
		}
	}
	return reindex(ctx, c)
}

// migrateProjects folds each Project's repository remotes and its
// memberships' subdirectory into the Project. A Project now has one
// subdirectory, so memberships that disagree on it, or share one that is not
// portable, stop the upgrade with migration-required instead of losing their
// topology.
func migrateProjects(ctx context.Context, c *sql.Conn) error {
	rows, err := c.QueryContext(ctx, `SELECT p.id, coalesce((SELECT json_group_array(DISTINCT a.remote) FROM memberships m
		JOIN repository_aliases a ON a.repository_id=m.repository_id WHERE m.project_id=p.id),'[]'),
		(SELECT count(DISTINCT s) FROM (SELECT CASE WHEN coalesce(subdirectory,'') IN ('','.') THEN '.' ELSE subdirectory END AS s
			FROM memberships WHERE project_id=p.id)),
		(SELECT min(s) FROM (SELECT CASE WHEN coalesce(subdirectory,'') IN ('','.') THEN '.' ELSE subdirectory END AS s
			FROM memberships WHERE project_id=p.id))
		FROM projects p`)
	if err != nil {
		return err
	}
	type update struct{ id, remotes, subdir string }
	var updates []update
	for rows.Next() {
		var u update
		var subdirs int
		var subdir sql.NullString
		if err := rows.Scan(&u.id, &u.remotes, &subdirs, &subdir); err != nil {
			rows.Close()
			return err
		}
		if subdirs > 1 {
			rows.Close()
			return store.ErrMigrationRequired
		}
		var remotes []string
		_ = json.Unmarshal([]byte(u.remotes), &remotes)
		valid := []string{}
		for _, r := range remotes {
			if validRemote(r) {
				valid = append(valid, r)
			}
		}
		slices.Sort(valid)
		valid = slices.Compact(valid)
		if len(valid) > 32 {
			// The new limit would drop remotes that identify the Project.
			rows.Close()
			return store.ErrMigrationRequired
		}
		raw, _ := json.Marshal(valid)
		u.remotes, u.subdir = string(raw), "."
		if subdir.Valid && subdir.String != "." {
			if !portableSubdir(subdir.String) {
				// The root instead would silently move every checkout.
				rows.Close()
				return store.ErrMigrationRequired
			}
			u.subdir = subdir.String
		}
		updates = append(updates, u)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, u := range updates {
		if _, err := c.ExecContext(ctx, "UPDATE projects SET remotes=?,subdir=? WHERE id=?", u.remotes, u.subdir, u.id); err != nil {
			return err
		}
		if err := migrateIdentity(ctx, c, u.id, func() (any, error) { return scanProjectV15(ctx, c, u.id) }); err != nil {
			return err
		}
	}
	return nil
}

// projectV15 is a Project payload of schema v15, before ADR 0003 added env.
type projectV15 struct {
	ID        string        `json:"id"`
	Slug      string        `json:"slug"`
	Summary   string        `json:"summary"`
	Remotes   []string      `json:"remotes"`
	Subdir    string        `json:"subdir"`
	Tags      []string      `json:"tags"`
	Links     []ProjectLink `json:"links"`
	CreatedAt string        `json:"createdAt"`
}

// scanProjectV15 reads a Project during the v15 migration, before the
// columns of later schemas exist.
func scanProjectV15(ctx context.Context, c *sql.Conn, id string) (projectV15, error) {
	var p projectV15
	var remotes, tags, links string
	err := c.QueryRowContext(ctx, "SELECT id,slug,summary,remotes,subdir,tags,links,created_at FROM projects WHERE id=?", id).
		Scan(&p.ID, &p.Slug, &p.Summary, &remotes, &p.Subdir, &tags, &links, &p.CreatedAt)
	if err != nil {
		return p, err
	}
	if json.Unmarshal([]byte(remotes), &p.Remotes) != nil || json.Unmarshal([]byte(tags), &p.Tags) != nil ||
		json.Unmarshal([]byte(links), &p.Links) != nil {
		return p, Fail("invalid-record", "stored Project topology is invalid")
	}
	full := Project{Remotes: p.Remotes, Tags: p.Tags, Links: p.Links, Subdir: p.Subdir}
	full.normalize()
	p.Remotes, p.Tags, p.Links, p.Subdir = full.Remotes, full.Tags, full.Links, full.Subdir
	return p, nil
}

// migrateIdentity moves a table-backed record's export identity to its
// deterministic successor when its payload changed.
func migrateIdentity(ctx context.Context, c *sql.Conn, id string, payload func() (any, error)) error {
	var revision, operation, fingerprint string
	err := c.QueryRowContext(ctx, "SELECT revision,operation_id,fingerprint FROM export_identities WHERE id=?", id).Scan(&revision, &operation, &fingerprint)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	v, err := payload()
	if err != nil {
		return err
	}
	hash, err := payloadFingerprint(v)
	if err != nil || hash == fingerprint {
		return err
	}
	_, err = c.ExecContext(ctx, "UPDATE export_identities SET revision=?,operation_id=?,fingerprint=?,previous_revision=? WHERE id=?",
		legacyID(revision), legacyID(operation), hash, revision, id)
	return err
}

// migrateRecords converts envelope and context records and removes Tasks,
// returning the removed Tasks by ID.
func migrateRecords(ctx context.Context, c *sql.Conn) (map[string]legacyTask, error) {
	type row struct{ id, kind, raw string }
	identities := map[string]bool{}
	rows, err := c.QueryContext(ctx, "SELECT id,kind,metadata FROM records ORDER BY id")
	if err != nil {
		return nil, err
	}
	var all []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.kind, &r.raw); err != nil {
			rows.Close()
			return nil, err
		}
		all = append(all, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	tasks := map[string]legacyTask{}
	for _, r := range all {
		var updated []byte
		switch r.kind {
		case "task":
			var env struct {
				Payload legacyTask `json:"payload"`
			}
			_ = json.Unmarshal([]byte(r.raw), &env)
			tasks[r.id] = env.Payload
			continue
		case "context":
			var old legacyContext
			if json.Unmarshal([]byte(r.raw), &old) != nil {
				return nil, store.ErrMigrationRequired
			}
			d := ContextDoc{Deleted: old.Deleted, SchemaVersion: 1, ID: old.ID, Kind: "context", WorkspaceID: old.WorkspaceID, Scope: old.Scope,
				Revision: legacyID(old.Revision), PreviousRevision: old.Revision, OperationID: legacyID(old.OperationID), DeviceID: old.DeviceID,
				Name: legacyDocName(old.Title, old.ID), Title: legacyTitle(old.Title), UpdatedAt: old.UpdatedAt, Policy: Policy{old.Policy.Storage, "full"},
				Summary: legacySummary(old.Summary)}
			updated, _ = json.Marshal(d)
		case "resource", secretBindingKind:
			var env publishedEnvelope
			wire := struct {
				*publishedEnvelope
				Payload json.RawMessage `json:"payload"`
			}{publishedEnvelope: &env}
			if json.Unmarshal([]byte(r.raw), &wire) != nil {
				return nil, store.ErrMigrationRequired
			}
			var payload any
			if r.kind == "resource" {
				var old legacyResource
				if json.Unmarshal(wire.Payload, &old) != nil || old.Kind == "" && old.Stage == "" {
					continue
				}
				spec, ok := old.convert(r.id, env.Policy.Storage == "shared")
				if !ok {
					return nil, store.ErrMigrationRequired
				}
				// Old identities were not unique: two live Resources of one
				// Project could share one, told apart only by UUID. A name
				// now addresses a Resource, so neither is chosen silently.
				if !env.Deleted {
					key := env.Scope.ID + "\x00" + spec.Identity
					if identities[key] {
						return nil, store.ErrMigrationRequired
					}
					identities[key] = true
				}
				payload = spec
			} else {
				var spec SecretBindingSpec
				if decodeSecretBinding(r.id, wire.Payload, &spec) != nil {
					return nil, store.ErrMigrationRequired
				}
				payload = spec
			}
			env.Payload = payload
			env.PreviousRevision, env.Revision, env.OperationID = env.Revision, legacyID(env.Revision), legacyID(env.OperationID)
			updated, _ = json.Marshal(env)
		default:
			continue
		}
		if _, err := c.ExecContext(ctx, "UPDATE records SET metadata=? WHERE id=?", string(updated), r.id); err != nil {
			return nil, err
		}
	}
	for id := range tasks {
		if _, err := c.ExecContext(ctx, "DELETE FROM records WHERE id=?", id); err != nil {
			return nil, err
		}
	}
	return tasks, nil
}

// migrateConfigurations drops retired fields and turns each Profile's
// credential mappings into env templates where one binding serves a variable.
func migrateConfigurations(ctx context.Context, c *sql.Conn, tasks map[string]legacyTask) error {
	bindings := map[string]SecretBinding{}
	resources := map[string]string{}
	rows, err := c.QueryContext(ctx, "SELECT kind,metadata FROM records WHERE kind IN ('resource','secret-binding')")
	if err != nil {
		return err
	}
	for rows.Next() {
		var kind, raw string
		if err := rows.Scan(&kind, &raw); err != nil {
			rows.Close()
			return err
		}
		r, err := decodeRecord([]byte(raw))
		if err != nil {
			continue
		}
		if kind == "resource" {
			resources[r.ID] = r.Resource.Identity
		} else {
			bindings[r.ID] = secretBindingFromRecord(r)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	type row struct {
		id, raw string
		project sql.NullString
	}
	var configs []row
	rows, err = c.QueryContext(ctx, "SELECT id,project_id,payload FROM configurations ORDER BY id")
	if err != nil {
		return err
	}
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.project, &r.raw); err != nil {
			rows.Close()
			return err
		}
		configs = append(configs, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, r := range configs {
		var old struct {
			SecretMappings []legacySecretMapping `json:"secretMappings"`
		}
		_ = json.Unmarshal([]byte(r.raw), &old)
		v, err := decodeConfigV15([]byte(r.raw), false)
		if err != nil {
			return store.ErrMigrationRequired
		}
		env := map[string]string{}
		conflicting := map[string]bool{}
		for _, m := range old.SecretMappings {
			task, ok := tasks[m.TaskID]
			binding, bound := bindings[m.BindingID]
			if !ok || !bound {
				continue
			}
			for _, req := range task.CredentialRequirements {
				if req.Name != m.Requirement || !envName.MatchString(req.Env) || reservedEnv(req.Env) {
					continue
				}
				template := "{{secret." + binding.Alias + "}}"
				if name, ok := resources[binding.ResourceID]; ok && binding.ResourceID != "" {
					template = "{{secret." + name + ":" + binding.Alias + "}}"
				} else if binding.ResourceID != "" {
					continue
				}
				if current, ok := env[req.Env]; ok && current != template {
					conflicting[req.Env] = true
				}
				env[req.Env] = template
			}
		}
		for name := range conflicting {
			delete(env, name)
		}
		if v.Profile != "" && len(env) > 0 {
			v.Env = env
		}
		// A Profile the current limits cannot hold (more than 128 env
		// entries, for example) is not cut down silently: the upgrade stops
		// before the Tasks that held these mappings are removed.
		if validateProfileV15(v) != nil {
			return store.ErrMigrationRequired
		}
		raw, _ := json.Marshal(v)
		if string(raw) == r.raw {
			continue
		}
		if _, err := c.ExecContext(ctx, "UPDATE configurations SET payload=? WHERE id=?", string(raw), r.id); err != nil {
			return err
		}
		if err := migrateIdentity(ctx, c, r.id, func() (any, error) { return v, nil }); err != nil {
			return err
		}
	}
	return nil
}

// migrateLocalConfigurations folds the local overrides kept before ADR 0002
// into each device's single local scope. They applied per Project, to the
// whole Project or to one checkout, while the local scope applies to every
// Project on the device. A key is promoted only when it already applied
// everywhere with one value: every Project in the catalog has a Project-wide
// override setting it, and no override sets it differently. Anything else
// would change another Project's or checkout's effective configuration, so
// the upgrade stops with migration-required instead.
func migrateLocalConfigurations(ctx context.Context, c *sql.Conn) error {
	projects, err := queryStrings(ctx, c, "SELECT id FROM projects")
	if err != nil {
		return err
	}
	rows, err := c.QueryContext(ctx, "SELECT device_id,project_id,checkout,payload FROM local_configurations_v14 ORDER BY device_id,project_id,checkout")
	if err != nil {
		return err
	}
	merged := map[string]configV15{}
	// wide[device][project] holds the keys a Project-wide override sets.
	wide := map[string]map[string]map[string]bool{}
	var devices []string
	for rows.Next() {
		var device, project, checkout, raw string
		if err := rows.Scan(&device, &project, &checkout, &raw); err != nil {
			rows.Close()
			return err
		}
		old, err := decodeConfigV15([]byte(raw), true)
		if err != nil {
			rows.Close()
			return store.ErrMigrationRequired
		}
		v, seen := merged[device]
		if !seen {
			v = configV15{Values: map[string]json.RawMessage{}}
			devices = append(devices, device)
			wide[device] = map[string]map[string]bool{}
		}
		for key, value := range old.Values {
			if prior, ok := v.Values[key]; ok && !sameJSON(prior, value) {
				rows.Close()
				return store.ErrMigrationRequired
			}
			v.Values[key] = value
			if checkout == "" {
				if wide[device][project] == nil {
					wide[device][project] = map[string]bool{}
				}
				wide[device][project][key] = true
			}
		}
		if old.UpdatedAt > v.UpdatedAt {
			v.UpdatedAt = old.UpdatedAt
		}
		merged[device] = v
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, device := range devices {
		for key := range merged[device].Values {
			for _, project := range projects {
				if !wide[device][project][key] {
					return store.ErrMigrationRequired
				}
			}
		}
	}
	for _, device := range devices {
		v := merged[device]
		if len(v.Values) == 0 {
			continue
		}
		v.Revision = uuid.NewString()
		if checkConfigSizeV15(v) != nil {
			return store.ErrMigrationRequired
		}
		raw, err := json.Marshal(v)
		if err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO local_configurations VALUES(?,?)", device, string(raw)); err != nil {
			return err
		}
	}
	return nil
}

// sameJSON reports whether two JSON values are equal once decoded.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}
