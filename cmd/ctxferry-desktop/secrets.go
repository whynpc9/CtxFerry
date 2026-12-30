package main

import (
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/bitwarden"
	"github.com/whynpc9/CtxFerry/internal/provider/infisical"
)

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
	scroll              *ui.ScrollState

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
	if project == "" || s.wait || !d.background() {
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

// secretsTab is Project · Credentials: SecretBindings by reference, with
// separate session and entry checks on this device. Values never appear.
func (d *desktop) secretsTab() {
	if !d.managementReady() {
		return
	}
	s := &d.secrets
	project := d.validProject(valueOr(d.route.ProjectID, s.project))
	if !s.ready || project != s.project {
		d.loadCredentials(project)
	}
	card().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp3), style.Wrap(true), style.Align(style.End)).Children(func() {
			muted("Shared references to provider entries. Values stay in the provider.").Style(style.Grow(1))
			ui.Button("New binding…").Disabled(s.wait || len(s.catalog.Providers) == 0).OnClick(act(func() {
				s.draft, s.confirm = newBindingDraft(s.catalog), false
			}))
		})
	})
	showManagementError(s.issue)
	if s.wait {
		muted("Reading credential bindings…")
	}
	if b := s.selected(); b != nil && s.receipt != "" && s.receiptBinding == s.binding {
		banner(toneOk, "Local check complete", s.receipt, nil)
	}
	if s.issue != "" {
		return
	}
	if !s.wait && len(s.catalog.Providers) == 0 {
		d.providerHandoff()
	}
	if s.draft != nil {
		d.bindingEditor()
	}
	if !s.wait && len(s.catalog.Bindings) == 0 {
		muted("This Project has no credential bindings.")
		return
	}
	managementColumns(func() { d.bindingList() }, func() { d.secretInspector() })
}

func (d *desktop) providerHandoff() {
	card().Children(func() {
		cardHeader(icKey, "Add a provider first", "A binding names an entry through a named provider. Providers are global to this Workspace.", nil)
		d.commandBlock(desktopCommand(d.core.DataDir, "provider", "add", "team", "--provider", infisical.Name, "--method", "personal"), true)
		d.afterRun("After adding the provider, Refresh reads it and enables New binding.")
	})
}

func (d *desktop) bindingList() {
	s := &d.secrets
	card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
		bindings := s.catalog.Bindings
		ui.List(bindings, func(b app.SecretBinding) string { return b.ID }, func(b app.SecretBinding, row ui.ListRow) {
			listRow(b.ID == s.binding, func() {
				ui.Column().Style(style.Grow(1), style.Gap(3)).Children(func() {
					ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
						strong(b.Ref())
						if b.TrustMode == "confirm-each-run" {
							tag("confirm each run")
						}
					})
					muted(providerEntryText(b.ProviderProfile, b.Locator))
					if users := app.BindingUsers(s.catalog.Project, b); len(users) > 0 {
						muted("Used by " + strings.Join(users, ", "))
					}
				})
			}).Style(
				style.Width(style.Fill),
				style.BorderColor(tk.Border),
				style.When(func() bool { return row.Index() > 0 }, style.BorderWidth(1, 0, 0, 0)),
			).Label("Select binding " + b.Ref()).OnClick(act(func() { d.chooseBinding(b.ID) }))
		}).RowStyle(style.Radius(0)).EstimatedRowHeight(68).MadeWhileShown(func(app.SecretBinding) bool { return true }).
			RowLabel(func(b app.SecretBinding) string { return b.Ref() }).
			Label("Credential bindings").
			Style(style.Width(style.Fill))
	})
}

type conditionRow struct{ name, status, stamp string }

func (d *desktop) secretInspector() {
	s := &d.secrets
	b := s.selected()
	if b == nil {
		return
	}
	card().Children(func() {
		cardHeader(icKey, b.Ref(), valueOr(b.Purpose, "No purpose recorded"), nil)
		entry := providerEntryText(b.ProviderProfile, b.Locator)
		source, exact := sourceURI(b.ProviderProfile, b.Locator, s.catalog.Providers)
		if exact && source == entry {
			inspectorField("Entry (--from)", entry)
		} else {
			inspectorField("Provider entry", entry)
			if exact {
				inspectorField("CLI --from", source)
				muted("The CLI omits any project and environment supplied by the provider.")
			} else {
				inspectorField("CLI --from", "No exact reference with current provider settings")
			}
		}
		inspectorField("Provider", b.ProviderProfile.Name+" · "+providerLabel(b.ProviderProfile.Provider)+" · "+b.ProviderProfile.Method)
		if b.Resource != "" {
			inspectorField("Resource", b.Resource)
		} else {
			inspectorField("Resource", "Standalone credential")
		}
		trust := "Persistent"
		if b.TrustMode == "confirm-each-run" {
			trust = "Confirm each run"
		}
		inspectorField("Trust mode", trust)
		if b.TrustMode == "confirm-each-run" {
			linkButton("Project approvals", icArrowR).OnClick(act(func() { d.openApprovals(s.project) }))
		}
		if users := app.BindingUsers(s.catalog.Project, *b); len(users) > 0 {
			inspectorField("Used by", strings.Join(users, ", "))
		} else {
			inspectorField("Used by", "No env template yet · reference it as {{secret."+b.Ref()+"}}")
		}
	})
	rows := []conditionRow{
		{"Provider authentication", authenticationLabel(s.status), timeLabel(s.authSeen)},
		{"Entry readable", entryLabel(s.status), timeLabel(s.entrySeen)},
	}
	if b.Resource != "" {
		endpoint, detail := "Unknown", "Not resolved on this device"
		if r, ok := s.catalog.Endpoints[b.Resource]; ok {
			endpoint, detail = endpointSource(r), valueOr(r.URI, "No endpoint")
		}
		rows = append(rows, conditionRow{"Resource endpoint", endpoint, detail})
	}
	card().Children(func() {
		device := d.data.Device.Name + " · local"
		cardHeader(icLaptop, device, environmentSystem(d.data.Device.OS, d.data.Device.Arch), nil)
		ui.Column().Style(style.Width(style.Fill)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
			for _, r := range rows {
				ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						body(r.name)
						muted(r.stamp)
					})
					statusLabel(r.status)
				})
			}
		})
		ui.Divider()
		d.providerActions(*b)
	})
	if b.ResourceID != "" {
		card().Children(func() {
			linkButton("Open Resource "+b.Resource, icArrowR).Style(style.AlignSelf(style.Start)).Disabled(d.fleet.wait).OnClick(act(func() {
				d.crossLink(desktopRoute{Page: pageProjects, ProjectID: s.project, Section: projectResources, Checkout: d.route.Checkout, RecordID: b.ResourceID})
				d.loadFleet(s.project, b.ResourceID)
			}))
		})
	}
}

