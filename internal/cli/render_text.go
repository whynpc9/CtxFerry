package cli

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"unicode"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
)

// textPage collects one human-readable result and writes it once.
type textPage struct{ strings.Builder }

func (p *textPage) line(format string, args ...any) { fmt.Fprintf(p, format+"\n", args...) }

// field writes "Label: value" when value is nonempty.
func (p *textPage) field(label, value string) {
	if value != "" {
		p.line("%s: %s", label, value)
	}
}

// table writes a heading and indented, tab-aligned rows, or nothing without rows.
func (p *textPage) table(heading string, rows [][]string) {
	if len(rows) == 0 {
		return
	}
	p.line("\n%s:", heading)
	p.grid("  ", rows)
}

func (p *textPage) grid(indent string, rows [][]string) {
	tw := tabwriter.NewWriter(p, 0, 4, 2, ' ', 0)
	for _, row := range rows {
		fmt.Fprintln(tw, indent+strings.Join(row, "\t"))
	}
	tw.Flush()
}

// flush escapes control characters other than newline and tab, so stored
// text such as a document body cannot send terminal escape sequences.
func (p *textPage) flush(w io.Writer) error {
	var b strings.Builder
	for _, r := range p.String() {
		if r != '\n' && r != '\t' && unicode.IsControl(r) {
			fmt.Fprintf(&b, `\x%02x`, r) // IsControl runes are all below U+00A0.
			continue
		}
		b.WriteRune(r)
	}
	_, err := io.WriteString(w, b.String())
	return err
}

func dash(purpose string) string {
	if purpose == "" {
		return ""
	}
	return "— " + purpose
}

func flag(v *bool) string {
	switch {
	case v == nil:
		return "not checked"
	case *v:
		return "yes"
	default:
		return "no"
	}
}

var safeToken = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellWord shows one program or argument unambiguously: anything but a plain
// token is quoted with every control character escaped, so a reviewed command
// line can neither split differently nor redraw the terminal.
func shellWord(s string) string {
	if safeToken.MatchString(s) {
		return s
	}
	return strconv.Quote(s)
}

// oneLine quotes a value that would otherwise break or redraw its line.
func oneLine(s string) string {
	if strings.ContainsFunc(s, unicode.IsControl) {
		return strconv.Quote(s)
	}
	return s
}

func list(values []string) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = oneLine(v)
	}
	return strings.Join(out, ", ")
}

func providerLabel(pp provider.Profile) string {
	return fmt.Sprintf("%s/%s (%s)", pp.Provider, pp.Name, pp.Method)
}

func locatorLabel(l provider.Locator) string {
	if l.EntryID != "" {
		return "entry " + l.EntryID
	}
	return fmt.Sprintf("%s:%s%s#%s", l.ProjectID, l.Environment, l.Path, l.Key)
}

func profileLabel(p *app.SelectedProfile) string {
	if p == nil {
		return "none"
	}
	return p.Name + " (" + p.Origin + ")"
}

func renderProject(p *textPage, r app.Project) {
	p.line("%s (%s)", r.Slug, r.ID)
	p.field("Summary", oneLine(r.Summary))
	p.field("Remotes", list(r.Remotes))
	p.field("Subdirectory", oneLine(r.Subdir))
	p.field("Tags", list(r.Tags))
	for _, l := range r.Links {
		p.line("Link: %s %s", l.TargetSlug, dash(oneLine(l.Purpose)))
	}
}

func renderBind(w io.Writer, r app.BindResult) error {
	var p textPage
	renderProject(&p, r.Project)
	p.line("Checkout: %s", oneLine(r.Binding.Path))
	return p.flush(w)
}

func renderProjectList(w io.Writer, r app.ListResult) error {
	var p textPage
	if len(r.Projects) == 0 {
		p.line("No Projects bound.")
		return p.flush(w)
	}
	rows := [][]string{}
	for _, project := range r.Projects {
		rows = append(rows, []string{project.Slug, project.ID, oneLine(project.Summary)})
	}
	p.grid("", rows)
	return p.flush(w)
}

