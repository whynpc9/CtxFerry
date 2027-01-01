package main

import (
	"maps"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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

type envEntryRow struct {
	variant string
	name    string
	value   string
}

func (p *projectPage) sortedEnvRows(variant string) []envEntryRow {
	entries := p.envEntries(variant)
	if len(entries) == 0 {
		return nil
	}
	names := slices.Sorted(maps.Keys(entries))
	rows := make([]envEntryRow, len(names))
	for i, name := range names {
		rows[i] = envEntryRow{variant: variant, name: name, value: entries[name]}
	}
	return rows
}

type envLayoutKey struct {
	envErr         string
	initialLoading bool
	compactRule    bool
	compactEditor  bool
	wideRuleReview bool
	stacked        bool
}

func (p *projectPage) envLayoutKey(size ui.Reader[ui.Size]) envLayoutKey {
	p.readProject()
	k := envLayoutKey{
		initialLoading: p.busy && p.env.Project.ID == "",
		stacked:        size.Get().Width < stackedColumns,
	}
	if p.envErr != nil {
		k.envErr = p.envErr.Error()
		return k
	}
	if p.host != nil && p.host.compact {
		k.compactRule = p.rule.open
		k.compactEditor = !p.rule.open && p.editor.open
	}
	k.wideRuleReview = !k.compactRule && !k.compactEditor && p.rule.open && p.rule.review
	return k
}

type variantStatusKey struct {
	checkoutID      string
	checkoutProblem string
	branch          string
	activeName      string
	activeProblem   string
}

func (p *projectPage) variantStatusKey() variantStatusKey {
	p.readProject()
	k := variantStatusKey{
		checkoutID:      p.target.CheckoutID,
		checkoutProblem: p.env.CheckoutProblem,
		branch:          p.env.Branch,
		activeProblem:   p.env.ActiveProblem,
	}
	if p.env.Active != nil {
		k.activeName = p.env.Active.Name
	}
	return k
}

func (p *projectPage) envCardsKey() string {
	p.readProject()
	variants := slices.Sorted(maps.Keys(p.env.Project.Variants))
	if len(variants) == 0 {
		return ""
	}
	var b strings.Builder
	for _, name := range variants {
		b.WriteString(name)
		b.WriteByte('\x00')
		b.WriteString(strings.Join(p.env.Project.Variants[name].BranchPatterns, "\x01"))
		b.WriteByte('\n')
	}
	return b.String()
}

type envInspectorKey struct {
	editorOpen       bool
	editorReview     bool
	editorNewVariant bool
	editorMode       int
	editorVariant    string
	editorName       string
	editorEditing    bool
	editorErr        string
	ruleOpen         bool
	ruleReview       bool
	ruleRemove       bool
	ruleCanonical    string
	ruleErr          string
	actionErr        string
	trustHandoff     bool
	trustRefreshing  bool
	activeVariant    string
	checkoutPath     string
	evidenceLoaded   bool
	shimsKey         string
	trustKey         string
	rulesKey         string
}

func (p *projectPage) envInspectorKey(project app.DesktopProject) envInspectorKey {
	p.readProject()
	if p.host != nil {
		p.host.sig().evidence.Get()
		p.host.sig().snapshot.Get()
	}
	k := envInspectorKey{
		editorOpen:       p.editor.open,
		editorReview:     p.editor.review,
		editorNewVariant: p.editor.newVariant,
		editorMode:       p.editor.mode,
		editorVariant:    p.editor.variant,
		editorName:       p.editor.name,
		ruleOpen:         p.rule.open,
		ruleReview:       p.rule.review,
		ruleRemove:       p.rule.remove,
		ruleCanonical:    p.rule.rule,
		trustHandoff:     p.trustHandoff,
		activeVariant:    p.activeVariant(),
		checkoutPath:     p.checkoutPath(),
		rulesKey:         strings.Join(p.env.Project.AutoExec, "\x00"),
	}
	if p.editor.open {
		_, k.editorEditing = p.envEntries(p.editor.variant)[p.editor.name]
		switch {
		case p.editor.review:
			// Review preview reflects input values directly.
			k.editorName = p.editor.name + "\x00" + p.editor.input + "\x00" + p.editor.entry + "\x00" + p.editor.template
		case !k.editorEditing:
			// While typing a new variable name, keep the editor mounted so
			// unrelated background updates never clear focus or undo history.
			k.editorName = ""
		}
	}
	if p.editor.err != nil {
		k.editorErr = p.editor.err.Error()
	}
	if p.rule.err != nil {
		k.ruleErr = p.rule.err.Error()
	}
	if p.actionErr != nil {
		k.actionErr = p.actionErr.Error()
	}
	if d := p.host; d != nil {
		k.evidenceLoaded = d.evidence.loaded
		k.trustRefreshing = p.trustHandoff && (d.loading || d.err != nil || d.evidence.loading)
		if d.evidence.shimsErr != nil {
			k.shimsKey = "err:" + d.evidence.shimsErr.Error()
		} else {
			var sb strings.Builder
			if d.evidence.shims.Enabled {
				sb.WriteByte('1')
			} else {
				sb.WriteByte('0')
			}
			for _, sh := range d.evidence.shims.Shims {
				sb.WriteByte('|')
				sb.WriteString(sh.Program)
				if sh.Installed {
					sb.WriteByte('I')
				}
				if sh.Routed {
					sb.WriteByte('R')
				}
			}
			k.shimsKey = sb.String()
		}
		if t, ok := p.checkoutTrust(k.checkoutPath); ok {
			var tb strings.Builder
			tb.WriteString(t.Review.Variant)
			tb.WriteByte('\x00')
			tb.WriteString(t.Review.State)
			tb.WriteByte('\x00')
			tb.WriteString(t.Review.EnabledAt)
			tb.WriteByte('\x00')
			tb.WriteString(t.Review.Preview)
			if t.Error != nil {
				tb.WriteByte('\x00')
				tb.WriteString(t.Error.Code)
			}
			for _, ch := range t.Review.Changes {
				tb.WriteByte('\n')
				tb.WriteString(ch.Field)
				tb.WriteByte('=')
				tb.Write(ch.Current)
			}
			k.trustKey = tb.String()
		}
	}
	return k
}

func (p *projectPage) environmentViewScoped(c *ui.Context, size ui.Reader[ui.Size], project app.DesktopProject) {
	ui.DynamicOn(func() envLayoutKey { return p.envLayoutKey(size) }, func(k envLayoutKey) {
		width = size.Peek().Width
		render(c, func() {
			if k.envErr != "" {
				banner(toneBlocked, "The environment is unavailable", "Reread the selected Project and Checkout before writing.", nil)
				projectError(p.envErr)
				return
			}
			if k.initialLoading {
				muted("Reading the environment…")
				return
			}
			if k.compactRule {
				ui.DynamicOn(func() envInspectorKey { return p.envInspectorKey(project) }, func(_ envInspectorKey) {
					render(c, func() { p.ruleEditorView(project) })
				})
				return
			}
			if k.compactEditor {
				ui.DynamicOn(func() envInspectorKey { return p.envInspectorKey(project) }, func(_ envInspectorKey) {
					render(c, func() { p.editorView(project) })
				})
				return
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(sp2), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
					section("Execution environment")
					muted("exec renders the base env, then the variant that applies, into the command's environment. Entries are credential-free templates shared with every device.")
				})
				ui.Button("New variant…").Disabled(p.overlayBusyBinding()).OnClick(act(func() {
					p.openEditor(projectEditor{open: true, mode: editBranches, newVariant: true})
				}))
			})
			ui.DynamicOn(p.variantStatusKey, func(_ variantStatusKey) {
				render(c, p.variantStatus)
			})
			if k.wideRuleReview {
				ui.DynamicOn(func() envInspectorKey { return p.envInspectorKey(project) }, func(_ envInspectorKey) {
					render(c, func() { p.ruleReviewLayout(project) })
				})
				return
			}
			managementColumns(func() {
				ui.DynamicOn(p.envCardsKey, func(_ string) {
					render(c, func() {
						p.envCard("")
						for _, name := range slices.Sorted(maps.Keys(p.env.Project.Variants)) {
							p.envCard(name)
						}
					})
				})
			}, func() {
				ui.DynamicOn(func() envInspectorKey { return p.envInspectorKey(project) }, func(_ envInspectorKey) {
					render(c, func() {
						switch {
						case p.editor.open:
							p.editorView(project)
						case p.rule.open:
							p.ruleEditorView(project)
						default:
							p.trustPanel()
							p.rulesPanel()
						}
					})
				})
			})
		})
	})
}

