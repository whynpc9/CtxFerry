package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// fleetView is the Resources page: each Resource's shared service URI and
// the endpoint this device uses. CtxFerry never probes a service; whether it
// is reachable is the network's concern (ADR 0003).
type fleetView struct {
	project, resource string
	data              app.DesktopFleet
	ready, wait       bool
	issue, saveIssue  string
	selected          int
	rows              ui.ListState
	override          string
	editing           string // resource the override input belongs to
	saved             string
	scroll            ui.ScrollState
}

func (d *desktop) fleetTarget() (string, string) {
	project := d.validProject(valueOr(d.route.ProjectID, d.fleet.project))
	resource := d.route.RecordID
	if resource == "" && project == d.fleet.project {
		resource = d.fleet.resource
	}
	return project, resource
}

func (d *desktop) loadFleet(project, resource string) {
	f := &d.fleet
	if project == "" || f.wait || d.window == nil {
		return
	}
	if project != f.project {
		*f = fleetView{project: project}
	}
	f.wait, f.ready, f.issue = true, true, ""
	desktopWork(d, func(ctx context.Context) (app.DesktopFleet, error) {
		return d.core.DesktopFleetView(ctx, project, resource)
	}, func(data app.DesktopFleet, err error) {
		if err == nil && data.Selected == nil && resource != "" {
			if d.onProjectTab(projectResources) && d.route.RecordID == resource && d.validProject(valueOr(d.route.ProjectID, f.project)) == project {
				d.route.RecordID = ""
			}
			if len(data.Resources) > 0 {
				f.wait = false
				d.loadFleet(project, "")
				return
			}
		}
		f.data, f.wait, f.issue = data, false, failureCode(err)
		f.resource = ""
		if data.Selected != nil {
			f.resource = data.Selected.Resource.ID
			for i, r := range data.Resources {
				if r.ID == f.resource {
					f.selected = i
				}
			}
		}
		if f.editing != f.resource {
			f.editing, f.override, f.saveIssue = f.resource, "", ""
			if data.Selected != nil {
				f.override = data.Selected.Override
			}
		}
	})
}

// fleetTab is Project · Resources: each Resource's shared service URI and
// the endpoint this device uses, with its origin.
func (d *desktop) fleetTab(c *ui.Context) {
	if !d.managementReady(c) {
		return
	}
	f := &d.fleet
	project, resource := d.fleetTarget()
	if !f.ready || project != f.project || (resource != "" && resource != f.resource && f.issue == "") {
		d.loadFleet(project, resource)
	}
	resources := make([]desktopOption, 0, len(f.data.Resources))
	for _, r := range f.data.Resources {
		resources = append(resources, desktopOption{r.ID, r.Identity})
	}
	card(c).Children(func() {
		ui.Row(c).FillWidth().Gap(sp3).Wrap().Children(func() {
			optionPicker(c, "Resource", f.resource, resources, f.wait, func(id string) {
				d.selectResource(id)
			})
			ui.Column(c).Grow(1).Gap(6).Children(func() {
				ui.Text(c, "This device").TextColor(tk.Muted)
				label := f.data.Device.Name
				if f.data.Kind != "" {
					label += " · " + f.data.Kind
				}
				ui.Text(c, valueOr(label, "—")).Bold()
			})
		})
	})
	if s := f.data.Selected; s != nil {
		scopeBar(c, []scopeItem{{label: "Resource", value: s.Resource.Identity, id: s.Resource.ID, icon: icServer}}, nil)
	}
	showManagementError(c, f.issue)
	if f.wait {
		muted(c, "Reading the Project's Resources…")
	}
	if f.saved != "" {
		banner(c, toneOk, "Endpoint override saved", f.saved, nil)
	}
	if f.issue != "" || f.wait {
		return
	}
	if len(f.data.Resources) == 0 {
		d.resourceHandoff(c, "No Resources yet")
		return
	}
	managementColumns(c, func() { d.fleetTable(c) }, func() { d.fleetInspector(c) })
	d.resourceHandoff(c, "Add a Resource")
}

func (d *desktop) resourceHandoff(c *ui.Context, title string) {
	d.handoffCard(c, handoff2{
		title:    title,
		why:      "Register a service with one credential-free URI; secrets stay in credential bindings. The app never probes a service.",
		cwd:      d.project.checkoutPath(),
		commands: []string{cdCommand(d.project.checkoutPath(), desktopCommand(d.core.DataDir, "resource", "add", "<name>", "--endpoint", "<scheme>://<host>:<port>/<path>", "--purpose", "<what it is for>"))},
		after:    "After adding it, Refresh reads the new Resource.",
	})
}

func (d *desktop) selectResource(id string) {
	f := &d.fleet
	f.saved = ""
	d.route.RecordID = id
	d.loadFleet(f.project, id)
}