func renderInspect(w io.Writer, r app.InspectResult) error {
	var p textPage
	renderProject(&p, r.Project)
	if res := r.Resolution; res != nil {
		p.line("Resolved from: %s (%s)", res.Source, oneLine(res.Directory))
		p.field("Current checkout", oneLine(res.Git.CheckoutRoot))
		p.field("Git common directory", oneLine(res.Git.CommonDir))
		p.line("Device: %s (%s/%s)", res.Device.ID, res.Device.OS, res.Device.Arch)
	}
	for _, b := range r.Checkouts {
		p.line("Checkout: %s", oneLine(b.Path))
	}
	renderLinks(&p, r.Topology)
	return p.flush(w)
}

func renderLinks(p *textPage, links []app.LinkStatus) {
	rows := [][]string{}
	for _, l := range links {
		where := l.Status
		if len(l.Paths) > 0 {
			where = list(l.Paths)
		}
		rows = append(rows, []string{l.TargetSlug, where, dash(oneLine(l.Purpose))})
	}
	p.table("Linked Projects", rows)
}

func renderContext(w io.Writer, r app.ContextResult) error {
	var p textPage
	if d := r.Document; d != nil {
		p.line("%s [%s] %s", d.Name, app.ScopeName(d.Scope), oneLine(d.Title))
		p.line("Revision: %s (updated %s, %s)", d.Revision, d.UpdatedAt, d.Policy.Storage)
		if d.Summary != nil && *d.Summary != "" {
			p.line("Summary: %s", oneLine(*d.Summary))
		}
		if d.Body != nil {
			p.line("\n%s", strings.TrimRight(*d.Body, "\n"))
		}
		return p.flush(w)
	}
	p.line("Project: %s (%s)", r.Project.Slug, r.Project.ID)
	p.field("Summary", oneLine(r.Project.Summary))
	p.field("Tags", list(r.Project.Tags))
	if e := r.Environment; e != nil {
		p.line("Device: %s %s/%s, tags %s", e.DeviceID, e.OS, e.Arch, list(e.Tags))
		p.field("Directory", oneLine(e.CWD))
		p.field("Branch", oneLine(e.Branch))
		p.line("Profile: %s", profileLabel(e.Profile))
	}
	if r.LastSyncAt != nil {
		p.line("Last sync: %s", *r.LastSyncAt)
	}
	if t := r.Topology; t != nil {
		p.field("Checkouts", list(t.Checkouts))
		renderLinks(&p, t.Links)
	}
	prefs := [][]string{}
	for _, pref := range r.Preferences {
		row := []string{pref.Key, oneLine(string(pref.Value)), pref.Origin.Scope}
		if len(pref.PeerDevices) > 0 {
			row = append(row, "needs device tag "+pref.RequiresDeviceTag+": "+list(pref.PeerDevices))
		}
		for _, o := range pref.Overridden {
			row = append(row, "overrides "+o.Scope)
		}
		prefs = append(prefs, row)
	}
	p.table("Preferences", prefs)
	profiles := [][]string{}
	for _, pr := range r.Profiles {
		row := []string{pr.Name}
		if len(pr.BranchPatterns) > 0 {
			row = append(row, "branches "+list(pr.BranchPatterns))
		}
		if len(pr.Resources) > 0 {
			row = append(row, "resources "+list(pr.Resources))
		}
		if len(pr.Secrets) > 0 {
			row = append(row, "secrets "+list(pr.Secrets))
		}
		profiles = append(profiles, row)
	}
	p.table("Profiles", profiles)
	if r.ProfilesOmitted > 0 {
		p.line("%d more Profiles: ctxferry profile list", r.ProfilesOmitted)
	}
	resources := [][]string{}
	for _, res := range r.Resources {
		name := res.Identity
		if res.Parent != "" {
			name = res.Parent + "/" + name
		}
		resources = append(resources, []string{name, res.RouteStatus, list(res.Tags), dash(oneLine(res.Purpose))})
	}
	p.table("Resources", resources)
	docs := [][]string{}
	for _, d := range r.Documents {
		summary := ""
		if d.Summary != nil {
			summary = oneLine(*d.Summary)
		}
		scope := d.Scope
		if d.Local {
			scope += ", local"
		}
		docs = append(docs, []string{d.Name, "[" + scope + "]", oneLine(d.Title), dash(summary)})
	}
	p.table("Documents", docs)
	if r.Environment == nil && len(docs) == 0 {
		p.line("No documents.")
	}
	if r.Truncated {
		p.line("\nMore entries: --cursor %s", r.NextCursor)
	}
	return p.flush(w)
}

