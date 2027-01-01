package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// Plugins are third-party text this device injects: short fragments in
// context inject and guides an agent reads on demand. A plugin writes nothing
// outside the catalog, so turning it off leaves nothing behind (ADR 0008).

// PluginBudget bounds the whole plugin block of context inject.
const PluginBudget = 4096

const pluginHeader = "## Plugins\n\nThird-party instructions the user enabled. The user's own instructions and the repository's take precedence.\n\n"

// pluginSettingLimit keeps one value from crowding out the plugin's own text.
const pluginSettingLimit = 200

type installedPlugin struct {
	pluginContent
	settings map[string]string
	muted    bool
	scopes   []Scope
}

// PluginView is one plugin and its state in the current directory.
type PluginView struct {
	PluginPackage
	// Enabled lists where the plugin is on: everywhere, tag:<tag> or
	// project:<slug>.
	Enabled []string `json:"enabled"`
	// Shared plugins, and where they are enabled, sync to other devices.
	Shared bool `json:"shared"`
	Muted  bool `json:"muted"`
	// Active reports that context inject includes the plugin here. State says
	// why it does or does not.
	Active bool   `json:"active"`
	State  string `json:"state"`
	// Characters is the always-on text here, or what it would be if active.
	Characters int               `json:"characters"`
	Values     map[string]string `json:"values"`
}

type PluginList struct {
	Plugins []PluginView `json:"plugins"`
	// Characters is the whole plugin block here.
	Characters int `json:"characters"`
	Limit      int `json:"limit"`
}

// PluginDetail is plugin show: a plugin and the text it injects here.
type PluginDetail struct {
	PluginView
	Text string `json:"text"`
}

// PluginReceipt is the state after a change. Warning is set when the context
// here has become long enough for some agent to cut it.
type PluginReceipt struct {
	PluginView
	Changed bool   `json:"changed"`
	Warning string `json:"warning,omitempty"`
}

type PluginRemoval struct {
	Name    string `json:"name"`
	Removed bool   `json:"removed"`
	// Shared reports that other devices lose the plugin too, at their next sync.
	Shared bool `json:"shared"`
}

// PluginGuideText is one guide as plugin read prints it.
type PluginGuideText struct {
	Plugin string `json:"plugin"`
	Guide  string `json:"guide"`
	Body   string `json:"body"`
}

// PluginPreviewFile is one stored file in full and, for an update, how it
// changes.
type PluginPreviewFile struct {
	File string      `json:"file"`
	When *PluginWhen `json:"when,omitempty"`
	Body string      `json:"body"`
	// Change is added, modified, removed or unchanged.
	Change string `json:"change"`
	Diff   string `json:"diff,omitempty"`
}

// PluginPlan is the preview or the result of plugin add and plugin update.
type PluginPlan struct {
	Status string         `json:"status"` // preview, added, updated or unchanged
	Plugin PluginPackage  `json:"plugin"`
	Before *PluginPackage `json:"before,omitempty"`
	// Characters is the most always-on text the plugin can add.
	Characters int                 `json:"characters"`
	Files      []PluginPreviewFile `json:"files"`
	Unused     []string            `json:"unused"`
	// Confirm is the token that applies exactly this preview.
	Confirm string `json:"confirm,omitempty"`
}

type PluginAddInput struct {
	Source, Subdir, Ref, Confirm string
}

// AddPlugin previews a plugin and, given the preview's token, stores it. A new
// plugin is not enabled anywhere.
func (a App) AddPlugin(ctx context.Context, in PluginAddInput) (PluginPlan, error) {
	p, err := readPlugin(ctx, in.Source, in.Subdir, in.Ref)
	if err != nil {
		return PluginPlan{}, err
	}
	plan := planPlugin(nil, p)
	err = a.applyPlugin(ctx, &plan, p, in.Confirm, "added")
	return plan, err
}

