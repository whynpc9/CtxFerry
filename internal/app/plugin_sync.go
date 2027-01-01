package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// A shared plugin is a plugin record with its text, and one plugin-scope
// record per place it is enabled, so that devices enabling it in different
// Projects do not conflict. The plugins and plugin_scopes rows of a shared
// plugin are a projection of its records; this device's settings and mute
// live only in the plugins row and never sync (ADR 0008).
const (
	pluginKind      = "plugin"
	pluginScopeKind = "plugin-scope"
)

// SharedPlugin is the payload of a plugin record. Source, Subdir, Ref and
// Commit are set only for a public HTTPS Git source: a local path means
// nothing elsewhere, and an SSH address can name a private host. A deleted
// record needs only the name.
type SharedPlugin struct {
	Name        string                   `json:"name"`
	Version     string                   `json:"version,omitempty"`
	Description string                   `json:"description,omitempty"`
	Source      string                   `json:"source,omitempty"`
	Subdir      string                   `json:"subdir,omitempty"`
	Ref         string                   `json:"ref,omitempty"`
	Commit      string                   `json:"commit,omitempty"`
	Digest      string                   `json:"digest,omitempty"`
	Settings    map[string]PluginSetting `json:"settings,omitempty"`
	Context     []PluginFragment         `json:"context,omitempty"`
	Guides      []PluginGuide            `json:"guides,omitempty"`
	Files       []SharedPluginFile       `json:"files,omitempty"`
}

