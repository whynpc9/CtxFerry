package main

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// Approvals is a local snapshot, never a watcher. Merely opening the desktop
// must not make exec or a shim wait for an answer (ADR 0007).
const (
	approvalLog     = "log"
	approvalMethods = "methods"
)

type approvalState struct {
	answer  int
	log     app.TrustLog
	logErr  error
	loading bool
	readID  uint64
}

func (d *desktop) openApprovals(project string) {
	d.crossLink(desktopRoute{Page: pageDevice, Section: deviceApprovals, ProjectID: project})
}

func (d *desktop) enterApprovals(refresh bool) {
	a := &d.device.approvals
	if !refresh {
		a.answer = 0
	}
	if d.route.Filter != approvalLog {
		d.selectFirstApproval()
		return
	}
	// The log contains historical command lines. Only fetch it on demand.
	a.readID++
	id := a.readID
	a.loading = true
	desktopJob(d, d.core.TrustLog, func(log app.TrustLog, err error) {
		if a.readID != id {
			return
		}
		a.log, a.logErr, a.loading = log, err, false
		d.selectFirstApproval()
	})
}

type approvalItem struct {
	key, project, variant, at string
	lease                     *app.PendingLease
	review                    *app.PendingReview
	decision                  *app.TrustDecision
}

func (d *desktop) approvalItems() []approvalItem {
	var rows []approvalItem
	match := func(id string) bool { return d.route.ProjectID == "" || d.route.ProjectID == id }
	if d.route.Filter == approvalLog {
		for i := range d.device.approvals.log.Decisions {
			r := &d.device.approvals.log.Decisions[i]
			if match(r.ProjectID) {
				rows = append(rows, approvalItem{key: r.DecidedAt + "/" + r.Token + r.Preview, project: valueOr(r.ProjectSlug, r.ProjectID),
					variant: r.Variant, at: r.DecidedAt, decision: r})
			}
		}
		return rows
	}
	pending := &d.evidence.pending
	for i := range pending.Leases {
		r := &pending.Leases[i]
		if match(r.ProjectID) {
			rows = append(rows, approvalItem{key: r.RequestID, project: r.ProjectSlug, variant: r.Variant, at: r.RequestedAt, lease: r})
		}
	}
	for i := range pending.Reviews {
		r := &pending.Reviews[i]
		if match(r.ProjectID) {
			rows = append(rows, approvalItem{key: r.Digest, project: r.ProjectSlug, variant: r.Variant, at: r.RequestedAt, review: r})
		}
	}
	// The core orders each kind separately using fixed-width UTC timestamps.
	slices.SortStableFunc(rows, func(x, y approvalItem) int { return strings.Compare(y.at, x.at) })
	return rows
}

// Pin the initial selection, too. When an answer arrives elsewhere, a new
// request for the same command can have the same token but a different ID.
func (d *desktop) selectFirstApproval() {
	r := &d.route
	if r.Page != pageDevice || r.Section != deviceApprovals || r.RecordID != "" || r.Filter == approvalMethods {
		return
	}
	if r.Filter == approvalLog {
		if d.device.approvals.loading || d.device.approvals.logErr != nil {
			return
		}
	} else if d.evidence.loading || d.evidence.pendingErr != nil {
		return
	}
	if rows := d.approvalItems(); len(rows) > 0 {
		r.RecordID = rows[0].key
	}
}

func (r approvalItem) status() (tone, string) {
	if r.lease != nil {
		return tonePending, "Command"
	}
	if r.review != nil {
		return toneAttention, "Trust review"
	}
	switch r.decision.Decision {
	case "once":
		return toneOk, "Once"
	case "ttl":
		return toneOk, "Timed grant"
	case "enable":
		return toneOk, "Enabled"
	case "deny":
		return toneBlocked, "Denied"
	}
	return toneUnknown, "Unknown"
}

func (r approvalItem) summary() string {
	switch {
	case r.lease != nil:
		return approvalCommand(r.lease.Command)
	case r.review != nil:
		return approvalText(r.review.CheckoutDir)
	default:
		return valueOr(r.decision.Via, "Unknown source") + " · " + workTime(r.at)
	}
}

