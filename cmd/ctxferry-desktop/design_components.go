package main

// Ported from plans/desktop-reform/round-05/fixture/components.go, the
// design the council selected; keep the two in step.

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ---------- Text roles ----------

func title(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsTitle), style.FontWeight(680), style.LetterSpacing(-0.5))
}

func h2(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsSection), style.FontWeight(650), style.LetterSpacing(-0.15))
}

func body(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsBody), style.LineHeight(1.45))
}

func strong(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsBody), style.FontWeight(600))
}

func muted(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.LineHeight(1.4))
}

func subtle(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsMeta), style.TextColor(tk.Subtle))
}

func overline(s string) ui.Element {
	return ui.Text(s).Style(style.FontSize(fsOverline), style.FontWeight(600), style.LetterSpacing(0.6), style.TextColor(tk.Subtle))
}

func mono(s string) ui.Element {
	return ui.Text(s).Style(style.Font(fontMono), style.FontSize(fsMono))
}

func monoMuted(s string) ui.Element {
	return mono(s).Style(style.TextColor(tk.Muted))
}

func ico(s *ui.SVG, size float32, col style.Color) ui.Element {
	return ui.Icon(s).Style(style.FontSize(size), style.TextColor(col))
}

// ---------- Containers ----------

func card() ui.Element {
	return ui.Column().Style(style.Background(tk.Surface), style.BorderWidth(1), style.BorderColor(tk.Border), style.Radius(radiusCard), style.Padding(sp4), style.Gap(sp3))
}

func well() ui.Element {
	return ui.Column().Style(style.Background(tk.Sunken), style.Radius(radiusControl), style.Padding(sp3), style.Gap(sp2))
}

// cardHeader: icon, title, optional subtitle, trailing content.
func cardHeader(icon *ui.SVG, t, sub string, trailing func()) {
	cardHeaderWith(icon, t, func() {
		if sub != "" {
			muted(sub)
		}
	}, trailing)
}

// cardHeaderWith is cardHeader with its own line below the title.
func cardHeaderWith(icon *ui.SVG, t string, sub, trailing func()) {
	ui.Row().Style(style.Gap(sp3), style.Align(style.Start)).Children(func() {
		if icon != nil {
			ui.Box().Style(style.Width(28), style.Height(28), style.Radius(radiusControl), style.Background(tk.AccentSoft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
				ico(icon, 15, tk.Accent)
			})
		}
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			h2(t)
			sub()
		})
		if trailing != nil {
			ui.Row().Style(style.Gap(sp2), style.NoShrink(true)).Children(trailing)
		}
	})
}

// ---------- Status ----------

// pill is a compact status label: icon + text on the tone's soft fill.
func pill(t tone, label string) ui.Element {
	strongC, soft := t.colors()
	return ui.Row().Style(style.Gap(5), style.Padding(2, 8, 2, 6), style.Radius(radiusPill), style.Background(soft), style.NoShrink(true)).Children(func() {
		ico(t.icon(), 12, strongC)
		cut(ui.Text(label).Style(style.FontSize(fsMeta), style.FontWeight(560), style.TextColor(strongC)))
	})
}

// tag is a neutral label for kinds and layers.
func tag(label string) ui.Element {
	return ui.Row().Style(style.Padding(1, 7), style.Radius(4), style.Background(tk.UnknownSoft), style.NoShrink(true)).Children(func() {
		cut(ui.Text(label).Style(style.FontSize(fsMeta-0.5), style.FontWeight(520), style.TextColor(tk.Muted)))
	})
}

// idChip shows a shortened stable ID as quiet mono text; the full value is
// in its tooltip. No fill: IDs are evidence, not controls.
func idChip(id string) ui.Element {
	return ui.Row().Style(style.Padding(1, 2), style.NoShrink(true)).Tooltip(id).Children(func() {
		ui.Text(shortID(id)).Style(style.Font(fontMono), style.FontSize(fsMono-1), style.TextColor(tk.Subtle))
	})
}

