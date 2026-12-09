package main

import (
	"strings"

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
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		data := projectRelated{loaded: true}
		data.context, data.err = p.core.ShowContext(p.ctx, project, cwd, "", "")
		return func() { p.related = data }
	})
}

// relatedView is Project · Context: the documents, and beside them the
// Markdown context inject prints for this Checkout, or the overlay editor.
func (p *projectPage) relatedView(c *ui.Context) {
	r := &p.related
	project := p.currentProject()
	if project == nil {
		return
	}
	if p.overlay.open && p.host != nil && p.host.compact {
		p.overlayEditorView(c, *project)
		return
	}
	columns(c, p.host != nil && p.host.compact, 1, 1.1, func() {
		switch {
		case r.err != nil:
			projectError(c, r.err)
		case !r.loaded:
			muted(c, "Reading Context…")
		default:
			if r.detailErr != nil {
				projectError(c, r.detailErr)
			}
			p.contextView(c)
		}
	}, func() {
		if p.overlay.open {
			p.overlayEditorView(c, *project)
		} else {
			p.overlayCard(c)
		}
	})
}

func projectRecord(c *ui.Context, name, description string) {
	card(c).Children(func() {
		strong(c, name)
		if description != "" {
			muted(c, description)
		}
	})
}

func projectEmpty(c *ui.Context, count int, message string) {
	if count == 0 {
		muted(c, message)
	}
}

func (p *projectPage) contextView(c *ui.Context) {
	r := &p.related
	if doc := r.document; doc != nil {
		card(c).Children(func() {
			cardHeader(c, icFile, valueOr(doc.Title, doc.Name), valueOr(deref(doc.Summary), app.ScopeName(doc.Scope)), func() {
				ui.Button(c, "Back to Context").OnClick(func() { r.document = nil })
			})
			kvGrid(c, []kvRow{
				{k: "Name", v: doc.Name, mono: true}, {k: "Scope", v: app.ScopeName(doc.Scope)}, {k: "Document ID", v: doc.ID, mono: true},
				{k: "Revision", v: doc.Revision, mono: true}, {k: "Updated", v: doc.UpdatedAt}, {k: "Storage", v: doc.Policy.Storage},
			})
			ui.Divider(c)
			switch {
			case doc.Body != nil:
				ui.Text(c, *doc.Body).FillWidth().Multiline(true).Selectable().LineHeight(1.5)
			default:
				banner(c, toneUnknown, "Body unavailable", "This read returned the document's metadata without its body; this is different from an empty document.", nil)
			}
		})
		return
	}
	card(c).Children(func() {
		cardHeader(c, icFile, "Context documents", "Reference lookup checks device, Project, tags, then global. Session overlays are injected global first and device last.", nil)
		projectEmpty(c, len(r.context.Documents), "No visible Context documents in this scope.")
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, doc := range r.context.Documents {
				doc := doc
				// Name, then scope, type and summary beneath it; storage in a
				// fixed column, so the half-width card keeps whole names and
				// every row's storage and action line up.
				ui.Row(c).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(3).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Baseline).MinWidth(0).Children(func() {
							strong(c, valueOr(doc.Title, doc.Name)).Shrink(0)
							cut(ui.Text(c, doc.Name).Font(fontMono).FontSize(fsMeta).TextColor(tk.Muted)).MinWidth(0)
						})
						ui.Row(c).Gap(sp1).AlignItems(ui.Center).Children(func() {
							tag(c, doc.Scope)
							if doc.Overlay {
								tag(c, "overlay")
							}
						})
						muted(c, valueOr(deref(doc.Summary), "No summary")).MaxLines(2) // wraps rather than losing meaning
					})
					ui.Row(c).Width(124).Shrink(0).Children(func() {
						if doc.Local {
							chipLocal(c)
						} else {
							chipShared(c)
						}
					})
					ui.Button(c, "Open").Label("Open Context " + doc.Name).Disabled(p.busy).OnClick(func() { p.openContext(doc.Name, doc.Scope) })
				})
			}
		})
		if r.context.Truncated {
			listFooter(c, "More documents are available under the same scope", func() {
				ui.Button(c, "Load more").Disabled(p.busy).OnClick(func() { p.readMoreContext(r.context.NextCursor) })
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
