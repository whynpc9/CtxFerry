package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// Auto-exec rules and execution trust in Project · Environment (ADR 0004).

type ruleEditor struct {
	open, review, remove bool
	input                string
	rule                 string   // canonical rule, once checked
	rules                []string // the rules after the change
	err                  error
}

type ruleReceipt struct {
	target   projectTarget
	remove   bool
	receipt  app.AutoExecReceipt
	written  time.Time
	readBack *bool
}

func (p *projectPage) checkRule() {
	e := &p.rule
	e.rule, e.rules, e.err = app.PlanAutoExec(p.env.Project.AutoExec, strings.Fields(e.input), e.remove)
	e.review = e.err == nil
}

// shimFor is this device's shim evidence for a rule's program.
func (d *desktop) shimFor(rule string) (app.ShimEntry, bool) {
	program, _, _ := strings.Cut(rule, " ")
	for _, s := range d.evidence.shims.Shims {
		if s.Program == program {
			return s, true
		}
	}
	return app.ShimEntry{}, false
}

func (d *desktop) ruleShimChip(rule string) {
	s := d.evidence.shims
	shim, ok := d.shimFor(rule)
	switch {
	case d.evidence.shimsErr != nil || !d.evidence.loaded:
		chip(toneUnknown, icRoute, "Shim unknown")
	case !s.Enabled:
		chip(toneNeutral, icRoute, "No shim · disabled")
	case !ok || !shim.Installed:
		chip(toneAttention, icRoute, "No shim")
	case shim.Routed:
		chipRouted()
	default:
		chipNotRout()
	}
}

// ruleMatches describes what a rule matches: the rule and the rule with
// more arguments, never a different subcommand or an absolute path.
func ruleMatches(rule string) (matches, misses string) {
	words := strings.Fields(rule)
	matches = rule + " · " + rule + " --more-args"
	if len(words) > 1 {
		misses = words[0] + " <another subcommand> · "
	}
	return matches, misses + "/abs/path/" + words[0] + ", which skips a shim"
}

func (p *projectPage) rulesPanel() {
	d := p.host
	rules := p.env.Project.AutoExec
	panel(icRoute, "Auto-exec rules", "Shared · in every variant's reviewed definition · "+strconv.Itoa(len(rules))+" of 32", func() {
		ui.Button("Add rule…").Disabled(func() bool {
			p.readProject()
			return p.overlayBusy() || len(p.env.Project.AutoExec) >= 32
		}).OnClick(act(func() {
			p.rule = ruleEditor{open: true}
		}))
	}, func() {
		if len(rules) == 0 {
			muted("No rules. A rule makes a bare command, such as dotnet test, run through exec with this Project's env when shims are enabled.")
		}
		for _, rule := range rules {
			rule := rule
			matches, _ := ruleMatches(rule)
			well().Children(func() {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					mono(rule).Style(style.FontWeight(600), style.Grow(1))
					if d != nil {
						d.ruleShimChip(rule)
					}
					quietIcon(icTrash, "Remove rule "+rule+"…").OnClick(act(func() {
						if !p.overlayBusy() {
							p.rule = ruleEditor{open: true, remove: true, input: rule}
							p.checkRule()
						}
					}))
				})
				muted("Matches " + matches)
			})
		}
		if d != nil && len(rules) > 0 {
			if !d.evidence.shims.Enabled {
				note("Routed is read in the desktop's environment. Shims are disabled on " + d.data.Device.Name + ", so bare commands run without the Project's env.")
			} else {
				note("Routed is read in the desktop's environment, which can differ from a terminal's.")
			}
		}
	})
}

// ruleEditorView is the rule input with the core's checks, then the review.
// Wide windows lay the review out beside the input (frame 07); compact
// collapses the checked input to one row above it (frame C2).
func (p *projectPage) ruleEditorView(project app.DesktopProject) {
	d := p.host
	if d != nil && d.compact && p.rule.review {
		p.ruleSummaryRow()
		p.ruleReviewView(project)
		return
	}
	if !p.rule.remove {
		p.ruleInputView()
	}
	p.ruleReviewView(project)
}

