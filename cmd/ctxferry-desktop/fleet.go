package main

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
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
	override          string
	editing           string // resource the override input belongs to
	saved             string
	scroll            *ui.ScrollState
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
	if project == "" || f.wait || !d.background() {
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
func (d *desktop) fleetTab() {
	if !d.managementReady() {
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
	card().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp3), style.Wrap(true)).Children(func() {
			optionPicker("Resource", f.resource, resources, f.wait, func(id string) {
				d.selectResource(id)
			})
			ui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
				ui.Text("This device").Style(style.TextColor(tk.Muted))
				label := f.data.Device.Name
				if f.data.Kind != "" {
					label += " · " + f.data.Kind
				}
				ui.Text(valueOr(label, "—")).Style(style.FontWeight(style.Bold))
			})
		})
	})
	if s := f.data.Selected; s != nil {
		scopeBar([]scopeItem{{label: "Resource", value: s.Resource.Identity, id: s.Resource.ID, icon: icServer}}, nil)
	}
	showManagementError(f.issue)
	if f.wait {
		muted("Reading the Project's Resources…")
	}
	if f.saved != "" {
		banner(toneOk, "Endpoint override saved", f.saved, nil)
	}
	if f.issue != "" || f.wait {
		return
	}
	if len(f.data.Resources) == 0 {
		d.resourceHandoff("No Resources yet")
		return
	}
	managementColumns(func() { d.fleetTable() }, func() { d.fleetInspector() })
	d.resourceHandoff("Add a Resource")
}

func (d *desktop) resourceHandoff(title string) {
	d.handoffCard(handoff2{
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

func (d *desktop) fleetTable() {
	f := &d.fleet
	card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
		ui.Row().Style(style.Padding(sp4, sp4, 0, sp4)).Children(func() {
			cardHeader(icServer, "Resources", "The endpoint column is what exec uses on this device.", nil)
		})
		const rowHeight = 36
		resources := f.data.Resources
		key := func(r app.DesktopResource) string { return r.ID }
		ui.Table(resources, key, []ui.TableColumn{
			{Title: "Name", Width: 170}, {Title: "Endpoint here"}, {Title: "Source", Width: 130},
		}, func(r app.DesktopResource, col int) {
			switch col {
			case 0:
				name := r.Identity
				if r.Parent != "" {
					name = r.Parent + " / " + name
				}
				ui.Text(name).Style(style.NoWrap(true), style.Ellipsis("…"))
			case 1:
				mono(valueOr(r.Endpoint.URI, "No endpoint")).Style(style.NoWrap(true), style.Ellipsis("…"))
			case 2:
				statusLabel(endpointSource(r.Endpoint))
			}
		}).Select(bindIndex(&f.selected, resources, key, nil)).RowHeight(rowHeight).
			RowLabel(func(r app.DesktopResource) string { return r.Identity }).
			Style(style.Width(style.Fill), style.Height(float32(min(len(resources), 10))*rowHeight+40))
	})
	if i := f.selected; i >= 0 && i < len(f.data.Resources) && f.data.Resources[i].ID != f.resource && !f.wait {
		d.selectResource(f.data.Resources[i].ID)
	}
	s := f.data.Selected
	if s == nil {
		return
	}
	card().Children(func() {
		cardHeader(icServer, s.Resource.Identity, valueOr(s.Resource.Purpose, "No purpose recorded"), nil)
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
		kvGrid(rows)
		if len(s.Attributes) > 0 {
			ui.Divider()
			section("Attributes")
			for _, k := range slices.Sorted(maps.Keys(s.Attributes)) {
				labelValue(k, s.Attributes[k])
			}
		}
		ui.Divider()
		section("Templates")
		muted("Use these in env templates (ctxferry env set) or export them with exec --use. url is the whole URI; endpoint is host:port, or the socket or file path.")
		for _, field := range resourceTemplateFields {
			mono("{{res." + s.Resource.Identity + "." + field + "}}")
		}
		for _, k := range slices.Sorted(maps.Keys(s.Attributes)) {
			mono("{{res." + s.Resource.Identity + ".attr." + k + "}}")
		}
	})
}

// resourceTemplateFields are the {{res.<name>.<field>}} fields besides
// attr.<key>; the Resource inspector and the env editor both list them.
var resourceTemplateFields = []string{"url", "scheme", "user", "host", "port", "path", "endpoint"}

func (d *desktop) fleetInspector() {
	f := &d.fleet
	s := f.data.Selected
	if s == nil {
		return
	}
	card().Children(func() {
		cardHeader(icLaptop, "Endpoint on this device", "Overrides never leave this device.", nil)
		muted("Set a full service URI when this device reaches the service elsewhere, such as a forwarded port or an absolute SQLite path. Children that inherit the endpoint follow it.")
		textInput(&f.override, "fleet.f.override").
			Placeholder(valueOr(s.Resource.Endpoint, "scheme://user@host:port/path")).Key("override-" + s.Resource.ID).Style(style.Width(style.Fill)).Label("Override URI").
			Disabled(f.wait).OnChange(typing(func() bool {
			stale := f.saveIssue != "" || f.saved != ""
			f.saveIssue, f.saved = "", ""
			return stale
		}))
		showManagementError(f.saveIssue)
		ui.Row().Style(style.Gap(sp2)).Children(func() {
			legiblePrimary(ui.PrimaryButton("Save override"), typed(func() bool {
				return f.wait || strings.TrimSpace(f.override) == "" || f.override == s.Override
			})).OnClick(act(func() {
				d.saveOverride(strings.TrimSpace(f.override), false)
			}))
			ui.Button("Clear").Disabled(f.wait || s.Override == "").OnClick(act(func() { d.saveOverride("", true) }))
		})
		ui.Divider()
		d.commandBlock(desktopCommand(d.core.DataDir, "resource", "override", s.Resource.Identity, "<uri>"), false)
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