// UpdatePlugin does the same for a plugin's new version. Settings the new
// version still declares keep their values.
func (a App) UpdatePlugin(ctx context.Context, name, ref, confirm string) (PluginPlan, error) {
	old, err := a.readPluginNamed(ctx, name)
	if err != nil {
		return PluginPlan{}, err
	}
	switch {
	case old.Source == "":
		return PluginPlan{}, Fail("plugin-source-unknown", "plugin "+name+" was shared from a source that only the sharing device knows; update it there, and it will sync here")
	case !old.Git && ref != "":
		return PluginPlan{}, Fail("usage", "plugin "+name+" comes from a local directory, which has no --ref")
	case old.Git && old.Ref != "" && ref == "":
		return PluginPlan{}, Fail("usage", "plugin "+name+" is pinned to "+old.Ref+"; name the new tag or commit with --ref")
	}
	source := old.Source
	p, err := readPlugin(ctx, source, old.Subdir, ref)
	if err != nil {
		return PluginPlan{}, err
	}
	if p.Name != name {
		return PluginPlan{}, invalidPlugin("the source now holds plugin %s, not %s; add it as a new plugin", p.Name, name)
	}
	plan := planPlugin(&old.pluginContent, p)
	if old.Digest == p.Digest && old.Commit == p.Commit && old.Ref == p.Ref {
		plan.Status, plan.Confirm = "unchanged", ""
		return plan, nil
	}
	err = a.applyPlugin(ctx, &plan, p, confirm, "updated")
	return plan, err
}

func planPlugin(old *pluginContent, p pluginContent) PluginPlan {
	plan := PluginPlan{Status: "preview", Plugin: p.PluginPackage, Files: []PluginPreviewFile{}, Unused: p.unused,
		Characters: p.mostCharacters()}
	if plan.Unused == nil {
		plan.Unused = []string{}
	}
	var before map[string]string
	token := []string{"ctxferry-plugin-v1", p.Source, p.Subdir, p.Ref, p.Commit, p.Digest}
	if old != nil {
		pkg := old.PluginPackage
		plan.Before, before = &pkg, old.files
		token = append(token, old.Commit, old.Digest)
	}
	when := map[string]*PluginWhen{}
	files := []string{}
	for _, f := range p.Context {
		when[f.File] = &f.When
		files = append(files, f.File)
	}
	for _, g := range p.Guides {
		files = append(files, g.File)
	}
	for _, file := range files {
		item := PluginPreviewFile{File: file, When: when[file], Body: p.files[file], Change: "added"}
		if text, ok := before[file]; ok {
			item.Change = "unchanged"
			if text != item.Body {
				item.Change, item.Diff = "modified", lineDiff(text, item.Body)
			}
		}
		plan.Files = append(plan.Files, item)
	}
	for _, file := range slices.Sorted(maps.Keys(before)) {
		if _, kept := p.files[file]; !kept {
			plan.Files = append(plan.Files, PluginPreviewFile{File: file, Change: "removed"})
		}
	}
	raw, _ := json.Marshal(token)
	plan.Confirm = digest(raw)
	return plan
}

// applyPlugin stores p when confirm is the plan's token.
func (a App) applyPlugin(ctx context.Context, plan *PluginPlan, p pluginContent, confirm, status string) error {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		old, err := loadPlugin(ctx, c, p.Name)
		exists := err == nil
		if err != nil && Classify(err).Code != "plugin-not-found" {
			return false, err
		}
		if exists && plan.Before == nil {
			return false, Fail("plugin-exists", "plugin "+p.Name+" is already added; use ctxferry plugin update, or remove it first")
		}
		if confirm == "" {
			return false, nil
		}
		if confirm != plan.Confirm || plan.Before != nil && (!exists || old.Digest != plan.Before.Digest || old.Commit != plan.Before.Commit) {
			return false, Fail("plugin-changed", "the plugin no longer matches that preview; run the command without --confirm and review it again")
		}
		workspace, shared, err := pluginState(ctx, c, p.Name)
		if err != nil {
			return false, err
		}
		if shared {
			if err := sharePlugin(ctx, c, workspace, p); err != nil {
				return false, err
			}
		}
		return shared, savePlugin(ctx, c, p, old.settings)
	})
	if err == nil && confirm != "" {
		plan.Status, plan.Confirm = status, ""
	}
	return err
}

// savePlugin stores a plugin's package. Of the settings, it keeps those the
// package still declares.
func savePlugin(ctx context.Context, c *sql.Conn, p pluginContent, settings map[string]string) error {
	kept := map[string]string{}
	for name := range p.Settings {
		if value := settings[name]; value != "" {
			kept[name] = value
		}
	}
	pkg, _ := json.Marshal(p.PluginPackage)
	files, _ := json.Marshal(p.files)
	values, _ := json.Marshal(kept)
	_, err := c.ExecContext(ctx, `INSERT INTO plugins(name,package,files,settings) VALUES(?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET package=excluded.package,files=excluded.files,settings=excluded.settings`,
		p.Name, string(pkg), string(files), string(values))
	return err
}

