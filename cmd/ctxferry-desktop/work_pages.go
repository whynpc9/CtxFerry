package main

import (
	"context"
	"slices"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type workProjects struct {
	items           []app.Project
	loading, loaded bool
	err             error
}

func desktopJob[T any](d *desktop, read func(context.Context) (T, error), done func(T, error)) {
	desktopJobOn(d, d.sig().other, read, done)
}

func desktopJobOn[T any](d *desktop, sig *ui.Signal[uint64], read func(context.Context) (T, error), done func(T, error)) {
	if !d.background() {
		value, err := read(context.Background())
		done(value, err)
		notifySignal(sig)
		return
	}
	workspace, device := d.data.Workspace.ID, d.data.Device.ID
	runDesktopOn(d, sig, read, func(value T, err error) {
		if d.data.Workspace.ID == workspace && d.data.Device.ID == device {
			done(value, err)
		}
	})
}

// routeNeedsWorkProjects reports whether the current route renders the
// work-pages project picker (d.projectPicker). Home and non-picker views
// ignore project-picker-only loads.
func (d *desktop) routeNeedsWorkProjects() bool {
	r := d.route
	switch r.Page {
	case pageArtifacts:
		return r.Section != artifactsStore
	case pageProjects:
		return r.ProjectID != "" && r.Section == projectSkills
	case pageDevice:
		return r.Section == deviceSkills
	}
	return false
}

// enterWorkPageAfterRefresh reloads route-scoped work data after refresh()
// has already started loadEvidence(), avoiding a duplicate evidence read on
// Artifacts · Store and This device.
func (d *desktop) enterWorkPageAfterRefresh() {
	d.enterWorkPageWith(true, false)
}

// enterWorkPage loads what the current route shows. refresh rereads it
// after Refresh; otherwise a read that already happened is kept.
func (d *desktop) enterWorkPage(refresh bool) {
	d.enterWorkPageWith(refresh, refresh)
}

func (d *desktop) enterWorkPageWith(refresh, refreshEvidence bool) {
	if d.data.ReadAt.IsZero() {
		return
	}
	if d.routeNeedsWorkProjects() {
		d.loadWorkProjects(refresh)
	}
	r := d.route
	switch r.Page {
	case pageProjects:
		if r.ProjectID == "" {
			return
		}
		switch r.Section {
		case projectSkills:
			d.enterSkills(r.ProjectID, refresh)
		case projectRuns:
			d.enterLibrary(r.ProjectID, r.Filter, r.RecordID, refresh)
			d.enterRuns(r.ProjectID, "", refresh)
		case projectCredentials, projectResources:
			if refresh {
				d.refreshManagement()
			}
		}
	case pageArtifacts:
		switch r.Section {
		case artifactsLibrary:
			d.enterLibrary(r.ProjectID, r.Filter, r.RecordID, refresh)
		case artifactsRuns:
			d.enterRuns(r.ProjectID, r.RecordID, refresh)
		case artifactsUploads:
			d.enterUploads(r.ProjectID, refresh)
		case artifactsStore:
			d.enterStore(refreshEvidence)
		case artifactsRetention:
			d.enterRetention(r.ProjectID)
		}
	case pagePlugins:
		d.enterPlugins(refresh)
	case pageDevice:
		d.enterDeviceWith(r.Section, refresh, refreshEvidence)
	}
}

func (d *desktop) enterSkills(project string, refresh bool) {
	if project != d.skills.project || !d.skills.loaded && !d.skills.loading {
		d.setSkillProject(project)
	} else if refresh && !d.skills.loading && !d.skills.busy {
		d.loadSkills()
	}
}

func (d *desktop) loadWorkProjects(refresh bool) {
	p := &d.workProjects
	if p.loading || p.loaded && !refresh {
		return
	}
	p.loading = true
	// Artifacts and Retention scopes need a subscription, so offer
	// subscribed Projects only.
	desktopJobOn(d, d.sig().workProjects, func(ctx context.Context) ([]app.Project, error) { return d.core.ReadProjects(ctx, false) }, func(projects []app.Project, err error) {
		p.items, p.err, p.loading, p.loaded = projects, err, false, true
	})
}

const allProjects = "All Projects"

func (d *desktop) projectPicker(id string, allowAll, disabled bool, changed func(string)) {
	c := ui.Current()
	type pickerKey struct {
		rev      uint64
		id       string
		allowAll bool
		disabled bool
	}
	ui.DynamicOn(func() pickerKey {
		return pickerKey{d.sig().workProjects.Get(), id, allowAll, disabled}
	}, func(_ pickerKey) {
		render(c, func() {
			if d.workProjects.err != nil {
				workMessage("The Project directory could not be read", d.workProjects.err)
				return
			}
			options := make([]string, 0, len(d.workProjects.items)+1)
			allLabel := allProjects
			if allowAll {
				options = append(options, allLabel)
			}
			label := "Select Project"
			if allowAll && id == "" {
				label = allLabel
			}
			for _, project := range d.workProjects.items {
				options = append(options, project.Slug)
				if project.ID == id {
					label = project.Slug
				}
			}
			if id != "" && label == "Select Project" {
				label = "Project unavailable"
			}
			workPicker("Project", &label, options, disabled || d.workProjects.loading, func() {
				index := slices.IndexFunc(d.workProjects.items, func(p app.Project) bool { return p.Slug == label })
				if index >= 0 {
					changed(d.workProjects.items[index].ID)
				} else if allowAll && label == allLabel {
					changed("")
				}
			})
		})
	})
}

func workPicker(label string, value *string, choices []string, disabled bool, onChange func()) {
	ui.Column().Style(s.Grow(1), s.MinWidth(120), s.Gap(4)).Children(func() {
		ui.Text(label).Style(s.TextColor(tk.Muted), s.FontSize(fsMeta))
		ui.Select(bindChoice(value, onChange), choices).Style(s.Width(s.Fill)).Label(label).Disabled(disabled || len(choices) == 0)
	})
}

func workMessage(label string, err error) {
	text := workErrorText(err)
	ui.Column().Style(s.Gap(4), s.Width(s.Fill), s.Padding(sp3, sp4), s.Radius(radiusCard), s.Background(tk.ConflictSoft)).Children(func() {
		ui.Text(label).Style(s.FontWeight(s.Bold), s.TextColor(tk.Conflict))
		ui.Text(text).Style(s.TextColor(tk.Conflict))
	})
}

// workErrorText is a failure as the desktop shows it: the classified
// message and code, never raw diagnostics.
func workErrorText(err error) string {
	e := app.Classify(err)
	message := e.Message
	switch e.Code {
	case "store-error":
		message = "The request could not complete. Check the local data root and retry."
	case "not-subscribed":
		message = "This Project is not subscribed on the current device."
	case "skill-plan-changed":
		message = "The plan changed. Rescan and review the new diff."
	case "skill-candidate-changed":
		message = "The candidate pin changed. Refresh and select it again."
	case "skill-no-previous-version":
		message = "This target has no previous version available for rollback."
	case "artifact-hash-mismatch":
		message = "The content does not match its registered size or SHA-256."
	case "artifact-store-missing":
		message = "No artifact store is configured. Set one with ctxferry artifact store set."
	case "output-exists":
		message = "The destination already exists. Choose another folder."
	}
	return message + " · " + e.Code
}

var workWarning = tk.Conflict
var workWarningBG = tk.ConflictSoft

func workInspector(build func()) {
	card().Style(s.Width(s.Percent(35)), s.MinWidth(240)).Children(build)
}

func workDetail(label, value string) {
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		ui.Text(label).Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
		ui.Text(value).Style(s.Width(s.Fill), s.TextColor(tk.Text), s.LineHeight(1.4)).Selectable()
	})
}
