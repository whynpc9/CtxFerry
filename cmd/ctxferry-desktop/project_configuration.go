package main

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// Configuration resolves global → tag → project → profile → local; a later
// scope overrides an earlier one. The desktop writes the four scopes a
// Checkout can name; tag scopes are shown where they contribute.
var writableScopes = []string{"global", "project", "profile", "local"}

func scopeKind(scope string) string {
	kind, _, _ := strings.Cut(scope, ":")
	return kind
}

func configScopeLabel(scope string) string {
	kind, name, _ := strings.Cut(scope, ":")
	switch kind {
	case "global":
		return "Global"
	case "tag":
		return "Tag " + name
	case "project":
		return "Project"
	case "profile":
		if name == "" {
			return "Profile"
		}
		return "Profile " + name
	case "local":
		return "Local"
	}
	return "—"
}

func scopeText(scope string) string {
	switch scopeKind(scope) {
	case "global":
		return "Shared · every Project in this Workspace unless a later scope overrides it"
	case "tag":
		return "Shared · Projects carrying this tag"
	case "project":
		return "Shared · every device and Checkout of this Project"
	case "profile":
		return "Shared · Checkouts using this Profile"
	default:
		return "Local only · this device, never published"
	}
}

type projectEditor struct {
	open, create, newKey, reset, review bool
	key, input                          string
	err                                 error
}

type configurationReceiptState struct {
	receipt app.ConfigurationReceipt
	target  projectTarget
	reset   bool
	written time.Time
	read    time.Time
}

// writeScope names the selected write scope for ChangeConfiguration.
func (p *projectPage) writeScope() (app.ConfigScope, string) {
	if p.scope == "profile" {
		profile := p.profile()
		if profile == nil {
			return app.ConfigScope{}, ""
		}
		return app.ConfigScope{Kind: "profile", Name: profile.Name}, "profile:" + profile.Name
	}
	return app.ConfigScope{Kind: p.scope}, p.scope
}

// valueAt is what scope itself holds for key in the latest read, nil when
// the scope does not set it. A reviewed change is confirmed against it.
func (p *projectPage) valueAt(key, scope string) json.RawMessage {
	field := p.findField(key)
	if field == nil {
		return nil
	}
	if field.Origin.Scope == scope {
		return field.Value
	}
	for _, o := range field.Overridden {
		if o.Scope == scope {
			return o.Value
		}
	}
	return nil
}

func (p *projectPage) configurationView(c *ui.Context) {
	if p.editor.open && !p.editor.create {
		project := p.currentProject()
		if project == nil {
			return
		}
		if p.host != nil && p.host.compact {
			p.editorView(c, *project)
			return
		}
		managementColumns(c, func() { p.fieldTable(c) }, func() { p.editorView(c, *project) })
		return
	}
	ui.Row(c).FillWidth().Gap(sp2).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			section(c, "Effective Configuration")
			muted(c, "Scopes resolve global → tag → project → profile → local; a later scope overrides an earlier one. Only the local scope stays on this device.")
		})
		ui.Button(c, "New key…").Disabled(p.busy).OnClick(func() {
			p.editor = projectEditor{open: true, newKey: true}
		})
		ui.Button(c, "New Profile…").Disabled(p.busy).OnClick(func() {
			p.editor = projectEditor{open: true, create: true}
		})
	})
	if len(p.config.Explanation.Values) == 0 {
		card(c).Children(func() {
			muted(c, "No Configuration keys are set for this Project. Add a key to write workflow.*, agent.* or env.* values.")
		})
		return
	}
	managementColumns(c, func() {
		p.fieldTable(c)
		if field := p.selectedField(); field != nil {
			p.scopeTable(c, *field)
		}
	}, func() {
		if field := p.selectedField(); field != nil {
			p.configurationInspector(c, *field)
		}
	})
}

