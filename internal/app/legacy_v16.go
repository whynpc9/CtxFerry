package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// ADR 0003 retires layered configuration, Profiles, routes and probes. The
// v16 migration converts what this device holds with deterministic identities
// (as the v15 one did), so devices that upgrade independently publish the
// same records:
//
//   - provider.<name> values become provider records;
//   - env.* values and the default Profile's env become Project.env, and every
//     other Profile a variant with its branch patterns;
//   - workflow.* and agent.* values become an overlay document per scope;
//   - a Resource keeps its one endpoint and drops its tags, and a device route
//     keeps its endpoint as an override.
//
// What cannot be expressed stops the upgrade with migration-required instead
// of being dropped: a Resource with several endpoints, literal values that
// read as templates, and env that exceeds the current limits. Device-local
// env.* values have no synced home; exec stops delivering them, and the local
// overlay document lists them so the agent and user still see them.

func init() { store.Migrations[16] = migrateV16 }

// legacyID16 derives a v16 revision or operation from an earlier one.
func legacyID16(old string) string {
	if old == "" {
		return uuid.NewString()
	}
	return uuid.NewSHA1(legacyNamespace, []byte("ctxferry-v16/"+old)).String()
}

// v15Config is one row of the retired configurations table.
type v15Config struct {
	id      string
	project string // empty outside a Project
	value   configV15
}