// ver is the immutable version a user acts on, as the CLI accepts it:
// <name>@<id-prefix>.
func ver(name, id string) string { return name + "@" + shortID(id) }

// verLabel shows a version as its series name, then @ and the ID prefix
// in quiet mono, so every list, review and receipt names the same version.
func verLabel(name, id string) ui.Element {
	// In a narrow column the name ellipsizes and the short ID stays whole.
	return ui.Row().Style(style.Gap(0), style.Align(style.Baseline), style.MinWidth(0)).Tooltip(name + "@" + id).Children(func() {
		cut(ui.Text(name).Style(style.FontSize(fsBody), style.FontWeight(600))).Style(style.MinWidth(0))
		ui.Text("@"+shortID(id)).Style(style.Font(fontMono), style.FontSize(fsMono-0.5), style.TextColor(tk.Muted), style.NoShrink(true))
	})
}

func cut(e ui.Element) ui.Element {
	return e.Style(style.SingleLine(true))
}

func shortID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

func dot(col style.Color) ui.Element {
	return ui.Box().Style(style.Width(8), style.Height(8), style.Radius(4), style.Background(col), style.NoShrink(true))
}

// ---------- Key/value ----------

type kvRow struct {
	k    string
	v    string
	mono bool
	fn   func() // custom value, overrides v
}

func kvGrid(rows []kvRow) ui.Element {
	return ui.Box().Style(style.Columns(style.Tracks(style.Fixed(136), style.Fr(1))), style.GapX(sp3), style.GapY(sp2+2)).Children(func() {
		for _, r := range rows {
			ui.Text(r.k).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.Padding(1, 0, 0, 0))
			switch {
			case r.fn != nil:
				ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(r.fn)
			case r.mono:
				mono(r.v)
			default:
				body(r.v)
			}
		}
	})
}

// ---------- Buttons ----------

func iconButton(icon *ui.SVG, label string, primary bool) ui.Element {
	var b ui.Element
	if primary {
		b = ui.PrimaryButton("")
	} else {
		b = ui.Button("")
	}
	return b.Children(func() {
		ui.Icon(icon).Style(style.FontSize(14))
		cut(ui.Text(label))
	})
}

func linkButton(label string, icon *ui.SVG) ui.Element {
	return ui.ButtonBase().Style(style.Gap(4), style.Padding(2, 0), style.Cursor(style.CursorPointer)).Children(func() {
		cut(ui.Text(label).Style(style.FontSize(fsBody), style.FontWeight(560), style.TextColor(tk.Accent)))
		if icon != nil {
			ico(icon, 13, tk.Accent)
		}
	})
}

// ---------- Command and CLI handoff ----------

// cmdBlock is a command the operator runs elsewhere. Its copy action is a
// labelled native button above the command, never a bare icon, and it is the
// primary action of its card unless the caller says otherwise.
func cmdBlock(cmd string) ui.Element {
	return cmdBlockP(cmd, true)
}

func cmdBlockP(cmd string, primary bool) ui.Element {
	first := strings.SplitN(cmd, " \\", 2)[0]
	return ui.Column().Style(style.Gap(sp2)).Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			ico(icTerminal, 13, tk.Muted)
			muted("Run in a terminal").Style(style.Grow(1))
			iconButton(icCopy, "Copy command", primary).Label("Copy command: " + first).Tooltip("Copies the full command, including --data-dir")
		})
		ui.Row().Style(style.Background(style.Hex("#11161C")), style.Radius(radiusControl), style.Padding(sp2+2, sp3), style.Gap(sp3), style.Align(style.Start)).Children(func() {
			ui.Text("$").Style(style.Font(fontMono), style.FontSize(fsMono), style.TextColor(style.Hex("#94A0AE")), style.NoShrink(true))
			ui.Text(cmd).Style(style.Font(fontMono), style.FontSize(fsMono), style.TextColor(style.Hex("#E6EDF3")), style.LineHeight(1.5), style.Grow(1))
		})
	})
}

