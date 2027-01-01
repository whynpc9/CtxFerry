package app

import (
	"context"
	"database/sql"
	"slices"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// Why a plugin is or is not part of the context, as the desktop shows it.
const (
	PluginActive         = "active"
	PluginOff            = "off"
	PluginMuted          = "muted"
	PluginElsewhere      = "elsewhere"
	PluginLeftOut        = "left-out"
	PluginNothingApplies = "nothing-applies"
)

// PluginScopeView is one scope a plugin is on in.
type PluginScopeView struct {
	Scope
	// Name is everywhere, tag:<tag> or project:<slug>.
	Name string
	// Here reports that the scope covers the Project looked at.
	Here bool
}

// DesktopPlugin is a plugin with everything its page shows.
type DesktopPlugin struct {
	PluginDetail
	Reason string
	Scopes []PluginScopeView
	// Unset are the settings without a value on this device.
	Unset []string
	// MakeRoom are the active plugins that each leave enough room for this one,
	// which is left out, if they are turned off.
	MakeRoom []string
	// Applies tells, for each context fragment, whether its conditions hold.
	Applies []bool
	// Files is the stored text by path.
	Files map[string]string
}

// DesktopPlugins are the plugins as a session in one Project, or outside any,
// gets them.
type DesktopPlugins struct {
	// Project is nil outside any.
	Project  *Project
	Plugins  []DesktopPlugin
	Projects []Project // the subscribed ones, which a plugin can be on for
	// Characters is the plugin block, and Context all of context inject.
	Characters, Context int
}

// PluginContextLimit is the size of the whole context from which some agents
// cut it.
const PluginContextLimit = longContext

// ReadDesktopPlugins reads every plugin as seen from a subscribed Project, or
// from outside any when projectID is empty.
func (a App) ReadDesktopPlugins(ctx context.Context, projectID string) (DesktopPlugins, error) {
	var out DesktopPlugins
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return out, err
	}
	defer db.Close()
	if out.Project, err = subscribedProject(ctx, db, projectID); err != nil {
		return out, err
	}
	list, err := listProjects(ctx, db, false)
	if err != nil {
		return out, err
	}
	out.Projects = list.Projects
	if out.Plugins, out.Characters, err = describePlugins(ctx, db, out.Project); err != nil {
		return out, err
	}
	cwd := a.DataDir // A Project without a Checkout here is measured without one.
	if out.Project != nil {
		bindings, err := a.readBindings(ctx)
		if err != nil {
			return out, err
		}
		if i := slices.IndexFunc(bindings, func(b DesktopBinding) bool { return b.ProjectID == out.Project.ID }); i >= 0 {
			cwd = bindings[i].Path
		}
	}
	in, err := renderInjection(ctx, db, out.Project, cwd, a.ShimDir(), "")
	out.Context = characters(in.Markdown)
	return out, err
}

func subscribedProject(ctx context.Context, db *sql.DB, id string) (*Project, error) {
	if id == "" {
		return nil, nil
	}
	p, err := selectProject(ctx, db, id)
	if err != nil {
		return nil, err
	}
	return &p, requireSubscription(ctx, db, p.ID)
}

// SetPluginScope turns a plugin on or off in exactly one scope. Unlike
// DisablePlugin, it removes a scope that a wider one covers, because the
// desktop shows both. It stops if the plugin is not shared as the user saw it.
func (a App) SetPluginScope(ctx context.Context, name string, scope Scope, on, shared bool) (bool, error) {
	return a.editPlugin(ctx, name, a.mutateCatalog, pluginScopeEdit(ctx, name, on, func(c *sql.Conn, p installedPlugin) ([]Scope, error) {
		if _, now, err := pluginState(ctx, c, name); err != nil || now != shared {
			if err == nil {
				err = pluginReachChanged(name)
			}
			return nil, err
		}
		if on {
			project, tag := "", ""
			switch scope.Kind {
			case "project":
				project = scope.ID
			case "tag":
				tag = scope.ID
			}
			var err error
			if scope, err = pluginScope(ctx, c, project, tag); err != nil {
				return nil, err
			}
		}
		if slices.Contains(p.scopes, scope) == on {
			return nil, nil
		}
		return []Scope{scope}, nil
	}))
}

// RemoveReviewedPlugin removes a plugin if it still is what the user reviewed.
func (a App) RemoveReviewedPlugin(ctx context.Context, name, digest string, shared bool) (PluginRemoval, error) {
	return a.removePlugin(ctx, name, func(p installedPlugin, now bool) error {
		if p.Digest != digest {
			return Fail("plugin-changed", "plugin "+name+" changed since that review; review it again")
		}
		if now != shared {
			return pluginReachChanged(name)
		}
		return nil
	})
}

// PluginGap is a plugin that does not fit in the context of Projects
// checked out here, although it is on for them.
type PluginGap struct {
	Plugin   string
	Projects []Project
}

// ReadPluginGaps lists the plugins that have no room in the context of a
// Project checked out on this device.
func (a App) ReadPluginGaps(ctx context.Context) ([]PluginGap, error) {
	bindings, err := a.readBindings(ctx)
	if err != nil {
		return nil, err
	}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	device, err := readDevice(ctx, db)
	if err != nil {
		return nil, err
	}
	plugins, err := queryPlugins(ctx, db, pluginColumns+" ORDER BY name")
	if err != nil || len(plugins) == 0 {
		return nil, err
	}
	var out []PluginGap
	seen := map[string]bool{}
	for _, b := range bindings {
		if seen[b.ProjectID] {
			continue
		}
		seen[b.ProjectID] = true
		project, err := subscribedProject(ctx, db, b.ProjectID)
		if err != nil {
			if isStoreFailure(err) {
				return nil, err
			}
			continue
		}
		for _, name := range renderPlugins(plugins, project, currentDeviceTags(device)).omitted {
			i := slices.IndexFunc(out, func(g PluginGap) bool { return g.Plugin == name })
			if i < 0 {
				i, out = len(out), append(out, PluginGap{Plugin: name})
			}
			out[i].Projects = append(out[i].Projects, *project)
		}
	}
	return out, nil
}