func migrateV16(ctx context.Context, c *sql.Conn) error {
	var workspace, device string
	err := c.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&workspace, &device)
	if err == sql.ErrNoRows {
		return nil // An uninitialized catalog holds nothing to convert.
	}
	if err != nil {
		return err
	}
	configs, err := readConfigsV15(ctx, c)
	if err != nil {
		return err
	}
	// A disputed configuration has no successor that could carry its
	// conflict, and converting one side would make it usable unresolved.
	// Resolve it with the CtxFerry version that recorded it first.
	retired, err := retiredSyncIDs(ctx, c)
	if err != nil {
		return err
	}
	for _, cfg := range configs {
		retired = append(retired, cfg.id)
	}
	for _, id := range retired {
		if err := requireNoConflict(ctx, c, id); err != nil {
			return store.ErrMigrationRequired
		}
	}
	// A Resource conflict keeps both sides in the v15 shape, which this
	// version may not express (several endpoints), and the upgrade does not
	// convert them; resolve it with the older version too.
	disputed, err := resourceConflicts(ctx, c)
	if err != nil {
		return err
	}
	if disputed {
		return store.ErrMigrationRequired
	}
	if err := migrateProviders(ctx, c, workspace, configs); err != nil {
		return err
	}
	if err := migrateProjectEnv(ctx, c, configs); err != nil {
		return err
	}
	if err := migratePreferences(ctx, c, workspace, device, configs); err != nil {
		return err
	}
	if err := migrateResourcesV16(ctx, c); err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, `INSERT INTO resource_overrides(resource_id,device_id,endpoint)
		SELECT resource_id,device_id,endpoint FROM resource_routes WHERE endpoint<>''`); err != nil {
		return err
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

// resourceConflicts reports an active conflict on a Resource: its record,
// or any retained version of kind resource.
func resourceConflicts(ctx context.Context, c *sql.Conn) (bool, error) {
	rows, err := c.QueryContext(ctx, `SELECT x.id, coalesce(x.base,x''), x.local, x.remote, EXISTS(SELECT 1 FROM records r WHERE r.id=x.id AND r.kind='resource')
		FROM sync_conflicts x WHERE x.active=1`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var base, local, remote []byte
		var resource bool
		if err := rows.Scan(&id, &base, &local, &remote, &resource); err != nil {
			return false, err
		}
		if resource {
			return true, nil
		}
		for _, version := range [][]byte{base, local, remote} {
			var head struct {
				Kind string `json:"kind"`
			}
			if json.Unmarshal(version, &head) == nil && head.Kind == "resource" {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

// retiredSyncIDs finds pending sync state of retired record kinds whose
// projection is already gone, such as the tombstone of a configuration a
// workspace restore deleted. Left in place, export would republish it.
func retiredSyncIDs(ctx context.Context, c *sql.Conn) ([]string, error) {
	var ids []string
	for _, query := range []string{"SELECT id,data FROM sync_tombstones", "SELECT id,proposed FROM sync_outbox"} {
		rows, err := c.QueryContext(ctx, query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id string
			var raw []byte
			if err := rows.Scan(&id, &raw); err != nil {
				rows.Close()
				return nil, err
			}
			var head struct {
				Kind string `json:"kind"`
			}
			if json.Unmarshal(raw, &head) == nil && slices.Contains(retiredKinds, head.Kind) {
				ids = append(ids, id)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return ids, nil
}

func readConfigsV15(ctx context.Context, c *sql.Conn) ([]v15Config, error) {
	rows, err := c.QueryContext(ctx, "SELECT id,coalesce(project_id,''),payload FROM configurations ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []v15Config
	for rows.Next() {
		var cfg v15Config
		var raw string
		if err := rows.Scan(&cfg.id, &cfg.project, &raw); err != nil {
			return nil, err
		}
		if cfg.value, err = decodeConfigV15([]byte(raw), false); err != nil {
			return nil, store.ErrMigrationRequired
		}
		out = append(out, cfg)
	}
	return out, rows.Err()
}

// published reports whether this device has exported a record, so its
// successor needs the deterministic identity other devices derive.
func published(ctx context.Context, c *sql.Conn, id string) (revision string, ok bool, err error) {
	err = c.QueryRowContext(ctx, "SELECT revision FROM export_identities WHERE id=?", id).Scan(&revision)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	return revision, err == nil, err
}

// setIdentity gives a converted table-backed record the export identity
// every device derives from the same source revision.
func setIdentity(ctx context.Context, c *sql.Conn, id, source string, payload any) error {
	hash, err := payloadFingerprint(payload)
	if err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, `INSERT INTO export_identities VALUES(?,?,?,?,'') ON CONFLICT(id) DO UPDATE SET
		revision=excluded.revision,operation_id=excluded.operation_id,fingerprint=excluded.fingerprint`,
		id, legacyID16(source), legacyID16(source+"/operation"), hash)
	return err
}

// migrateIdentity16 moves a published record whose payload changed to the
// successor of its exported revision; salt names what else the new payload
// was derived from.
func migrateIdentity16(ctx context.Context, c *sql.Conn, id, salt string, payload any) error {
	var revision, operation, fingerprint string
	err := c.QueryRowContext(ctx, "SELECT revision,operation_id,fingerprint FROM export_identities WHERE id=?", id).Scan(&revision, &operation, &fingerprint)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	hash, err := payloadFingerprint(payload)
	if err != nil || hash == fingerprint {
		return err
	}
	_, err = c.ExecContext(ctx, "UPDATE export_identities SET revision=?,operation_id=?,fingerprint=?,previous_revision=? WHERE id=?",
		legacyID16(revision+salt), legacyID16(operation+salt), hash, revision, id)
	return err
}

// migrateProviders turns the global provider.<name> values into provider
// records.
func migrateProviders(ctx context.Context, c *sql.Conn, workspace string, configs []v15Config) error {
	for _, cfg := range configs {
		if cfg.project != "" || cfg.value.Tag != "" {
			continue
		}
		_, shared, err := published(ctx, c, cfg.id)
		if err != nil {
			return err
		}
		for _, key := range slices.Sorted(maps.Keys(cfg.value.Values)) {
			name, ok := strings.CutPrefix(key, "provider.")
			if !ok {
				continue
			}
			p := providerRecord{ID: providerID(workspace, name), Name: name}
			if strictJSON(cfg.value.Values[key], &p.NamedProvider) != nil || !validProviderRecord(workspace, p.ID, p) {
				return store.ErrMigrationRequired
			}
			if err := saveProvider(ctx, c, p); err != nil {
				return err
			}
			if shared {
				if err := setIdentity(ctx, c, p.ID, cfg.value.Revision+"/provider/"+name, p); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// literalEnv reads a configuration record's env.* values, which were literal
// text. They become templates, so one that reads as a template stops the
// upgrade rather than changing meaning.
func literalEnv(v configV15) (map[string]string, error) {
	out := map[string]string{}
	for key, raw := range v.Values {
		name, ok := strings.CutPrefix(key, "env.")
		if !ok {
			continue
		}
		var s string
		if json.Unmarshal(raw, &s) != nil || strings.Contains(s, "{{") || strings.Contains(s, "}}") {
			return nil, store.ErrMigrationRequired
		}
		out[name] = s
	}
	return out, nil
}

// overlayEnv lays upper over lower: an upper entry replaces every lower one
// that names the same variable without case. Two entries of one layer that
// differ only in case are ambiguous.
func overlayEnv(lower, upper map[string]string) (map[string]string, error) {
	out := maps.Clone(lower)
	if out == nil {
		out = map[string]string{}
	}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(upper)) {
		if seen[strings.ToUpper(name)] {
			return nil, store.ErrMigrationRequired
		}
		seen[strings.ToUpper(name)] = true
		for existing := range out {
			if strings.EqualFold(existing, name) {
				delete(out, existing)
			}
		}
		out[name] = upper[name]
	}
	return out, nil
}

// migrateProjectEnv folds each Project's env.* configuration and Profiles
// into Project.env and variants. Configuration env applied under every
// Profile, so it joins the base env, which variants inherit; the default
// Profile's env is the base env's top layer. Tags that set one variable
// differently, with nothing above them deciding, were ambiguous and stop the
// upgrade.
func migrateProjectEnv(ctx context.Context, c *sql.Conn, configs []v15Config) error {
	var global map[string]string
	tags := map[string]map[string]string{}
	for _, cfg := range configs {
		if cfg.project != "" {
			continue
		}
		env, err := literalEnv(cfg.value)
		if err != nil {
			return err
		}
		if cfg.value.Tag != "" {
			tags[cfg.value.Tag] = env
		} else {
			global = env
		}
	}
	// A deleted Project keeps its projection beside its tombstone; it has no
	// env to convert.
	ids, err := queryStrings(ctx, c, "SELECT id FROM projects WHERE "+live("projects.id")+" ORDER BY id")
	if err != nil {
		return err
	}
	for _, id := range ids {
		p, err := selectProject(ctx, c, id)
		if err != nil {
			return err
		}
		var projectEnv map[string]string
		profiles := map[string]configV15{}
		source := ""
		for _, cfg := range configs {
			if cfg.project != id {
				continue
			}
			source += cfg.value.Revision
			if cfg.value.Profile != "" {
				profiles[cfg.value.Profile] = cfg.value
				continue
			}
			if projectEnv, err = literalEnv(cfg.value); err != nil {
				return err
			}
		}
		// Tags share one precedence level; a value two of them set
		// differently is ambiguous unless the Project scope decides it.
		tagEnv := map[string]string{}
		for _, tag := range p.Tags {
			for name, value := range tags[tag] {
				if prior, ok := tagEnv[strings.ToUpper(name)]; ok && prior != value && !decides(projectEnv, name) {
					return store.ErrMigrationRequired
				}
				tagEnv[strings.ToUpper(name)] = value
			}
		}
		base, err := overlayEnv(nil, global)
		if err == nil {
			for _, tag := range p.Tags {
				if base, err = overlayEnv(base, tags[tag]); err != nil {
					break
				}
			}
		}
		if err == nil {
			base, err = overlayEnv(base, projectEnv)
		}
		if err != nil {
			return err
		}
		variants := map[string]Variant{}
		for _, name := range slices.Sorted(maps.Keys(profiles)) {
			v := profiles[name]
			literal, err := literalEnv(v)
			if err != nil {
				return err
			}
			env, err := overlayEnv(literal, v.Env)
			if err != nil {
				return err
			}
			if name == defaultProfileV15 {
				if base, err = overlayEnv(base, env); err != nil {
					return err
				}
				continue
			}
			variants[name] = Variant{BranchPatterns: slices.Clone(v.BranchPatterns), Env: env}
		}
		p.Env, p.Variants = base, variants
		p.normalize()
		if validateProject(p) != nil {
			return store.ErrMigrationRequired
		}
		if payload, _ := json.Marshal(p.payload()); len(payload)+projectEnvelopeRoom > MetadataLimit {
			return store.ErrMigrationRequired
		}
		if err := saveProject(ctx, c, p); err != nil {
			return err
		}
		// Every Project's payload changed shape (env is always present), so
		// each published one takes the successor identity other devices
		// derive from the same revision and configuration.
		if err := migrateIdentity16(ctx, c, id, "/env/"+source, p.payload()); err != nil {
			return err
		}
	}
	return nil
}

// defaultProfileV15 was the Profile exec fell back to (ADR 0002).
const defaultProfileV15 = "default"

func decides(env map[string]string, name string) bool {
	for existing := range env {
		if strings.EqualFold(existing, name) {
			return true
		}
	}
	return false
}

// preferenceDocID names the overlay document converted from one
// configuration record.
func preferenceDocID(configID string) string {
	return uuid.NewSHA1(legacyNamespace, []byte("ctxferry-v16/preferences/"+configID)).String()
}

// preferenceBody renders workflow.* and agent.* values as Markdown; local
// also lists env.* values, which exec no longer delivers.
func preferenceBody(values map[string]json.RawMessage, variant string, local bool) string {
	var b strings.Builder
	b.WriteString("# Preferences\n\n")
	if variant != "" {
		b.WriteString("These applied with Profile `" + variant + "`, now variant `" + variant + "` (`ctxferry exec --variant " + variant + "`).\n\n")
	}
	b.WriteString("Migrated from `ctxferry config` (ADR 0003). Edit this document with `ctxferry context put`.\n\n")
	var env []string
	for _, key := range slices.Sorted(maps.Keys(values)) {
		if name, ok := strings.CutPrefix(key, "env."); ok && local {
			var s string
			_ = json.Unmarshal(values[key], &s)
			env = append(env, "- `"+name+"` = `"+strings.ReplaceAll(s, "`", "'")+"`\n")
			continue
		}
		if !preferenceKey.MatchString(key) {
			continue
		}
		var s string
		if json.Unmarshal(values[key], &s) == nil && !strings.ContainsAny(s, "\n`") {
			b.WriteString("- `" + key + "`: " + s + "\n")
			continue
		}
		text := s
		if json.Unmarshal(values[key], &s) != nil {
			text = string(values[key])
		}
		b.WriteString("- `" + key + "`:\n\n  ```\n  " + strings.ReplaceAll(text, "\n", "\n  ") + "\n  ```\n")
	}
	if len(env) > 0 {
		b.WriteString("\n## Device-local env\n\nThis device set these variables for every `ctxferry exec`. Exec no longer delivers device-local values: set them in your shell, or in a Project with `ctxferry env set`.\n\n")
		b.WriteString(strings.Join(env, ""))
	}
	return b.String()
}

func hasPreferences(values map[string]json.RawMessage, local bool) bool {
	for key := range values {
		if preferenceKey.MatchString(key) || local && strings.HasPrefix(key, "env.") {
			return true
		}
	}
	return false
}

// migratePreferences turns each scope's workflow.* and agent.* values into an
// overlay document of that scope. Profile preferences go to the Project
// scope, named after the Profile; device-local ones to a local global
// document.
func migratePreferences(ctx context.Context, c *sql.Conn, workspace, device string, configs []v15Config) error {
	type doc struct {
		id, name, title, revision, updatedAt string
		scope                                Scope
		local                                bool
		body                                 string
	}
	var docs []doc
	for _, cfg := range configs {
		v := cfg.value
		if !hasPreferences(v.Values, false) {
			continue
		}
		d := doc{id: preferenceDocID(cfg.id), name: "preferences", title: "Preferences", revision: v.Revision, updatedAt: v.UpdatedAt,
			body: preferenceBody(v.Values, v.Profile, false)}
		switch {
		case cfg.project != "":
			d.scope = Scope{"project", cfg.project}
			if v.Profile != "" {
				d.name, d.title = shortName("preferences-"+v.Profile), "Preferences for variant "+v.Profile
			}
		case v.Tag != "":
			d.scope = Scope{"tag", v.Tag}
		default:
			d.scope = Scope{"workspace", workspace}
		}
		docs = append(docs, d)
	}
	rows, err := c.QueryContext(ctx, "SELECT device_id,payload FROM local_configurations WHERE device_id=?", device)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		v, err := decodeConfigV15([]byte(raw), true)
		if err != nil {
			rows.Close()
			return store.ErrMigrationRequired
		}
		if hasPreferences(v.Values, true) {
			docs = append(docs, doc{id: preferenceDocID("local/" + id), name: "local-preferences", title: "Preferences on this device",
				revision: v.Revision, updatedAt: v.UpdatedAt, scope: Scope{"workspace", workspace}, local: true, body: preferenceBody(v.Values, "", true)})
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, d := range docs {
		name := d.name
		if _, _, err := findContext(ctx, c, d.scope, name); err == nil {
			// The name is taken; the record ID keeps the new one unique.
			name = disambiguatedName(name, d.id)
		} else if Classify(err).Code != "document-not-found" {
			return err
		}
		storage := "shared"
		if d.local {
			storage = "local-only"
		}
		body := d.body
		doc := ContextDoc{SchemaVersion: 1, ID: d.id, Kind: "context", WorkspaceID: workspace, Scope: d.scope,
			Revision: legacyID16(d.revision + "/preferences"), OperationID: legacyID16(d.revision + "/preferences/operation"),
			DeviceID: device, Name: name, Title: d.title, UpdatedAt: d.updatedAt, Policy: Policy{storage, "full"}, Overlay: true}
		raw, err := json.Marshal(doc)
		if err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,'context',?) ON CONFLICT(id) DO NOTHING", d.id, scopeProjectID(d.scope), string(raw)); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO context_bodies VALUES(?,?) ON CONFLICT(record_id) DO NOTHING", d.id, body); err != nil {
			return err
		}
	}
	return nil
}

// shortName fits a name to the 63-character document name limit.
// disambiguatedName appends part of the record ID to a taken name,
// shortening the name first so the suffix always survives.
func disambiguatedName(name, id string) string {
	suffix := "-" + strings.ReplaceAll(id, "-", "")[:8]
	return strings.TrimRight(name[:min(len(name), 63-len(suffix))], "-") + suffix
}

func shortName(name string) string {
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	return name
}

// migrateResourcesV16 gives each Resource its one endpoint. Converted records
// take the deterministic successor of their revision.
// currentResourceSpec normalizes a converted endpoint and checks the
// Resource against the current rules.
func currentResourceSpec(spec ResourceSpec, shared bool) (ResourceSpec, error) {
	if spec.Endpoint != "" {
		if p, pathOnly, err := childPath(spec.Endpoint); pathOnly {
			if err != nil {
				return spec, err
			}
			spec.Endpoint = p
		} else if spec.Endpoint, err = normalizeEndpoint(spec.Endpoint, shared); err != nil {
			return spec, err
		}
	}
	return spec, validateResourceSpec(spec, shared)
}

func migrateResourcesV16(ctx context.Context, c *sql.Conn) error {
	// A restore keeps a deleted Resource's envelope in sync_tombstones too,
	// and export publishes it from there; convert both copies alike.
	for _, table := range []struct{ query, update string }{
		{"SELECT id,metadata FROM records WHERE kind='resource' ORDER BY id", "UPDATE records SET metadata=? WHERE id=?"},
		{"SELECT id,data FROM sync_tombstones ORDER BY id", "UPDATE sync_tombstones SET data=? WHERE id=?"},
	} {
		type row struct{ id, raw string }
		var all []row
		rows, err := c.QueryContext(ctx, table.query)
		if err != nil {
			return err
		}
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.raw); err != nil {
				rows.Close()
				return err
			}
			all = append(all, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		for _, r := range all {
			updated, convert, err := convertResourceV16(r.id, r.raw)
			if err != nil {
				return err
			}
			if !convert {
				continue
			}
			if _, err := c.ExecContext(ctx, table.update, updated, r.id); err != nil {
				return err
			}
		}
	}
	return nil
}

// convertResourceV16 gives a Resource envelope its one current endpoint and
// the successor revision. Other record kinds are left alone.
func convertResourceV16(id, raw string) (string, bool, error) {
	var env publishedEnvelope
	wire := struct {
		*publishedEnvelope
		Payload json.RawMessage `json:"payload"`
	}{publishedEnvelope: &env}
	if json.Unmarshal([]byte(raw), &wire) != nil {
		return "", false, store.ErrMigrationRequired
	}
	if env.Kind != "resource" {
		return "", false, nil
	}
	var spec ResourceSpec
	if env.Deleted {
		// A deleted Resource is never used again: whatever cannot be
		// expressed now loses its endpoint rather than blocking sync.
		if err := decodeResourceSpec(id, wire.Payload, &spec, true); err != nil {
			return "", false, store.ErrMigrationRequired
		}
	} else {
		var old resourceSpecV15
		if strictJSON(wire.Payload, &old) != nil {
			return "", false, store.ErrMigrationRequired
		}
		converted, ok := old.convert()
		if !ok {
			return "", false, store.ErrMigrationRequired
		}
		// The endpoint must read back under the current rules; one that
		// does not would leave the Project unreadable after a one-way
		// upgrade, so stop instead.
		var err error
		if spec, err = currentResourceSpec(converted, env.Policy.Storage == "shared"); err != nil {
			return "", false, store.ErrMigrationRequired
		}
	}
	env.Payload = spec
	env.PreviousRevision, env.Revision, env.OperationID = env.Revision, legacyID16(env.Revision), legacyID16(env.OperationID)
	updated, err := json.Marshal(env)
	return string(updated), true, err
}