func (p *projectPage) environmentView() {
	project := p.currentProject()
	if project == nil {
		return
	}
	if p.host != nil && p.host.compact {
		if p.rule.open {
			p.ruleEditorView(*project)
			return
		}
		if p.editor.open {
			p.editorView(*project)
			return
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(sp2), s.Align(s.Center)).Children(func() {
		ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
			section("Execution environment")
			muted("exec renders the base env, then the variant that applies, into the command's environment. Entries are credential-free templates shared with every device.")
		})
		ui.Button("New variant…").Disabled(p.overlayBusyBinding()).OnClick(act(func() {
			p.openEditor(projectEditor{open: true, mode: editBranches, newVariant: true})
		}))
	})
	p.variantStatus()
	if p.rule.open && p.rule.review {
		p.ruleReviewLayout(*project)
		return
	}
	managementColumns(func() {
		p.envCard("")
		for _, name := range slices.Sorted(maps.Keys(p.env.Project.Variants)) {
			p.envCard(name)
		}
	}, func() {
		switch {
		case p.editor.open:
			p.editorView(*project)
		case p.rule.open:
			p.ruleEditorView(*project)
		default:
			p.trustPanel()
			p.rulesPanel()
		}
	})
}

// variantStatus states the branch read and the variant exec applies there.
func (p *projectPage) variantStatus() {
	if p.env.ActiveProblem == "ambiguous-variant" {
		banner(toneAttention, "Several variants match branch "+p.env.Branch,
			"exec stops with ambiguous-variant here until --variant names one or the branch patterns stop overlapping.", nil)
	}
	card().Children(func() {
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
		kvGrid([]kvRow{{k: "Branch here", v: branch}, {k: "Variant exec applies", v: active}})
	})
}

