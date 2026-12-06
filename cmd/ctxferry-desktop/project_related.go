package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type projectRelated struct {
	loadedTab int
	loaded    bool
	err       error
	context   app.ContextResult
	resources []app.Resource
	skills    []string
	artifacts []app.ArtifactManifest
	document  *app.ContextDoc
	detailErr error
}

func (p *projectPage) loadRelated() {
	tab := p.tab
	if tab == projectConfig || tab == projectOverview || p.busy || (p.related.loaded && p.related.loadedTab == tab) {
		return
	}
	p.related = projectRelated{}
	project, cwd := p.target.ProjectID, p.selectedCheckoutDir()
	p.work(func() func() {
		data := projectRelated{loaded: true, loadedTab: tab}
		switch tab {
		case projectContext:
			data.context, data.err = p.core.ShowContext(p.ctx, project, cwd, "", "", false)
		case projectResources:
			result, err := p.core.ListResources(p.ctx, project, cwd, "")
			data.resources, data.err = result.Resources, err
		case projectSkills:
			result, err := p.core.ReadProjectSkills(p.ctx, project)
			data.skills, data.err = result.Skills, err
		case projectArtifacts:
			result, err := p.core.ListArtifacts(p.ctx, project, cwd, "")
			data.artifacts, data.err = result.Artifacts, err
		}
		return func() { p.related = data }
	})
}

func (p *projectPage) relatedView(c *ui.Context) {
	r := &p.related
	if r.err != nil {
		projectError(c, r.err)
		return
	}
	if r.detailErr != nil {
		projectError(c, r.detailErr)
	}
	if !r.loaded {
		muted(c, "Reading Project records…")
		return
	}
	switch p.tab {
	case projectContext:
		p.contextView(c)
	case projectResources:
		section(c, "Project Resources")
		projectEmpty(c, len(r.resources), "This Project has no Resources yet.")
		for _, resource := range r.resources {
			resource := resource
			card(c).Children(func() {
				cardHeader(c, icServer, resource.Identity, resourceSummary(resource), nil)
				if p.host != nil {
					linkButton(c, "Open Resource "+resource.Identity, icArrowR).AlignSelf(ui.Start).OnClick(func() {
						p.host.navigate(desktopRoute{Page: pageFleet, ProjectID: p.target.ProjectID, RecordID: resource.ID})
					})
				}
			})
		}
	case projectSkills:
		section(c, "Project Skills")
		projectEmpty(c, len(r.skills), "This Project has no shared Skill selection.")
		for _, name := range r.skills {
			projectRecord(c, name, "Shared selection · open Skills to inspect the local target")
		}
	case projectArtifacts:
		section(c, "Project artifacts")
		projectEmpty(c, len(r.artifacts), "This Project has no registered run artifacts.")
		for _, artifact := range r.artifacts {
			state := artifact.Payload.Storage
			if artifact.Sync != nil {
				state = artifact.Sync.State
			}
			projectRecord(c, artifact.Payload.Name, fmt.Sprintf("%s · %d B · %s", artifact.Payload.Type, artifact.Payload.Size, state))
		}
	}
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
			case doc.Summary != nil:
				banner(c, toneUnknown, "Content is limited by disclosure", "Only the document summary is available under the current policy.", nil)
				ui.Text(c, *doc.Summary).FillWidth().Multiline(true).Selectable()
			default:
				banner(c, toneUnknown, "Content is unavailable", "The current disclosure rule provides metadata only; this is different from an empty document.", nil)
			}
		})
		return
	}
	card(c).Children(func() {
		cardHeader(c, icFile, "Context documents", "Documents are named within their scope; a project document overrides a tag or global one with the same name.", nil)
		projectEmpty(c, len(r.context.Documents), "No visible Context documents in this scope.")
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, doc := range r.context.Documents {
				doc := doc
				ui.Row(c).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, valueOr(doc.Title, doc.Name))
							tag(c, doc.Scope)
							if doc.Local {
								tag(c, "local")
							}
						})
						muted(c, valueOr(deref(doc.Summary), doc.Name))
					})
					ui.Button(c, "Open document").Label("Open Context " + doc.Name).Disabled(p.busy).OnClick(func() { p.openContext(doc.Name, doc.Scope) })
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
	if path := p.checkoutPath(); path != "" && p.config.CheckoutProblem == "" {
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

// resourceSummary is a Resource's purpose, endpoint and tags on one line.
func resourceSummary(r app.Resource) string {
	parts := []string{}
	if r.Purpose != "" {
		parts = append(parts, r.Purpose)
	}
	if len(r.Endpoints) > 0 {
		parts = append(parts, r.Endpoints[0])
	}
	if len(r.Tags) > 0 {
		parts = append(parts, strings.Join(r.Tags, ", "))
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
		result, err := p.core.ShowContext(p.ctx, project, cwd, "", cursor, false)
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
