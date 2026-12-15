package main

import (
	"context"

	"github.com/egoist/mygo/ui"
)

func init() {
	desktopPages[pageProjects] = (*desktop).projectsView
}

func (d *desktop) wireProjectPage() {
	p := &d.project
	p.host = d
	if p.run == nil {
		p.core, p.ctx = d.core, d.ctx
		p.run = func(work func() func()) {
			runDesktopOn(d, d.sig().project, func(context.Context) (func(), error) {
				return work(), nil
			}, func(finish func(), _ error) {
				finish()
			})
		}
	}
	p.device = d.data.Device.Name
	// Choices inside the Project replace the route's state; they push
	// nothing, so Back still returns to the calling destination.
	p.onSelect = func(id string) {
		if d.route.Page == pageProjects {
			d.route = desktopRoute{Page: pageProjects, ProjectID: id}
		}
	}
	p.onTab = func(tab int) {
		d.route.Section, d.route.RecordID, d.route.Filter = tab, "", ""
		d.enterWorkPage(false)
	}
	p.onCheckout = func(path string) { d.route.Checkout = path }
	p.tabView = d.projectTab
}

func (d *desktop) syncProjectPage() {
	d.wireProjectPage()
	p := &d.project
	if !p.busy && !p.editor.open && !p.observedAt.Equal(d.data.ReadAt) {
		p.observedAt = d.data.ReadAt
		p.refresh()
	}
	d.applyProjectRoute()
}

func (d *desktop) projectsView() {
	d.syncProjectPage()
	d.project.view()
}

func (d *desktop) projectsViewScoped(c *ui.Context, size ui.Reader[ui.Size]) {
	d.syncProjectPage()
	d.project.viewScoped(c, size)
}

// applyProjectRoute selects the route's Project, Checkout and tab once the
// Project list has them, so Back and cross-links restore the exact scope.
func (d *desktop) applyProjectRoute() {
	p, r := &d.project, d.route
	if r.ProjectID == "" || p.busy || p.catalogErr != nil {
		return
	}
	if r.ProjectID != p.target.ProjectID {
		for _, project := range p.projects {
			if project.ID == r.ProjectID {
				p.selectProjectAt(r.ProjectID, r.Checkout)
				break
			}
		}
		if r.ProjectID != p.target.ProjectID {
			return
		}
		d.route = r
	}
	if r.Checkout != "" && r.Checkout != p.checkoutPath() {
		if project := p.currentProject(); project != nil {
			for _, b := range project.Checkouts {
				if b.Path == r.Checkout {
					p.target.CheckoutID = b.ID
					p.readSelection()
					break
				}
			}
		}
	}
	if r.Section != p.tab {
		p.applyTab(r.Section)
		d.enterWorkPage(false)
	}
}

// projectTab renders the tabs whose views the desktop shares with other
// destinations, scoped to this Project.
func (d *desktop) projectTab(tab int) {
	id := d.project.target.ProjectID
	switch tab {
	case projectResources:
		d.fleetTab()
	case projectCredentials:
		d.secretsTab()
	case projectSkills:
		if d.skills.project != id {
			d.setSkillProject(id)
		}
		d.skillsPage()
	case projectRuns:
		d.projectRunsTab(id)
	}
}

// projectRunsTab is the Library and Runs filtered to this Project, with the
// capture handoffs in the selected Checkout.
func (d *desktop) projectRunsTab(id string) {
	if d.artifacts.project != id || d.runs.project != id {
		d.enterLibrary(id, d.route.Filter, d.route.RecordID, false)
		d.enterRuns(id, "", false)
	}
	a, r := &d.artifacts, &d.runs
	empty := a.loaded && r.loaded && a.err == nil && r.err == nil && len(a.items) == 0 && len(r.runs) == 0
	if empty {
		d.runHandoffIn(id, d.project.checkoutPath(), "Nothing captured yet",
			"Runs and artifacts appear here after a command or an agent captures them. The desktop never runs a Project's commands.")
		return
	}
	sectionLabel("RUNS", nil)
	d.runsView(true)
	sectionLabel("ARTIFACTS", nil)
	d.libraryView(true)
	d.runHandoffIn(id, d.project.checkoutPath(), "Capture more", "Run these in a terminal, in the selected Checkout.")
}