// quietButton is a borderless accent action for a step that comes after the
// main one, such as Refresh once a CLI command has finished.
func quietButton(icon *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Style(style.Gap(5), style.Padding(4, 6), style.Radius(radiusControl), style.Cursor(style.CursorPointer), style.NoShrink(true)).Label(label).Children(func() {
		ico(icon, 13, tk.Accent)
		cut(ui.Text(label).Style(style.FontSize(fsBody), style.FontWeight(560), style.TextColor(tk.Accent)))
	})
}

// afterRun is the return step of every CLI handoff: what Refresh will read,
// and a quiet Refresh. It stays subordinate to Copy command until the
// operator has run the command.
func afterRun(after, label string) ui.Element {
	if label == "" {
		label = "Refresh"
	}
	return ui.Row().Style(style.Gap(sp2), style.Padding(sp2, 0, 0, 0), style.BorderColor(tk.Border), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		muted(after).Style(style.Grow(1), style.Shrink(1))
		quietButton(icSync, label)
	})
}

type prereq struct {
	t     tone
	label string
}

type handoff struct {
	title    string
	why      string
	prereqs  []prereq
	commands []string
	after    string
	refresh  string // label of the quiet Refresh; "Refresh" if empty
}

func cli(dataRoot, first string, more ...string) string {
	lines := append([]string{"ctxferry " + first}, more...)
	lines = append(lines, "--data-dir "+dataRoot)
	return strings.Join(lines, " \\\n    ")
}

// cliHandoff is the standard card for an action that continues in the CLI:
// prerequisites, the exact command (which carries the data root), and how
// to come back.
func cliHandoff(h handoff) ui.Element {
	return card().Children(func() {
		cardHeader(icTerminal, h.title, h.why, nil)
		if len(h.prereqs) > 0 {
			ui.Column().Style(style.Gap(6)).Children(func() {
				for _, p := range h.prereqs {
					ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
						col, _ := p.t.colors()
						ico(p.t.icon(), 14, col)
						body(p.label)
					})
				}
			})
		}
		for i, cmd := range h.commands {
			cmdBlockP(cmd, i == 0)
		}
		afterRun(h.after, h.refresh)
	})
}

// ---------- Preview and receipt ----------

type effect struct {
	t      tone
	target string
	detail string
}

// confirmSpec is the single confirmation contract used by every preview in
// every window size: the token the confirm is bound to, the button that
// names the exact target, and the way back. Full-width panels render it as
// a footer; compact windows render the same strings in the pinned bar.
type confirmSpec struct {
	tokenLabel string // "preview token" or "conflict token"
	token      string
	cancel     string
	confirm    string
	icon       *ui.SVG // optional icon on the primary button
}

// confirmToken is the complete label: what the confirm checks, and its ID.
func confirmToken(cf confirmSpec) {
	ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		ico(icKey, 13, tk.Muted)
		cut(ui.Text("Confirms against "+cf.tokenLabel).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted)))
		idChip(cf.token)
	})
}

func confirmButtons(cf confirmSpec) {
	ui.Button(cf.cancel)
	if cf.icon != nil {
		iconButton(cf.icon, cf.confirm, true)
	} else {
		ui.PrimaryButton(cf.confirm)
	}
}

// confirmFooter closes a preview panel: the token line directly above the
// buttons it governs, so neither is ever truncated by the other.
func confirmFooter(cf confirmSpec) {
	ui.Row().Style(style.Gap(sp2), style.Padding(sp3, 0, 0, 0), style.BorderColor(tk.Border), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		confirmBar(cf)
	})
}

