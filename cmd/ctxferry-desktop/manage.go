package main

import (
	"context"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type desktopProjects struct {
	items   []app.Project
	loading bool
	ready   bool
	err     error
}

func desktopWork[T any](d *desktop, run func(context.Context) (T, error), done func(T, error)) {
	if d.window == nil {
		return
	}
	generation := d.managementGeneration
	runDesktop(d, run, func(result T, err error) {
		if d.managementGeneration == generation {
			done(result, err)
		}
	})
}

func (d *desktop) refreshManagement() {
	if d.projects.loading || d.window == nil {
		return
	}
	d.projects.loading = true
	desktopWork(d, func(ctx context.Context) ([]app.Project, error) { return d.core.ReadProjects(ctx, false) }, func(projects []app.Project, err error) {
		d.projects = desktopProjects{items: projects, ready: true, err: err}
		if err != nil {
			return
		}
		if d.onProjectTab(projectCredentials) && !d.secrets.wait {
			d.loadCredentials(d.validProject(valueOr(d.route.ProjectID, d.secrets.project)))
		} else if d.onProjectTab(projectResources) && !d.fleet.wait {
			project, resource := d.fleetTarget()
			d.loadFleet(project, resource)
		}
	})
}

func (d *desktop) validProject(id string) string {
	for _, project := range d.projects.items {
		if project.ID == id {
			return id
		}
	}
	if len(d.projects.items) > 0 {
		return d.projects.items[0].ID
	}
	return ""
}

func (d *desktop) managementReady() bool {
	if !d.projects.ready && !d.projects.loading {
		d.refreshManagement()
	}
	if !d.projects.ready {
		muted("Reading subscribed Projects…")
		return false
	}
	if d.projects.err != nil {
		banner(toneBlocked, "Projects could not be read", "Refresh the local view to retry.", nil)
		return false
	}
	if len(d.projects.items) == 0 {
		card().Children(func() {
			cardHeader(icFolder, "No subscribed Projects", "Subscribe to or bind a Project first.", nil)
			linkButton("Open Projects", icArrowR).Style(s.AlignSelf(s.Start)).OnClick(act(func() { d.navigateRoot(pageProjects) }))
		})
		return false
	}
	return true
}

type desktopOption struct{ id, label string }

func (d *desktop) projectOptions() []desktopOption {
	out := make([]desktopOption, 0, len(d.projects.items))
	for _, p := range d.projects.items {
		out = append(out, desktopOption{p.ID, p.Slug})
	}
	return out
}

// onProjectTab reports that the route shows one tab of one Project.
func (d *desktop) onProjectTab(tab int) bool {
	return d.route.Page == pageProjects && d.route.ProjectID != "" && d.route.Section == tab
}

func optionPicker(title, selected string, options []desktopOption, disabled bool, onChange func(string)) {
	labels := make([]string, len(options))
	counts := make(map[string]int, len(options))
	for _, o := range options {
		counts[o.label]++
	}
	current := "Select"
	for i, o := range options {
		labels[i] = o.label
		if counts[o.label] > 1 {
			labels[i] += " · " + o.id
		}
		if o.id == selected {
			current = labels[i]
		}
	}
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(4)).Children(func() {
		ui.Text(title).Style(s.TextColor(tk.Muted), s.FontSize(fsMeta))
		ui.Select(bindChoice(&current, func() {
			if i := slices.Index(labels, current); i >= 0 {
				onChange(options[i].id)
			}
		}), labels).Label(title).Style(s.Width(s.Fill)).Disabled(disabled || len(labels) == 0)
	})
}

func managementColumns(main, inspector func()) {
	if width < stackedColumns {
		main()
		inspector()
		return
	}
	ui.Row().Style(s.Width(s.Fill), s.Align(s.Start), s.Gap(sp4)).Children(func() {
		ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(sp3)).Children(main)
		ui.Column().Style(s.Width(340), s.Gap(sp3)).Children(inspector)
	})
}

func inspectorPanel(content func()) {
	card().Style(s.Width(s.Fill)).Children(content)
}

func labelValue(label, value string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		ui.Text(label).Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
		ui.Text(value).Style(s.Width(s.Fill), s.TextColor(tk.Text), s.LineHeight(1.4))
	})
}

func inspectorField(label, value string) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
		ui.Text(label).Style(s.Width(112), s.FontSize(fsMeta), s.TextColor(tk.Muted))
		ui.Text(value).Style(s.Grow(1), s.MinWidth(0), s.TextColor(tk.Text))
	})
}

func timeLabel(timestamp string) string {
	t, err := time.Parse(time.RFC3339Nano, timestamp)
	if err != nil {
		return "Not observed"
	}
	if t.Local().Format(time.DateOnly) == time.Now().Format(time.DateOnly) {
		return t.Local().Format("today 15:04:05")
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func managementError(code string) string {
	switch code {
	case "binding-missing":
		return "No credential binding is bound for this reference."
	case "binding-conflict":
		return "The Project has a sync conflict. Resolve it in Sync first."
	case "incompatible":
		return "The requirement, Resource or shared reference is incompatible."
	case "authentication-required":
		return "Sign in or unlock the provider on this device, then adopt its session."
	case "credential-storage-unavailable":
		return "Secure credential storage is unavailable on this device."
	case "secret-unavailable":
		return "The referenced entry could not be confirmed readable."
	case "provider-link-unavailable":
		return "The provider management URL could not be verified. Find the entry by its displayed locator."
	case "invalid-secret-binding", "usage":
		return "Review the alias, authentication method and entry locator."
	case "selection-changed":
		return "The selection changed. Refresh and confirm again."
	case "endpoint-missing":
		return "The Resource has no endpoint on this device. Set a shared endpoint or an override here."
	case "invalid-resource":
		return "Use one credential-free service URI, such as mysql://root@127.0.0.1:3306/app."
	case "provider-not-found":
		return "The source names a provider that is not configured. Add it with ctxferry provider add."
	case "invalid-secret-source":
		return "Review the source reference: <provider-type>://<provider-name>/… as shown below the field."
	case "resource-not-found":
		return "The Resource is unavailable. Refresh and choose it again."
	case "store-busy":
		return "The local database is busy. Retry after the current writer finishes."
	default:
		return "The operation did not complete. Refresh local records and retry."
	}
}

func showManagementError(code string) {
	if code != "" {
		banner(toneAttention, "Action needs attention", managementError(code)+" ["+code+"]", nil)
	}
}

func failureCode(err error) string {
	if err == nil {
		return ""
	}
	return app.Classify(err).Code
}

func environmentSystem(os, arch string) string {
	if os == "" {
		if arch == "" {
			return "Unknown"
		}
		return "Unknown OS · " + arch
	}
	switch os {
	case "darwin":
		os = "macOS"
	case "windows":
		os = "Windows"
	case "linux":
		os = "Linux"
	}
	return strings.Join([]string{os, arch}, " · ")
}

func nowLabel() string { return time.Now().UTC().Format(time.RFC3339Nano) }