func (p *projectPage) fieldTable(c *ui.Context) {
	p.fieldRows.Selected = &p.field
	fields := p.config.Explanation.Values
	p.fieldRows.Key = func(row int) any { return fields[row].Key }
	p.fieldRows.Label = func(row int) string { return fields[row].Key }
	card(c).Padding(0).Clip().Children(func() {
		columns := []ui.TableColumn{{Title: "Key", Width: 170}, {Title: "Effective value"}, {Title: "Scope", Width: 120}}
		ui.Table(c, &p.fieldRows, columns, len(fields), func(row, col int) {
			field := fields[row]
			switch col {
			case 0:
				ui.Text(c, field.Key).Font(fontMono)
			case 1:
				ui.Text(c, formatValue(field.Value)).TruncateMiddle().Tooltip(formatValue(field.Value))
			case 2:
				ui.Text(c, configScopeLabel(field.Origin.Scope))
			}
		}).Height(float32(min(8, len(fields))+1)*31 + 10).FillWidth().Label("Configuration keys")
		listFooter(c, "Showing "+plural(len(fields), "key", "keys")+" from the latest read", nil)
	})
}

func (p *projectPage) selectedField() *app.EffectiveValue {
	values := p.config.Explanation.Values
	if p.field < 0 || p.field >= len(values) {
		return nil
	}
	return &values[p.field]
}

// setAt reports whether scope sets the key directly.
func setAt(field app.EffectiveValue, scope string) bool {
	if field.Origin.Scope == scope {
		return true
	}
	for _, o := range field.Overridden {
		if o.Scope == scope {
			return true
		}
	}
	return false
}

func (p *projectPage) scopeTable(c *ui.Context, field app.EffectiveValue) {
	card(c).Padding(sp3, sp4).Children(func() {
		cardHeader(c, icLayers, field.Key+" · scope contributions", "The last scope that sets a key supplies its value; local values on other devices are not visible here.", nil)
		for _, origin := range field.Overridden {
			listRow(c, false, func() {
				ui.Text(c, configScopeLabel(origin.Scope)).Width(128).Shrink(0).TextColor(tk.Muted)
				ui.Text(c, formatValue(origin.Value)).Grow(1).MinWidth(0).Multiline(true).TextColor(tk.Muted)
				tag(c, "Overridden")
			}).Label(configScopeLabel(origin.Scope) + " · overridden")
		}
		listRow(c, true, func() {
			ui.Text(c, configScopeLabel(field.Origin.Scope)).Width(128).Shrink(0).TextColor(tk.Muted)
			ui.Text(c, formatValue(field.Value)).Grow(1).MinWidth(0).Multiline(true)
			tag(c, "Wins")
		}).Label("Winning configuration scope")
	})
}

func (p *projectPage) configurationInspector(c *ui.Context, field app.EffectiveValue) {
	card(c).Children(func() {
		cardHeader(c, icSliders, field.Key, "Effective value and writable scope", nil)
		strong(c, formatValue(field.Value))
		muted(c, "Origin · "+configScopeLabel(field.Origin.Scope)+" · "+field.Origin.Storage)
		if updated, err := time.Parse(time.RFC3339Nano, field.Origin.UpdatedAt); err == nil {
			muted(c, "Updated "+updated.Local().Format("2006-01-02 15:04"))
		}
		ui.Divider(c)
		ui.Text(c, "Writing scope").FontSize(fsMeta).TextColor(tk.Muted)
		p.scopePicker(c)
		_, scope := p.writeScope()
		muted(c, scopeText(p.scope))
		if reason := p.scopeUnavailable(p.scope); reason != "" {
			muted(c, reason)
			return
		}
		ui.PrimaryButton(c, "Edit at "+configScopeLabel(scope)+"…").FillWidth().Disabled(p.busy).OnClick(func() {
			p.editor = projectEditor{open: true, key: field.Key}
			if field.Origin.Scope == scope {
				p.editor.input = editableValue(field.Value)
			}
		})
		if setAt(field, scope) {
			ui.Button(c, "Remove from "+configScopeLabel(scope)+"…").FillWidth().Disabled(p.busy).OnClick(func() {
				p.editor = projectEditor{open: true, key: field.Key, reset: true, review: true}
			})
		}
	})
}

func (p *projectPage) scopePicker(c *ui.Context) {
	labels := make([]string, 0, len(writableScopes))
	for _, scope := range writableScopes {
		labels = append(labels, configScopeLabel(scope))
	}
	if p.scopeChoice == "" {
		p.scopeChoice = configScopeLabel(p.scope)
	}
	if ui.Select(c, &p.scopeChoice, labels).MinWidth(0).FillWidth().Label("Select configuration write scope").Disabled(p.busy).Changed() {
		for _, scope := range writableScopes {
			if configScopeLabel(scope) == p.scopeChoice {
				p.scope = scope
				break
			}
		}
	}
}