// ruleReviewLayout is the wide review: input and trust after saving on the
// left, the preview on the right.
func (p *projectPage) ruleReviewLayout(project app.DesktopProject) {
	split(1, 1.8, func() {
		stack(sp3, func() {
			if !p.rule.remove {
				p.ruleInputView()
			}
			p.trustAfterSaving(project)
		})
		stack(sp3, func() { p.ruleReviewView(project) })
	})
}

func (p *projectPage) ruleInputView() {
	e := &p.rule
	panel(icRoute, "Add auto-exec rule", "Shared · "+strconv.Itoa(len(p.env.Project.AutoExec))+" of 32 rules today", nil, func() {
		ui.Text("Program and leading arguments").Style(style.FontSize(fsMeta), style.FontWeight(600)).AccessHidden(true) // the field carries the name
		textInput(&e.input, "project_rules.e.input").Placeholder("dotnet test").Label("Program and leading arguments").Style(style.Width(style.Fill), style.Font(fontMono)).
			Disabled(p.busyBinding()).OnChange(typing(func() bool {
			stale := e.review || e.err != nil
			e.review, e.err = false, nil
			return stale
		}))
		if e.err != nil {
			workMessage("Refused before review", e.err)
		}
		if e.review && e.err == nil {
			for _, check := range p.ruleChecks() {
				ui.Row().Key(check).Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					ico(icCheck, 13, tk.Ok)
					muted(check)
				})
			}
		} else {
			note("1–8 words without whitespace; the first a program name, not a path; at most 32 rules per Project.")
		}
		if !e.review {
			ui.Row().Style(style.Gap(sp2)).Children(func() {
				ui.Button("Cancel").OnClick(act(func() { p.rule = ruleEditor{} }))
				legiblePrimary(ui.PrimaryButton("Review"), typed(func() bool {
					p.readProject()
					return strings.TrimSpace(e.input) == "" || p.busy
				})).OnClick(act(p.checkRule))
			})
		}
	})
}

// ruleChecks are the checks the core passed, in words.
func (p *projectPage) ruleChecks() []string {
	words := strings.Fields(p.rule.rule)
	if len(words) == 0 {
		return nil
	}
	return []string{
		strconv.Itoa(len(words)) + " words of 1–8, none with whitespace",
		words[0] + " is a program name, not a path",
		"Rule " + strconv.Itoa(len(p.rule.rules)) + " of at most 32 for " + p.currentSlug(),
	}
}

func (p *projectPage) currentSlug() string {
	if project := p.currentProject(); project != nil {
		return project.Slug
	}
	return ""
}

// ruleSummaryRow is the checked rule on one row, for compact review.
func (p *projectPage) ruleSummaryRow() {
	e := &p.rule
	title := "New auto-exec rule"
	if e.remove {
		title = "Remove auto-exec rule"
	}
	card().Children(func() {
		ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
			ico(icRoute, 16, tk.Accent)
			ui.Text(title).Style(style.FontWeight(600))
			ui.Text(e.rule).Style(style.Font(fontMono), style.Padding(4, sp2), style.Radius(radiusControl), style.Background(tk.Sunken))
			if !e.remove {
				ico(icCheck, 13, tk.Ok)
				muted(strconv.Itoa(len(strings.Fields(e.rule))) + " words · a program name, not a path · rule " + strconv.Itoa(len(e.rules)) + " of 32")
				ui.Spacer()
				linkButton("Edit rule", icPencil).Disabled(p.busyBinding()).OnClick(act(func() { e.review = false }))
			}
		})
	})
}

