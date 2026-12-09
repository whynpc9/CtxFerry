package main

import (
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// The Environment tab edits what exec renders for a Project (ADR 0003): the
// base env, the variants that overlay it for some branches, and shows the
// private AGENTS.md overlay context inject prints for the Checkout.

const (
	editEntry = iota
	removeEntry
	editBranches
	removeVariant
)

type projectEditor struct {
	open, review, newVariant bool
	mode                     int
	// variant is the variant edited, empty for the base env.
	variant, name, input string
	// entry and template are a new variant's optional first entry.
	entry, template string
	// expected is the edited scope as the editor opened it; the write
	// refuses a scope that changed since.
	expected app.Variant
	err      error
}

// openEditor opens the env editor on the scope as last read.
func (p *projectPage) openEditor(e projectEditor) {
	if e.variant == "" {
		e.expected = app.Variant{Env: maps.Clone(p.env.Project.Env)}
	} else if v, ok := p.env.Project.Variants[e.variant]; ok {
		e.expected = app.Variant{Env: maps.Clone(v.Env), BranchPatterns: slices.Clone(v.BranchPatterns)}
	}
	p.editor = e
}

// variantWouldVanish reports a branch-pattern change that leaves a variant
// with neither entries nor patterns, which ChangeEnv removes.
func (p *projectPage) variantWouldVanish() bool {
	e := p.editor
	if e.mode != editBranches || len(branchList(e.input)) > 0 {
		return false
	}
	if e.newVariant {
		return strings.TrimSpace(e.entry) == ""
	}
	return len(p.env.Project.Variants[e.variant].Env) == 0
}

type envReceiptState struct {
	summary string
	receipt app.EnvReceipt
	target  projectTarget
	written time.Time
	read    time.Time
}

func envScopeLabel(variant string) string {
	if variant == "" {
		return "Base env"
	}
	return "Variant " + variant
}

// envScopeRef names the base env or a variant inside a sentence or action.
func envScopeRef(variant string) string {
	if variant == "" {
		return "base env"
	}
	return "variant " + variant
}

// envEntries is the env of the base or of one variant in the latest read.
func (p *projectPage) envEntries(variant string) map[string]string {
	if variant == "" {
		return p.env.Project.Env
	}
	return p.env.Project.Variants[variant].Env
}

func (p *projectPage) activeVariant() string {
	if p.env.Active == nil {
		return ""
	}
	return p.env.Active.Name
}

func (p *projectPage) environmentView(c *ui.Context) {
	project := p.currentProject()
	if project == nil {
		return
	}
	if p.host != nil && p.host.compact {
		if p.rule.open {
			p.ruleEditorView(c, *project)
			return
		}
		if p.editor.open {
			p.editorView(c, *project)
			return
		}
	}
	ui.Row(c).FillWidth().Gap(sp2).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Gap(3).Children(func() {
			section(c, "Execution environment")
			muted(c, "exec renders the base env, then the variant that applies, into the command's environment. Entries are credential-free templates shared with every device.")
		})
		ui.Button(c, "New variant…").Disabled(p.overlayBusy()).OnClick(func() {
			p.openEditor(projectEditor{open: true, mode: editBranches, newVariant: true})
		})
	})
	p.variantStatus(c)
	if p.rule.open && p.rule.review {
		p.ruleReviewLayout(c, *project)
		return
	}
	managementColumns(c, func() {
		p.envCard(c, "")
		for _, name := range slices.Sorted(maps.Keys(p.env.Project.Variants)) {
			p.envCard(c, name)
		}
	}, func() {
		switch {
		case p.editor.open:
			p.editorView(c, *project)
		case p.rule.open:
			p.ruleEditorView(c, *project)
		default:
			p.trustPanel(c)
			p.rulesPanel(c)
		}
	})
}