func (d *desktop) approvalsView() {
	a, r := &d.device.approvals, d.route
	filters := []string{"", approvalLog, approvalMethods}
	tab := slices.Index(filters, r.Filter)
	ui.Row().Style(style.Gap(sp3), style.Align(style.Center), style.Wrap(true)).Children(func() {
		ui.Segmented(bindChoice(&tab, func() {
			r.Filter, r.RecordID = filters[tab], ""
			d.navigate(r)
		}), "Pending", "Decision log", "Ways to approve").Label("Approval views")
		ui.Spacer()
		if r.ProjectID != "" && r.Filter != approvalMethods {
			chip(toneAccent, icFolder, "Project · "+d.projectSlug(r.ProjectID))
			linkButton("Show all Projects", icArrowR).OnClick(act(func() {
				r.ProjectID, r.RecordID = "", ""
				d.navigate(r)
			}))
		}
	})
	log := r.Filter == approvalLog
	switch {
	case r.Filter == approvalMethods:
		d.approvalMethodsView()
		return
	case log && a.loading:
		muted("Reading this device’s decisions…")
		return
	case log && a.logErr != nil:
		workMessage("Decision log unavailable", a.logErr)
		return
	case !log && d.evidence.pendingErr != nil:
		workMessage("Approval requests unavailable", d.evidence.pendingErr)
		return
	case !log && d.evidence.loading:
		muted("Reading approval requests…")
		return
	}

	rows := d.approvalItems()
	if len(rows) == 0 {
		if log {
			panel(icHistory, "No decisions in this view", "The log covers the latest 100 decisions on this device in the last 30 days.", nil, func() {})
		} else {
			panel(icInbox, "No pending requests", "Refresh after a command asks for approval. Unanswered requests remain here for 24 hours.", nil, func() {
				d.approvalMethodsLink()
			})
		}
		return
	}
	current := slices.IndexFunc(rows, func(row approvalItem) bool { return row.key == r.RecordID })
	split(0.85, 1.15, func() {
		stack(sp3, func() {
			title, sub := plural(len(rows), "pending request", "pending requests"), "Last 24 hours · Refresh to check for new requests."
			if log {
				title, sub = "Decision log", "Latest 100 on this device in 30 days. The source identifies the tool that answered. A host can answer automatically."
			}
			card().Style(style.Padding(0), style.Gap(sp2), style.Overflow(style.Clip)).Children(func() {
				ui.Column().Style(style.Padding(sp4, sp4, sp2, sp4), style.Gap(sp1)).Children(func() {
					h2(title)
					muted(sub)
				})
				selected := r.RecordID
				key := func(row approvalItem) string { return row.key }
				label := func(row approvalItem) string {
					_, name := row.status()
					return row.project + " · " + runVariant(row.variant) + " · " + name + " · " + row.summary()
				}
				column := "Request"
				if log {
					column = "Decision"
				}
				ui.Table(rows, key, []ui.TableColumn{{Title: "Project · variant"}, {Title: column, Width: 124}}, func(row approvalItem, col int) {
					if col == 0 {
						ui.Column().Style(style.MinWidth(0), style.Gap(3)).Children(func() {
							cut(strong(row.project + " · " + runVariant(row.variant)))
							cut(muted(row.summary()))
						})
					} else {
						pill(row.status())
					}
				}).Select(bindChoice(&selected, func() {
					d.route.RecordID, a.answer = selected, 0
				})).RowHeight(56).RowLabel(label).Label(title).
					Style(style.Width(style.Fill), style.Height(float32(min(len(rows), 7)*56+38)))
				if !log && current >= 0 {
					ui.Column().Style(style.Gap(sp1), style.Padding(sp2, sp4, sp4, sp4)).Children(func() {
						label := "Selected request ID"
						if rows[current].review != nil {
							label = "Selected preview digest"
						}
						muted(label)
						mono(r.RecordID).Selectable()
					})
				}
			})
			if !log {
				note("Run the copied command in a terminal outside the agent session, then Refresh. If the request is stale, review the new one.")
				d.approvalMethodsLink()
			}
		})
		stack(sp3, func() {
			if current >= 0 {
				d.approvalDetail(rows[current])
			} else {
				banner(toneNeutral, "Selection no longer listed", "Select another row to see its details.", nil)
			}
		})
	})
}

func (d *desktop) approvalMethodsLink() {
	linkButton("Set up a watcher or agent dialog", icArrowR).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
		d.crossLink(desktopRoute{Page: pageDevice, Section: deviceApprovals, Filter: approvalMethods})
	}))
}

// This is displayed evidence, never a command to execute. Preserve argv
// boundaries, including empty arguments, and escape invisible controls.
var plainApprovalWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

func approvalCommand(argv []string) string {
	words := make([]string, len(argv))
	for i, word := range argv {
		words[i] = word
		if !plainApprovalWord.MatchString(word) {
			words[i] = strconv.Quote(word)
		}
	}
	return strings.Join(words, " ")
}

func approvalText(s string) string {
	if strings.ContainsFunc(s, func(r rune) bool { return !strconv.IsPrint(r) }) {
		return strconv.Quote(s)
	}
	return s
}

