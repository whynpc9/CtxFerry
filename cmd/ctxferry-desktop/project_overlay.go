package main

import (
	"strings"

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
func (p *projectPage) overlayList(c *ui.Context) {
	ui.Column(c).FillWidth().Dividers(1, tk.Border).Children(func() {
		for _, ref := range p.env.Overlay.Overlays {
			ui.Row(c).FillWidth().Gap(sp2).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
				mono(c, ref).Grow(1).MinWidth(0).NoWrap().Ellipsis("…")
				ui.Button(c, "Edit…").Label("Edit overlay document " + ref).Disabled(p.overlayBusy()).OnClick(func() { p.openOverlay(ref) })
			})
		}
	})
	ui.Button(c, "New overlay document…").Disabled(p.overlayBusy()).OnClick(func() {
		p.overlay = overlayEditor{open: true, isNew: true, scope: "project", scopeChoice: overlayScopeText("project")}
	})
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

func (p *projectPage) overlayEditorView(c *ui.Context, project app.DesktopProject) {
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
		stackedPreviewPanel(c, "Review: save overlay "+ref, subject, effects, func() {
			p.overlayActions(c, "Save overlay", false, p.saveOverlay)
		})
		return
	}
	card(c).Children(func() {
		title := "Edit overlay " + ref
		if e.isNew {
			title = "New overlay document"
		}
		cardHeader(c, icFile, title, "A private AGENTS.md fragment. Agents follow it like the repository's AGENTS.md.", nil)
		if e.isNew {
			ui.TextInput(c, &e.name).Label("Document name").Placeholder("house-rules").FillWidth().Disabled(p.busy)
			labels := []string{}
			for _, scope := range p.overlayScopes() {
				labels = append(labels, overlayScopeText(scope))
			}
			ui.Text(c, "Applies to").FontSize(fsMeta).TextColor(tk.Muted)
			if ui.Select(c, &e.scopeChoice, labels).FillWidth().Label("Overlay scope").Disabled(p.busy).Changed() {
				for _, scope := range p.overlayScopes() {
					if overlayScopeText(scope) == e.scopeChoice {
						e.scope = scope
					}
				}
			}
		}
		ui.TextArea(c, &e.body).Label("Overlay Markdown").Placeholder("- Run the tests before proposing a change.").FillWidth().Height(220).Disabled(p.busy)
		if local {
			muted(c, "Agents on this device see the full Markdown. Keep secrets in SecretBindings.")
		} else {
			muted(c, "Agents see the full Markdown. Shared overlays sync in plaintext. Keep secrets in SecretBindings.")
		}
		p.overlayActions(c, "Review change", strings.TrimSpace(e.name) == "" || strings.TrimSpace(e.body) == "" || (!e.isNew && e.body == e.original), func() {
			e.review, e.err = true, nil
		})
	})
}

func (p *projectPage) overlayActions(c *ui.Context, label string, disabled bool, action func()) {
	if p.overlay.err != nil {
		projectError(c, p.overlay.err)
	}
	ui.Row(c).FillWidth().Gap(sp2).Justify(ui.End).Children(func() {
		ui.Button(c, "Cancel").Disabled(p.busy).OnClick(func() { p.overlay = overlayEditor{} })
		ui.PrimaryButton(c, label).Disabled(disabled || p.busy).OnClick(action)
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
