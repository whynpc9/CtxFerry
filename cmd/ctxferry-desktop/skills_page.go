package main

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type skillsState struct {
	project, name, target, mode, ref string
	entries                          []app.DesktopSkill
	targetState                      app.DesktopSkillTarget
	preview                          app.DesktopSkillPreview
	action                           string
	candidate                        string
	loading, loaded, busy            bool
	readID                           uint64
	err                              error
	receipt                          string
	scanned                          time.Time
	row                              int
	diff                             *editor.DiffState
	showLocal                        bool
	showPackages                     bool
}

func (d *desktop) setSkillProject(project string) {
	s := &d.skills
	if s.busy || s.project == project && s.loaded {
		return
	}
	s.project, s.name, s.ref, s.receipt = project, "", "", ""
	d.route.ProjectID = project
	s.candidate = "update"
	d.loadSkills()
}

func (d *desktop) loadSkills() {
	s := &d.skills
	project := s.project
	s.readID++
	readID := s.readID
	s.loading, s.err = true, nil
	desktopJob(d, func(ctx context.Context) ([]app.DesktopSkill, error) {
		return d.core.ListDesktopSkills(ctx, project)
	}, func(entries []app.DesktopSkill, err error) {
		if s.readID != readID {
			return
		}
		s.entries, s.err, s.loading, s.loaded = entries, err, false, true
		if err != nil || len(entries) == 0 {
			s.name = ""
			return
		}
		name := s.name
		if slices.IndexFunc(entries, func(entry app.DesktopSkill) bool { return entry.Name == name }) < 0 {
			s.name = entries[0].Name
			s.candidate = "update"
		}
		if s.target == "" {
			s.target, s.mode = "agents", "Managed copy"
		}
		d.loadSkillTarget()
	})
}

// clearPreview forgets the preview of the candidate pin, and reports
// whether there was one to forget.
func (s *skillsState) clearPreview() bool {
	stale := s.action != "" || !s.scanned.IsZero() || s.row != -1 || s.diff != nil || s.showLocal || s.showPackages ||
		!reflect.DeepEqual(s.preview, app.DesktopSkillPreview{})
	s.preview, s.action, s.scanned = app.DesktopSkillPreview{}, "", time.Time{}
	s.row, s.diff, s.showLocal, s.showPackages = -1, nil, false, false
	return stale
}

func (d *desktop) loadSkillTarget() {
	s := &d.skills
	s.clearPreview()
	s.readID++
	readID := s.readID
	s.loading, s.err, s.targetState = true, nil, app.DesktopSkillTarget{}
	name, target, link := s.name, s.target, s.mode == "Managed symlink"
	desktopJob(d, func(ctx context.Context) (app.DesktopSkillTarget, error) {
		return d.core.ReadDesktopSkillTarget(ctx, name, target, link)
	}, func(state app.DesktopSkillTarget, err error) {
		if s.readID != readID {
			return
		}
		s.targetState, s.err, s.loading = state, err, false
		if !state.CanRollback || s.candidate == "" {
			s.candidate = "update"
		}
	})
}

func (d *desktop) previewSkill(action string) {
	s := &d.skills
	input := app.SkillChangeInput{Name: s.name, Target: s.target, Ref: strings.TrimSpace(s.ref), Rollback: action == "rollback"}
	var selected *app.SkillPackage
	if input.Rollback {
		input.Ref = ""
		selected = s.targetState.Previous
	} else if s.targetState.Shared {
		selected = s.sharedPin()
	}
	link := s.mode == "Managed symlink"
	if s.targetState.Mode != "" {
		link = s.targetState.Mode == "symlink"
	}
	rescan := s.action == action
	var selectedPath string
	if rescan && s.row >= 0 && s.row < len(s.preview.Files) {
		selectedPath = s.preview.Files[s.row].Path
	}
	s.clearPreview()
	s.busy, s.err, s.action, s.receipt = true, nil, action, ""
	desktopJob(d, func(ctx context.Context) (app.DesktopSkillPreview, error) {
		if action == "install" {
			return d.core.PreviewDesktopSkillInstall(ctx, input.Name, input.Target, link)
		}
		return d.core.PreviewDesktopSkillChange(ctx, input, selected)
	}, func(preview app.DesktopSkillPreview, err error) {
		s.preview, s.err, s.busy = preview, err, false
		defer d.enterWorkPage(false)
		if rescan && err == nil {
			s.scanned = time.Now()
		}
		if len(preview.Files) > 0 {
			s.row = 0
			if index := slices.IndexFunc(preview.Files, func(f app.DesktopSkillDiff) bool { return f.Path == selectedPath }); index >= 0 {
				s.row = index
			} else if index := slices.IndexFunc(preview.Files, func(f app.DesktopSkillDiff) bool { return f.LocalChanged }); index >= 0 {
				s.row = index
			}
			s.showLocal = preview.Files[s.row].LocalChanged
			s.updateDiff()
		}
	})
}