// trustAfterSaving lists this Project's trust records on this device and
// which of them the change sends back to review.
func (p *projectPage) trustAfterSaving(project app.DesktopProject) {
	d := p.host
	name := "this device"
	if d != nil && d.data.Device.Name != "" {
		name = d.data.Device.Name
	}
	panel(icShield, "Trust on "+name+" after saving", "", nil, func() {
		if d == nil || !d.evidence.loaded {
			muted("Reading trust…")
			return
		}
		n := 0
		for _, t := range d.evidence.trust {
			if t.ProjectID != project.ID {
				continue
			}
			n++
			ui.Row().Key(t.Path+t.Review.Variant).Style(style.Gap(sp3), style.Align(style.Center)).Children(func() {
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(1)).Children(func() {
					ui.Text(runVariant(t.Review.Variant)).Style(style.FontWeight(600))
					detail := t.Path
					if t.Review.EnabledAt != "" {
						detail += " · enabled " + workTime(t.Review.EnabledAt)
					}
					cut(muted(detail)).Style(style.MinWidth(0))
				})
				switch {
				case t.Error != nil:
					pill(toneUnknown, "Unknown")
				case t.Review.EnabledAt != "":
					chip(toneAttention, icShield, "Will need review")
				default:
					chip(toneNeutral, icShield, "Not enabled")
				}
			})
		}
		if n == 0 {
			muted("No Checkout of " + project.Slug + " on this device.")
		}
	})
}

// ruleReviewView is the preview of a checked rule change.
func (p *projectPage) ruleReviewView(project app.DesktopProject) {
	d := p.host
	e := &p.rule
	if !e.review {
		return
	}
	verb, prep := "Add", " to "
	if e.remove {
		verb, prep = "Remove", " from "
	}
	matches, misses := ruleMatches(e.rule)
	variants := slices.Sorted(maps.Keys(p.env.Project.Variants))
	affected := strings.Join(append(variants, "no variant"), ", ")
	var trust []app.CheckoutTrust
	if d != nil {
		trust = d.evidence.trust
	}
	trustHere := trustAffected(trust, project.ID)
	shims, shimsTarget := "Unknown on this device.", "Shims on this device"
	if d != nil && d.data.Device.Name != "" {
		shimsTarget = "Shims on " + d.data.Device.Name
	}
	if d != nil && d.evidence.loaded && d.evidence.shimsErr == nil {
		switch {
		case !d.evidence.shims.Enabled:
			shims = "Disabled. Bare commands stay unchanged until shims are enabled. Devices with shims disabled are unaffected for bare commands."
		case e.remove:
			shims = "Enabled. The shim is removed when no rule names its program, and the shims are refreshed to point at the ctxferry CLI."
		default:
			shims = "Enabled. Saving refreshes the shims; each points at the ctxferry CLI, never at the desktop."
		}
	}
	effects := []effect{}
	if !e.remove {
		effects = append(effects, effect{t: toneOk, target: "Matches", detail: matches}, effect{t: toneNeutral, target: "Does not match", detail: misses})
	}
	effects = append(effects,
		effect{t: toneAttention, target: "Affected definitions", detail: "Every variant: " + affected + ". A rule change affects all of them."},
		effect{t: toneAttention, target: "Trust on every device", detail: "Each device that enabled an affected definition stops delivering secrets until trust is enabled again. " + trustHere},
		effect{t: toneNeutral, target: shimsTarget, detail: shims},
		effect{t: tonePending, target: "Sync", detail: "Saved here, then queued until a sync confirms publication."},
	)
	previewPanelWith(verb+" rule "+e.rule+prep+project.Slug,
		"Shared write. Rules after the change: "+valueOr(strings.Join(e.rules, ", "), "none")+" ("+strconv.Itoa(len(e.rules))+" of 32).", effects, nil, func() {
			if p.actionErr != nil {
				projectError(p.actionErr)
			}
			if d == nil || !d.compact { // compact pins these in its action bar
				reviewFooter("Cancel writes nothing.", "Cancel", verb+" rule", p.busyBinding(), func() { p.rule = ruleEditor{} }, p.applyRule)
			}
		}, effectRows)
}

func (p *projectPage) applyRule() {
	e := p.rule
	target, cwd := p.target, p.selectedCheckoutDir()
	p.actionErr = nil
	p.work(func() func() {
		receipt, err := p.core.ChangeAutoExec(p.ctx, target.ProjectID, cwd, strings.Fields(e.rule), e.remove)
		return func() {
			if err != nil {
				// Reread before offering a retry.
				p.actionErr = err
				p.readSelection()
				return
			}
			p.rule = ruleEditor{}
			p.ruleReceipt = &ruleReceipt{target: target, remove: e.remove, receipt: receipt, written: time.Now()}
			p.readSelection()
			if p.host != nil {
				p.host.refresh()
			}
		}
	})
}

