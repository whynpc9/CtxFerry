package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// overlayEditor writes one overlay document: a private AGENTS.md fragment
// that context inject prints whole at session start (ADR 0003).
type overlayEditor struct {
	open, review, isNew bool
	// local is a document kept local-only: the device scope, or one marked
	// local-only before that scope existed, which an edit keeps local-only.
	local bool
	// scope is project, global, device or tag:<name>.
	name, scope, scopeChoice string
	body, revision           string
	original                 string
	err                      error
}

// overlayRef is how context inject names a document: <scope>/<name>.
func overlayRef(scope, name string) string {
	return scope + "/" + name
}

func overlayScopeText(scope string) string {
	switch {
	case scope == "device":
		return "This device only (never synced)"
	case scope == "global":
		return "Every Project, and directories outside a bound Project"
	case strings.HasPrefix(scope, "tag:"):
		return "Every Project tagged " + strings.TrimPrefix(scope, "tag:")
	}
	return "This Project"
}

// overlayScopes are the scopes a new overlay document can use for the
// selected Project.
func (p *projectPage) overlayScopes() []string {
	scopes := []string{"project"}
	for _, tag := range p.env.Project.Tags {
		scopes = append(scopes, "tag:"+tag)
	}
	return append(scopes, "global", "device")
}

func (p *projectPage) overlayBusy() bool {
	return p.busy || p.editor.open || p.overlay.open || p.rule.open
}

// overlayList lists the overlay documents that apply with an edit action.
func (p *projectPage) overlayList() {
	ui.Column().Style(style.Width(style.Fill)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
		for _, ref := range p.env.Overlay.Overlays {
			ref := ref
			ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
				mono(ref).Style(style.Grow(1), style.MinWidth(0), style.NoWrap(true), style.Ellipsis("…"))
				ui.Button("Edit…").Label("Edit overlay document " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() { p.openOverlay(ref) }))
			})
		}
	})
	ui.Button("New overlay document…").Disabled(p.overlayBusyBinding()).OnClick(act(func() {
		p.overlay = overlayEditor{open: true, isNew: true, scope: "project", scopeChoice: overlayScopeText("project")}
	}))
}

func (p *projectPage) openOverlay(ref string) {
	scope, rest, _ := strings.Cut(ref, "/")
	name, _ := strings.CutSuffix(rest, " (local)")
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		result, err := p.core.GetContext(p.ctx, project, cwd, name, scope)
		return func() {
			p.overlay = overlayEditor{open: true, name: name, scope: scope, err: err}
			if doc := result.Document; err == nil && doc != nil {
				p.overlay.revision, p.overlay.local = doc.Revision, doc.Policy.Storage == "local-only"
				if doc.Body != nil {
					p.overlay.body, p.overlay.original = *doc.Body, *doc.Body
				}
			}
		}
	})
}

func (p *projectPage) overlayEditorView(project app.DesktopProject) {
	e := &p.overlay
	local := e.local || e.scope == "device"
	ref := overlayRef(e.scope, strings.TrimSpace(e.name))
	if e.review {
		effects := []effect{{toneAccent, ref, "New overlay document"}}
		if !e.isNew {
			effects[0].detail = "Body replaced · " + plural(lineCount(e.original), "line", "lines") + " → " + plural(lineCount(e.body), "line", "lines")
		}
		effects = append(effects, effect{toneNeutral, "Agents receive it", overlayScopeText(e.scope) + " · the whole body at every session start"})
		if local {
			effects = append(effects, effect{toneNeutral, "Local only", "Stays on this device and never syncs."})
		} else {
			effects = append(effects, effect{tonePending, "Other devices", "Receive it after the next confirmed sync. The body is published in plaintext to the sync repository."})
		}
		if !e.isNew {
			effects = append(effects, effect{toneNeutral, "Confirms against", "Revision " + shortID(e.revision) + "; a change since this read stops the write."})
		}
		subject := "Project " + project.Slug
		if e.scope == "device" {
			subject = "Applies to every Project on " + valueOr(p.deviceName(), "this device")
		}
		stackedPreviewPanel("Review: save overlay "+ref, subject, effects, func() {
			p.overlayActions("Save overlay", never, p.saveOverlay)
		})
		return
	}
	card().Children(func() {
		title := "Edit overlay " + ref
		if e.isNew {
			title = "New overlay document"
		}
		cardHeader(icFile, title, "A private AGENTS.md fragment. Agents follow it like the repository's AGENTS.md.", nil)
		if e.isNew {
			textInput(&e.name, "project_overlay.e.name").Placeholder("house-rules").Label("Document name").Style(style.Width(style.Fill)).Disabled(p.busyBinding())
			labels := []string{}
			for _, scope := range p.overlayScopes() {
				labels = append(labels, overlayScopeText(scope))
			}
			ui.Text("Applies to").Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))
			ui.Select(bindChoice(&e.scopeChoice, func() {
				for _, scope := range p.overlayScopes() {
					if overlayScopeText(scope) == e.scopeChoice {
						e.scope = scope
					}
				}
			}), labels).Style(style.Width(style.Fill)).Label("Overlay scope").Disabled(p.busyBinding())
		}
		textArea(&e.body, "project_overlay.e.body").Placeholder("- Run the tests before proposing a change.").Label("Overlay Markdown").Style(style.Width(style.Fill), style.Height(220)).Disabled(p.busyBinding())
		if local {
			muted("Agents on this device see the full Markdown. Keep secrets in SecretBindings.")
		} else {
			muted("Agents see the full Markdown. Shared overlays sync in plaintext. Keep secrets in SecretBindings.")
		}
		p.overlayActions("Review change", func() bool {
			return strings.TrimSpace(e.name) == "" || strings.TrimSpace(e.body) == "" || (!e.isNew && e.body == e.original)
		}, func() {
			e.review, e.err = true, nil
		})
	})
}

// overlayActions are the overlay editor's Cancel and its action, which
// disabled, following the fields as they are typed, holds back.
func (p *projectPage) overlayActions(label string, disabled func() bool, action func()) {
	if p.overlay.err != nil {
		projectError(p.overlay.err)
	}
	ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Justify(style.End)).Children(func() {
		ui.Button("Cancel").Disabled(p.busyBinding()).OnClick(act(func() { p.overlay = overlayEditor{} }))
		ui.PrimaryButton(label).Disabled(typed(func() bool {
			p.readProject()
			return disabled() || p.busy
		})).OnClick(act(action))
	})
}

func (p *projectPage) saveOverlay() {
	if p.host != nil && p.host.err != nil {
		return
	}
	e := p.overlay
	scope, err := app.ParseContextScope(e.scope)
	if err != nil {
		p.overlay.err, p.overlay.review = err, false
		return
	}
	overlay := true
	in := app.ContextInput{Name: strings.TrimSpace(e.name), Scope: scope, Overlay: &overlay, Body: e.body, IfRevision: e.revision, CreateOnly: e.isNew}
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		_, err := p.core.PutContext(p.ctx, project, cwd, in)
		return func() {
			if err != nil {
				p.overlay.err, p.overlay.review = err, false
				return
			}
			storage := "queued for publication"
			if e.local || e.scope == "device" {
				storage = "local only"
			}
			p.receipt = nil
			p.notice = "Saved overlay " + overlayRef(e.scope, in.Name) + " · " + storage
			p.readSelection()
		}
	})
}

func lineCount(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(s, "\n"), "\n") + 1
}

func (p *projectPage) deviceName() string {
	if p.host != nil {
		return p.host.data.Device.Name
	}
	return ""
}