// variantStatus states the branch read and the variant exec applies there.
func (p *projectPage) variantStatus(c *ui.Context) {
	if p.env.ActiveProblem == "ambiguous-variant" {
		banner(c, toneAttention, "Several variants match branch "+p.env.Branch,
			"exec stops with ambiguous-variant here until --variant names one or the branch patterns stop overlapping.", nil)
	}
	card(c).Children(func() {
		branch := p.env.Branch
		switch {
		case p.target.CheckoutID == "":
			branch = "No Checkout selected · variants apply by branch only inside a Checkout"
		case p.env.CheckoutProblem != "":
			branch = "The Checkout directory is unavailable"
		case branch == "":
			branch = "Unknown (not a Git branch)"
		}
		active := "Base env only"
		if v := p.env.Active; v != nil {
			active = v.Name + " · matched by branch"
		}
		if p.env.ActiveProblem != "" {
			active = "None until --variant names one (" + p.env.ActiveProblem + ")"
		}
		kvGrid(c, []kvRow{{k: "Branch here", v: branch}, {k: "Variant exec applies", v: active}})
	})
}

func (p *projectPage) envCard(c *ui.Context, variant string) {
	scope, ref := envScopeLabel(variant), envScopeRef(variant)
	entries := p.envEntries(variant)
	card(c).Children(func() {
		sub := "Rendered for every branch"
		if variant != "" {
			sub = "Only with --variant " + variant
			if patterns := p.env.Project.Variants[variant].BranchPatterns; len(patterns) > 0 {
				sub = "Branches " + strings.Join(patterns, ", ") + " · or --variant " + variant
			}
		}
		ui.Row(c).FillWidth().Gap(sp2).AlignItems(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				cardHeader(c, icSliders, scope, sub, nil)
			})
			if variant != "" && variant == p.activeVariant() {
				pill(c, toneAccent, "Applies here")
			}
		})
		if len(entries) == 0 {
			muted(c, "No entries.")
		}
		ui.Column(c).FillWidth().Dividers(1, tk.Border).Children(func() {
			for _, name := range slices.Sorted(maps.Keys(entries)) {
				ui.Row(c).FillWidth().Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					mono(c, name).Width(170).Shrink(0).NoWrap().Ellipsis("…")
					mono(c, entries[name]).Grow(1).MinWidth(0).TruncateMiddle().Tooltip(entries[name])
					ui.Button(c, "Edit…").Label("Edit " + name + " in " + ref).Disabled(p.overlayBusy()).OnClick(func() {
						p.openEditor(projectEditor{open: true, mode: editEntry, variant: variant, name: name, input: entries[name]})
					})
					ui.Button(c, "Remove…").Label("Remove " + name + " from " + ref).Disabled(p.overlayBusy()).OnClick(func() {
						p.openEditor(projectEditor{open: true, mode: removeEntry, variant: variant, name: name, review: true})
					})
				})
			}
		})
		ui.Row(c).Gap(sp2).Wrap().Children(func() {
			ui.Button(c, "Add entry…").Label("Add entry to " + ref).Disabled(p.overlayBusy()).OnClick(func() {
				p.openEditor(projectEditor{open: true, mode: editEntry, variant: variant})
			})
			if variant == "" {
				return
			}
			ui.Button(c, "Branch patterns…").Label("Branch patterns of " + ref).Disabled(p.overlayBusy()).OnClick(func() {
				p.openEditor(projectEditor{open: true, mode: editBranches, variant: variant,
					input: strings.Join(p.env.Project.Variants[variant].BranchPatterns, ", ")})
			})
			ui.Button(c, "Remove variant…").Label("Remove " + ref).Disabled(p.overlayBusy()).OnClick(func() {
				p.openEditor(projectEditor{open: true, mode: removeVariant, variant: variant, review: true})
			})
		})
	})
}

// overlayCard previews what context inject prints for this Checkout.
func (p *projectPage) overlayCard(c *ui.Context) {
	card(c).Children(func() {
		cardHeader(c, icFile, "Private AGENTS.md overlay", "What ctxferry context inject gives an agent at session start here: your instructions kept outside Git.", nil)
		if len(p.env.Overlay.Overlays) == 0 {
			muted(c, "No overlay documents apply. An overlay document is injected whole for its scope; other documents stay retrievable by name.")
		} else {
			ui.Text(c, "Overlay documents, in injection order").FontSize(fsMeta).TextColor(tk.Muted)
		}
		p.overlayList(c)
		if p.env.Overlay.Markdown != "" {
			ui.Divider(c)
			ui.Text(c, "Injected Markdown").FontSize(fsMeta).TextColor(tk.Muted)
			ui.Scroll(c).Height(260).FillWidth().Background(tk.Sunken).Radius(radiusControl).Label("Injected Markdown").Children(func() {
				mono(c, p.env.Overlay.Markdown).Multiline(true).Selectable().Padding(sp2)
			})
		}
		if d := p.host; d != nil {
			ui.Divider(c)
			muted(c, "Print the overlay as a session hook does:")
			d.commandBlock(c, desktopCommand(d.core.DataDir, "context", "inject"), false)
		}
	})
}