// ruleReceiptView reports Written, Read back and Sync, then the shim
// refresh as a separate outcome.
func (p *projectPage) ruleReceiptView() {
	r := p.ruleReceipt
	rec := r.receipt
	verb := "Added"
	if r.remove {
		verb = "Removed"
	}
	readStatus := func() (string, string) {
		p.readProject()
		if !p.busy && p.env.Project.ID == r.target.ProjectID {
			present := slices.Contains(p.env.Project.AutoExec, rec.Rule)
			if present != r.remove {
				return "Confirmed", "The reread Project " + map[bool]string{true: "no longer has", false: "has"}[r.remove] + " the rule."
			}
			return "Different", "The reread Project does not match the write. Refresh before changing it again."
		}
		return "Pending", "Rereading the Project…"
	}
	pubTone, published, pubDetail := tonePending, "Queued", "Waiting for a confirmed sync."
	if !rec.Changed {
		pubTone, published, pubDetail = toneNeutral, "Nothing to publish", "The rule was already in that state."
	}
	t := toneOk
	if rec.ShimError != nil {
		t = toneAttention
	}
	card().Children(func() {
		receiptOverline(t, rec.Project.Slug+" · "+r.written.Local().Format("15:04:05"))
		strong(verb + " rule " + rec.Rule)
		evidenceList(evidence{
			written: "Saved locally", writtenDetail: "Rules now: " + valueOr(strings.Join(rec.AutoExec, ", "), "none"),
			readFn:       func() string { s, _ := readStatus(); return s },
			readDetailFn: func() string { _, d := readStatus(); return d },
			published:    published, pubDetail: pubDetail, pubTone: pubTone,
		})
		switch {
		case rec.ShimError != nil:
			toneNote(toneAttention, "Shims not refreshed · "+rec.ShimError.Code, rec.ShimError.Message+" The rule is saved either way.")
			if d := p.host; d != nil {
				d.commandBlock(desktopCommand(d.core.DataDir, "shim", "enable"), true)
			}
		case rec.Shims != nil:
			fact("Shim refresh", func() { pill(toneOk, "Refreshed") }, "Shims in "+rec.Shims.Dir+" point at the ctxferry CLI.")
		default:
			fact("Shim refresh", func() { pill(toneNeutral, "Not needed") }, "Shims are disabled on this device.")
		}
		ui.Button("Dismiss").Style(style.AlignSelf(style.Start)).OnClick(act(func() { p.ruleReceipt = nil }))
	})
}

