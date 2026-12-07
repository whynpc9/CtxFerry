package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/bitwarden"
	"github.com/whynpc9/CtxFerry/internal/provider/infisical"
)

func init() { desktopPages[pageSecrets] = (*desktop).secretsPage }

// secretsView lists one Project's SecretBindings and checks the selected one
// on this device. Values never reach the page.
type secretsView struct {
	project, binding    string
	catalog             app.DesktopSecrets
	status              *app.SecretStatus
	ready, wait         bool
	issue, receipt      string
	providerIssue       string
	authSeen, entrySeen string
	receiptBinding      string
	scroll              ui.ScrollState

	draft   *bindingDraft
	confirm bool
}

func (s *secretsView) setReceipt(message string) {
	s.receipt, s.receiptBinding = message, s.binding
}

func (s *secretsView) selected() *app.SecretBinding {
	i := slices.IndexFunc(s.catalog.Bindings, func(b app.SecretBinding) bool { return b.ID == s.binding })
	if i < 0 {
		return nil
	}
	return &s.catalog.Bindings[i]
}

func (d *desktop) loadCredentials(project string) {
	s := &d.secrets
	if project == "" || s.wait || d.window == nil {
		return
	}
	if s.project != project {
		*s = secretsView{project: project}
	}
	s.ready, s.wait, s.issue = true, true, ""
	desktopWork(d, func(ctx context.Context) (app.DesktopSecrets, error) {
		return d.core.DesktopSecrets(ctx, project)
	}, func(catalog app.DesktopSecrets, err error) {
		s.wait, s.issue, s.catalog = false, failureCode(err), catalog
		if s.selected() == nil {
			s.binding, s.status = "", nil
			if len(catalog.Bindings) > 0 {
				s.binding = catalog.Bindings[0].ID
			}
		}
	})
}

func (d *desktop) chooseBinding(id string) {
	s := &d.secrets
	if s.binding == id {
		return
	}
	s.binding, s.status, s.providerIssue = id, nil, ""
	s.authSeen, s.entrySeen, s.draft, s.confirm = "", "", nil, false
}

func (d *desktop) secretsPage(c *ui.Context) {
	pageHeader(c, "Credential bindings", "Shared references to provider entries. Values stay in the provider and are checked on this device only.", nil)
	if !d.managementReady(c) {
		return
	}
	s := &d.secrets
	project := d.validProject(valueOr(d.route.ProjectID, s.project))
	if !s.ready || project != s.project {
		d.loadCredentials(project)
	}
	card(c).Children(func() {
		ui.Row(c).FillWidth().Gap(sp3).Wrap().AlignItems(ui.End).Children(func() {
			optionPicker(c, "Project", s.project, d.projectOptions(), s.wait, func(id string) {
				d.navigate(desktopRoute{Page: pageSecrets, ProjectID: id})
				d.loadCredentials(id)
			})
			ui.Button(c, "New binding…").Disabled(s.wait || len(s.catalog.Providers) == 0).OnClick(func() {
				s.draft, s.confirm = newBindingDraft(s.catalog), false
			})
		})
	})
	showManagementError(c, s.issue)
	if s.wait {
		muted(c, "Reading credential bindings…")
	}
	if b := s.selected(); b != nil && s.receipt != "" && s.receiptBinding == s.binding {
		banner(c, toneOk, "Local check complete", s.receipt, nil)
	}
	if s.issue != "" {
		return
	}
	if !s.wait && len(s.catalog.Providers) == 0 {
		d.providerHandoff(c)
	}
	if s.draft != nil {
		d.bindingEditor(c)
	}
	if !s.wait && len(s.catalog.Bindings) == 0 {
		muted(c, "This Project has no credential bindings.")
		return
	}
	managementColumns(c, func() { d.bindingList(c) }, func() { d.secretInspector(c) })
}

func (d *desktop) providerHandoff(c *ui.Context) {
	card(c).Children(func() {
		cardHeader(c, icKey, "Add a provider first", "A binding names an entry through a named provider. Providers are global to this Workspace.", nil)
		d.commandBlock(c, desktopCommand(d.core.DataDir, "provider", "add", "team", "--provider", infisical.Name, "--method", "personal"), true)
		d.afterRun(c, "After adding the provider, Refresh reads it and enables New binding.")
	})
}

// usedBy lists the Profiles whose env templates reference the binding.
func usedBy(b app.SecretBinding, profiles []app.Profile) []string {
	var out []string
	for _, p := range profiles {
		if slices.Contains(p.Secrets, b.Ref()) {
			out = append(out, p.Name)
		}
	}
	return out
}

func (d *desktop) bindingList(c *ui.Context) {
	s := &d.secrets
	card(c).Padding(0).Clip().Children(func() {
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, b := range s.catalog.Bindings {
				b := b
				listRow(c, b.ID == s.binding, func() {
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, b.Ref())
							if b.TrustMode == "confirm-each-run" {
								tag(c, "confirm each run")
							}
						})
						muted(c, sourceURI(b, s.catalog.Providers))
						if profiles := usedBy(b, s.catalog.Profiles); len(profiles) > 0 {
							muted(c, "Used by Profile "+strings.Join(profiles, ", "))
						}
					})
				}).Label("Select binding " + b.Ref()).OnClick(func() { d.chooseBinding(b.ID) })
			}
		})
	})
}