func (d *desktop) confirmSkill() {
	if d.err != nil {
		return
	}
	s := &d.skills
	p := s.preview
	if s.busy || s.err != nil || p.Confirmation == "" {
		return
	}
	action := s.action
	input := app.SkillChangeInput{
		Name: s.name, Target: s.target, Ref: strings.TrimSpace(s.ref), Rollback: action == "rollback", Confirm: p.Confirmation,
	}
	if input.Rollback {
		input.Ref = ""
	}
	s.busy, s.receipt = true, ""
	s.preview.Confirmation = ""
	desktopJob(d, func(ctx context.Context) (string, error) {
		if action == "install" {
			plan, err := d.core.ApplyDesktopSkill(ctx, input.Name, input.Target, p.Mode == "symlink", input.Confirm)
			return plan.Path, err
		}
		plan, err := d.core.ChangeSkill(ctx, input)
		return plan.Path, err
	}, func(path string, err error) {
		s.busy, s.err = false, err
		defer d.enterWorkPage(false)
		if err != nil {
			return
		}
		s.receipt = fmt.Sprintf("%s complete · %s · %s", skillAction(action, p.Status), d.data.Device.Name, path)
		d.loadSkillTarget()
	})
}

func (d *desktop) skillsPage() {
	s := &d.skills
	card().Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp3), style.Wrap(true)).Children(func() {
			d.projectPicker(s.project, true, s.busy || s.loading, d.setSkillProject)
			names := make([]string, 0, len(s.entries))
			for _, entry := range s.entries {
				names = append(names, entry.Name)
			}
			workPicker("Skill", &s.name, names, s.busy || s.loading, func() {
				s.ref, s.receipt = "", ""
				s.candidate = "update"
				d.loadSkillTarget()
			})
			workPicker("Install target", &s.target, []string{"agents", "claude-code"}, s.busy || s.loading, func() {
				s.ref, s.receipt = "", ""
				s.candidate = "update"
				d.loadSkillTarget()
			})
			if s.targetState.Installed == nil && s.targetState.Status != "recovery-pending" {
				workPicker("Install mode", &s.mode, []string{"Managed copy", "Managed symlink"}, s.busy || s.loading, d.loadSkillTarget)
			}
			if pin := s.sharedPin(); pin != nil {
				ui.Column().Style(style.MinWidth(112), style.Gap(4)).Children(func() {
					ui.Text("Approved shared pin").Style(style.TextColor(tk.Muted))
					ui.Text(skillShortPin(pin)).Style(style.FontWeight(style.Bold), style.TextColor(tk.Text))
				})
			}
			if s.targetState.Status == "installed" && s.targetState.Installed != nil {
				s.candidatePicker()
			}
		})
	})
	if s.loading {
		muted("Reading the Skill catalog and local installation…")
		return
	}
	if s.err != nil {
		workMessage("Skill operation did not complete", s.err)
	}
	if s.name == "" {
		if s.err == nil {
			if s.project == "" {
				muted("No Skills are registered in this Workspace. Use ctxferry skill add, then Refresh.")
			} else {
				muted("This Project has no shared Skills selected.")
			}
		}
		return
	}
	if s.receipt != "" {
		banner(toneOk, "Local installation receipt", s.receipt+" · Shared pin approval is unchanged.", nil)
	}
	managementColumns(func() {
		if s.action != "" {
			d.skillPlanView()
		}
		d.skillInstallView()
	}, func() {
		selected := s.row >= 0 && s.row < len(s.preview.Files)
		if selected && !s.showPackages {
			s.skillFileInspector()
			ui.Button("View versions and source").OnClick(act(func() { s.showPackages = true }))
		} else {
			d.skillSourceInspector()
			if selected {
				ui.Button("Back to selected file").OnClick(act(func() { s.showPackages = false }))
			}
		}
	})
}