func (p *projectPage) editorView(c *ui.Context, project app.DesktopProject) {
	e := &p.editor
	if !e.open {
		return
	}
	if !e.review {
		card(c).Children(func() {
			switch e.mode {
			case editBranches:
				title := "Branch patterns · " + envScopeLabel(e.variant)
				if e.newVariant {
					title = "New variant"
				}
				cardHeader(c, icLayers, title, "Project "+project.Slug+" · shared with every device", nil)
				if e.newVariant {
					ui.TextInput(c, &e.variant).Label("Variant name").Placeholder("dameng").FillWidth().Disabled(p.busy)
				}
				ui.TextInput(c, &e.input).Label("Branch patterns").Placeholder("dameng/*, release/*").FillWidth().Disabled(p.busy)
				muted(c, "Comma-separated globs. exec applies the variant on a matching branch; without patterns it applies only with --variant.")
				if e.newVariant {
					ui.TextInput(c, &e.entry).Label("First entry name").Placeholder("LOG_LEVEL").FillWidth().Disabled(p.busy)
					ui.TextInput(c, &e.template).Label("First entry template").Placeholder("debug").FillWidth().Disabled(p.busy)
				}
				vanish := p.variantWouldVanish()
				if vanish {
					muted(c, "A variant needs branch patterns or at least one entry; one with neither is removed.")
				}
				p.editorActions(c, "Review change", vanish || (e.newVariant && strings.TrimSpace(e.variant) == ""), func() { e.review, e.err = true, nil })
			default:
				title := "Add an entry · " + envScopeLabel(e.variant)
				known := p.envEntries(e.variant)
				_, editing := known[e.name]
				if editing {
					title = "Edit " + e.name + " · " + envScopeLabel(e.variant)
				}
				cardHeader(c, icSliders, title, "Project "+project.Slug+" · shared with every device", nil)
				if !editing {
					ui.TextInput(c, &e.name).Label("Variable name").Placeholder("DATABASE_URL").FillWidth().Disabled(p.busy)
				}
				ui.TextInput(c, &e.input).Label("Template").Placeholder("{{res.db.url}}").FillWidth().Disabled(p.busy)
				muted(c, "Literal text, or templates {{res.<resource>.<field>}} and {{secret.<alias>}}. Fields: "+strings.Join(resourceTemplateFields, " ")+" attr.<key>. Secret values never enter the env; exec resolves them on this device.")
				p.editorActions(c, "Review change", strings.TrimSpace(e.name) == "", func() { e.review, e.err = true, nil })
			}
		})
		return
	}
	stackedPreviewPanel(c, "Review: "+strings.ToLower(p.editorAction()), "Project "+project.Slug+" · "+envScopeLabel(e.variant), p.editorEffects(), func() {
		// The compact layout puts these actions in its bottom bar.
		if p.host == nil || !p.host.compact {
			p.editorActions(c, p.editorAction(), false, p.applyChange)
		}
	})
}

func (p *projectPage) editorAction() string {
	e := p.editor
	switch e.mode {
	case removeEntry:
		return "Remove from " + envScopeRef(e.variant)
	case editBranches:
		if e.newVariant {
			return "Create " + envScopeRef(strings.TrimSpace(e.variant))
		}
		return "Save branch patterns"
	case removeVariant:
		return "Remove " + envScopeRef(e.variant)
	}
	return "Save to " + envScopeRef(e.variant)
}

func branchList(input string) []string {
	out := []string{}
	for _, pattern := range strings.Split(input, ",") {
		if pattern = strings.TrimSpace(pattern); pattern != "" {
			out = append(out, pattern)
		}
	}
	return out
}

