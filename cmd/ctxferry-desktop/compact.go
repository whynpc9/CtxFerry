package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

func (d *desktop) compactActionBar() {
	var build func()
	switch {
	case d.route.Page == pageProjects && d.project.editor.open && d.project.editor.review:
		p := &d.project
		build = func() {
			ui.Spacer()
			ui.Button("Cancel").Disabled(p.busyBinding()).OnClick(act(func() { p.editor.open = false }))
			ui.PrimaryButton(p.editorAction()).Disabled(p.busyBinding()).OnClick(act(p.applyChange))
		}
	case d.route.Page == pageProjects && d.project.rule.open && d.project.rule.review:
		p := &d.project
		verb := "Add"
		if p.rule.remove {
			verb = "Remove"
		}
		build = func() {
			ico(icInfo, 14, tk.Muted)
			cut(muted(verb + " rule " + p.rule.rule + " · Cancel writes nothing")).Style(style.MinWidth(0))
			ui.Spacer()
			legibleDisabled(ui.Button("Cancel"), p.busyBinding()).OnClick(act(func() { p.rule = ruleEditor{} }))
			legiblePrimary(ui.PrimaryButton(verb+" rule"), p.busyBinding()).OnClick(act(p.applyRule))
		}
	case d.route.Page == pageConflict && d.conflict != nil && d.conflict.choice != "" && d.conflict.revision == "":
		p := d.conflict
		build = func() {
			confirmToken(confirmSpec{tokenLabel: "conflict token", token: p.detail.ConflictID})
			ui.Spacer()
			ui.Button("Cancel").Disabled(p.writing).OnClick(act(d.back))
			ui.PrimaryButton(choiceLabel(p.choice, p.version(p.choice))).Label("Confirm " + choiceLabel(p.choice, p.version(p.choice))).Disabled(typed(func() bool { return !p.canConfirm() })).OnClick(act(func() { d.resolveConflict(p) }))
		}
	case d.route.Page == pageSync && d.syncState.tab == syncBackupTab && d.syncState.backupReview && d.syncState.backupAt.IsZero():
		s := &d.syncState
		build = func() {
			ui.Checkbox(bindValue(&s.backupAck), "I reviewed the plaintext exposure").Label("Acknowledge plaintext backup exposure")
			ui.Spacer()
			ui.Button("Cancel").OnClick(act(func() { s.backupReview, s.backupAck = false, false }))
			legiblePrimary(ui.PrimaryButton("Write backup"), !s.backupAck).OnClick(act(func() { d.createBackup(strings.TrimSpace(s.backupPath), s.includeLocal) }))
		}
	}
	if build == nil {
		return
	}
	ui.Row().Style(style.NoShrink(true), style.Gap(sp2), style.Padding(sp3, sp4), style.Align(style.Center), style.Background(tk.Sunken), style.BorderColor(tk.BorderStrong), style.BorderWidth(1, 0, 0, 0)).Label("Confirmation actions").Children(build)
}