func (p *projectPage) envCard(variant string) {
	scope, ref := envScopeLabel(variant), envScopeRef(variant)
	rowsMemo := ui.NewMemoFunc(func() []envEntryRow {
		p.readProject()
		return p.sortedEnvRows(variant)
	}, slices.Equal)
	card().Children(func() {
		sub := "Rendered for every branch"
		if variant != "" {
			sub = "Only with --variant " + variant
			if patterns := p.env.Project.Variants[variant].BranchPatterns; len(patterns) > 0 {
				sub = "Branches " + strings.Join(patterns, ", ") + " · or --variant " + variant
			}
		}
		ui.Row().Style(s.Width(s.Fill), s.Gap(sp2), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(func() {
				cardHeader(icSliders, scope, sub, nil)
			})
			if variant != "" {
				ui.Show(func() bool {
					p.readProject()
					return variant == p.activeVariant()
				}, func() {
					pill(toneAccent, "Applies here")
				})
			}
		})
		ui.Column().Style(s.Width(s.Fill)).Children(func() {
			ui.Show(func() bool { return len(rowsMemo.Get()) == 0 }, func() {
				muted("No entries.")
			})
			ui.List(rowsMemo, func(r envEntryRow) string { return r.name }, func(r envEntryRow, row ui.ListRow) {
				ui.Row().Style(
					s.Width(s.Fill), s.Gap(sp3), s.Padding(sp2, 0), s.Align(s.Center),
					s.BorderColor(tk.Border),
					s.When(func() bool { return row.Index() > 0 }, s.BorderWidth(1, 0, 0, 0)),
				).Children(func() {
					mono(r.name).Style(s.Width(170), s.NoShrink(true), s.NoWrap(true), s.Ellipsis("…"))
					mono(r.value).Style(s.Grow(1), s.MinWidth(0)).TruncateMiddle().Tooltip(r.value)
					ui.Button("Edit…").Label("Edit " + r.name + " in " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() {
						p.openEditor(projectEditor{open: true, mode: editEntry, variant: r.variant, name: r.name, input: r.value})
					}))
					ui.Button("Remove…").Label("Remove " + r.name + " from " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() {
						p.openEditor(projectEditor{open: true, mode: removeEntry, variant: r.variant, name: r.name, review: true})
					}))
				})
			}).RowStyle(s.Radius(0)).EstimatedRowHeight(44).MadeWhileShown(func(envEntryRow) bool { return true }).
				RowLabel(func(r envEntryRow) string { return r.name }).
				Label(scope + " entries").
				Style(s.Width(s.Fill))
		})
		ui.Row().Style(s.Gap(sp2), s.Wrap(true)).Children(func() {
			ui.Button("Add entry…").Label("Add entry to " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() {
				p.openEditor(projectEditor{open: true, mode: editEntry, variant: variant})
			}))
			if variant == "" {
				return
			}
			ui.Button("Branch patterns…").Label("Branch patterns of " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() {
				p.openEditor(projectEditor{open: true, mode: editBranches, variant: variant,
					input: strings.Join(p.env.Project.Variants[variant].BranchPatterns, ", ")})
			}))
			ui.Button("Remove variant…").Label("Remove " + ref).Disabled(p.overlayBusyBinding()).OnClick(act(func() {
				p.openEditor(projectEditor{open: true, mode: removeVariant, variant: variant, review: true})
			}))
		})
	})
}