func renderContextReceipt(w io.Writer, r app.ContextReceipt) error {
	var p textPage
	state := "unchanged"
	switch {
	case r.Created:
		state = "created"
	case r.Changed:
		state = "updated"
	}
	d := r.Document
	if d.Deleted {
		state = "deleted"
	}
	p.line("%s [%s] %s, revision %s (%s)", d.Name, app.ScopeName(d.Scope), state, d.Revision, d.Policy.Storage)
	return p.flush(w)
}

func renderResource(p *textPage, r app.Resource, parent *app.Resource) {
	p.line("%s (%s)", r.Identity, r.ID)
	if parent != nil {
		p.line("Parent: %s", parent.Identity)
	}
	p.field("Purpose", oneLine(r.Purpose))
	p.line("Storage: %s", r.Policy.Storage)
	p.field("Endpoints", list(r.Endpoints))
	p.field("Tags", list(r.Tags))
	p.field("Requires device tags", list(r.RequiresTags))
	keys := make([]string, 0, len(r.Attributes))
	for k := range r.Attributes {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		p.line("Attribute %s: %s", k, oneLine(r.Attributes[k]))
	}
}

func renderResourceList(w io.Writer, r app.ResourceList) error {
	var p textPage
	if len(r.Resources) == 0 {
		p.line("No Resources in %s.", r.Project.Slug)
		return p.flush(w)
	}
	parents := map[string]string{}
	for _, res := range r.Resources {
		parents[res.ID] = res.Identity
	}
	rows := [][]string{{"NAME", "PARENT", "STORAGE", "ENDPOINTS", "PURPOSE"}}
	for _, res := range r.Resources {
		rows = append(rows, []string{res.Identity, parents[res.ParentID], res.Policy.Storage, list(res.Endpoints), oneLine(res.Purpose)})
	}
	p.grid("", rows)
	return p.flush(w)
}

func observationLine(o app.Observation) string {
	return fmt.Sprintf("%s %s %s (%s)", o.ObservedAt, o.Status, o.Scope.Target, o.Tool)
}

func renderResourceDetail(w io.Writer, r app.ResourceDetail) error {
	var p textPage
	renderResource(&p, r.Resource, r.Parent)
	route := "Route: " + r.Route.Status
	if r.Route.Endpoint != "" {
		route += " " + r.Route.Endpoint
	}
	if r.Route.Proxy != "" {
		route += " via proxy " + r.Route.Proxy
	}
	if r.Route.Source != "" {
		route += " (" + r.Route.Source + ")"
	}
	if len(r.Route.MissingTags) > 0 {
		route += "; this device lacks " + list(r.Route.MissingTags)
	}
	p.line("%s", route)
	if len(r.Observations) > 0 {
		p.line("Last check: %s", observationLine(r.Observations[0]))
	}
	return p.flush(w)
}

func renderObservation(w io.Writer, o app.Observation) error {
	var p textPage
	p.line("%s", observationLine(o))
	return p.flush(w)
}