func (d *desktop) skillInstallView() {
	s := &d.skills
	state := s.targetState
	card().Children(func() {
		cardHeader(icSkill, "Local installation", "User-level target on "+d.data.Device.Name, nil)
		workDetail("Target path", state.Path)
		switch state.Status {
		case "installed":
			label := "Installed"
			if len(state.Issues) != 0 {
				label = "Installed receipt present · files need review"
			}
			strong(label + " · " + skillMode(state.Mode))
			if state.Installed != nil && !state.Shared && state.Installed.SourceKind == "git" && s.candidate != "rollback" {
				muted("Candidate Git pin")
				textInput(&s.ref, "skills_page.s.ref").Placeholder("Full commit or refs/tags/<release>").Style(style.Width(style.Fill)).Label("Candidate Git pin").Disabled(s.busy).OnChange(typing(s.clearPreview))
			}
			actionLabel := "Preview " + skillAction(s.candidate, "") + "…"
			noApprovedPin := s.candidate != "rollback" && state.Shared && s.sharedPin() == nil
			ui.Button(actionLabel).Disabled(s.busy || state.Installed == nil || noApprovedPin).OnClick(act(func() { d.previewSkill(s.candidate) }))
		case "recovery-pending":
			banner(toneAttention, "Interrupted installation", "Review the recovery plan before any other change to this target.", nil)
			ui.Button("Preview recovery…").Disabled(s.busy).OnClick(act(func() { d.previewSkill("install") }))
		default:
			muted("Not installed")
			ui.Button("Preview install…").Disabled(s.busy || len(state.Issues) > 0).OnClick(act(func() { d.previewSkill("install") }))
		}
		if s.action == "" {
			skillIssues(state.Issues)
		}
	})
}

func (s *skillsState) candidatePicker() {
	state := s.targetState
	update := "Reread local source"
	switch {
	case state.Shared:
		update = "Approved shared pin"
		if pin := s.sharedPin(); pin != nil {
			update = "Shared · " + skillShortPin(pin)
		} else {
			update += " unavailable"
		}
	case state.Installed.SourceKind == "git":
		update = "Specified Git pin"
	}
	rollback := "Previous installed version"
	if state.Previous != nil {
		rollback = "Previous local · " + skillShortPin(state.Previous)
	}
	choices, selected := []string{update}, update
	if state.CanRollback {
		choices = append(choices, rollback)
		if s.candidate == "rollback" {
			selected = rollback
		}
	}
	workPicker("Candidate pin", &selected, choices, s.busy, func() {
		s.candidate = "update"
		if selected == rollback {
			s.candidate = "rollback"
		}
		s.clearPreview()
	})
}