func (p *projectPage) editorEffects() []effect {
	e := p.editor
	name := strings.TrimSpace(e.name)
	var effects []effect
	switch e.mode {
	case editEntry, removeEntry:
		before := "Not set"
		if v, ok := p.envEntries(e.variant)[name]; ok {
			before = v
		}
		after := strings.TrimSpace(e.input)
		if e.mode == removeEntry {
			after = "Removed"
			if e.variant != "" {
				if base, ok := p.env.Project.Env[name]; ok {
					after = "Removed · the base env's " + base + " applies"
				}
			}
		}
		effects = append(effects, effect{toneAccent, name, before + " → " + after})
	case editBranches:
		before := "None"
		if v, ok := p.env.Project.Variants[e.variant]; ok && len(v.BranchPatterns) > 0 {
			before = strings.Join(v.BranchPatterns, ", ")
		}
		after := valueOr(strings.Join(branchList(e.input), ", "), "None · only with --variant")
		effects = append(effects, effect{toneAccent, "Branch patterns", before + " → " + after})
		if entry := strings.TrimSpace(e.entry); e.newVariant && entry != "" {
			effects = append(effects, effect{toneAccent, entry, "Not set → " + strings.TrimSpace(e.template)})
		}
	case removeVariant:
		n := len(p.env.Project.Variants[e.variant].Env)
		effects = append(effects, effect{toneAccent, envScopeLabel(e.variant), "Removed with " + plural(n, "entry", "entries") + " and its branch patterns"})
	}
	return append(effects,
		effect{toneNeutral, "Trust", "Changing the env changes the reviewed execution definition; devices with secret delivery enabled review it again."},
		effect{tonePending, "Other devices", "Receive the Project's env after the next confirmed sync."})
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
	e := p.editor
	variant, name := strings.TrimSpace(e.variant), strings.TrimSpace(e.name)
	// A new variant must not exist yet; any other edit applies to the scope
	// as the editor opened it.
	expected := e.expected
	if e.newVariant {
		expected = app.Variant{}
	}
	change := app.EnvChange{Variant: variant, Expected: &expected}
	switch e.mode {
	case editEntry:
		change.Set = map[string]string{name: strings.TrimSpace(e.input)}
	case removeEntry:
		change.Unset = []string{name}
	case editBranches:
		patterns := branchList(e.input)
		change.BranchPatterns = &patterns
		if entry := strings.TrimSpace(e.entry); e.newVariant && entry != "" {
			change.Set = map[string]string{entry: strings.TrimSpace(e.template)}
		}
	case removeVariant:
		change.RemoveVariant = true
	}
	summary := p.editorAction()
	if e.mode == editEntry || e.mode == removeEntry {
		summary += " · " + name
	}
	target, checkout := p.target, p.checkoutPath()
	if checkout == "" || p.env.CheckoutProblem != "" {
		checkout = p.core.DataDir
	}
	p.work(func() func() {
		receipt, err := p.core.ChangeEnv(p.ctx, target.ProjectID, checkout, change)
		return func() {
			if err != nil {
				p.editor.err, p.editor.review = err, false
				return
			}
			if !receipt.Changed {
				summary = "Unchanged · " + summary
			}
			p.notice = summary
			p.receipt = &envReceiptState{summary: summary, receipt: receipt, target: target, written: time.Now()}
			p.readSelection()
		}
	})
}

func (p *projectPage) envReceiptView(c *ui.Context) {
	r := p.receipt
	if r == nil || r.target != p.target {
		return
	}
	published, publication, t := "Not yet", "Queued locally; only a confirmed sync publishes it", tonePending
	if !r.receipt.Changed {
		published, publication, t = "Not applicable", "Nothing changed", toneNeutral
	}
	read := "Reload pending"
	if !r.read.IsZero() {
		read = "Reread " + r.read.Local().Format("15:04:05")
	}
	receiptPanel(c, receipt{
		heading: r.summary,
		rows: []kvRow{
			{k: "Project", v: r.receipt.Project.Slug},
			{k: "Scope", v: envScopeLabel(r.receipt.Variant)},
			{k: "Applies to", v: "Every device and Checkout of this Project"},
			{k: "Record ID", v: r.receipt.Project.ID, mono: true},
		},
		ev: evidence{
			written: "Saved " + r.written.Local().Format("15:04:05"), writtenDetail: r.receipt.Project.ID,
			read: read, readDetail: "Env and overlay reloaded for the same Project and Checkout",
			published: published, pubDetail: publication, pubTone: t,
		},
	})
}
