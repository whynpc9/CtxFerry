package main

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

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

func (d *desktop) ruleShimChip(c *ui.Context, rule string) {
	s := d.evidence.shims
	shim, ok := d.shimFor(rule)
	switch {
	case d.evidence.shimsErr != nil || !d.evidence.loaded:
		chip(c, toneUnknown, icRoute, "Shim unknown")
	case !s.Enabled:
		chip(c, toneNeutral, icRoute, "No shim · disabled")
	case !ok || !shim.Installed:
		chip(c, toneAttention, icRoute, "No shim")
	case shim.Routed:
		chipRouted(c)
	default:
		chipNotRout(c)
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

func (p *projectPage) rulesPanel(c *ui.Context) {
	d := p.host
	rules := p.env.Project.AutoExec
	panel(c, icRoute, "Auto-exec rules", "Shared · in every variant's reviewed definition · "+strconv.Itoa(len(rules))+" of 32", func() {
		ui.Button(c, "Add rule…").Disabled(p.overlayBusy() || len(rules) >= 32).OnClick(func() {
			p.rule = ruleEditor{open: true}
		})
	}, func() {
		if len(rules) == 0 {
			muted(c, "No rules. A rule makes a bare command, such as dotnet test, run through exec with this Project's env when shims are enabled.")
		}
		for _, rule := range rules {
			rule := rule
			matches, _ := ruleMatches(rule)
			well(c.Key(rule)).Children(func() {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					mono(c, rule).FontWeight(600).Grow(1)
					if d != nil {
						d.ruleShimChip(c, rule)
					}
					quietIcon(c, icTrash, "Remove rule "+rule+"…").OnClick(func() {
						if !p.overlayBusy() {
							p.rule = ruleEditor{open: true, remove: true, input: rule}
							p.checkRule()
						}
					})
				})
				muted(c, "Matches "+matches)
			})
		}
		if d != nil && len(rules) > 0 {
			if !d.evidence.shims.Enabled {
				note(c, "Routed is read in the desktop's environment. Shims are disabled on "+d.data.Device.Name+", so bare commands run without the Project's env.")
			} else {
				note(c, "Routed is read in the desktop's environment, which can differ from a terminal's.")
			}
		}
	})
}

// ruleEditorView is the rule input with the core's checks, then the review.
// Wide windows lay the review out beside the input (frame 07); compact
// collapses the checked input to one row above it (frame C2).
func (p *projectPage) ruleEditorView(c *ui.Context, project app.DesktopProject) {
	d := p.host
	if d != nil && d.compact && p.rule.review {
		p.ruleSummaryRow(c)
		p.ruleReviewView(c, project)
		return
	}
	if !p.rule.remove {
		p.ruleInputView(c)
	}
	p.ruleReviewView(c, project)
}

// ruleReviewLayout is the wide review: input and trust after saving on the
// left, the preview on the right.
func (p *projectPage) ruleReviewLayout(c *ui.Context, project app.DesktopProject) {
	split(c, 1, 1.8, func() {
		stack(c, sp3, func() {
			if !p.rule.remove {
				p.ruleInputView(c)
			}
			p.trustAfterSaving(c, project)
		})
		stack(c, sp3, func() { p.ruleReviewView(c, project) })
	})
}