func bindingName(b app.SecretBinding) string {
	if b.Resource != "" {
		return b.Resource + ":" + b.Alias
	}
	return b.Alias
}

func renderSecretList(w io.Writer, r app.SecretList) error {
	var p textPage
	if len(r.Bindings) == 0 {
		p.line("No SecretBindings in %s.", r.Project.Slug)
		return p.flush(w)
	}
	rows := [][]string{{"SECRET", "PROVIDER", "LOCATOR", "TRUST"}}
	for _, b := range r.Bindings {
		rows = append(rows, []string{bindingName(b), providerLabel(b.ProviderProfile), locatorLabel(b.Locator), b.TrustMode})
	}
	p.grid("", rows)
	return p.flush(w)
}

func renderSecretStatus(w io.Writer, r app.SecretStatusReport) error {
	var p textPage
	p.line("Profile: %s", profileLabel(r.Profile))
	if len(r.Secrets) == 0 {
		p.line("No secrets referenced.")
	}
	for _, s := range r.Secrets {
		p.line("\n%s", s.Ref)
		if s.Binding == nil {
			p.line("  Bound: no — bind it with ctxferry secret bind")
		} else {
			p.line("  Bound: via %s, %s", providerLabel(s.Binding.ProviderProfile), locatorLabel(s.Binding.Locator))
		}
		if s.RouteStatus != "" {
			p.line("  Resource route: %s", s.RouteStatus)
		}
		auth := flag(s.Authenticated)
		if s.Authentication != nil && s.Authentication.State != "" {
			auth += " (" + string(s.Authentication.State) + ")"
		}
		p.line("  Provider authenticated: %s", auth)
		p.line("  Entry retrievable: %s", flag(s.EntryRetrievable))
		if s.Error != nil {
			p.line("  %s: %s", s.Error.Code, oneLine(s.Error.Message))
		}
	}
	p.line("\nReady: %t", r.Ready)
	return p.flush(w)
}

func renderSecretBind(w io.Writer, r app.SecretBindResult) error {
	var p textPage
	b := r.Binding
	state := "unchanged"
	if r.Created {
		state = "created"
	} else if r.Changed {
		state = "updated"
	}
	p.line("%s %s: %s, %s (%s)", bindingName(b), state, providerLabel(b.ProviderProfile), locatorLabel(b.Locator), b.TrustMode)
	p.line("Use it in a Profile env template as {{secret.%s}}", b.Ref())
	return p.flush(w)
}

func renderProviderLogin(w io.Writer, r app.ProviderLoginResult) error {
	var p textPage
	p.line("%s: %s", providerLabel(r.Profile), r.Authentication.State)
	if r.Authentication.ExpiresAt != nil {
		p.line("Expires: %s", r.Authentication.ExpiresAt.UTC().Format("2006-01-02T15:04:05Z"))
	}
	return p.flush(w)
}

func renderProviders(w io.Writer, r app.ProviderList) error {
	var p textPage
	if len(r.Providers) == 0 {
		p.line("No named providers. Add one with ctxferry provider add.")
		return p.flush(w)
	}
	rows := [][]string{{"NAME", "PROVIDER", "METHOD", "PROJECT", "ENVIRONMENT"}}
	for _, e := range r.Providers {
		rows = append(rows, []string{e.Name, e.Provider, e.Method, e.ProjectID, e.Environment})
	}
	p.grid("", rows)
	return p.flush(w)
}