func (p *projectPage) scopeUnavailable(scope string) string {
	if scope == "profile" && p.profile() == nil {
		if p.target.CheckoutID == "" {
			return "Choose a local Checkout first"
		}
		return "This Checkout resolves no Profile"
	}
	return ""
}

func formatValue(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	return string(raw)
}

// editableValue shows a string without quotes and any other JSON as is.
func editableValue(raw json.RawMessage) string { return formatValue(raw) }

// inputValue mirrors ctxferry config set: valid JSON other than a bare word
// is stored as JSON, anything else as a string.
func inputValue(input string) json.RawMessage {
	trimmed := strings.TrimSpace(input)
	var v any
	if json.Unmarshal([]byte(trimmed), &v) == nil {
		return json.RawMessage(trimmed)
	}
	raw, _ := json.Marshal(input)
	return raw
}

func (p *projectPage) editorView(c *ui.Context, project app.DesktopProject) {
	e := &p.editor
	if !e.open {
		return
	}
	if e.create {
		card(c).Children(func() {
			cardHeader(c, icLayers, "Create a shared Profile", "Project "+project.Slug+" · shared Configuration", nil)
			ui.TextInput(c, &e.input).FillWidth().Label("New Profile name").Disabled(p.busy)
			p.editorActions(c, "Create shared Profile", e.input == "", p.createProfile)
		})
		return
	}
	scope, scopeName := p.writeScope()
	if !e.review {
		title := "Edit Configuration · " + e.key
		if e.newKey {
			title = "Add a Configuration key"
		}
		card(c).Children(func() {
			cardHeader(c, icSliders, title, scopeText(p.scope), nil)
			muted(c, "Project "+project.Slug+" · writing scope "+configScopeLabel(scopeName))
			if e.newKey {
				ui.Text(c, "Key").FontSize(fsMeta).TextColor(tk.Muted)
				ui.TextInput(c, &e.key).Label("Configuration key").Placeholder("workflow.test or env.LOG_LEVEL").FillWidth().Disabled(p.busy)
				ui.Text(c, "Writing scope").FontSize(fsMeta).TextColor(tk.Muted)
				p.scopePicker(c)
				if reason := p.scopeUnavailable(p.scope); reason != "" {
					muted(c, reason)
				}
			}
			ui.TextInput(c, &e.input).Label("New configuration value").FillWidth().Disabled(p.busy)
			muted(c, "Numbers, true/false, arrays and objects are stored as JSON; other text is stored as a string.")
			blocked := e.key == "" || e.input == "" || p.scopeUnavailable(p.scope) != ""
			p.editorActions(c, "Review change", blocked, func() { e.review, e.err = true, nil })
		})
		return
	}
	before := "Not set"
	field := p.findField(e.key)
	if field != nil {
		before = formatValue(field.Value) + " · " + configScopeLabel(field.Origin.Scope)
	}
	after := "Removed from " + configScopeLabel(scopeName) + "; the effective value is unchanged"
	if field != nil && field.Origin.Scope == scopeName {
		after = "Not set"
		if n := len(field.Overridden); n > 0 {
			fallback := field.Overridden[n-1]
			after = formatValue(fallback.Value) + " · " + configScopeLabel(fallback.Scope)
		}
	}
	action := "Remove from " + configScopeLabel(scopeName)
	if !e.reset {
		after = formatValue(inputValue(e.input)) + " · " + configScopeLabel(scopeName)
		action = "Save to " + configScopeLabel(scopeName)
	}
	heading := "Review: " + strings.ToLower(action[:1]) + action[1:]
	held := "Not set"
	if v := p.valueAt(e.key, scopeName); v != nil {
		held = formatValue(v)
	}
	effects := []effect{{toneAccent, e.key, before + " → " + after},
		{toneNeutral, "Confirms against", configScopeLabel(scopeName) + " still holding " + held + "; a change since this read stops the write."}}
	if scope.Kind == "local" {
		effects = append(effects, effect{toneNeutral, "Local only", "Saved on this device and never published."})
	} else {
		effects = append(effects, effect{tonePending, "Other devices", "Receive the shared value after the next confirmed sync, unless their own local scope overrides it."})
	}
	stackedPreviewPanel(c, heading, "Project "+project.Slug+" · "+scopeText(p.scope), effects, func() {
		// The compact layout puts these actions in its bottom bar.
		if p.host == nil || !p.host.compact {
			p.editorActions(c, action, false, p.applyChange)
		}
	})
}