func (d *desktop) skillPlanView() {
	s := &d.skills
	p := &s.preview
	title := skillAction(s.action, p.Status)
	ui.Column().Style(style.Width(style.Fill), style.Gap(sp3), style.Padding(sp4), style.Radius(radiusCard), style.Background(tk.Surface), style.BorderWidth(1.5), style.BorderColor(tk.BorderStrong), style.BorderStyle(style.Dashed)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
			previewBadge()
			section(title + " plan")
			if len(p.Issues) > 0 {
				localChanges := 0
				for _, file := range p.Files {
					if file.LocalChanged {
						localChanges++
					}
				}
				message := fmt.Sprintf("%s · %s paused", plural(len(p.Issues), "blocking issue", "blocking issues"), title)
				if localChanges > 0 {
					message = fmt.Sprintf("%s local drift · %s paused", plural(localChanges, "file has", "files have"), title)
				}
				pill(toneAttention, message)
			} else if !s.scanned.IsZero() {
				pill(toneOk, "Rescanned · 0 blockers · "+s.scanned.Local().Format("15:04:05"))
			}
		})
		if s.busy {
			muted("Building " + s.name + " · " + s.target + " plan…")
			return
		}
		if p.Status == "" {
			ui.Button("Rescan and build plan").OnClick(act(func() { d.previewSkill(s.action) }))
			return
		}
		if len(p.Issues) == 0 && s.scanned.IsZero() {
			switch p.Status {
			case "unchanged":
				muted("The candidate pin matches the local installation.")
			case "installed":
				muted("This target already has the planned version.")
			default:
				muted(plural(len(p.Files), "file record", "file records") + " · waiting for confirmation")
			}
		}
		if len(p.Files) > 0 {
			columns := []ui.TableColumn{{Title: "Target file"}, {Title: "Plan", Width: 82}, {Title: "Local copy", Width: 110}}
			path := func(file app.DesktopSkillDiff) string { return file.Path }
			ui.Table(p.Files, path, columns, func(file app.DesktopSkillDiff, col int) {
				value := file.Path
				if col == 1 {
					value = skillFileAction(file)
				}
				if col == 2 {
					switch {
					case file.LocalChanged:
						value = "Local drift"
					case file.Before == nil:
						value = "Target absent"
					default:
						value = "Matches receipt"
					}
				}
				ui.Text(value).Style(style.NoWrap(true), style.Ellipsis("…")).Tooltip(value)
			}).Select(bindIndex(&s.row, p.Files, path, func() {
				if s.row >= 0 && s.row < len(p.Files) {
					s.showLocal = p.Files[s.row].LocalChanged
				}
				s.updateDiff()
			})).RowLabel(path).Style(style.Width(style.Fill), style.Height(float32(min(8, len(p.Files))+1)*31+10))
		}
		ui.Row().Style(style.Width(style.Fill), style.Gap(sp4), style.Wrap(true)).Children(func() {
			if p.Before != nil && p.Before.Digest != "" {
				muted("Installed · " + skillShortPin(p.Before))
			}
			if p.After != nil {
				strong("Candidate · " + skillShortPin(p.After))
			}
		})
		if s.diff != nil {
			s.skillDiffView()
		}
		scope := "Writes only the local user-level target and installation receipt."
		if s.sharedPin() != nil {
			scope += " The approved shared pin remains unchanged."
		}
		muted(scope)
		confirmToken(confirmSpec{tokenLabel: "Skill plan token", token: p.Confirmation})
		ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
			ui.Button("Rescan and build plan").OnClick(act(func() { d.previewSkill(s.action) }))
			ui.Spacer()
			ui.PrimaryButton("Confirm " + title).Disabled(p.Confirmation == "" || s.err != nil).OnClick(act(d.confirmSkill))
		})
		skillIssues(p.Issues)
	})
}

func (s *skillsState) sharedPin() *app.SkillPackage {
	for _, entry := range s.entries {
		if entry.Name == s.name {
			return entry.Shared
		}
	}
	return nil
}

func (s *skillsState) skillDiffView() {
	file := s.preview.Files[s.row]
	label := "Installed version → candidate version"
	switch {
	case s.showLocal:
		label = "Installed version → current local file (drift)"
	case s.action == "install":
		label = "Existing target file → version to be written"
	}
	ui.Text(label+" · "+file.Path).Style(style.FontWeight(style.Bold), style.TextColor(tk.Text))
	editor.DiffView(s.diff).Style(style.Width(style.Fill), style.Height(160))
}

func (d *desktop) skillSourceInspector() {
	s := &d.skills
	card().Children(func() {
		cardHeader(icLayers, "Installation intent and source", "Approved shared intent is independent of the local receipt.", nil)
		if pin := s.sharedPin(); pin != nil {
			workDetail("Shared pin", skillPin(pin))
			workDetail("Shared source", skillSource(pin))
		}
		if pkg := s.targetState.Installed; pkg != nil {
			ui.Divider()
			workDetail("Installed pin", skillPin(pkg))
			workDetail("Installation source", skillSource(pkg))
			if pkg.Commit != "" {
				workDetail("Installed package SHA-256", pkg.Digest)
			}
			workDetail("Ownership", "This device · CtxFerry · "+skillMode(s.targetState.Mode))
		} else if pkg := s.targetState.Available; pkg != nil {
			workDetail("Available pin", skillPin(pkg))
			workDetail("Package source", skillSource(pkg))
		}
		if pkg := s.preview.After; pkg != nil {
			ui.Divider()
			workDetail("Candidate pin", skillPin(pkg))
			workDetail("Candidate source", skillSource(pkg))
			workDetail("License", pkg.License)
			if pkg.Commit != "" {
				workDetail("Candidate package SHA-256", pkg.Digest)
			}
			if s.preview.Link != "" {
				workDetail("Symlink source", s.preview.Link)
			}
		}
	})
}