// trustPanel is execution trust for the selected Checkout's repository and
// variant, read from trust preview. It applies only to commands that
// deliver secrets.
func (p *projectPage) trustPanel() {
	d := p.host
	if d == nil {
		return
	}
	variant := "base env"
	if v := p.env.Active; v != nil {
		variant = v.Name
	}
	path := p.checkoutPath()
	panel(icShield, "Trust · "+variant, "This device · selected repository", func() {
		linkButton("Approvals", icArrowR).OnClick(act(func() { d.openApprovals(d.route.ProjectID) }))
	}, func() {
		if path == "" {
			note("Choose a Checkout: trust is enabled per repository and variant.")
			return
		}
		t, ok := p.checkoutTrust(path)
		switch {
		case !d.evidence.loaded:
			muted("Reading trust…")
			return
		case !ok:
			note("No trust preview for this Checkout. Refresh to read it.")
			return
		case t.Error != nil:
			workMessage("Trust could not be previewed", t.Error)
			return
		}
		r := t.Review
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
			trustChip(t)
			if r.EnabledAt != "" {
				subtle("enabled " + workTime(r.EnabledAt))
			}
		})
		switch r.State {
		case "not-required":
			note("This variant's env and bindings deliver no secrets, so no trust is needed. Commands run with the env as rendered.")
			return
		case "enabled":
			note("This definition is trusted. Changes to its env, bindings or rules require another review.")
		case "not-enabled":
			note("Commands that deliver secrets are refused here until trust is enabled. Commands that deliver none are unaffected; a binding used only by exec --use still counts.")
		case "execution-definition-changed":
			card().Style(style.Padding(0), style.Overflow(style.Clip)).Children(func() {
				table([]tcol{{head: "CHANGED FIELD", width: 120}, {head: "ENABLED"}, {head: "NOW"}}, len(r.Changes), -1, nil, nil, func(i, col int) {
					ch := r.Changes[i]
					switch col {
					case 0:
						mono(ch.Field)
					case 1:
						cut(monoMuted(compactJSON(ch.Enabled)))
					case 2:
						cut(mono(compactJSON(ch.Current)))
					}
				})
			})
			body("Commands that deliver secrets are refused until trust is enabled again. Removing the change instead restores the enabled definition.")
		}
		if r.State != "enabled" {
			if !p.trustHandoff {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
					iconButton(icTerminal, "Review and enable…", true).OnClick(act(func() { p.trustHandoff = true }))
					ui.Spacer()
					subtle("Terminal handoff")
				})
			} else {
				d.trustHandoffBody(path, r)
			}
		}
		if confirmEachRun(r) {
			ui.Divider()
			strong("Confirm each run")
			muted("For these bindings, trust alone cannot release secrets. Open Approvals to review the command or set up a terminal watcher or agent dialog.")
		}
	})
}

func (d *desktop) trustHandoffBody(path string, r app.ExecutionReview) {
	if d.err != nil || d.loading || d.evidence.loading || r.Preview == "" || path == "" {
		muted("Refresh the local view before enabling trust.")
		return
	}
	args, enable := trustArgs(r.Variant, r.Preview)
	if r.Definition != nil && r.Definition.ProjectID != "" {
		args = append(args, "--project", r.Definition.ProjectID)
		enable = append(enable, "--project", r.Definition.ProjectID)
	}
	// Both entry points already show the Checkout. Keep each step's
	// instruction beside its own Copy button, with the directory in the command.
	d.labeledCommand("1. Preview the definition in your terminal", cdCommand(path, desktopCommand(d.core.DataDir, args...)), true)
	d.labeledCommand("2. Enable only if the preview matches this definition", cdCommand(path, desktopCommand(d.core.DataDir, enable...)), false)
	d.afterRun("Refresh after enabling or if the preview is stale.")
}

func confirmEachRun(r app.ExecutionReview) bool {
	if r.Definition == nil {
		return false
	}
	return slices.ContainsFunc(r.Definition.Bindings, func(b app.ReviewedBinding) bool { return b.TrustMode == "confirm-each-run" })
}

func compactJSON(raw []byte) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return "none"
	}
	return strings.NewReplacer(`"`, "", "[", "", "]", "", ",", ", ").Replace(s)
}

// trustArgs are the trust preview and trust enable handoffs for a variant.
func trustArgs(variant, preview string) (previewArgs, enableArgs []string) {
	previewArgs = []string{"trust", "preview"}
	enableArgs = []string{"trust", "enable", "--preview", preview}
	if variant != "" {
		previewArgs = append(previewArgs, "--variant", variant)
		enableArgs = append(enableArgs, "--variant", variant)
	}
	return previewArgs, enableArgs
}

// trustAffected names this device's trust records a rule change sends back
// to review: every record that was enabled, including one already changed.
func trustAffected(trust []app.CheckoutTrust, projectID string) string {
	var enabled []string
	for _, t := range trust {
		if t.ProjectID == projectID && t.Error == nil && t.Review.EnabledAt != "" {
			enabled = append(enabled, runVariant(t.Review.Variant)+", enabled "+workTime(t.Review.EnabledAt))
		}
	}
	if len(enabled) == 0 {
		return "No Checkout on this device has trust enabled for this Project."
	}
	return "Here: " + strings.Join(enabled, "; ") + " will need review."
}