func (p *projectPage) findField(key string) *app.EffectiveValue {
	for i, v := range p.config.Explanation.Values {
		if v.Key == key {
			return &p.config.Explanation.Values[i]
		}
	}
	return nil
}

func (p *projectPage) editorActions(c *ui.Context, label string, disabled bool, action func()) {
	if p.editor.err != nil {
		projectError(c, p.editor.err)
	}
	ui.Row(c).FillWidth().Gap(sp2).Justify(ui.End).Children(func() {
		ui.Button(c, "Cancel").Disabled(p.busy).OnClick(func() { p.editor.open = false })
		ui.PrimaryButton(c, label).Disabled(disabled || p.busy).OnClick(action)
	})
}

func (p *projectPage) applyChange() {
	if p.host != nil && p.host.err != nil {
		return
	}
	scope, _ := p.writeScope()
	_, scopeName := p.writeScope()
	change := app.ConfigurationChange{Scope: scope, Key: strings.TrimSpace(p.editor.key), Guarded: true}
	change.Expected = p.valueAt(change.Key, scopeName)
	if !p.editor.reset {
		change.Value = inputValue(p.editor.input)
	}
	target, checkout, reset := p.target, p.checkoutPath(), p.editor.reset
	if checkout == "" || p.config.CheckoutProblem != "" {
		checkout = p.core.DataDir
	}
	p.work(func() func() {
		receipt, err := p.core.ChangeConfiguration(p.ctx, target.ProjectID, checkout, change)
		return func() {
			if err != nil {
				p.editor.err, p.editor.review = err, false
				return
			}
			p.notice = configurationReceipt(receipt, reset)
			p.receipt = &configurationReceiptState{receipt: receipt, target: target, reset: reset, written: time.Now()}
			p.readSelection()
		}
	})
}

func (p *projectPage) createProfile() {
	if p.host != nil && p.host.err != nil {
		return
	}
	project, checkout, name := p.target.ProjectID, p.checkoutPath(), strings.TrimSpace(p.editor.input)
	if checkout == "" || p.config.CheckoutProblem != "" {
		checkout = p.core.DataDir
	}
	p.work(func() func() {
		_, err := p.core.ChangeProfile(p.ctx, project, checkout, name, app.ProfileChange{Create: true})
		return func() {
			if err != nil {
				p.editor.err = err
				return
			}
			p.notice = "Created shared Profile " + name + ". Select it for a Checkout, or give it branch patterns with ctxferry profile branch set."
			p.readSelection()
		}
	})
}

func configurationReceipt(receipt app.ConfigurationReceipt, reset bool) string {
	action := "Saved"
	if reset {
		action = "Removed"
	}
	if !receipt.Changed {
		action = "Unchanged"
	}
	storage := "local only"
	if receipt.Storage == "shared" {
		storage = "saved locally and queued for publication"
	}
	return action + " · " + receipt.Key + " · " + configScopeLabel(receipt.Scope) + " scope · " + storage
}

func (p *projectPage) configurationReceiptView(c *ui.Context) {
	r := p.receipt
	if r == nil || r.target != p.target {
		return
	}
	published, publication, t := "Not applicable", "Local-only change; nothing is shared", toneNeutral
	if r.receipt.Storage == "shared" {
		published, publication, t = "Not yet", "Queued locally; only a confirmed sync publishes it", tonePending
	}
	read := "Reload pending"
	if !r.read.IsZero() {
		read = "Reread " + r.read.Local().Format("15:04:05")
	}
	receiptPanel(c, receipt{
		heading: configurationReceipt(r.receipt, r.reset),
		rows: []kvRow{
			{k: "Key", v: r.receipt.Key, mono: true},
			{k: "Scope", v: configScopeLabel(r.receipt.Scope)},
			{k: "Applies to", v: scopeText(r.receipt.Scope)},
			{k: "Record ID", v: valueOr(r.receipt.ID, "Local-only record"), mono: true},
		},
		ev: evidence{
			written: "Saved " + r.written.Local().Format("15:04:05"), writtenDetail: valueOr(r.receipt.ID, "Local-only write"),
			read: read, readDetail: "Effective values reloaded for the same Project and Checkout",
			published: published, pubDetail: publication, pubTone: t,
		},
	})
}