// overlayCard previews what context inject prints for this Checkout.
func (p *projectPage) overlayCard() {
	card().Children(func() {
		cardHeader(icFile, "Private AGENTS.md overlay", "Offline preview from ctxferry context inject. Managed hooks can refresh it at session start when auto-sync is on.", nil)
		if len(p.env.Overlay.Overlays) == 0 {
			muted("No overlay documents apply. An overlay document is injected whole for its scope; other documents stay retrievable by name.")
		} else {
			ui.Text("Overlay documents, in injection order").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
		}
		p.overlayList()
		if d := p.host; d != nil {
			ui.Divider()
			ui.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				ico(icPuzzle, 14, tk.Muted)
				text := "No plugin is active here."
				if names := p.env.Overlay.Plugins; len(names) > 0 {
					text = "Plugins active here: " + strings.Join(names, ", ") + "."
				}
				body(text).Style(s.Grow(1), s.Shrink(1))
				linkButton("Plugins", icArrowR).Style(s.NoShrink(true)).OnClick(act(func() {
					d.crossLink(desktopRoute{Page: pagePlugins, ProjectID: p.target.ProjectID})
				}))
			})
		}
		if p.env.Overlay.Markdown != "" {
			ui.Divider()
			ui.Text("Injected Markdown").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
			ui.ScrollView().Style(s.Height(260), s.Width(s.Fill), s.Background(tk.Sunken), s.Radius(radiusControl)).Label("Injected Markdown").Children(func() {
				mono(p.env.Overlay.Markdown).Multiline(true).Selectable().Style(s.Padding(sp2))
			})
		}
		if d := p.host; d != nil {
			ui.Divider()
			muted("Print the overlay as a session hook does:")
			d.commandBlock(desktopCommand(d.core.DataDir, "context", "inject"), false)
		}
	})
}

