package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// standaloneBinding is the picker value for no Resource. Parentheses are
// outside the Resource-name grammar, so no Resource can share it.
const standaloneBinding = "(standalone)"

// bindingDraft is a secret bind: an alias on a Resource (or standalone) and
// the --from reference of its provider entry. It never holds a value.
type bindingDraft struct {
	alias, from, resource, purpose string
	confirmEachRun                 bool
	issue                          string
	confirmed                      app.SecretBindInput
}

func newBindingDraft(catalog app.DesktopSecrets) *bindingDraft {
	draft := &bindingDraft{resource: standaloneBinding}
	if len(catalog.Providers) > 0 {
		p := catalog.Providers[0]
		draft.from = p.Provider + "://" + p.Name + "/"
	}
	return draft
}

func (d *desktop) bindingEditor(c *ui.Context) {
	s, draft := &d.secrets, d.secrets.draft
	resources := []desktopOption{{standaloneBinding, "Standalone credential"}}
	for _, r := range s.catalog.Resources {
		resources = append(resources, desktopOption{r.Identity, r.Identity})
	}
	var providers []string
	for _, p := range s.catalog.Providers {
		providers = append(providers, p.Provider+"://"+p.Name)
	}
	card(c).Children(func() {
		cardHeader(c, icLink, "Bind a credential", "Name the provider entry by reference. Secret values are never placed in drafts or commands.", nil)
		labeledInput(c, "Alias", &draft.alias, "password", s.wait)
		optionPicker(c, "Resource", draft.resource, resources, s.wait, func(id string) { draft.resource, draft.issue = id, "" })
		labeledInput(c, "Source", &draft.from, "infisical://team/app/dev#DB_PASSWORD", s.wait)
		muted(c, "Providers: "+strings.Join(providers, ", ")+". Infisical takes /<project>/<env>/<path>#<key> unless the provider sets defaults; Bitwarden takes /<item-uuid>.")
		labeledInput(c, "Purpose", &draft.purpose, "Application database login", s.wait)
		ui.Checkbox(c, &draft.confirmEachRun, "Confirm each run").Label("Require confirmation on each run")
		showManagementError(c, draft.issue)
		ui.Row(c).FillWidth().Gap(sp2).Children(func() {
			ui.Spacer(c)
			ui.Button(c, "Cancel").Disabled(s.wait).OnClick(func() { s.draft = nil })
			ui.PrimaryButton(c, "Review shared change…").Disabled(s.wait || !draft.valid()).OnClick(func() {
				draft.confirmed = draft.input()
				s.confirm = true
			})
		})
	})
	if s.confirm {
		in := draft.confirmed
		ref := in.Alias
		if in.Resource != "" {
			ref = in.Resource + ":" + in.Alias
		}
		message := fmt.Sprintf("%s → %s\n\nThis saves a shared reference. Once published, other devices of this Project use the same reference. Provider-held values are not copied.", ref, in.From)
		if ui.AlertDialog(c, &s.confirm, "Confirm shared credential binding", message, "Back to edit", "Save binding") == 1 {
			d.saveBinding(draft)
		}
	}
}

func labeledInput(c *ui.Context, name string, value *string, hint string, disabled bool) {
	ui.Column(c).FillWidth().Gap(3).Children(func() {
		ui.Text(c, name).FontSize(fsMeta).TextColor(tk.Muted)
		ui.TextInput(c, value).Label(name).Placeholder(hint).FillWidth().Disabled(disabled)
	})
}

func (draft bindingDraft) valid() bool {
	in := draft.input()
	return in.Alias != "" && strings.Contains(in.From, "://")
}

func (draft bindingDraft) input() app.SecretBindInput {
	in := app.SecretBindInput{Alias: strings.TrimSpace(draft.alias), From: strings.TrimSpace(draft.from),
		Purpose: strings.TrimSpace(draft.purpose), ConfirmEachRun: draft.confirmEachRun}
	if draft.resource != standaloneBinding {
		in.Resource = draft.resource
	}
	return in
}

func (d *desktop) saveBinding(draft *bindingDraft) {
	s := &d.secrets
	project, in := s.project, draft.confirmed
	s.wait, draft.issue = true, ""
	desktopWork(d, func(ctx context.Context) (app.SecretBindResult, error) {
		return d.core.BindSecret(ctx, project, d.core.DataDir, in)
	}, func(result app.SecretBindResult, err error) {
		s.wait, draft.issue = false, failureCode(err)
		if err != nil {
			return
		}
		s.draft, s.scroll.Y = nil, 0
		state := "Unchanged"
		switch {
		case result.Created:
			state = "Saved locally · new shared binding queued for publication"
		case result.Changed:
			state = "Saved locally · shared change queued for publication"
		}
		s.binding = result.Binding.ID
		s.status = nil
		s.setReceipt(fmt.Sprintf("%s. %s → %s", state, result.Binding.Ref(), sourceURI(result.Binding, s.catalog.Providers)))
		s.ready = false
		d.loadCredentials(project)
	})
}