func (d *desktop) fleetTable(c *ui.Context) {
	f := &d.fleet
	card(c).Padding(0).Clip().Children(func() {
		ui.Row(c).Padding(sp4, sp4, 0, sp4).Children(func() {
			cardHeader(c, icServer, "Resources", "The endpoint column is what exec uses on this device.", nil)
		})
		const rowHeight = 36
		f.rows.RowHeight = rowHeight
		f.rows.Selected = &f.selected
		f.rows.Key = func(i int) any { return f.data.Resources[i].ID }
		f.rows.Label = func(i int) string { return f.data.Resources[i].Identity }
		ui.Table(c, &f.rows, []ui.TableColumn{
			{Title: "Name", Width: 170}, {Title: "Endpoint here"}, {Title: "Source", Width: 130},
		}, len(f.data.Resources), func(i, col int) {
			r := f.data.Resources[i]
			switch col {
			case 0:
				name := r.Identity
				if r.Parent != "" {
					name = r.Parent + " / " + name
				}
				ui.Text(c, name).NoWrap().Ellipsis("…")
			case 1:
				mono(c, valueOr(r.Endpoint.URI, "No endpoint")).NoWrap().Ellipsis("…")
			case 2:
				statusLabel(c, endpointSource(r.Endpoint))
			}
		}).FillWidth().Height(float32(min(len(f.data.Resources), 10))*rowHeight + 40)
	})
	if i := f.selected; i >= 0 && i < len(f.data.Resources) && f.data.Resources[i].ID != f.resource && !f.wait {
		d.selectResource(f.data.Resources[i].ID)
	}
	s := f.data.Selected
	if s == nil {
		return
	}
	card(c).Children(func() {
		cardHeader(c, icServer, s.Resource.Identity, valueOr(s.Resource.Purpose, "No purpose recorded"), nil)
		rows := []kvRow{
			{k: "Shared endpoint", v: valueOr(s.Resource.Endpoint, "None · inherits or set per device"), mono: true},
			{k: "Endpoint here", v: valueOr(s.Endpoint.URI, "Missing"), mono: true},
			{k: "Source", v: endpointSource(s.Endpoint)},
			{k: "Storage", v: s.Resource.Policy.Storage},
		}
		if s.Endpoint.Problem != "" {
			rows = append(rows, kvRow{k: "Problem", v: s.Endpoint.Problem})
		}
		if s.Parent != nil {
			rows = append(rows, kvRow{k: "Parent", v: s.Parent.Identity})
		}
		kvGrid(c, rows)
		if len(s.Attributes) > 0 {
			ui.Divider(c)
			section(c, "Attributes")
			for _, k := range slices.Sorted(maps.Keys(s.Attributes)) {
				labelValue(c, k, s.Attributes[k])
			}
		}
		ui.Divider(c)
		section(c, "Templates")
		muted(c, "Use these in env templates (ctxferry env set) or export them with exec --use. url is the whole URI; endpoint is host:port, or the socket or file path.")
		for _, field := range resourceTemplateFields {
			mono(c, "{{res."+s.Resource.Identity+"."+field+"}}")
		}
		for _, k := range slices.Sorted(maps.Keys(s.Attributes)) {
			mono(c, "{{res."+s.Resource.Identity+".attr."+k+"}}")
		}
	})
}

// resourceTemplateFields are the {{res.<name>.<field>}} fields besides
// attr.<key>; the Resource inspector and the env editor both list them.
var resourceTemplateFields = []string{"url", "scheme", "user", "host", "port", "path", "endpoint"}

func (d *desktop) fleetInspector(c *ui.Context) {
	f := &d.fleet
	s := f.data.Selected
	if s == nil {
		return
	}
	card(c).Children(func() {
		cardHeader(c, icLaptop, "Endpoint on this device", "Overrides never leave this device.", nil)
		muted(c, "Set a full service URI when this device reaches the service elsewhere, such as a forwarded port or an absolute SQLite path. Children that inherit the endpoint follow it.")
		ui.TextInput(c.Key("override-"+s.Resource.ID), &f.override).FillWidth().Label("Override URI").
			Placeholder(valueOr(s.Resource.Endpoint, "scheme://user@host:port/path")).Disabled(f.wait).OnChange(func() { f.saveIssue, f.saved = "", "" })
		showManagementError(c, f.saveIssue)
		ui.Row(c).Gap(sp2).Children(func() {
			legiblePrimary(ui.PrimaryButton(c, "Save override"), f.wait || strings.TrimSpace(f.override) == "" || f.override == s.Override).OnClick(func() {
				d.saveOverride(strings.TrimSpace(f.override), false)
			})
			ui.Button(c, "Clear").Disabled(f.wait || s.Override == "").OnClick(func() { d.saveOverride("", true) })
		})
		ui.Divider(c)
		d.commandBlock(c, desktopCommand(d.core.DataDir, "resource", "override", s.Resource.Identity, "<uri>"), false)
	})
}

func (d *desktop) saveOverride(endpoint string, clear bool) {
	f := &d.fleet
	project, resource := f.project, f.resource
	f.wait, f.saveIssue, f.saved = true, "", ""
	desktopWork(d, func(ctx context.Context) (app.ResourceDetail, error) {
		return d.core.SetDesktopResourceOverride(ctx, project, resource, endpoint, clear)
	}, func(detail app.ResourceDetail, err error) {
		f.wait, f.saveIssue = false, failureCode(err)
		if err == nil {
			f.saved = detail.Resource.Identity + " · " + valueOr(detail.Endpoint.URI, "no endpoint") + " · " + endpointSource(detail.Endpoint)
			f.editing = ""
		}
		d.loadFleet(project, resource)
	})
}

func endpointSource(e app.ResourceEndpoint) string {
	switch {
	case e.Status == "invalid":
		return "Invalid here"
	case e.Status != "resolved":
		return "Missing"
	case e.Source == "override":
		return "This device"
	case e.Source == "parent-override":
		return "Parent · this device"
	case e.Source == "parent":
		return "Parent"
	default:
		return "Shared"
	}
}
