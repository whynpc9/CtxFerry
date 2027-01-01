package main

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// The six primary destinations, in reading order
// (plans/desktop-information-architecture.md, "Destination map").
const (
	pageOverview  = "overview"
	pageProjects  = "projects"
	pageArtifacts = "artifacts"
	pagePlugins   = "plugins"
	pageDevice    = "device"
	pageSync      = "sync"
	pageConflict  = "conflict"
)

// Artifacts sections.
const (
	artifactsLibrary = iota
	artifactsRuns
	artifactsUploads
	artifactsStore
	artifactsRetention
)

var artifactSections = []string{"Library", "Runs", "Uploads", "Store", "Retention"}

// This device sections.
const (
	deviceIdentity = iota
	deviceShims
	deviceDelivery
	deviceApprovals
	deviceProviders
	deviceContext
	deviceOverrides
	deviceSkills
	deviceCache
)

var deviceSections = []string{"Identity", "Shims", "Agent delivery", "Approvals", "Providers", "Device context", "Endpoint overrides", "Device Skills", "Artifact cache"}

// desktopRoute is a destination with its scope: Project, Checkout (by
// directory, which the core resolves), section or tab, a filter and a
// selected record. Back restores every field.
type desktopRoute struct {
	Page, ProjectID, RecordID string
	Checkout, Filter          string
	Section                   int
}

var desktopPages = map[string]func(*desktop){}

func init() {
	desktopPages[pageOverview] = (*desktop).overview
	desktopPages[pageSync] = (*desktop).syncPage
}

func primaryPage(page string) string {
	if page == pageConflict {
		return pageSync
	}
	return page
}

func (d *desktop) pushOrigin(route desktopRoute) {
	if route.Page == "" || route.Page == pageConflict {
		return
	}
	if len(d.origins) > 0 && d.origins[len(d.origins)-1] == route {
		return
	}
	d.origins = append(d.origins, route)
}

func (d *desktop) blocked() bool { return d.writingConflict() || d.syncState.backingUp }

// navigate replaces the current route. Selections, filters and section
// switches inside a view use it; they push nothing.
func (d *desktop) navigate(route desktopRoute) { d.goTo(route, false) }

// crossLink pushes the current route, so Back returns to the exact row it
// left: a Home item, Run → Library, a fixture input, an artifact's run,
// Credential → Resource and Endpoint overrides → Project · Resources.
func (d *desktop) crossLink(route desktopRoute) { d.goTo(route, true) }

func (d *desktop) goTo(route desktopRoute, push bool) {
	if desktopPages[route.Page] == nil || d.route == route || d.blocked() {
		return
	}
	if route.Page == pageConflict {
		d.syncState.returnRoute = d.route
		d.route = route
		d.openConflict(route.RecordID)
		return
	}
	if push {
		d.pushOrigin(d.route)
	}
	d.route = route
	d.conflict = nil
	d.enterWorkPage(false)
	if route.Page == pageProjects {
		d.applyProjectRoute()
	}
}

func (d *desktop) navigateRoot(page string) {
	if page == pageSync && d.route.Page == pageConflict {
		d.back()
		return
	}
	d.origins = nil
	d.navigate(desktopRoute{Page: page})
}

func (d *desktop) back() {
	if d.blocked() {
		return
	}
	if d.route.Page == pageConflict {
		p := d.conflict
		d.conflict = nil
		d.route = d.syncState.returnRoute
		d.syncState.tab = syncQueueTab
		if p != nil {
			d.syncState.restoreRecord = p.id
			if p.review {
				d.refresh()
			}
		}
		return
	}
	if len(d.origins) > 0 {
		last := len(d.origins) - 1
		route := d.origins[last]
		d.origins = d.origins[:last]
		d.route = route
		d.enterWorkPage(false)
		return
	}
	if d.route.Page == pageProjects && d.route.ProjectID != "" {
		d.route = desktopRoute{Page: pageProjects}
		d.project.selectProject("")
	}
}

func (d *desktop) projectSlug(id string) string {
	for _, p := range d.project.projects {
		if p.ID == id {
			return p.Slug
		}
	}
	for _, b := range d.data.Bindings {
		if b.ProjectID == id {
			return b.Project
		}
	}
	return "Project"
}