// confirmBar is the compact rendering of the same contract, in one row of
// the action bar pinned under the page.
func confirmBar(cf confirmSpec) {
	confirmToken(cf)
	ui.Spacer()
	confirmButtons(cf)
}

// effectRows lists what a preview will change, one target per row.
func effectRows(effects []effect) {
	ui.Column().Style(style.Gap(0), style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
		for _, e := range effects {
			ui.Row().Style(style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
				col, _ := e.t.colors()
				ico(e.t.icon(), 15, col)
				ui.Text(e.target).Style(style.FontSize(fsBody), style.FontWeight(560), style.Width(152), style.NoShrink(true))
				body(e.detail).Style(style.TextColor(tk.Muted), style.Grow(1))
			})
		}
	})
}

// previewBadge marks unconfirmed content. Dashed border: nothing has
// happened yet.
func previewBadge() {
	ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
		ui.Row().Style(style.Padding(2, 8), style.Radius(4), style.Background(tk.Text)).Children(func() {
			ui.Text("PREVIEW").Style(style.FontSize(fsOverline), style.FontWeight(650), style.LetterSpacing(0.6), style.TextColor(tk.Surface))
		})
		muted("Nothing has changed yet")
	})
}

// previewPanel describes a possible effect. With cf == nil the confirm is
// pinned in the shell's action bar instead (compact windows).
func previewPanel(heading, scope string, effects []effect, cf *confirmSpec, extra func()) ui.Element {
	return previewPanelWith(heading, scope, effects, cf, extra, effectRows)
}

// stackedPreviewPanel is previewPanel for a narrow inspector column: each
// effect's detail sits below its target at full width.
func stackedPreviewPanel(heading, scope string, effects []effect, extra func()) ui.Element {
	return previewPanelWith(heading, scope, effects, nil, extra, stackedEffectRows)
}

func stackedEffectRows(effects []effect) {
	ui.Column().Style(style.Gap(0), style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
		for _, e := range effects {
			ui.Row().Style(style.Gap(sp2), style.Padding(sp2, 0), style.Align(style.Start)).Children(func() {
				col, _ := e.t.colors()
				ico(e.t.icon(), 15, col).Style(style.Margin(2, 0, 0, 0))
				ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
					ui.Text(e.target).Style(style.FontSize(fsBody), style.FontWeight(560))
					body(e.detail).Style(style.TextColor(tk.Muted)).Multiline(true)
				})
			})
		}
	})
}

func previewPanelWith(heading, scope string, effects []effect, cf *confirmSpec, extra func(), rows func([]effect)) ui.Element {
	return ui.Column().Style(style.Gap(sp3), style.Padding(sp4), style.Radius(radiusCard), style.Background(tk.Surface), style.BorderWidth(1.5), style.BorderColor(tk.BorderStrong), style.BorderStyle(style.Dashed)).Children(func() {
		previewBadge()
		h2(heading)
		if scope != "" {
			muted(scope)
		}
		rows(effects)
		if extra != nil {
			extra()
		}
		if cf != nil {
			confirmFooter(*cf)
		}
	})
}

// previewStrip is the compact rendering of a preview: badge and heading on
// one line, the same effects laid out across columns. Its confirm is the
// pinned confirmBar.
func previewStrip(heading string, effects []effect) ui.Element {
	return ui.Column().Style(style.Gap(sp3), style.Padding(sp3, sp4), style.Radius(radiusCard), style.Background(tk.Surface), style.BorderWidth(1.5), style.BorderColor(tk.BorderStrong), style.BorderStyle(style.Dashed)).Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			ui.Row().Style(style.Padding(2, 8), style.Radius(4), style.Background(tk.Text)).Children(func() {
				ui.Text("PREVIEW").Style(style.FontSize(fsOverline), style.FontWeight(650), style.LetterSpacing(0.6), style.TextColor(tk.Surface))
			})
			h2(heading)
			muted("· Nothing has changed yet")
		})
		tracks := make([]style.Track, len(effects))
		for i := range tracks {
			tracks[i] = style.Fr(1)
		}
		ui.Box().Style(style.Columns(style.Tracks(tracks...)), style.GapX(sp4)).Children(func() {
			for _, e := range effects {
				ui.Row().Style(style.Gap(sp2), style.Align(style.Start)).Children(func() {
					col, _ := e.t.colors()
					ico(e.t.icon(), 15, col).Style(style.Margin(2, 0, 0, 0))
					ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
						strong(e.target)
						muted(e.detail)
					})
				})
			}
		})
	})
}