func renderExecutionReview(w io.Writer, r app.ExecutionReview) error {
	var p textPage
	p.line("Profile %s in %s: %s", dashless(r.Profile), oneLine(r.RepoScope), r.State)
	p.field("Enabled at", r.EnabledAt)
	if d := r.Definition; d != nil {
		p.field("Profile UUID", d.ProfileID)
		p.field("Subdirectory", oneLine(d.Subdir))
		keys := make([]string, 0, len(d.Env))
		for k := range d.Env {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			if slices.Contains(d.Literal, k) {
				// Configuration text, delivered as written.
				p.line("Env %s = %s (literal)", k, oneLine(d.Env[k]))
				continue
			}
			p.line("Env %s = %s", k, oneLine(d.Env[k]))
		}
		// Every reviewed field of each binding, so a first approval shows the
		// whole delivery before an enable token is used.
		for _, b := range d.Bindings {
			p.line("\nSecret %s (%s, %s)", b.Ref, b.ID, b.TrustMode)
			p.field("  Resource", b.ResourceID)
			p.line("  Via %s, %s", providerLabel(b.ProviderProfile), locatorLabel(b.Locator))
		}
	}
	changes := [][]string{}
	for _, c := range r.Changes {
		changes = append(changes, []string{c.Field, oneLine(string(c.Enabled)), "->", oneLine(string(c.Current))})
	}
	p.table("Changed since enabled", changes)
	if r.Preview != "" && r.State != "enabled" && r.State != "not-required" {
		p.line("\nPreview token: %s", r.Preview)
		enable := "ctxferry trust enable --preview " + r.Preview
		if r.Profile != "" {
			enable += " --profile " + shellWord(r.Profile)
		}
		p.line("Enable with %s", enable)
	}
	return p.flush(w)
}

func dashless(s string) string {
	if s == "" {
		return "(none)"
	}
	return oneLine(s)
}

func renderLease(w io.Writer, r app.LeaseReceipt) error {
	var p textPage
	uses := "any number of runs"
	if r.Uses >= 0 {
		uses = fmt.Sprintf("%d run(s)", r.Uses)
	}
	p.line("Granted %s until %s", uses, r.ExpiresAt)
	renderConfirmation(&p, app.ExecConfirmation{Command: r.Request.Command, Profile: r.Request.Profile, Dir: r.Request.RepoScope, Bindings: r.Request.Bindings})
	return p.flush(w)
}

func renderDevices(w io.Writer, r app.DeviceList) error {
	var p textPage
	p.line("This device: %s (%s/%s), tags %s", r.Device.ID, r.Device.OS, r.Device.Arch, list(r.Tags))
	rows := [][]string{}
	for _, d := range r.Devices {
		rows = append(rows, []string{d.ID, oneLine(d.Name), d.OS + "/" + d.Arch, list(d.Tags)})
	}
	p.table("Devices", rows)
	return p.flush(w)
}

func renderProfile(p *textPage, r app.Profile) {
	p.line("Profile %s (%s)", r.Name, r.ID)
	p.field("Branch patterns", list(r.BranchPatterns))
	keys := make([]string, 0, len(r.Env))
	for k := range r.Env {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		p.line("  %s = %s", k, oneLine(r.Env[k]))
	}
}

func renderProfiles(w io.Writer, r app.ProfileList) error {
	var p textPage
	p.line("Active: %s", profileLabel(r.Profile))
	p.field("Branch", oneLine(r.Branch))
	for _, pr := range r.Profiles {
		p.line("")
		renderProfile(&p, pr)
	}
	return p.flush(w)
}

func renderProfileSelection(w io.Writer, r app.ProfileSelection) error {
	var p textPage
	p.line("Checkout %s: Profile %s", oneLine(r.Checkout.Root), profileLabel(r.Profile))
	return p.flush(w)
}

func renderConfiguration(w io.Writer, r app.ConfigurationExplanation) error {
	var p textPage
	p.line("Project %s, Profile %s", r.Project.Slug, profileLabel(r.Profile))
	rows := [][]string{}
	for _, v := range r.Values {
		row := []string{v.Key, oneLine(string(v.Value)), v.Origin.Scope}
		for _, o := range v.Overridden {
			row = append(row, "overrides "+o.Scope+" ("+oneLine(string(o.Value))+")")
		}
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		p.line("No configuration set.")
	}
	p.grid("", rows)
	return p.flush(w)
}