type SharedPluginFile struct {
	File   string `json:"file"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}

type pluginScopePayload struct {
	Plugin string `json:"plugin"`
}

// shared returns the payload and the objects that publish p.
func (p pluginContent) shared() (SharedPlugin, map[string][]byte) {
	// The digest is computed again: schema v21 stored a different one for a
	// manifest with an empty settings object.
	out := SharedPlugin{Name: p.Name, Version: p.Version, Description: p.Description, Digest: p.digest(),
		Settings: p.Settings, Context: p.Context, Guides: p.Guides}
	if p.Git && validPublicSkillURL(p.Source) {
		out.Source, out.Subdir, out.Ref, out.Commit = p.Source, p.Subdir, p.Ref, p.Commit
	}
	objects := map[string][]byte{}
	for _, file := range slices.Sorted(maps.Keys(p.files)) {
		data := []byte(p.files[file])
		hash := digest(data)
		objects["objects/"+hash] = data
		out.Files = append(out.Files, SharedPluginFile{file, len(data), hash})
	}
	return out, objects
}

// content rebuilds the package from its record and objects, and checks it as
// plugin add does: this device injects the text without another review.
func (s SharedPlugin) content(object func(path string) ([]byte, bool)) (pluginContent, error) {
	out := pluginContent{files: map[string]string{}, PluginPackage: PluginPackage{Name: s.Name, Version: s.Version, Description: s.Description,
		Source: s.Source, Git: s.Source != "", Subdir: s.Subdir, Ref: s.Ref, Commit: s.Commit, Digest: s.Digest,
		Settings: s.Settings, Context: s.Context, Guides: s.Guides}}
	if out.Context == nil {
		out.Context = []PluginFragment{}
	}
	if out.Guides == nil {
		out.Guides = []PluginGuide{}
	}
	if s.Source == "" && s.Subdir+s.Ref+s.Commit != "" ||
		s.Source != "" && (!validPublicSkillURL(s.Source) || !skillObjectID(s.Commit) || s.Subdir != "" && !validateSkillPath(s.Subdir) || s.Ref != "" && !fieldText(s.Ref)) {
		return out, invalidPlugin("the shared source is invalid")
	}
	size := 0
	for _, f := range s.Files {
		data, ok := object("objects/" + f.SHA256)
		if _, repeated := out.files[f.File]; repeated || !ok || len(data) != f.Size || digest(data) != f.SHA256 {
			return out, invalidPlugin("the text of %q is missing or does not match", f.File)
		}
		if size += len(data); size > pluginMaxBytes {
			return out, invalidPlugin("the plugin is too large")
		}
		out.files[f.File] = string(data)
	}
	if err := out.check(); err != nil {
		return out, err
	}
	if out.Digest != out.digest() {
		return out, invalidPlugin("the content does not match its digest")
	}
	return out, nil
}

func (r remoteRecord) pluginObjects() []string {
	if r.Kind != pluginKind || r.Deleted {
		return nil
	}
	paths := make([]string, 0, len(r.Plugin.Files))
	for _, f := range r.Plugin.Files {
		paths = append(paths, "objects/"+f.SHA256)
	}
	return paths
}

func pluginRecordID(workspace, name string) string {
	return skillRecordID(workspace, pluginKind, Scope{"workspace", workspace}, name)
}

func validPluginName(name string) bool { return len(name) <= 64 && validSlug.MatchString(name) }

func validatePluginKind(r remoteRecord, s *snapshotCheck) error {
	if !workspaceScope(r, s) || r.Policy != (Policy{"shared", "full"}) || !validPluginName(r.Plugin.Name) ||
		r.ID != pluginRecordID(s.workspace.WorkspaceID, r.Plugin.Name) {
		return invalidCatalog()
	}
	if r.Deleted {
		return nil
	}
	if _, err := r.Plugin.content(func(path string) ([]byte, bool) { b, ok := s.files[path]; return b, ok }); err != nil {
		return Fail("incomplete", "shared plugin "+r.Plugin.Name+": "+Classify(err).Message)
	}
	return nil
}

func validatePluginScopeKind(r remoteRecord, s *snapshotCheck) error {
	if !validRecordScope(r.Scope, s.workspace.WorkspaceID) || r.Policy != (Policy{"shared", "full"}) || !validPluginName(r.PluginScope.Plugin) ||
		r.ID != skillRecordID(s.workspace.WorkspaceID, pluginScopeKind, r.Scope, r.PluginScope.Plugin) {
		return invalidCatalog()
	}
	return nil
}

func pluginScopeDependencies(r remoteRecord) []string {
	return []string{pluginRecordID(r.WorkspaceID, r.PluginScope.Plugin)}
}

var pluginRecordKind = recordKind{
	name:  pluginKind,
	table: "records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.Plugin)
	},
	validate:   validatePluginKind,
	install:    installPlugin,
	export:     exportPluginKind(pluginKind),
	mergeEqual: true,
}

var pluginScopeRecordKind = recordKind{
	name:  pluginScopeKind,
	table: "records",
	decode: func(r *remoteRecord, payload json.RawMessage, _ map[string]json.RawMessage) error {
		return strictJSON(payload, &r.PluginScope)
	},
	validate: validatePluginScopeKind,
	references: func(r remoteRecord, records map[string]remoteRecord) bool {
		return liveRecord(records, pluginScopeDependencies(r)[0], pluginKind)
	},
	dependencies: pluginScopeDependencies,
	install:      installPluginScope,
	export:       exportPluginKind(pluginScopeKind),
	mergeEqual:   true,
}

// exportPluginKind publishes every record of a plugin kind. All of them are
// shared: a plugin that is not has no record.
func exportPluginKind(kind string) func(x *snapshotExport) error {
	return func(x *snapshotExport) error {
		var records []remoteRecord
		err := x.eachRecord(kind, func(id, pid, raw string, body sql.NullString) error {
			r, err := decodeRecord([]byte(raw))
			if err != nil {
				return err
			}
			projectOK := r.Scope.Kind != "project" && pid == "" || r.Scope.Kind == "project" && r.Scope.ID == pid && x.projects[pid]
			if r.ID != id || r.Kind != kind || !projectOK || r.WorkspaceID != x.conf.WorkspaceID || body.Valid || x.files[recordPath(id)] != nil {
				return Fail("invalid-reference", "shared "+kind+" has an invalid identity or Project dependency")
			}
			records = append(records, r)
			return nil
		})
		if err != nil {
			return err
		}
		check := &snapshotCheck{workspace: workspaceFormat{WorkspaceID: x.conf.WorkspaceID}, files: x.files}
		validate := validatePluginScopeKind
		if kind == pluginKind {
			validate = validatePluginKind
		}
		for _, r := range records {
			if kind == pluginKind && !r.Deleted {
				p, err := loadPlugin(x.ctx, x.conn, r.Plugin.Name)
				if err != nil {
					return err
				}
				_, objects := p.shared()
				maps.Copy(x.files, objects)
			}
			if err := validate(r, check); err != nil {
				return err
			}
			if err := x.addJSON(recordPath(r.ID), r.publishedEnvelope); err != nil {
				return err
			}
			x.ops = append(x.ops, r.OperationID)
		}
		return nil
	}
}

func loadPluginRecord(ctx context.Context, q rowQuerier, id string) (remoteRecord, bool, error) {
	var raw []byte
	err := q.QueryRowContext(ctx, "SELECT metadata FROM records WHERE id=?", id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return remoteRecord{}, false, nil
	}
	if err != nil {
		return remoteRecord{}, false, err
	}
	r, err := decodeRecord(raw)
	return r, err == nil, err
}

// pluginShared reports whether the plugin has a live record.
func pluginShared(ctx context.Context, q rowQuerier, workspace, name string) (bool, error) {
	r, ok, err := loadPluginRecord(ctx, q, pluginRecordID(workspace, name))
	return ok && !r.Deleted, err
}

// installPlugin projects a plugin record. A device that has the plugin already
// takes the shared text and scopes, and keeps its settings and mute.
func installPlugin(ctx context.Context, c *sql.Conn, files map[string][]byte, r remoteRecord) error {
	prior, existed, err := loadPluginRecord(ctx, c, r.ID)
	if err != nil {
		return err
	}
	if err := installEnvelope(ctx, c, files, r); err != nil {
		return err
	}
	name := r.Plugin.Name
	if r.Deleted {
		// Without a shared plugin to remove here, a plugin of this name is
		// the device's own.
		if !existed || prior.Deleted {
			return nil
		}
		scopes, err := livePluginScopes(ctx, c, name)
		if err != nil {
			return err
		}
		for _, scope := range scopes {
			if err := writePluginRecord(ctx, c, pluginScopeKind, scope, name, pluginScopePayload{name}, nil, true); err != nil {
				return err
			}
		}
		return deletePluginRow(ctx, c, name)
	}
	p, err := r.Plugin.content(func(path string) ([]byte, bool) { b, ok := files[path]; return b, ok })
	if err != nil {
		return err
	}
	local, err := loadPlugin(ctx, c, name)
	if err != nil && Classify(err).Code != "plugin-not-found" {
		return err
	}
	if p.Source == "" && local.Source != "" {
		// Only the device that holds the source can update from it.
		p.Source, p.Git, p.Subdir, p.Ref = local.Source, local.Git, local.Subdir, local.Ref
		if local.digest() == p.Digest { // Not the stored one; see shared.
			p.Commit = local.Commit
		}
	}
	if err := savePlugin(ctx, c, p, local.settings); err != nil {
		return err
	}
	return projectPluginScopes(ctx, c, name)
}

func installPluginScope(ctx context.Context, c *sql.Conn, files map[string][]byte, r remoteRecord) error {
	if err := installEnvelope(ctx, c, files, r); err != nil {
		return err
	}
	name := r.PluginScope.Plugin
	if !r.Deleted {
		// Another device enabled the plugin while its removal waits here. The
		// removal wins; otherwise this scope would hold it back for good.
		plugin, ok, err := loadPluginRecord(ctx, c, pluginRecordID(r.WorkspaceID, name))
		if err != nil {
			return err
		}
		if ok && plugin.Deleted {
			gone := r.publishedEnvelope
			gone.Deleted, gone.PreviousRevision = true, r.Revision
			gone.Revision, gone.OperationID = uuid.NewString(), uuid.NewString()
			gone.Provenance.UpdatedAt = now()
			if err := c.QueryRowContext(ctx, "SELECT id FROM device").Scan(&gone.Provenance.DeviceID); err != nil {
				return err
			}
			r.publishedEnvelope = gone
			return installSnapshot(ctx, c, files, map[string]remoteRecord{r.ID: r})
		}
	}
	return projectPluginScopes(ctx, c, name)
}

func livePluginScopes(ctx context.Context, c *sql.Conn, name string) ([]Scope, error) {
	rows, err := c.QueryContext(ctx, `SELECT json_extract(metadata,'$.scope.kind'),json_extract(metadata,'$.scope.id') FROM records
		WHERE kind=? AND json_extract(metadata,'$.payload.plugin')=? AND NOT json_extract(metadata,'$.deleted') ORDER BY id`, pluginScopeKind, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Scope
	for rows.Next() {
		var s Scope
		if err := rows.Scan(&s.Kind, &s.ID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// projectPluginScopes makes a shared plugin's plugin_scopes rows match its
// records.
func projectPluginScopes(ctx context.Context, c *sql.Conn, name string) error {
	var workspace string
	if err := c.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return err
	}
	if shared, err := pluginShared(ctx, c, workspace, name); err != nil || !shared {
		return err
	}
	scopes, err := livePluginScopes(ctx, c, name)
	if err != nil {
		return err
	}
	if _, err := c.ExecContext(ctx, "DELETE FROM plugin_scopes WHERE plugin=?", name); err != nil {
		return err
	}
	for _, s := range scopes {
		if _, err := c.ExecContext(ctx, "INSERT INTO plugin_scopes VALUES(?,?,?)", name, s.Kind, s.ID); err != nil {
			return err
		}
	}
	return nil
}

// writePluginRecord records a local edit of a shared plugin and projects it.
// An edit that returns to the published state takes back its revision, and
// deleting a record nobody has seen removes it, so neither leaves anything to
// publish or to conflict with.
func writePluginRecord(ctx context.Context, c *sql.Conn, kind string, scope Scope, name string, payload any, objects map[string][]byte, deleted bool) error {
	r := publishedEnvelope{Kind: kind, Scope: scope, SchemaVersion: 1, Revision: uuid.NewString(), OperationID: uuid.NewString(),
		Deleted: deleted, Policy: Policy{"shared", "full"}, Payload: payload}
	r.Provenance.UpdatedAt = now()
	if err := c.QueryRowContext(ctx, "SELECT (SELECT id FROM workspace),(SELECT id FROM device)").Scan(&r.WorkspaceID, &r.Provenance.DeviceID); err != nil {
		return err
	}
	r.ID = skillRecordID(r.WorkspaceID, kind, scope, name)
	prior, existed, err := loadPluginRecord(ctx, c, r.ID)
	if err != nil {
		return err
	}
	r.PreviousRevision = prior.Revision
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if len(raw) > MetadataLimit {
		return Fail("size-limit", "the plugin's settings and descriptions are too long to share")
	}
	next, err := decodeRecord(raw)
	if err != nil {
		return err
	}
	if existed && sameContent(prior, next) {
		return nil
	}
	var published []byte
	err = c.QueryRowContext(ctx, "SELECT data FROM sync_baselines WHERE path=?", recordPath(r.ID)).Scan(&published)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if deleted {
			if kind == pluginKind {
				// Project the removal before its record goes.
				if err := installSnapshot(ctx, c, objects, map[string]remoteRecord{r.ID: next}); err != nil {
					return err
				}
			}
			for _, statement := range []string{"DELETE FROM records WHERE id=?", "DELETE FROM sync_tombstones WHERE id=?"} {
				if _, err := c.ExecContext(ctx, statement, r.ID); err != nil {
					return err
				}
			}
			if kind == pluginScopeKind {
				return projectPluginScopes(ctx, c, name)
			}
			return nil
		}
	case err != nil:
		return err
	default:
		base, err := decodeRecord(published)
		if err != nil {
			return err
		}
		if sameContent(base, next) {
			next = base
		}
	}
	return installSnapshot(ctx, c, objects, map[string]remoteRecord{r.ID: next})
}

// sameContent reports two versions of a record that leave the same state,
// whoever wrote them.
func sameContent(a, b remoteRecord) bool {
	return a.Kind == b.Kind && a.Scope == b.Scope && a.Policy == b.Policy && a.Deleted == b.Deleted && (a.Deleted || bytes.Equal(a.Data, b.Data))
}

// sharePlugin writes the record of a plugin's current text.
func sharePlugin(ctx context.Context, c *sql.Conn, workspace string, p pluginContent) error {
	if err := requireNoConflict(ctx, c, pluginRecordID(workspace, p.Name)); err != nil {
		return err
	}
	payload, objects := p.shared()
	return writePluginRecord(ctx, c, pluginKind, Scope{"workspace", workspace}, p.Name, payload, objects, false)
}

// setPluginScope enables or disables a shared plugin in one scope.
func setPluginScope(ctx context.Context, c *sql.Conn, workspace, name string, scope Scope, enabled bool) error {
	if err := requireNoConflict(ctx, c, skillRecordID(workspace, pluginScopeKind, scope, name)); err != nil {
		return err
	}
	return writePluginRecord(ctx, c, pluginScopeKind, scope, name, pluginScopePayload{name}, nil, !enabled)
}

// PluginShare is the preview or the result of plugin share.
type PluginShare struct {
	Status string       `json:"status"` // preview, shared or unchanged
	Plugin SharedPlugin `json:"plugin"`
	// Enabled lists where the plugin is on, which is shared too.
	Enabled []string `json:"enabled"`
	// First marks the workspace's first shared plugin. Sharing it stops sync
	// on every device whose CtxFerry does not know plugins.
	First bool `json:"first"`
	// Syncing reports that this workspace is synced.
	Syncing bool   `json:"syncing"`
	Confirm string `json:"confirm,omitempty"`
	// Text is the content of Plugin.Files, by file, that Confirm covers.
	Text map[string]string `json:"-"`
}

// SharePlugin publishes a plugin and where it is enabled to the workspace's
// other devices. There is no way back to an unshared plugin: removing it
// leaves tombstones, as every shared record does.
func (a App) SharePlugin(ctx context.Context, name, confirm string) (PluginShare, error) {
	out := PluginShare{Status: "preview", Enabled: []string{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		p, err := loadPlugin(ctx, c, name)
		if err != nil {
			return false, err
		}
		var workspace string
		var records, configured int
		if err := c.QueryRowContext(ctx, `SELECT (SELECT id FROM workspace),(SELECT count(*) FROM records WHERE kind IN (?,?)),(SELECT count(*) FROM sync_config)`,
			pluginKind, pluginScopeKind).Scan(&workspace, &records, &configured); err != nil {
			return false, err
		}
		out.Plugin, _ = p.shared()
		out.Text = p.files
		out.First, out.Syncing = records == 0, configured > 0
		if out.Enabled, err = pluginScopeNames(ctx, c, p.scopes); err != nil {
			return false, err
		}
		shared, err := pluginShared(ctx, c, workspace, name)
		if err != nil {
			return false, err
		}
		if shared {
			out.Status = "unchanged"
			return false, nil
		}
		token, _ := json.Marshal([]any{"ctxferry-plugin-share-v1", out.Plugin, out.Enabled, out.First})
		want := digest(token)
		if confirm == "" {
			out.Confirm = want
			return false, nil
		}
		if confirm != want {
			return false, Fail("plugin-changed", "the plugin no longer matches that preview; run the command without --confirm and review it again")
		}
		if err := sharePlugin(ctx, c, workspace, p.pluginContent); err != nil {
			return false, err
		}
		for _, scope := range p.scopes {
			if err := setPluginScope(ctx, c, workspace, name, scope, true); err != nil {
				return false, err
			}
		}
		out.Status = "shared"
		return true, nil
	})
	return out, err
}

// backupPlugins copies what the catalog snapshot needs of the plugins: the
// shared ones, or all of them with this device's settings.
func backupPlugins(ctx context.Context, c *sql.Conn, includeLocal bool) error {
	if includeLocal {
		for _, table := range []string{"plugins", "plugin_scopes"} {
			if _, err := c.ExecContext(ctx, "INSERT INTO backup."+table+" SELECT * FROM main."+table); err != nil {
				return err
			}
		}
		return nil
	}
	plugins, err := queryPlugins(ctx, c, pluginColumns+` WHERE name IN (SELECT json_extract(metadata,'$.payload.name') FROM main.records
		WHERE kind='plugin' AND NOT json_extract(metadata,'$.deleted'))`)
	if err != nil {
		return err
	}
	for _, p := range plugins {
		payload, _ := p.shared()
		// The shared form leaves out a source that belongs to this device.
		shared, err := payload.content(func(path string) ([]byte, bool) {
			for _, text := range p.files {
				if "objects/"+digest([]byte(text)) == path {
					return []byte(text), true
				}
			}
			return nil, false
		})
		if err != nil {
			return err
		}
		pkg, _ := json.Marshal(shared.PluginPackage)
		files, _ := json.Marshal(shared.files)
		if _, err := c.ExecContext(ctx, "INSERT INTO backup.plugins(name,package,files) VALUES(?,?,?)", p.Name, string(pkg), string(files)); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO backup.plugin_scopes SELECT * FROM main.plugin_scopes WHERE plugin=?", p.Name); err != nil {
			return err
		}
	}
	return nil
}