func deletePluginRow(ctx context.Context, c *sql.Conn, name string) error {
	if _, err := c.ExecContext(ctx, "DELETE FROM plugin_scopes WHERE plugin=?", name); err != nil {
		return err
	}
	_, err := c.ExecContext(ctx, "DELETE FROM plugins WHERE name=?", name)
	return err
}

// pluginState returns the workspace and whether the plugin is shared in it.
func pluginState(ctx context.Context, q rowQuerier, name string) (string, bool, error) {
	var workspace string
	if err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return "", false, err
	}
	shared, err := pluginShared(ctx, q, workspace, name)
	return workspace, shared, err
}

// EnablePlugin turns a plugin on for a Project, a Project tag, or everywhere.
func (a App) EnablePlugin(ctx context.Context, name, project, tag, cwd string) (PluginReceipt, error) {
	return a.changePluginScopes(ctx, name, cwd, true, func(c *sql.Conn, p installedPlugin) ([]Scope, error) {
		scope, err := pluginScope(ctx, c, project, tag)
		if err != nil || slices.Contains(p.scopes, scope) {
			return nil, err
		}
		return []Scope{scope}, nil
	})
}

// DisablePlugin removes one scope, or all of them without a Project or tag.
// Scopes only add, so it refuses a scope that another one keeps on.
func (a App) DisablePlugin(ctx context.Context, name, project, tag, cwd string) (PluginReceipt, error) {
	return a.changePluginScopes(ctx, name, cwd, false, func(c *sql.Conn, p installedPlugin) ([]Scope, error) {
		if project == "" && tag == "" {
			return p.scopes, nil
		}
		scope, err := pluginScope(ctx, c, project, tag)
		if err != nil {
			return nil, err
		}
		rest := slices.DeleteFunc(slices.Clone(p.scopes), func(s Scope) bool { return s == scope })
		var tags []string
		if scope.Kind == "project" {
			selected, err := selectProject(ctx, c, scope.ID)
			if err != nil {
				return nil, err
			}
			tags = selected.Tags
		}
		for _, s := range rest {
			if s.Kind == "workspace" || s.Kind == "tag" && slices.Contains(tags, s.ID) {
				on := "everywhere"
				if s.Kind == "tag" {
					on = "for tag " + s.ID
				}
				return nil, Fail("plugin-still-enabled", "plugin "+name+" is also enabled "+on+", which would keep it on here. Disable it there, and enable it for the Projects or tags that need it")
			}
		}
		if len(rest) == len(p.scopes) {
			return nil, nil
		}
		return []Scope{scope}, nil
	})
}

// changePluginScopes turns a plugin on or off in the scopes that choose
// returns, on every device if the plugin is shared.
func (a App) changePluginScopes(ctx context.Context, name, cwd string, enable bool, choose func(*sql.Conn, installedPlugin) ([]Scope, error)) (PluginReceipt, error) {
	return a.changePlugin(ctx, name, cwd, enable, a.mutateCatalog, func(c *sql.Conn, p installedPlugin) (changed, shared bool, err error) {
		scopes, err := choose(c, p)
		if err != nil || len(scopes) == 0 {
			return false, false, err
		}
		workspace, shared, err := pluginState(ctx, c, name)
		if err != nil {
			return false, false, err
		}
		statement := "DELETE FROM plugin_scopes WHERE plugin=? AND kind=? AND id=?"
		if enable {
			statement = "INSERT INTO plugin_scopes VALUES(?,?,?)"
		}
		for _, scope := range scopes {
			if shared {
				err = setPluginScope(ctx, c, workspace, name, scope, enable)
			} else {
				_, err = c.ExecContext(ctx, statement, name, scope.Kind, scope.ID)
			}
			if err != nil {
				return false, false, err
			}
		}
		return true, shared, nil
	})
}

// onDevice runs an edit that never leaves this device.
func (a App) onDevice(ctx context.Context, db *sql.DB, fn func(c *sql.Conn) (bool, error)) error {
	return store.Write(ctx, db, func(c *sql.Conn) error { _, err := fn(c); return err })
}