// Show the entry recorded with the binding, request or decision. Infisical
// defaults can change. Writing a project and environment into a --from URI
// when the provider supplies them would turn them into path components.
func providerEntryText(p provider.Profile, l provider.Locator) string {
	if l.EntryID != "" {
		return p.Provider + "://" + p.Name + "/" + url.PathEscape(l.EntryID)
	}
	path := url.URL{Path: l.Path, Fragment: l.Key}
	return fmt.Sprintf("%s://%s · project %s · env %s · %s", p.Provider, p.Name, url.PathEscape(l.ProjectID), url.PathEscape(l.Environment), path.String())
}

// Only offer a --from reference if the CLI can read it back as this entry.
func sourceURI(p provider.Profile, l provider.Locator, providers []app.ProviderEntry) (string, bool) {
	named := make(map[string]app.NamedProvider, len(providers))
	for _, entry := range providers {
		named[entry.Name] = entry.NamedProvider
	}
	return app.FormatSecretSource(p, l, named)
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

func (d *desktop) providerActions(b app.SecretBinding) {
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
			muted(help)
		}
	}
	if why := providerRetryHint(s.status); s.providerIssue == "secret-unavailable" && why != "" {
		toneNote(toneAttention, "Provider temporarily unavailable", why)
	} else {
		showManagementError(s.providerIssue)
	}
	ui.Column().Style(style.Width(style.Fill), style.Gap(sp2)).Children(func() {
		ui.PrimaryButton("Check authentication and entry").Disabled(s.wait).Style(style.Width(style.Fill)).OnClick(act(func() { d.checkBinding(b) }))
		ui.Button("Adopt configured session").Disabled(s.wait).Style(style.Width(style.Fill)).OnClick(act(func() { d.loginForBinding(b) }))
	})
	label := "Manage entry in provider ↗"
	if profile.Provider == infisical.Name {
		label = "Open Infisical console ↗"
	}
	ui.Button(label).Disabled(s.wait).Style(style.Width(style.Fill)).OnClick(act(func() {
		d.openProvider(ui.Current(), b)
	}))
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
	if s == nil || providerRetryHint(s) != "" {
		return "Unknown"
	}
	return boolLabel(s.EntryRetrievable, "Readable", "Not readable")
}

// A transport failure does not establish that access was denied. Only use
// the provider's classified retry metadata, never a URL or raw diagnostics.
func providerRetryHint(s *app.SecretStatus) string {
	if s == nil || s.Error == nil || s.Error.Code != "secret-unavailable" {
		return ""
	}
	details, _ := s.Error.Details.(map[string]any)
	if retryable, _ := details["retryable"].(bool); !retryable {
		return ""
	}
	cause, _ := details["cause"].(string)
	reason := map[string]string{
		"connect-refused": "Connection refused", "connection-reset": "Connection reset",
		"connect-timeout": "Connection timed out", "timeout": "Request timed out",
		"dns": "Name lookup failed", "tls-handshake": "TLS handshake failed",
		"http-429": "Provider rate limit reached", "eof": "Connection closed early",
	}[cause]
	if cause == "http-500" || cause == "http-502" || cause == "http-503" || cause == "http-504" {
		reason = "Provider error " + strings.TrimPrefix(cause, "http-")
	}
	reason = valueOr(reason, "Network request failed")
	if n, _ := details["attempts"].(int); n > 0 {
		reason += " · " + plural(n, "attempt", "attempts")
	}
	return reason + ". Wait about 3 seconds and check again. If it persists, check provider access."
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

func statusLabel(label string) {
	t := toneUnknown
	switch label {
	case "Authenticated", "Readable", "Shared", "Parent", "This device", "Parent · this device":
		t = toneOk
	case "Sign-in required", "Unlock required", "Session expired", "Not readable", "Missing", "Invalid here":
		t = toneAttention
	}
	pill(t, label)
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

func (d *desktop) openProvider(c *ui.Context, b app.SecretBinding) {
	s := &d.secrets
	s.wait, s.providerIssue = true, ""
	desktopWork(d, func(ctx context.Context) (string, error) {
		return d.core.SecretManagementURL(ctx, b)
	}, func(url string, err error) {
		s.wait, s.providerIssue = false, failureCode(err)
		if err == nil {
			if ui.SafeToOpen(url) {
				c.OpenURL(url)
			} else {
				s.providerIssue = "provider-link-unavailable"
			}
		}
	})
}
