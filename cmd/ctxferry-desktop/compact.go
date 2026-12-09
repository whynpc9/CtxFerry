package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

func (d *desktop) compactActionBar(c *ui.Context) {
	var build func()
	switch {
	case d.route.Page == pageProjects && d.project.editor.open && d.project.editor.review:
		p := &d.project
		build = func() {
			ui.Spacer(c)
			ui.Button(c, "Cancel").OnClick(func() { p.editor.open = false })
			ui.PrimaryButton(c, p.editorAction()).Disabled(p.busy).OnClick(p.applyChange)
		}
	case d.route.Page == pageProjects && d.project.rule.open && d.project.rule.review:
		p := &d.project
		verb := "Add"
		if p.rule.remove {
			verb = "Remove"
		}
		build = func() {
			ico(c, icInfo, 14, tk.Muted)
			cut(muted(c, verb+" rule "+p.rule.rule+" · Cancel writes nothing")).MinWidth(0)
			ui.Spacer(c)
			legibleDisabled(ui.Button(c, "Cancel"), p.busy).OnClick(func() { p.rule = ruleEditor{} })
			legiblePrimary(ui.PrimaryButton(c, verb+" rule"), p.busy).OnClick(p.applyRule)
		}
	case d.route.Page == pageConflict && d.conflict != nil && d.conflict.choice != "" && d.conflict.revision == "":
		p := d.conflict
		build = func() {
			confirmToken(c, confirmSpec{tokenLabel: "conflict token", token: p.detail.ConflictID})
			ui.Spacer(c)
			ui.Button(c, "Cancel").Disabled(p.writing).OnClick(d.back)
			ui.PrimaryButton(c, choiceLabel(p.choice, p.version(p.choice))).Label("Confirm " + choiceLabel(p.choice, p.version(p.choice))).Disabled(!p.canConfirm()).OnClick(func() { d.resolveConflict(p) })
		}
	case d.route.Page == pageSync && d.syncState.tab == syncBackupTab && d.syncState.backupReview && d.syncState.backupAt.IsZero():
		s := &d.syncState
		build = func() {
			ui.Checkbox(c, &s.backupAck, "I reviewed the plaintext exposure").Label("Acknowledge plaintext backup exposure")
			ui.Spacer(c)
			ui.Button(c, "Cancel").OnClick(func() { s.backupReview, s.backupAck = false, false })
			legiblePrimary(ui.PrimaryButton(c, "Write backup"), !s.backupAck).OnClick(func() { d.createBackup(strings.TrimSpace(s.backupPath), s.includeLocal) })
		}
	}
	if build == nil {
		return
	}
	ui.Row(c).Shrink(0).Gap(sp2).Padding(sp3, sp4).AlignItems(ui.Center).Background(tk.Sunken).
		BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderStrong).Label("Confirmation actions").Children(build)
}