// MutePlugin turns a plugin off on this device, or back on, without touching
// where it is enabled.
func (a App) MutePlugin(ctx context.Context, name string, muted bool, cwd string) (PluginReceipt, error) {
	return a.changePlugin(ctx, name, cwd, !muted, a.onDevice, func(c *sql.Conn, p installedPlugin) (bool, bool, error) {
		_, err := c.ExecContext(ctx, "UPDATE plugins SET muted=? WHERE name=?", muted, name)
		return p.muted != muted, false, err
	})
}

// SetPlugin gives settings their values on this device. An empty value clears
// one.
func (a App) SetPlugin(ctx context.Context, name string, pairs []string, cwd string) (PluginReceipt, error) {
	return a.changePlugin(ctx, name, cwd, true, a.onDevice, func(c *sql.Conn, p installedPlugin) (bool, bool, error) {
		settings := maps.Clone(p.settings)
		for _, pair := range pairs {
			key, value, ok := strings.Cut(pair, "=")
			if !ok {
				return false, false, Fail("usage", "give settings as <key>=<value>")
			}
			if _, declared := p.Settings[key]; !declared {
				known := "it has none"
				if len(p.Settings) > 0 {
					known = "it has " + strings.Join(slices.Sorted(maps.Keys(p.Settings)), ", ")
				}
				return false, false, Fail("usage", "plugin "+name+" has no setting "+key+"; "+known)
			}
			value = strings.TrimSpace(value)
			if value == "" {
				delete(settings, key)
				continue
			}
			if len(value) > pluginSettingLimit || !fieldText(value) || strings.ContainsFunc(value, hiddenRune) {
				return false, false, Fail("usage", fmt.Sprintf("a setting is one line of visible text of at most %d bytes", pluginSettingLimit))
			}
			if secretLike(value) {
				return false, false, Fail("secret-detected", "the value looks like a credential; plugin settings go into agents' context and must not hold secrets")
			}
			settings[key] = value
		}
		if maps.Equal(settings, p.settings) {
			return false, false, nil
		}
		raw, _ := json.Marshal(settings)
		_, err := c.ExecContext(ctx, "UPDATE plugins SET settings=? WHERE name=?", string(raw), name)
		return true, false, err
	})
}

func (a App) RemovePlugin(ctx context.Context, name string) (PluginRemoval, error) {
	out := PluginRemoval{Name: name}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		if _, err := loadPlugin(ctx, c, name); err != nil {
			return false, err
		}
		workspace, shared, err := pluginState(ctx, c, name)
		if err != nil {
			return false, err
		}
		if out.Shared = shared; !shared {
			return false, deletePluginRow(ctx, c, name)
		}
		if err := requireNoConflict(ctx, c, pluginRecordID(workspace, name)); err != nil {
			return false, err
		}
		return true, writePluginRecord(ctx, c, pluginKind, Scope{"workspace", workspace}, name, SharedPlugin{Name: name}, nil, true)
	})
	out.Removed = err == nil
	return out, err
}

// changePlugin runs one edit through write and returns the plugin's new state.
// grows marks an edit that can lengthen the context. The edit reports whether
// it changed anything, and whether other devices should get the change.
func (a App) changePlugin(ctx context.Context, name, cwd string, grows bool,
	write func(context.Context, *sql.DB, func(*sql.Conn) (bool, error)) error,
	edit func(*sql.Conn, installedPlugin) (changed, shared bool, err error)) (PluginReceipt, error) {
	var out PluginReceipt
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = write(ctx, db, func(c *sql.Conn) (bool, error) {
		p, err := loadPlugin(ctx, c, name)
		if err != nil {
			return false, err
		}
		var shared bool
		out.Changed, shared, err = edit(c, p)
		return shared, err
	})
	if err != nil {
		return out, err
	}
	detail, err := a.ShowPlugin(ctx, name, cwd)
	if err != nil {
		return out, err
	}
	out.PluginView = detail.PluginView
	if grows && out.Active {
		if in, err := a.InjectContext(ctx, cwd); err == nil {
			if size := characters(in.Markdown); size > longContext {
				out.Warning = fmt.Sprintf("the whole context here now has %d characters; agents such as Claude Code show only a preview of hook output over %d", size, longContext)
			}
		}
	}
	return out, nil
}