// listFooter closes every list: the truthful displayed range and the way
// to see more.
func listFooter(text string, actions func()) ui.Element {
	return ui.Row().Style(style.Gap(sp2), style.Padding(sp2, sp3), style.BorderColor(tk.Border), style.Align(style.Center), style.BorderWidth(1, 0, 0, 0)).Children(func() {
		muted(text).Style(style.Grow(1))
		if actions != nil {
			actions()
		}
	})
}

// evidence keeps the three facts a change can have apart, in one fixed
// order and vocabulary: WRITTEN (saved locally), READ BACK (a reread of the
// destination found it) and SYNC (the record is queued, or published at a
// confirmed commit). Only a published record is visible to other devices.
// SYNC never describes a hosted page: receipts say "Hosted page live" or
// "No hosted page" for the site. A write taken from an earlier read (a
// backup) names that read as its SOURCE SNAPSHOT instead of READ BACK.
type evidence struct {
	written, writtenDetail string
	read, readDetail       string
	readFn, readDetailFn   func() string
	source, sourceDetail   string
	published, pubDetail   string
	pubTone                tone
}

func evidenceStrip(e evidence) ui.Element {
	return ui.Row().Style(style.Radius(radiusControl), style.BorderWidth(1), style.BorderColor(tk.Border), style.Align(style.Stretch)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
		cell := func(icon *ui.SVG, label string, t tone, value string, valueFn func() string, detail string, detailFn func() string) {
			ui.Column().Style(style.Grow(1), style.Basis(0), style.Gap(4), style.Padding(sp2+2, sp3)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ico(icon, 12, tk.Muted)
					overline(label)
				})
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					col, _ := t.colors()
					vi := t.icon()
					if label == "SOURCE SNAPSHOT" {
						vi, col = icCommit, tk.Text
					}
					ico(vi, 13, col)
					if valueFn != nil {
						ui.Text(valueFn).Style(style.FontSize(fsBody), style.FontWeight(600), style.TextColor(col))
					} else {
						ui.Text(value).Style(style.FontSize(fsBody), style.FontWeight(600), style.TextColor(col))
					}
				})
				if detailFn != nil {
					ui.Text(detailFn).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.LineHeight(1.4))
				} else if detail != "" {
					muted(detail)
				}
			})
		}
		if e.source != "" {
			cell(icDatabase, "SOURCE SNAPSHOT", toneNeutral, e.source, nil, e.sourceDetail, nil)
			cell(icDrive, "WRITTEN", toneOk, e.written, nil, e.writtenDetail, nil)
		} else {
			cell(icDrive, "WRITTEN", toneOk, e.written, nil, e.writtenDetail, nil)
			cell(icEye, "READ BACK", toneOk, e.read, e.readFn, e.readDetail, e.readDetailFn)
		}
		cell(icSync, "SYNC", e.pubTone, e.published, nil, e.pubDetail, nil)
	})
}

