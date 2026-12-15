package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type projectRelated struct {
	loaded    bool
	err       error
	context   app.ContextResult
	document  *app.ContextDoc
	detailErr error
}

// loadRelated reads the Context documents visible to the selected Checkout.
func (p *projectPage) loadRelated() {
	if p.busy || p.related.loaded {
		return
	}
	target, cwd := p.target, p.selectedCheckoutDir()
	p.work(func() func() {
		data := projectRelated{loaded: true}
		data.context, data.err = p.core.ShowContext(p.ctx, target.ProjectID, cwd, "", "")
		return func() {
			if p.target != target {
				return
			}
			p.related = data
		}
	})
}

func (p *projectPage) relatedViewScoped(c *ui.Context, _ app.DesktopProject) {
	ui.DynamicOn(func() uint64 { return p.readProject() }, func(uint64) {
		render(c, p.relatedView)
	})
}

// relatedView is Project · Context: the documents, and beside them the
// Markdown context inject prints for this Checkout, or the overlay editor.
func (p *projectPage) relatedView() {
	r := &p.related
	project := p.currentProject()
	if project == nil {
		return
	}
	if p.overlay.open && p.host != nil && p.host.compact {
		p.overlayEditorView(*project)
		return
	}
	columns(p.host != nil && p.host.compact, 1, 1.1, func() {
		switch {
		case r.err != nil:
			projectError(r.err)
		case !r.loaded:
			muted("Reading Context…")
		default:
			if r.detailErr != nil {
				projectError(r.detailErr)
			}
			p.contextView()
		}
	}, func() {
		if p.overlay.open {
			p.overlayEditorView(*project)
		} else {
			p.overlayCard()
		}
	})
}

func projectRecord(name, description string) {
	card().Children(func() {
		strong(name)
		if description != "" {
			muted(description)
		}
	})
}

func projectEmpty(count int, message string) {
	if count == 0 {
		muted(message)
	}
}

func (p *projectPage) contextView() {
	r := &p.related
	if doc := r.document; doc != nil {
		card().Children(func() {
			cardHeader(icFile, valueOr(doc.Title, doc.Name), valueOr(deref(doc.Summary), app.ScopeName(doc.Scope)), func() {
				ui.Button("Back to Context").OnClick(act(func() { r.document = nil }))
			})
			kvGrid([]kvRow{
				{k: "Name", v: doc.Name, mono: true}, {k: "Scope", v: app.ScopeName(doc.Scope)}, {k: "Document ID", v: doc.ID, mono: true},
				{k: "Revision", v: doc.Revision, mono: true}, {k: "Updated", v: doc.UpdatedAt}, {k: "Storage", v: doc.Policy.Storage},
			})
			ui.Divider()
			switch {
			case doc.Body != nil:
				ui.Text(*doc.Body).Style(style.Width(style.Fill), style.LineHeight(1.5)).Multiline(true).Selectable()
			default:
				banner(toneUnknown, "Body unavailable", "This read returned the document's metadata without its body; this is different from an empty document.", nil)
			}
		})
		return
	}
	card().Children(func() {
		cardHeader(icFile, "Context documents", "Reference lookup checks device, Project, tags, then global. Session overlays are injected global first and device last.", nil)
		projectEmpty(len(r.context.Documents), "No visible Context documents in this scope.")
		if len(r.context.Documents) > 0 {
			docs := r.context.Documents
			ui.List(docs, func(doc app.ContextEntry) string { return doc.Scope + "/" + doc.Name }, func(doc app.ContextEntry, row ui.ListRow) {
				// Name, then scope, type and summary beneath it; storage in a
				// fixed column, so the half-width card keeps whole names and
				// every row's storage and action line up.
				ui.Row().Style(
					style.Width(style.Fill), style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center),
					style.BorderColor(tk.Border),
					style.When(func() bool { return row.Index() > 0 }, style.BorderWidth(1, 0, 0, 0)),
				).Children(func() {
					ui.Column().Style(style.Grow(1), style.Basis(0), style.MinWidth(0), style.Gap(3)).Children(func() {
						ui.Row().Style(style.Gap(sp2), style.Align(style.Baseline), style.MinWidth(0)).Children(func() {
							strong(valueOr(doc.Title, doc.Name)).Style(style.NoShrink(true))
							cut(ui.Text(doc.Name).Style(style.Font(fontMono), style.FontSize(fsMeta), style.TextColor(tk.Muted))).Style(style.MinWidth(0))
						})
						ui.Row().Style(style.Gap(sp1), style.Align(style.Center)).Children(func() {
							tag(doc.Scope)
							if doc.Overlay {
								tag("overlay")
							}
						})
						muted(valueOr(deref(doc.Summary), "No summary")).Style(style.MaxLines(2)) // wraps rather than losing meaning
					})
					ui.Row().Style(style.Width(124), style.NoShrink(true)).Children(func() {
						if doc.Local {
							chipLocal()
						} else {
							chipShared()
						}
					})
					ui.Button("Open").Label("Open Context " + doc.Name).Disabled(p.busyBinding()).OnClick(act(func() { p.openContext(doc.Name, doc.Scope) }))
				})
			}).RowStyle(style.Radius(0)).EstimatedRowHeight(78).MadeWhileShown(func(app.ContextEntry) bool { return true }).
				RowLabel(func(doc app.ContextEntry) string { return valueOr(doc.Title, doc.Name) }).
				Label("Context documents").
				Style(style.Width(style.Fill))
		}
		if r.context.Truncated {
			listFooter("More documents are available under the same scope", func() {
				ui.Button("Load more").Disabled(p.busyBinding()).OnClick(act(func() { p.readMoreContext(r.context.NextCursor) }))
			})
		}
	})
}

func (p *projectPage) selectedCheckoutDir() string {
	if path := p.checkoutPath(); path != "" && p.env.CheckoutProblem == "" {
		return path
	}
	return p.core.DataDir
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// resourceSummary is a Resource's purpose and shared endpoint on one line.
func resourceSummary(r app.Resource) string {
	parts := []string{}
	if r.Purpose != "" {
		parts = append(parts, r.Purpose)
	}
	if r.Endpoint != "" {
		parts = append(parts, r.Endpoint)
	}
	return valueOr(strings.Join(parts, " · "), "No purpose recorded")
}

func (p *projectPage) openContext(name, scope string) {
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		result, err := p.core.GetContext(p.ctx, project, cwd, name, scope)
		return func() { p.related.document, p.related.detailErr = result.Document, err }
	})
}

func (p *projectPage) readMoreContext(cursor string) {
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		result, err := p.core.ShowContext(p.ctx, project, cwd, "", cursor)
		return func() {
			p.related.detailErr = err
			if err == nil {
				r := &p.related.context
				r.Documents = append(r.Documents, result.Documents...)
				r.Truncated, r.NextCursor = result.Truncated, result.NextCursor
			}
		}
	})
}