func (d *desktop) routeLabel(route desktopRoute) string {
	switch route.Page {
	case pageOverview:
		return "Home"
	case pageProjects:
		if route.ProjectID == "" {
			return "Projects"
		}
		return d.projectSlug(route.ProjectID) + " · " + projectTabs[min(route.Section, len(projectTabs)-1)]
	case pageArtifacts:
		return "Artifacts · " + artifactSections[min(route.Section, len(artifactSections)-1)]
	case pagePlugins:
		if d.route.Page == pagePlugins && route.RecordID != "" {
			return route.RecordID // from one plugin to another
		}
		return "Plugins"
	case pageDevice:
		return "This device · " + deviceSections[min(route.Section, len(deviceSections)-1)]
	case pageSync:
		return "Sync"
	}
	return "Back"
}

func (d *desktop) backLabel() string {
	if d.route.Page == pageConflict {
		switch queueFilter(d.syncState.filter) {
		case queueConflicts:
			return "Queue · Conflicts"
		case queueBlocked:
			return "Queue · Blocked"
		case queuePending:
			return "Queue · Waiting"
		default:
			return "Queue"
		}
	}
	if len(d.origins) > 0 {
		return d.routeLabel(d.origins[len(d.origins)-1])
	}
	if d.route.Page == pageProjects && d.route.ProjectID != "" {
		return "Projects"
	}
	return ""
}

func (d *desktop) breadcrumbs() []string {
	r := d.route
	switch r.Page {
	case pageOverview:
		return []string{"Home"}
	case pageProjects:
		crumbs := []string{"Projects"}
		if r.ProjectID != "" {
			crumbs = append(crumbs, d.projectSlug(r.ProjectID), projectTabs[min(r.Section, len(projectTabs)-1)])
		}
		return crumbs
	case pageArtifacts:
		return []string{"Artifacts", artifactSections[min(r.Section, len(artifactSections)-1)]}
	case pagePlugins:
		if d.plugins.mode == pluginSource && d.plugins.updating == "" || d.plugins.mode == pluginPlan && d.plugins.plan.Before == nil {
			return []string{"Plugins", "Add plugin"}
		}
		if d.plugins.name != "" {
			return []string{"Plugins", d.plugins.name}
		}
		return []string{"Plugins"}
	case pageDevice:
		return []string{"This device", deviceSections[min(r.Section, len(deviceSections)-1)]}
	case pageConflict:
		return []string{"Sync", "Queue", "Resolve conflict"}
	case pageSync:
		return []string{"Sync", []string{"Repository", "Queue", "Backup"}[d.syncState.tab]}
	}
	return nil
}

type navItem struct {
	page, title string
	icon        *ui.SVG
}

var navItems = []navItem{
	{pageOverview, "Home", icHome},
	{pageProjects, "Projects", icFolder},
	{pageArtifacts, "Artifacts", icPackage},
	{pagePlugins, "Plugins", icPuzzle},
	{pageDevice, "This device", icLaptop},
	{pageSync, "Sync", icSync},
}

// navBadge is the open attention count of a destination, with its tone:
// conflict colour only for conflicts and blocked records.
func (d *desktop) navBadge(page string, counts map[string]int) (int, tone) {
	n := counts[page]
	if page == pageSync {
		if d.attentionCount() > 0 {
			return n, toneConflict
		}
		// Waiting records are information, never a warning.
		return n, toneNeutral
	}
	return n, toneAttention
}

func (d *desktop) sidebar() {
	selected := primaryPage(d.route.Page)
	previous := selected
	counts := d.attentionByPage()
	ui.Sidebar(bindValue(&selected), func() {
		ui.SidebarSection("", nil, func() {
			for _, item := range navItems {
				entry := ui.SidebarItem(item.page, item.icon, item.title).Disabled(d.data.ReadAt.IsZero())
				if previous == item.page {
					entry.Style(s.BorderWidth(0, 0, 0, 3), s.BorderColor(tk.Accent))
				}
				if n, t := d.navBadge(item.page, counts); n > 0 {
					strongC, soft := t.colors()
					label := fmt.Sprintf("%s: %s", item.title, plural(n, "item needs attention", "items need attention"))
					entry.Children(func() {
						ui.Badge(fmt.Sprint(n)).Style(s.Background(soft), s.TextColor(strongC)).Label(label).Tooltip(label)
					})
				}
				entry.OnClick(act(func() {
					d.navigateRoot(item.page)
				}))
			}
		})
	}).Style(s.Grow(1), s.Width(s.Fill), s.Padding(0, sp2))
}