// evidenceList is the same three facts as evidenceStrip, stacked as rows
// for narrow detail columns.
func evidenceList(e evidence) ui.Element {
	return ui.Column().Style(style.Radius(radiusControl), style.BorderWidth(1), style.BorderColor(tk.Border)).Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
		row := func(icon *ui.SVG, label string, t tone, value string, valueFn func() string, detail string, detailFn func() string) {
			ui.Row().Style(style.Gap(sp3), style.Padding(sp2, sp3), style.Align(style.Start)).Children(func() {
				ui.Row().Style(style.Gap(6), style.Width(128), style.NoShrink(true), style.Align(style.Center), style.Padding(2, 0, 0, 0)).Children(func() {
					ico(icon, 12, tk.Muted)
					overline(label)
				})
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						col, _ := t.colors()
						ico(t.icon(), 13, col)
						if valueFn != nil {
							ui.Text(valueFn).Style(style.FontSize(fsBody), style.FontWeight(600), style.TextColor(col))
						} else {
							ui.Text(value).Style(style.FontSize(fsBody), style.FontWeight(600), style.TextColor(col))
						}
					})
					if detailFn != nil {
						ui.Text(detailFn).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.LineHeight(1.4))
					} else if detail != "" {
						muted(detail)
					}
				})
			})
		}
		row(icDrive, "WRITTEN", toneOk, e.written, nil, e.writtenDetail, nil)
		row(icEye, "READ BACK", toneOk, e.read, e.readFn, e.readDetail, e.readDetailFn)
		row(icSync, "SYNC", e.pubTone, e.published, nil, e.pubDetail, nil)
	})
}

type receipt struct {
	meta    string
	heading string
	rows    []kvRow
	ev      evidence
	actions func()
}

// receiptPanel records a completed operation: target and scope, then the
// written / read back / published evidence, then the way on.
func receiptPanel(r receipt) ui.Element {
	return ui.Row().Style(style.Radius(radiusCard), style.BorderWidth(1), style.BorderColor(tk.Border), style.Background(tk.Surface), style.Overflow(style.Clip)).Children(func() {
		ui.Box().Style(style.Width(4), style.Height(style.Fill), style.Background(tk.Ok))
		ui.Column().Style(style.Grow(1), style.Padding(sp4), style.Gap(sp3)).Children(func() {
			receiptOverline(toneOk, r.meta)
			h2(r.heading)
			kvGrid(r.rows)
			evidenceStrip(r.ev)
			if r.actions != nil {
				ui.Row().Style(style.Gap(sp2)).Children(r.actions)
			}
		})
	})
}

// receiptOverline opens every receipt: RECEIPT in the outcome's tone, then
// the scope and the time of the write in one quiet line.
func receiptOverline(t tone, meta string) ui.Element {
	col, _ := t.colors()
	icon := icCheckCircle
	if t != toneOk {
		icon = icAlert
	}
	return ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
		ico(icon, 16, col)
		ui.Text("RECEIPT").Style(style.FontSize(fsOverline), style.FontWeight(650), style.LetterSpacing(0.6), style.TextColor(col))
		if meta != "" {
			subtle("· " + meta)
		}
	})
}

// ---------- Banners ----------

func banner(t tone, heading, text string, actions func()) ui.Element {
	strongC, soft := t.colors()
	return ui.Row().Style(style.Gap(sp3), style.Padding(sp3, sp4), style.Radius(radiusCard), style.Background(soft), style.BorderWidth(1), style.BorderColor(strongC.Alpha(0.25)), style.Align(style.Center)).Children(func() {
		ico(t.icon(), 18, strongC).Style(style.AlignSelf(style.Start), style.Margin(1, 0, 0, 0))
		ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
			ui.Text(heading).Style(style.FontSize(fsBody), style.FontWeight(620), style.TextColor(strongC))
			if text != "" {
				body(text).Style(style.TextColor(tk.Text))
			}
		})
		if actions != nil {
			ui.Row().Style(style.Gap(sp2), style.NoShrink(true)).Children(actions)
		}
	})
}

// ---------- Scope bar ----------

type scopeItem struct {
	label string
	value string
	id    string
	icon  *ui.SVG
}