func (p *projectPage) ruleInputView(c *ui.Context) {
	e := &p.rule
	panel(c, icRoute, "Add auto-exec rule", "Shared · "+strconv.Itoa(len(p.env.Project.AutoExec))+" of 32 rules today", nil, func() {
		ui.Text(c, "Program and leading arguments").FontSize(fsMeta).FontWeight(600).AccessHidden(true) // the field carries the name
		ui.TextInput(c, &e.input).Label("Program and leading arguments").Placeholder("dotnet test").FillWidth().Font(fontMono).
			Disabled(p.busy).OnChange(func() { e.review, e.err = false, nil })
		if e.err != nil {
			workMessage(c, "Refused before review", e.err)
		}
		if e.review && e.err == nil {
			for _, check := range p.ruleChecks() {
				ui.Row(c.Key(check)).Gap(sp2).AlignItems(ui.Center).Children(func() {
					ico(c, icCheck, 13, tk.Ok)
					muted(c, check)
				})
			}
		} else {
			note(c, "1–8 words without whitespace; the first a program name, not a path; at most 32 rules per Project.")
		}
		if !e.review {
			ui.Row(c).Gap(sp2).Children(func() {
				ui.Button(c, "Cancel").OnClick(func() { p.rule = ruleEditor{} })
				legiblePrimary(ui.PrimaryButton(c, "Review"), strings.TrimSpace(e.input) == "" || p.busy).OnClick(p.checkRule)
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
func (p *projectPage) ruleSummaryRow(c *ui.Context) {
	e := &p.rule
	title := "New auto-exec rule"
	if e.remove {
		title = "Remove auto-exec rule"
	}
	card(c).Children(func() {
		ui.Row(c).Gap(sp3).AlignItems(ui.Center).Wrap().Children(func() {
			ico(c, icRoute, 16, tk.Accent)
			ui.Text(c, title).FontWeight(600)
			ui.Text(c, e.rule).Font(fontMono).Padding(4, sp2).Radius(radiusControl).Background(tk.Sunken)
			if !e.remove {
				ico(c, icCheck, 13, tk.Ok)
				muted(c, strconv.Itoa(len(strings.Fields(e.rule)))+" words · a program name, not a path · rule "+strconv.Itoa(len(e.rules))+" of 32")
				ui.Spacer(c)
				linkButton(c, "Edit rule", icPencil).Disabled(p.busy).OnClick(func() { e.review = false })
			}
		})
	})
}

// trustAfterSaving lists this Project's trust records on this device and
// which of them the change sends back to review.
func (p *projectPage) trustAfterSaving(c *ui.Context, project app.DesktopProject) {
	d := p.host
	name := "this device"
	if d != nil && d.data.Device.Name != "" {
		name = d.data.Device.Name
	}
	panel(c, icShield, "Trust on "+name+" after saving", "", nil, func() {
		if d == nil || !d.evidence.loaded {
			muted(c, "Reading trust…")
			return
		}
		n := 0
		for _, t := range d.evidence.trust {
			if t.ProjectID != project.ID {
				continue
			}
			n++
			ui.Row(c.Key(t.Path + t.Review.Variant)).Gap(sp3).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, runVariant(t.Review.Variant)).FontWeight(600)
					detail := t.Path
					if t.Review.EnabledAt != "" {
						detail += " · enabled " + workTime(t.Review.EnabledAt)
					}
					cut(muted(c, detail)).MinWidth(0)
				})
				switch {
				case t.Error != nil:
					pill(c, toneUnknown, "Unknown")
				case t.Review.EnabledAt != "":
					chip(c, toneAttention, icShield, "Will need review")
				default:
					chip(c, toneNeutral, icShield, "Not enabled")
				}
			})
		}
		if n == 0 {
			muted(c, "No Checkout of "+project.Slug+" on this device.")
		}
	})
}

// ruleReviewView is the preview of a checked rule change.
func (p *projectPage) ruleReviewView(c *ui.Context, project app.DesktopProject) {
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
		effect{t: tonePending, target: "Sync", detail: "Saved here, then queued until the sync service publishes it."},
	)
	previewPanelWith(c, verb+" rule "+e.rule+prep+project.Slug,
		"Shared write. Rules after the change: "+valueOr(strings.Join(e.rules, ", "), "none")+" ("+strconv.Itoa(len(e.rules))+" of 32).", effects, nil, func() {
			if p.actionErr != nil {
				projectError(c, p.actionErr)
			}
			if d == nil || !d.compact { // compact pins these in its action bar
				reviewFooter(c, "Cancel writes nothing.", "Cancel", verb+" rule", p.busy, func() { p.rule = ruleEditor{} }, p.applyRule)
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
func (p *projectPage) ruleReceiptView(c *ui.Context) {
	r := p.ruleReceipt
	rec := r.receipt
	verb := "Added"
	if r.remove {
		verb = "Removed"
	}
	read, readDetail := "Pending", "Rereading the Project…"
	if !p.busy && p.env.Project.ID == r.target.ProjectID {
		present := slices.Contains(p.env.Project.AutoExec, rec.Rule)
		if present != r.remove {
			read, readDetail = "Confirmed", "The reread Project "+map[bool]string{true: "no longer has", false: "has"}[r.remove]+" the rule."
		} else {
			read, readDetail = "Different", "The reread Project does not match the write. Refresh before changing it again."
		}
	}
	pubTone, published, pubDetail := tonePending, "Queued", "Waits for the sync service to publish it."
	if !rec.Changed {
		pubTone, published, pubDetail = toneNeutral, "Nothing to publish", "The rule was already in that state."
	}
	t := toneOk
	if rec.ShimError != nil {
		t = toneAttention
	}
	card(c).Children(func() {
		receiptOverline(c, t, rec.Project.Slug+" · "+r.written.Local().Format("15:04:05"))
		strong(c, verb+" rule "+rec.Rule)
		evidenceList(c, evidence{
			written: "Saved locally", writtenDetail: "Rules now: " + valueOr(strings.Join(rec.AutoExec, ", "), "none"),
			read: read, readDetail: readDetail,
			published: published, pubDetail: pubDetail, pubTone: pubTone,
		})
		switch {
		case rec.ShimError != nil:
			toneNote(c, toneAttention, "Shims not refreshed · "+rec.ShimError.Code, rec.ShimError.Message+" The rule is saved either way.")
			if d := p.host; d != nil {
				d.commandBlock(c, desktopCommand(d.core.DataDir, "shim", "enable"), true)
			}
		case rec.Shims != nil:
			fact(c, "Shim refresh", func() { pill(c, toneOk, "Refreshed") }, "Shims in "+rec.Shims.Dir+" point at the ctxferry CLI.")
		default:
			fact(c, "Shim refresh", func() { pill(c, toneNeutral, "Not needed") }, "Shims are disabled on this device.")
		}
		ui.Button(c, "Dismiss").AlignSelf(ui.Start).OnClick(func() { p.ruleReceipt = nil })
	})
}

// trustPanel is execution trust for the selected Checkout's repository and
// variant, read from trust preview. It applies only to commands that
// deliver secrets.
func (p *projectPage) trustPanel(c *ui.Context) {
	d := p.host
	if d == nil {
		return
	}
	variant := "base env"
	if v := p.env.Active; v != nil {
		variant = v.Name
	}
	path := p.checkoutPath()
	panel(c, icShield, "Trust · "+variant, "This device · repository of "+valueOr(path, "no Checkout"), nil, func() {
		if path == "" {
			note(c, "Choose a Checkout: trust is enabled per repository and variant.")
			return
		}
		t, ok := p.checkoutTrust(path)
		switch {
		case !d.evidence.loaded:
			muted(c, "Reading trust…")
			return
		case !ok:
			note(c, "No trust preview for this Checkout. Refresh to read it.")
			return
		case t.Error != nil:
			workMessage(c, "Trust could not be previewed", t.Error)
			return
		}
		r := t.Review
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Wrap().Children(func() {
			trustChip(c, t)
			if r.EnabledAt != "" {
				subtle(c, "enabled "+workTime(r.EnabledAt))
			}
		})
		switch r.State {
		case "not-required":
			note(c, "This variant's env and bindings deliver no secrets, so no trust is needed. Commands run with the env as rendered.")
			return
		case "enabled":
			note(c, "Commands that deliver secrets run here. A later change to env, bindings or rules stops them until trust is enabled again.")
		case "not-enabled":
			note(c, "Commands that deliver secrets are refused here until trust is enabled. Commands that deliver none are unaffected; a binding used only by exec --use still counts.")
		case "execution-definition-changed":
			card(c).Padding(0).Clip().Children(func() {
				table(c, []tcol{{head: "CHANGED FIELD", width: 120}, {head: "ENABLED"}, {head: "NOW"}}, len(r.Changes), -1, nil, nil, func(i, col int) {
					ch := r.Changes[i]
					switch col {
					case 0:
						mono(c, ch.Field)
					case 1:
						cut(monoMuted(c, compactJSON(ch.Enabled)))
					case 2:
						cut(mono(c, compactJSON(ch.Current)))
					}
				})
			})
			body(c, "Commands that deliver secrets are refused until trust is enabled again. Removing the change instead restores the enabled definition.")
		}
		if r.State != "enabled" {
			if !p.trustHandoff {
				ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
					iconButton(c, icTerminal, "Review and enable…", true).OnClick(func() { p.trustHandoff = true })
					ui.Spacer(c)
					subtle(c, "Terminal handoff")
				})
			} else {
				d.trustHandoffBody(c, path, r)
			}
		}
		if confirmEachRun(r) {
			ui.Divider(c)
			strong(c, "Each run needs approval")
			muted(c, "A confirm-each-run binding asks on every run: exec prompts on a terminal, and otherwise fails with approval-required and a token. Approve it, then rerun:")
			d.commandBlock(c, cdCommand(path, desktopCommand(d.core.DataDir, "trust", "grant", "<token>")), false)
		}
	})
}

func (d *desktop) trustHandoffBody(c *ui.Context, path string, r app.ExecutionReview) {
	args, enable := trustArgs(r.Variant, r.Preview)
	d.handoffBody(c, handoff2{
		cwd:      path,
		commands: []string{cdCommand(path, desktopCommand(d.core.DataDir, args...)), cdCommand(path, desktopCommand(d.core.DataDir, enable...))},
		steps:    []string{"Read what secret delivery will use", "Enable it with the preview's token"},
		after:    "After enabling, Refresh shows the new state.",
	})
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
	enableArgs = []string{"trust", "enable", "--preview", valueOr(preview, "<token>")}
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