type conditionRow struct{ name, status, stamp string }

func (d *desktop) secretInspector(c *ui.Context) {
	s := &d.secrets
	b := s.selected()
	if b == nil {
		return
	}
	card(c).Children(func() {
		cardHeader(c, icKey, b.Ref(), valueOr(b.Purpose, "No purpose recorded"), nil)
		inspectorField(c, "Source", sourceURI(*b, s.catalog.Providers))
		inspectorField(c, "Provider", b.ProviderProfile.Name+" · "+providerLabel(b.ProviderProfile.Provider)+" · "+b.ProviderProfile.Method)
		if b.Resource != "" {
			inspectorField(c, "Resource", b.Resource)
		} else {
			inspectorField(c, "Resource", "Standalone credential")
		}
		trust := "Persistent"
		if b.TrustMode == "confirm-each-run" {
			trust = "Confirm each run"
		}
		inspectorField(c, "Trust mode", trust)
		if profiles := usedBy(*b, s.catalog.Profiles); len(profiles) > 0 {
			inspectorField(c, "Used by Profiles", strings.Join(profiles, ", "))
		}
	})
	rows := []conditionRow{
		{"Provider authentication", authenticationLabel(s.status), timeLabel(s.authSeen)},
		{"Entry readable", entryLabel(s.status), timeLabel(s.entrySeen)},
	}
	if b.Resource != "" {
		route, detail := "Unknown", "Not resolved on this device"
		if r, ok := s.catalog.Routes[b.Resource]; ok {
			route, detail = routeStatusLabel(r.Status), valueOr(r.Endpoint, "No endpoint")
			if r.Source == "device-local" || r.Source == "parent-device-local" {
				detail += " · local route"
			}
		}
		rows = append(rows, conditionRow{"Resource route", route, detail})
	}
	card(c).Children(func() {
		device := d.data.Device.Name + " · local"
		cardHeader(c, icLaptop, device, environmentSystem(d.data.Device.OS, d.data.Device.Arch), nil)
		ui.Column(c).FillWidth().Dividers(1, tk.Border).Children(func() {
			for _, r := range rows {
				ui.Row(c).FillWidth().Gap(sp2).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						body(c, r.name)
						muted(c, r.stamp)
					})
					statusLabel(c, r.status)
				})
			}
		})
		ui.Divider(c)
		d.providerActions(c, *b)
	})
	if b.ResourceID != "" {
		card(c).Children(func() {
			linkButton(c, "Open Resource "+b.Resource, icArrowR).AlignSelf(ui.Start).Disabled(d.fleet.wait).OnClick(func() {
				d.navigate(desktopRoute{Page: pageFleet, ProjectID: s.project, RecordID: b.ResourceID})
				d.loadFleet(s.project, b.ResourceID)
			})
		})
	}
}

// sourceURI is the --from reference that names the binding's entry. The
// backend project and environment appear only when the named provider has
// no defaults, matching how secret bind parses it.
func sourceURI(b app.SecretBinding, providers []app.ProviderEntry) string {
	p, l := b.ProviderProfile, b.Locator
	if l.EntryID != "" {
		return p.Provider + "://" + p.Name + "/" + l.EntryID
	}
	uri := p.Provider + "://" + p.Name
	i := slices.IndexFunc(providers, func(e app.ProviderEntry) bool { return e.Name == p.Name })
	if i < 0 || providers[i].ProjectID != l.ProjectID || providers[i].Environment != l.Environment {
		uri += "/" + l.ProjectID + "/" + l.Environment
	}
	if path := strings.TrimPrefix(l.Path, "/"); path != "" {
		uri += "/" + path
	}
	return uri + "#" + l.Key
}

func providerLabel(name string) string {
	switch name {
	case infisical.Name:
		return "Infisical"
	case bitwarden.Name:
		return "Bitwarden"
	default:
		return name
	}
}

func (d *desktop) providerActions(c *ui.Context, b app.SecretBinding) {
	s := &d.secrets
	profile := b.ProviderProfile
	var authed *bool
	if s.status != nil {
		authed = s.status.Authenticated
	}
	if authed == nil || !*authed {
		var help string
		switch {
		case profile.Provider == infisical.Name && profile.Method == "personal":
			help = "Sign in with the Infisical CLI in this environment, then adopt that session in CtxFerry."
		case profile.Provider == bitwarden.Name:
			help = "Sign in and unlock the Bitwarden CLI, then adopt the session."
		case profile.Method == "universal-auth":
			help = "Authentication uses the machine identity configured on this device."
		}
		if help != "" {
			muted(c, help)
		}
	}
	showManagementError(c, s.providerIssue)
	ui.Column(c).FillWidth().Gap(sp2).Children(func() {
		ui.PrimaryButton(c, "Check authentication and entry").Disabled(s.wait).FillWidth().OnClick(func() { d.checkBinding(b) })
		ui.Button(c, "Adopt configured session").Disabled(s.wait).FillWidth().OnClick(func() { d.loginForBinding(b) })
	})
	label := "Manage entry in provider ↗"
	if profile.Provider == infisical.Name {
		label = "Open Infisical console ↗"
	}
	ui.Button(c, label).Disabled(s.wait).FillWidth().OnClick(func() { d.openProvider(c.Services(), b) })
}