func (d *desktop) approvalDetail(item approvalItem) {
	title, at := "Command approval", "Last requested "
	if item.review != nil {
		title = "Persistent trust"
	}
	if item.decision != nil {
		title, at = "Recorded decision", "Decided "
	}
	panel(icShield, title, item.project+" · "+runVariant(item.variant)+" · "+at+timeLabel(item.at), func() {
		pill(item.status())
	}, func() {
		switch {
		case item.lease != nil:
			approvalCommandDetails(item.lease.LeaseRequest)
		case item.review != nil:
			approvalDefinition(*item.review)
		case item.decision != nil:
			decision := item.decision
			fields := []kvRow{{k: "Source", v: valueOr(decision.Via, "Unknown"), mono: true}}
			if decision.ExpiresAt != "" {
				fields = append(fields, kvRow{k: "Expiry", v: timeLabel(decision.ExpiresAt)})
			}
			if decision.Request == nil {
				fields = append(fields, kvRow{k: "Repository", v: approvalText(decision.RepoScope), mono: true},
					kvRow{k: "Definition", v: decision.Preview, mono: true})
			}
			kvGrid(fields)
			if decision.Request != nil {
				approvalCommandDetails(*decision.Request)
			}
			if decision.Decision == "ttl" {
				note(timedGrantScope)
			}
			return
		}
		ui.Divider()
		if d.err != nil || d.loading || d.evidence.loading {
			muted("Wait for a successful refresh before copying a decision.")
			return
		}
		if item.lease != nil {
			d.commandAnswer(*item.lease)
		} else {
			d.definitionAnswer(*item.review)
		}
	}).Style(style.Gap(sp2))
}

func approvalCommandDetails(r app.LeaseRequest) {
	well().Children(func() {
		mono(approvalCommand(r.Command)).Style(style.LineHeight(1.5)).Selectable()
	})
	kvGrid([]kvRow{
		{k: "Working directory", v: approvalText(r.Dir), mono: true},
		{k: "Repository", v: approvalText(r.RepoScope), mono: true},
	})
	approvalBindings(r.Bindings)
}

func approvalBindings(bindings []app.ReviewedBinding) {
	for _, b := range bindings {
		ui.Column().Style(style.Gap(sp1)).Children(func() {
			strong(approvalText(valueOr(b.Ref, b.ID)) + " · " + b.TrustMode + " · " + b.ProviderProfile.Method)
			monoMuted(approvalText(providerEntryText(b.ProviderProfile, b.Locator))).Selectable()
		})
	}
}

func approvalDefinition(r app.PendingReview) {
	fields := []kvRow{
		{k: "State at request", v: r.State},
		{k: "Checkout", v: approvalText(r.CheckoutDir), mono: true},
		{k: "Repository", v: approvalText(r.RepoScope), mono: true},
		{k: "Subdirectory", v: approvalText(valueOr(r.Definition.Subdir, ".")), mono: true},
	}
	kvGrid(fields)
	if len(r.Changes) > 0 {
		well().Children(func() {
			strong("Changed since enabled")
			for _, c := range r.Changes {
				mono(approvalText(c.Field) + "   " + approvalText(valueOr(string(c.Enabled), "absent")) + " → " + approvalText(valueOr(string(c.Current), "absent"))).Selectable()
			}
		})
	}
	if len(r.Definition.Env) > 0 || len(r.Definition.AutoExec) > 0 {
		well().Children(func() {
			strong("Effective environment and rules")
			for _, name := range slices.Sorted(maps.Keys(r.Definition.Env)) {
				mono(approvalText(name) + " = " + strconv.Quote(r.Definition.Env[name])).Selectable()
			}
			for _, rule := range r.Definition.AutoExec {
				mono("Auto-exec · " + approvalText(rule)).Selectable()
			}
		})
	}
	approvalBindings(r.Definition.Bindings)
}

const timedGrantScope = "A timed grant covers any command and directory using the same bindings, repository, variant and definition."
const denialScope = "Deny blocks this request for two minutes. Closing this view records no decision."

// Keep the current scope visible even when the command wraps. Reserve the
// border on every option so that choosing another duration never moves it.
func approvalChoices(choice *int, label string, options ...string) {
	control := ui.Segmented(bindValue(choice), options...)
	control.Label(label)
	for i, option := range options {
		fg, bg := tk.Accent, tk.AccentSoft
		if option == "Deny" {
			fg, bg = tk.Blocked, tk.BlockedSoft
		}
		control.Choice(i).Style(style.Padding(3, 11), style.BorderWidth(1), style.BorderColor(style.RGBA(0, 0, 0, 0)),
			style.Checked(style.BorderColor(fg), style.Background(bg), style.TextColor(fg)))
	}
}