func (s *skillsState) skillFileInspector() {
	file := s.preview.Files[s.row]
	card().Children(func() {
		cardHeader(icFile, "Selected target file", skillFileAction(file), nil)
		workDetail("Destination", filepath.Join(s.preview.Path, filepath.FromSlash(file.Path)))
		if file.LocalChanged {
			banner(toneAttention, "Local drift", "The current file differs from the installation receipt. Candidate and drift diffs are separate views.", nil)
		}
		skillFileDigest("Installed file", file.Before)
		skillFileDigest("Candidate file", file.After)
		if file.LocalChanged {
			skillFileDigest("Current local file", file.Local)
			ui.Button("View installed → local drift").Disabled(s.showLocal).OnClick(act(func() {
				s.showLocal = true
				s.updateDiff()
			}))
			ui.Button("View installed → candidate").Disabled(!s.showLocal).OnClick(act(func() {
				s.showLocal = false
				s.updateDiff()
			}))
		}
	})
}

func skillFileDigest(title string, file *app.DesktopSkillText) {
	if file == nil {
		return
	}
	label := title + " SHA-256"
	if file.Exec {
		label += " · executable"
	}
	switch file.Kind {
	case "binary":
		label += " · binary"
	case "large":
		label += " · above text preview limit"
	case "unavailable":
		label = title + " · content unavailable for preview"
	}
	workDetail(label, file.Digest)
}

func (s *skillsState) updateDiff() {
	s.diff = nil
	if s.row < 0 || s.row >= len(s.preview.Files) {
		return
	}
	file := s.preview.Files[s.row]
	before, after := file.Before, file.After
	if s.showLocal {
		after = file.Local
	}
	if before != nil && before.Kind != "text" || after != nil && after.Kind != "text" {
		return
	}
	var oldText, newText string
	if before != nil {
		oldText = before.Contents
	}
	if after != nil {
		newText = after.Contents
	}
	if oldText == newText {
		return
	}
	s.diff = &editor.DiffState{
		Old: editor.NewBuffer(oldText), New: editor.NewBuffer(newText),
		Layout: editor.DiffUnified, ExpandUnchanged: true, Wrap: true,
	}
}

func skillIssues(issues []app.SkillProblem) {
	for _, issue := range issues {
		message := issue.Message
		switch issue.Code {
		case "skill-external-edit":
			message = "Local files differ from the installation receipt. Reconcile them externally, then rescan."
		case "platform-unsupported":
			message = "This Skill does not apply to the current platform. " + issue.Message
		}
		ui.Text(message+" · "+issue.Code).Style(style.Width(style.Fill), style.TextColor(tk.Conflict))
		for _, path := range issue.Paths {
			ui.Text(path).Style(style.Width(style.Fill), style.TextColor(tk.Conflict)).Selectable()
		}
	}
}

func skillAction(action, status string) string {
	switch action {
	case "rollback":
		return "rollback"
	case "update":
		return "update"
	default:
		if status == "recovery-pending" {
			return "recovery"
		}
		return "install"
	}
}

func skillFileAction(file app.DesktopSkillDiff) string {
	switch {
	case file.Before == nil && file.After != nil:
		return "Add"
	case file.Before != nil && file.After == nil:
		return "Delete"
	case file.Before != nil && file.After != nil && (file.Before.Digest != file.After.Digest || file.Before.Exec != file.After.Exec):
		return "Replace"
	default:
		return "Keep"
	}
}

func skillMode(mode string) string {
	if mode == "symlink" {
		return "Managed symlink"
	}
	return "Managed copy"
}

func skillPin(p *app.SkillPackage) string {
	pin := "sha256:" + p.Digest
	if p.Commit != "" {
		pin = p.Commit
	}
	if p.Release != "" {
		pin = p.Release + " · " + pin
	}
	return pin
}

func skillShortPin(p *app.SkillPackage) string {
	pin := p.Digest
	if p.Commit != "" {
		pin = p.Commit
	}
	return pin[:min(12, len(pin))]
}

func skillSource(p *app.SkillPackage) string {
	if p.SourceKind == "private" {
		return "Workspace private snapshot"
	}
	if p.Subdir != "" && p.Subdir != "." {
		return p.SourceURL + " · " + p.Subdir
	}
	return p.SourceURL
}