func boolLabel(b *bool, yes, no string) string {
	if b == nil {
		return "Unknown"
	}
	if *b {
		return yes
	}
	return no
}

func entryLabel(s *app.SecretStatus) string {
	if s == nil {
		return "Unknown"
	}
	return boolLabel(s.EntryRetrievable, "Readable", "Not readable")
}

func routeStatusLabel(status string) string {
	switch status {
	case "resolved":
		return "Route resolved"
	case "route-missing":
		return "No route"
	case "route-ambiguous":
		return "Route ambiguous"
	case "device-tag-missing":
		return "Device tag missing"
	}
	return status
}

func authenticationLabel(s *app.SecretStatus) string {
	if s == nil {
		return "Unknown"
	}
	if s.Authentication != nil {
		switch s.Authentication.State {
		case provider.Authenticated:
			return "Authenticated"
		case provider.Locked:
			return "Unlock required"
		case provider.Expired:
			return "Session expired"
		case provider.SignedOut:
			return "Sign-in required"
		}
	}
	return boolLabel(s.Authenticated, "Authenticated", "Sign-in required")
}

func statusLabel(c *ui.Context, label string) {
	t := toneUnknown
	switch label {
	case "Authenticated", "Readable", "Route resolved", "TCP reachable", "Proxy TCP reachable":
		t = toneOk
	case "Sign-in required", "Unlock required", "Session expired", "Not readable", "No route", "Route ambiguous", "Device tag missing",
		"TCP unreachable", "Proxy TCP unreachable", "Previous observation":
		t = toneAttention
	}
	pill(c, t, label)
}

func (d *desktop) checkBinding(b app.SecretBinding) {
	s := &d.secrets
	project, id := s.project, b.ID
	s.wait, s.providerIssue = true, ""
	s.setReceipt("")
	desktopWork(d, func(ctx context.Context) (app.SecretStatusReport, error) {
		return d.core.StatusSecret(ctx, project, d.core.DataDir, "", b.Ref())
	}, func(report app.SecretStatusReport, err error) {
		s.wait, s.providerIssue = false, failureCode(err)
		if s.binding != id {
			return
		}
		if err != nil {
			if details, ok := app.Classify(err).Details.(app.SecretStatusReport); ok {
				report = details
			}
		}
		s.status = nil
		if len(report.Secrets) == 1 {
			status := report.Secrets[0]
			s.status = &status
			if status.Authenticated != nil {
				s.authSeen = nowLabel()
			}
			if status.EntryRetrievable != nil {
				s.entrySeen = nowLabel()
			}
		}
		if err == nil && s.status != nil {
			s.setReceipt(fmt.Sprintf("%s · %s is authenticated and its entry is readable.", d.data.Device.Name, b.Ref()))
		}
	})
}

func (d *desktop) loginForBinding(b app.SecretBinding) {
	s := &d.secrets
	id, name := b.ID, b.ProviderProfile.Name
	s.wait, s.providerIssue = true, ""
	s.setReceipt("")
	desktopWork(d, func(ctx context.Context) (app.ProviderLoginResult, error) {
		return d.core.LoginNamedProvider(ctx, name)
	}, func(result app.ProviderLoginResult, err error) {
		s.wait, s.providerIssue = false, failureCode(err)
		if s.binding != id {
			return
		}
		status := app.SecretStatus{Ref: b.Ref(), Binding: &b}
		if result.Authentication.State != "" {
			status.Authentication = &result.Authentication
			status.Authenticated = new(result.Authentication.State == provider.Authenticated && err == nil)
			s.authSeen, s.entrySeen = nowLabel(), ""
			s.status = &status
		}
		if err == nil {
			s.setReceipt(fmt.Sprintf("Adopted the %s session for provider %s on %s.", providerLabel(result.Profile.Provider), name, d.data.Device.Name))
		}
	})
}

func (d *desktop) openProvider(services ui.Services, b app.SecretBinding) {
	s := &d.secrets
	s.wait, s.providerIssue = true, ""
	desktopWork(d, func(ctx context.Context) (string, error) {
		return d.core.SecretManagementURL(ctx, b)
	}, func(url string, err error) {
		s.wait, s.providerIssue = false, failureCode(err)
		if err == nil {
			if ui.SafeToOpen(url) {
				services.OpenURL(url)
			} else {
				s.providerIssue = "provider-link-unavailable"
			}
		}
	})
}