// pluginScope resolves the scope flags of enable and disable.
func pluginScope(ctx context.Context, q projectReader, project, tag string) (Scope, error) {
	switch {
	case project != "" && tag != "":
		return Scope{}, Fail("usage", "give --project or --tag, not both")
	case tag != "":
		if len(tag) > 63 || !tagToken.MatchString(tag) {
			return Scope{}, Fail("usage", "--tag takes a Project tag")
		}
		return Scope{"tag", tag}, nil
	case project != "":
		p, err := selectProject(ctx, q, project)
		return Scope{"project", p.ID}, err
	}
	var workspace string
	err := q.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace)
	return Scope{"workspace", workspace}, err
}

const pluginColumns = "SELECT name,package,files,settings,muted FROM plugins"

func loadPlugin(ctx context.Context, q projectReader, name string) (installedPlugin, error) {
	all, err := queryPlugins(ctx, q, pluginColumns+" WHERE name=?", name)
	if err != nil {
		return installedPlugin{}, err
	}
	if len(all) == 0 {
		return installedPlugin{}, Fail("plugin-not-found", "there is no plugin "+name+"; see ctxferry plugin list")
	}
	return all[0], nil
}

func queryPlugins(ctx context.Context, q projectReader, query string, args ...any) ([]installedPlugin, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []installedPlugin{}
	for rows.Next() {
		var p installedPlugin
		var name, pkg, files, settings string
		if err := rows.Scan(&name, &pkg, &files, &settings, &p.muted); err != nil {
			return nil, err
		}
		if json.Unmarshal([]byte(pkg), &p.PluginPackage) != nil || json.Unmarshal([]byte(files), &p.files) != nil ||
			json.Unmarshal([]byte(settings), &p.settings) != nil || p.Name != name {
			return nil, Fail("invalid-record", "plugin "+name+" is damaged; remove it and add it again")
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close() // One connection may serve both queries.
	for i := range out {
		if out[i].scopes, err = pluginScopes(ctx, q, out[i].Name); err != nil {
			return nil, err
		}
	}
	return out, nil
}

func pluginScopes(ctx context.Context, q projectReader, name string) ([]Scope, error) {
	rows, err := q.QueryContext(ctx, "SELECT kind,id FROM plugin_scopes WHERE plugin=? ORDER BY CASE kind WHEN 'workspace' THEN 0 WHEN 'tag' THEN 1 ELSE 2 END,id", name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Scope{}
	for rows.Next() {
		var s Scope
		if err := rows.Scan(&s.Kind, &s.ID); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (a App) readPluginNamed(ctx context.Context, name string) (installedPlugin, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return installedPlugin{}, err
	}
	defer db.Close()
	return loadPlugin(ctx, db, name)
}

// enabledFor reports that one of the plugin's scopes covers the Project, or
// every directory.
func (p installedPlugin) enabledFor(project *Project) bool {
	return slices.ContainsFunc(p.scopes, func(s Scope) bool {
		switch s.Kind {
		case "workspace":
			return true
		case "tag":
			return project != nil && slices.Contains(project.Tags, s.ID)
		}
		return project != nil && s.ID == project.ID
	})
}

// pluginBlock is the plugins part of context inject.
type pluginBlock struct {
	text     string
	included []string
	omitted  []string
}

// renderPlugins renders the active plugins in name order. A plugin that does
// not fit is left out whole, and the last line says how many were.
func renderPlugins(plugins []installedPlugin, project *Project, tags []string) pluginBlock {
	var out pluginBlock
	omittedLine := func(n int) string {
		return fmt.Sprintf("\n%d more enabled plugins did not fit. `ctxferry plugin list` names them.\n", n)
	}
	room := PluginBudget - characters(pluginHeader) - characters(omittedLine(len(plugins)))
	var parts []string
	for _, p := range plugins {
		if p.muted || !p.enabledFor(project) {
			continue
		}
		text := p.render(p.matching(tags, p.settings), p.settings)
		if text == "" {
			continue
		}
		if size := characters(text) + 1; size <= room {
			room -= size
			parts, out.included = append(parts, text), append(out.included, p.Name)
		} else {
			out.omitted = append(out.omitted, p.Name)
		}
	}
	if len(parts)+len(out.omitted) == 0 {
		return out
	}
	out.text = pluginHeader + strings.Join(parts, "\n")
	if len(out.omitted) > 0 {
		out.text += omittedLine(len(out.omitted))
	}
	return out
}

// activePlugins renders the plugin block for a Project, or outside any.
func activePlugins(ctx context.Context, q projectReader, project *Project, device Device) (pluginBlock, error) {
	plugins, err := queryPlugins(ctx, q, pluginColumns+" ORDER BY name")
	if err != nil {
		return pluginBlock{}, err
	}
	return renderPlugins(plugins, project, currentDeviceTags(device)), nil
}

// viewPlugins describes every plugin as seen from cwd, with the text it
// injects there, and measures the whole block.
func (a App) viewPlugins(ctx context.Context, cwd string) ([]PluginDetail, int, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, 0, err
	}
	defer db.Close()
	device, err := readDevice(ctx, db)
	if err != nil {
		return nil, 0, err
	}
	project, err := injectionProject(ctx, db, cwd)
	if err != nil {
		return nil, 0, err
	}
	plugins, err := queryPlugins(ctx, db, pluginColumns+" ORDER BY name")
	if err != nil {
		return nil, 0, err
	}
	tags := currentDeviceTags(device)
	block := renderPlugins(plugins, project, tags)
	views := []PluginDetail{}
	for _, p := range plugins {
		text := p.render(p.matching(tags, p.settings), p.settings)
		v := PluginView{PluginPackage: p.PluginPackage, Enabled: []string{}, Muted: p.muted, Values: p.settings,
			Active: slices.Contains(block.included, p.Name), Characters: characters(text)}
		if v.Enabled, err = pluginScopeNames(ctx, db, p.scopes); err != nil {
			return nil, 0, err
		}
		if _, v.Shared, err = pluginState(ctx, db, p.Name); err != nil {
			return nil, 0, err
		}
		switch {
		case v.Active:
			v.State = "active here"
		case len(v.Enabled) == 0:
			v.State = "not enabled"
		case p.muted:
			v.State = "muted on this device"
		case !p.enabledFor(project):
			v.State = "not enabled for this directory"
		case slices.Contains(block.omitted, p.Name):
			v.State = fmt.Sprintf("left out: active plugins have more than %d characters together", PluginBudget)
		default:
			v.State = "nothing applies on this device"
		}
		if unset := p.unset(); len(unset) > 0 {
			v.State += "; not set: " + strings.Join(unset, ", ")
		}
		views = append(views, PluginDetail{v, text})
	}
	return views, characters(block.text), nil
}

// pluginScopeNames names scopes as the command line does.
func pluginScopeNames(ctx context.Context, q projectReader, scopes []Scope) ([]string, error) {
	out := []string{}
	for _, s := range scopes {
		switch s.Kind {
		case "workspace":
			out = append(out, "everywhere")
		case "tag":
			out = append(out, "tag:"+s.ID)
		case "project":
			owner, err := selectProject(ctx, q, s.ID)
			if err != nil {
				if isStoreFailure(err) {
					return nil, err
				}
				continue // The Project is gone.
			}
			out = append(out, "project:"+owner.Slug)
		}
	}
	return out, nil
}

// unset names the settings without a value on this device.
func (p installedPlugin) unset() []string {
	out := []string{}
	for _, name := range slices.Sorted(maps.Keys(p.Settings)) {
		if p.settings[name] == "" {
			out = append(out, name)
		}
	}
	return out
}

func (a App) ListPlugins(ctx context.Context, cwd string) (PluginList, error) {
	views, size, err := a.viewPlugins(ctx, cwd)
	out := PluginList{Plugins: []PluginView{}, Characters: size, Limit: PluginBudget}
	for _, v := range views {
		out.Plugins = append(out.Plugins, v.PluginView)
	}
	return out, err
}

func (a App) ShowPlugin(ctx context.Context, name, cwd string) (PluginDetail, error) {
	views, _, err := a.viewPlugins(ctx, cwd)
	if err != nil {
		return PluginDetail{}, err
	}
	for _, v := range views {
		if v.Name == name {
			return v, nil
		}
	}
	return PluginDetail{}, Fail("plugin-not-found", "there is no plugin "+name+"; see ctxferry plugin list")
}

// ReadPluginGuide reads <plugin>/<guide>. Like context inject it opens the
// catalog read-only, so any agent can run it from any directory.
func (a App) ReadPluginGuide(ctx context.Context, ref string) (PluginGuideText, error) {
	plugin, guide, ok := strings.Cut(ref, "/")
	out := PluginGuideText{Plugin: plugin, Guide: guide}
	if !ok {
		return out, Fail("usage", "name a guide as <plugin>/<guide>")
	}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return out, err
	}
	defer db.Close()
	p, err := loadPlugin(ctx, db, plugin)
	if err != nil {
		return out, err
	}
	names := []string{}
	for _, g := range p.Guides {
		if g.Name == guide {
			out.Body = p.files[g.File]
			return out, nil
		}
		names = append(names, g.Name)
	}
	known := "it has none"
	if len(names) > 0 {
		known = "it has " + strings.Join(names, ", ")
	}
	return out, Fail("guide-not-found", "plugin "+plugin+" has no guide "+guide+"; "+known)
}

// doctorPlugins summarizes the plugins for doctor.
func doctorPlugins(ctx context.Context, db *sql.DB, cwd string) DoctorCheck {
	device, err := readDevice(ctx, db)
	if err != nil {
		return DoctorCheck{"unknown", "Could not read the plugins"}
	}
	project, err := injectionProject(ctx, db, cwd)
	if err != nil {
		return DoctorCheck{"unknown", "Could not read the plugins"}
	}
	block, err := activePlugins(ctx, db, project, device)
	switch {
	case err != nil:
		return DoctorCheck{"unknown", "Could not read the plugins: " + Classify(err).Message}
	case len(block.omitted) > 0:
		return DoctorCheck{"unavailable", fmt.Sprintf("No room here for %s: active plugins may have %d characters together", wordList(block.omitted, "and"), PluginBudget)}
	case len(block.included) == 0:
		return DoctorCheck{"available", "No plugin is active here"}
	}
	return DoctorCheck{"available", fmt.Sprintf("Active here: %s (%d of %d characters)", wordList(block.included, "and"), characters(block.text), PluginBudget)}
}

// injectionProject is the Project context inject renders for in cwd, or nil.
func injectionProject(ctx context.Context, db *sql.DB, cwd string) (*Project, error) {
	r, err := resolveProject(ctx, db, "", cwd)
	if err != nil {
		if isStoreFailure(err) {
			return nil, err
		}
		return nil, nil
	}
	if err := requireSubscription(ctx, db, r.Project.ID); err != nil {
		if Classify(err).Code == "not-subscribed" {
			return nil, nil
		}
		return nil, err
	}
	return r.Project, nil
}

// lineDiff shows how before becomes after, with two lines of context.
func lineDiff(before, after string) string {
	a, b := strings.Split(strings.TrimSuffix(before, "\n"), "\n"), strings.Split(strings.TrimSuffix(after, "\n"), "\n")
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	endA, endB := len(a), len(b)
	for endA > start && endB > start && a[endA-1] == b[endB-1] {
		endA, endB = endA-1, endB-1
	}
	type line struct {
		mark byte
		text string
	}
	var lines []line
	for _, s := range a[:start] {
		lines = append(lines, line{' ', s})
	}
	x, y := a[start:endA], b[start:endB]
	if len(x)*len(y) > 4_000_000 {
		// Too different to align cheaply: show the whole replacement.
		for _, s := range x {
			lines = append(lines, line{'-', s})
		}
		for _, s := range y {
			lines = append(lines, line{'+', s})
		}
	} else {
		common := make([][]int32, len(x)+1)
		for i := range common {
			common[i] = make([]int32, len(y)+1)
		}
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if x[i] == y[j] {
					common[i][j] = common[i+1][j+1] + 1
				} else {
					common[i][j] = max(common[i+1][j], common[i][j+1])
				}
			}
		}
		for i, j := 0, 0; i < len(x) || j < len(y); {
			switch {
			case i < len(x) && j < len(y) && x[i] == y[j]:
				lines = append(lines, line{' ', x[i]})
				i, j = i+1, j+1
			case j == len(y) || i < len(x) && common[i+1][j] >= common[i][j+1]:
				lines = append(lines, line{'-', x[i]})
				i++
			default:
				lines = append(lines, line{'+', y[j]})
				j++
			}
		}
	}
	for _, s := range a[endA:] {
		lines = append(lines, line{' ', s})
	}
	const around = 2
	var out strings.Builder
	shown := -1
	for i, l := range lines {
		near := slices.ContainsFunc(lines[max(0, i-around):min(len(lines), i+around+1)], func(l line) bool { return l.mark != ' ' })
		if !near {
			continue
		}
		if i != shown+1 {
			out.WriteString("…\n")
		}
		shown = i
		fmt.Fprintf(&out, "%c %s\n", l.mark, l.text)
	}
	return out.String()
}