func (p *projectPage) editorView(project app.DesktopProject) {
	e := &p.editor
	if !e.open {
		return
	}
	if !e.review {
		card().Children(func() {
			switch e.mode {
			case editBranches:
				title := "Branch patterns · " + envScopeLabel(e.variant)
				if e.newVariant {
					title = "New variant"
				}
				cardHeader(icLayers, title, "Project "+project.Slug+" · shared with every device", nil)
				if e.newVariant {
					textInput(&e.variant, "project_env.e.variant").Placeholder("dameng").Label("Variant name").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
				}
				textInput(&e.input, "project_env.e.input").Placeholder("dameng/*, release/*").Label("Branch patterns").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
				muted("Comma-separated globs. exec applies the variant on a matching branch; without patterns it applies only with --variant.")
				if e.newVariant {
					textInput(&e.entry, "project_env.e.entry").Placeholder("LOG_LEVEL").Label("First entry name").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
					textInput(&e.template, "project_env.e.template").Placeholder("debug").Label("First entry template").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
				}
				live(func() {
					if p.variantWouldVanish() {
						muted("A variant needs branch patterns or at least one entry; one with neither is removed.")
					}
				})
				p.editorActions("Review change", func() bool {
					return p.variantWouldVanish() || (e.newVariant && strings.TrimSpace(e.variant) == "")
				}, func() { e.review, e.err = true, nil })
			default:
				title := "Add an entry · " + envScopeLabel(e.variant)
				known := p.envEntries(e.variant)
				_, editing := known[e.name]
				if editing {
					title = "Edit " + e.name + " · " + envScopeLabel(e.variant)
				}
				cardHeader(icSliders, title, "Project "+project.Slug+" · shared with every device", nil)
				if !editing {
					textInput(&e.name, "project_env.e.name").Placeholder("DATABASE_URL").Label("Variable name").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
				}
				textInput(&e.input, "project_env.e.input").Placeholder("{{res.db.url}}").Label("Template").Style(s.Width(s.Fill)).Disabled(p.busyBinding())
				muted("Literal text, or templates {{res.<resource>.<field>}} and {{secret.<alias>}}. Fields: " + strings.Join(resourceTemplateFields, " ") + " attr.<key>. Secret values never enter the env; exec resolves them on this device.")
				p.editorActions("Review change", func() bool { return strings.TrimSpace(e.name) == "" }, func() { e.review, e.err = true, nil })
			}
		})
		return
	}
	stackedPreviewPanel("Review: "+strings.ToLower(p.editorAction()), "Project "+project.Slug+" · "+envScopeLabel(e.variant), p.editorEffects(), func() {
		// The compact layout puts these actions in its bottom bar.
		if p.host == nil || !p.host.compact {
			p.editorActions(p.editorAction(), never, p.applyChange)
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

// closeEditor dismisses the env editor and retries any deferred Project
// refresh that completed while the editor was open.
func (p *projectPage) closeEditor() {
	p.editor.open = false
	if p.host != nil && p.host.route.Page == pageProjects {
		p.host.syncProjectPage()
	}
}

// editorActions are the editor's Cancel and its action, which disabled,
// following the fields as they are typed, holds back.
func (p *projectPage) editorActions(label string, disabled func() bool, action func()) {
	if p.editor.err != nil {
		projectError(p.editor.err)
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(sp2), s.Justify(s.End)).Children(func() {
		ui.Button("Cancel").Disabled(p.busyBinding()).OnClick(act(p.closeEditor))
		ui.PrimaryButton(label).Disabled(typed(func() bool {
			p.readProject()
			return disabled() || p.busy
		})).OnClick(act(action))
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

func (p *projectPage) envReceiptView() {
	r := p.receipt
	if r == nil || r.target != p.target {
		return
	}
	published, publication, t := "Not yet", "Queued locally; only a confirmed sync publishes it", tonePending
	if !r.receipt.Changed {
		published, publication, t = "Not applicable", "Nothing changed", toneNeutral
	}
	receiptPanel(receipt{
		heading: r.summary,
		rows: []kvRow{
			{k: "Project", v: r.receipt.Project.Slug},
			{k: "Scope", v: envScopeLabel(r.receipt.Variant)},
			{k: "Applies to", v: "Every device and Checkout of this Project"},
			{k: "Record ID", v: r.receipt.Project.ID, mono: true},
		},
		ev: evidence{
			written: "Saved " + r.written.Local().Format("15:04:05"), writtenDetail: r.receipt.Project.ID,
			readFn: func() string {
				p.readProject()
				if r.read.IsZero() {
					return "Reload pending"
				}
				return "Reread " + r.read.Local().Format("15:04:05")
			},
			readDetail: "Env and overlay reloaded for the same Project and Checkout",
			published:  published, pubDetail: publication, pubTone: t,
		},
	})
}