func (d *desktop) commandAnswer(r app.PendingLease) {
	if r.RequestID == "" || r.Token == "" || len(r.Command) == 0 {
		muted("Incomplete request. Ask for the command again, then Refresh.")
		return
	}
	choice := &d.device.approvals.answer
	var command string
	switch *choice {
	case 0:
		command = desktopCommand(d.core.DataDir, "trust", "grant", r.Token, "--request", r.RequestID)
	case 1, 2:
		if *choice == 1 {
			command = desktopCommand(d.core.DataDir, "trust", "grant", r.Token, "--request", r.RequestID, "--ttl", "15m")
		} else {
			command = desktopCommand(d.core.DataDir, "trust", "grant", r.Token, "--request", r.RequestID, "--ttl", "1h")
		}
	case 3:
		command = desktopCommand(d.core.DataDir, "trust", "deny", r.Token, "--request", r.RequestID)
	}
	ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
		approvalChoices(choice, "Command to copy", "Once", "15 min", "1 hour", "Deny")
		ui.Spacer()
		d.copyCommandButton(command, true)
	})
	switch *choice {
	case 0:
		muted("One run with this exact directory, program and arguments.")
	case 1, 2:
		toneNote(toneAttention, "Any command", timedGrantScope)
	case 3:
		muted(denialScope)
	}
	commandText(command)
}

func (d *desktop) definitionAnswer(r app.PendingReview) {
	if r.Digest == "" || r.Digest != r.Definition.Digest() || r.ProjectID != r.Definition.ProjectID || r.Variant != r.Definition.Variant || r.RepoScope != r.Definition.RepoScope {
		muted("The definition does not match its preview. Request a fresh review.")
		return
	}
	choice := &d.device.approvals.answer
	approvalChoices(choice, "Trust commands to copy", "Preview and enable", "Deny")
	if *choice == 1 {
		muted(denialScope)
		d.commandBlock(desktopCommand(d.core.DataDir, "trust", "deny", r.Digest), true)
		return
	}
	muted("This allows future secret delivery for this definition. Confirm-each-run bindings still require approval.")
	d.trustHandoffBody(r.CheckoutDir, app.ExecutionReview{Variant: r.Variant, Preview: r.Digest, Definition: &r.Definition})
}

// The registry decides which MCP clients can ask and whether the form may
// offer timed grants. File-based delivery is no evidence of MCP registration.
func (d *desktop) approvalMethodsView() {
	root := d.core.DataDir
	split(1, 1, func() {
		stack(sp3, func() {
			panel(icTerminal, "Watch in a terminal", "Keep this running in your own terminal beside the agent.", nil, func() {
				d.commandBlock(desktopCommand(root, "trust", "watch"), true)
				muted("While watching, exec and shims wait up to 60 seconds. A waiting command continues after approval. Otherwise rerun it.")
				note("Opening this page does not start a watcher. Use Refresh to check for requests.")
			})
			panel(icBot, "Pi extension", "Review commands and persistent trust with /ctxferry-approve.", nil, func() {
				if d.evidence.deliveryErr != nil {
					workMessage("Pi installation status unavailable", d.evidence.deliveryErr)
					return
				}
				for _, h := range d.evidence.delivery.Harnesses {
					if h.Name == "pi" && h.HookPresent() {
						chip(toneOk, icCheckCircle, "Extension installed").Style(style.AlignSelf(style.Start))
						muted("Use /reload in an existing Pi session or start a new one.")
						return
					}
				}
				d.handoffBody(handoff2{
					commands: []string{desktopCommand(root, "hook", "install", "pi", "--dry-run"), desktopCommand(root, "hook", "install", "pi")},
					steps:    []string{"Preview the extension", "Install or update Pi’s hook"},
					after:    "Reload Pi, then Refresh here.",
				})
			})
		})
		panel(icPlug, "Agent dialogs", "Optional MCP setup per agent. Only confirm-each-run commands can use these dialogs.", nil, func() {
			toneNote(toneAttention, "The host can answer automatically", "Codex in full access may grant one run without showing a dialog. Skip setup if you need to answer every request yourself.")
			server := desktopCommand(root, "mcp")
			for _, target := range []struct{ client, command string }{
				{"claude-code", "claude mcp add --scope user ctxferry -- "},
				{"codex-mcp-client", "codex mcp add ctxferry -- "},
			} {
				surface, timed, ok := app.ApprovalDialog(target.client)
				if !ok {
					continue
				}
				label := app.HarnessLabel(strings.TrimSuffix(surface, "-mcp"))
				if timed {
					strong(label + " · once, 15 min or 1 hour")
					muted(timedGrantScope)
				} else {
					strong(label + " · once")
				}
				d.commandBlock(target.command+server, false)
			}
			note("The desktop does not check MCP registration. Use the watcher or trust preview and enable for persistent trust.")
		})
	})
}