// scopeBar states exactly which Project, Checkout, variant and other IDs
// the page is scoped to. It is an unboxed context line under the title:
// sentence-case labels, values, quiet IDs and hairline separators.
func scopeBar(items []scopeItem, trailing func()) ui.Element {
	return ui.Row().Style(style.Gap(sp4), style.Padding(0, 0, sp3, 0), style.BorderColor(tk.Border), style.Align(style.Center), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		for i, it := range items {
			if i > 0 {
				ui.Box().Style(style.Width(1), style.Height(18), style.Background(tk.Border))
			}
			ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
				ui.Text(scopeLabel(it.label)).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted))
				if it.icon != nil {
					ico(it.icon, 13, tk.Muted)
				}
				ui.Text(it.value).Style(style.FontSize(fsBody), style.FontWeight(600))
				if it.id != "" {
					idChip(it.id)
				}
			})
		}
		ui.Spacer()
		if trailing != nil {
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(trailing)
		}
	})
}

// scopeLabel turns "FROM PROJECT · CHECKOUT" into "From Project · Checkout".
func scopeLabel(s string) string {
	words := strings.Fields(strings.ToLower(s))
	for i, w := range words {
		switch w {
		case "project", "checkout", "profile", "resource", "skill":
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	if len(words) > 0 {
		words[0] = strings.ToUpper(words[0][:1]) + words[0][1:]
	}
	return strings.Join(words, " ")
}

// ---------- Page header ----------

func pageHeader(t, sub string, actions func()) {
	ui.Row().Style(style.Gap(sp4), style.Align(style.End)).Children(func() {
		ui.Column().Style(style.Grow(1), style.Gap(6)).Children(func() {
			title(t)
			if sub != "" {
				ui.Text(sub).Style(style.FontSize(14), style.LineHeight(1.45), style.TextColor(tk.Muted))
			}
		})
		if actions != nil {
			ui.Row().Style(style.Gap(sp2), style.NoShrink(true)).Children(actions)
		}
	})
}

// sectionLabel is a small heading above a group inside a page.
func sectionLabel(s string, trailing func()) {
	ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
		overline(s).Style(style.Grow(1))
		if trailing != nil {
			trailing()
		}
	})
}

// listRow is a selectable row for master lists. Selection uses the accent
// soft fill plus a 3-DIP accent bar so it never depends on colour alone.
func listRow(selected bool, fn func()) ui.Element {
	r := ui.Row().Style(style.Gap(sp3), style.Padding(sp2+2, sp3), style.Align(style.Center), style.Radius(radiusControl))
	if selected {
		r.Style(style.Background(tk.AccentSoft)).AccessSelected(true)
		r.Children(func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(7), style.Bottom(7), style.Width(3), style.Radius(2), style.Background(tk.Accent))
			fn()
		})
		return r
	}
	return r.Children(fn)
}

func stepNumber(n string, t tone) ui.Element {
	strongC, soft := t.colors()
	return ui.Box().Style(style.Width(24), style.Height(24), style.Radius(12), style.Background(soft), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
		if t == toneOk {
			ico(icCheck, 13, strongC)
		} else {
			ui.Text(n).Style(style.FontSize(fsMeta), style.FontWeight(650), style.TextColor(strongC))
		}
	})
}

// rowActions is the quiet, per-row pair every editable Environment object
// carries: Edit… and Remove…, each opening a reviewed write. Icon-only,
// muted, and named for assistive technology and the tooltip.
func rowActions(subject string) ui.Element {
	return ui.Row().Style(style.Gap(2), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		quietIcon(icPencil, "Edit "+subject+"…")
		quietIcon(icTrash, "Remove "+subject+"…")
	})
}

func quietIcon(icon *ui.SVG, label string) ui.Element {
	return ui.ButtonBase().Style(style.Width(26), style.Height(26), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center), style.Cursor(style.CursorPointer), style.NoShrink(true)).
		Label(label).Tooltip(label).Children(func() { ico(icon, 14, tk.Muted) })
}
