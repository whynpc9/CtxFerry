package main

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

var conflictBorder = tk.Border

const conflictReceipt = "Local revision created"

func init() {
	desktopPages[pageConflict] = (*desktop).conflictView
}

func identifier(label, value string) {
	ui.Text(label+" "+value).Style(s.Font(fontMono), s.FontSize(fsMono), s.Width(s.Fill), s.TextColor(tk.Muted)).Selectable()
}

func (d *desktop) conflictToolbar() {
	p := d.conflict
	ui.Button("Back to Queue").Disabled(p.writing).OnClick(act(d.back))
	if p.revision == "" {
		ui.Button("Refresh comparison").Disabled(p.loading || p.writing).OnClick(act(d.loadConflict))
	}
}

func (d *desktop) conflictView() {
	p := d.conflict
	if p == nil {
		return
	}
	if p.revision != "" {
		read := "Reread pending"
		if !d.data.ReadAt.IsZero() && !d.data.ReadAt.Before(p.resolvedAt) {
			read = "Reread " + d.data.ReadAt.Local().Format("15:04:05")
		}
		receiptPanel(receipt{
			heading: conflictReceipt,
			rows: []kvRow{
				{k: "Document", v: p.resolvedTitle()},
				{k: "Resolution", v: choiceLabel(p.choice, p.version(p.choice)) + " · confirmed against conflict token"},
				{k: "Record ID", v: p.id, mono: true},
				{k: "Local revision", v: p.revision, mono: true},
			},
			ev: evidence{
				written: "Saved " + p.resolvedAt.Local().Format("15:04:05"), writtenDetail: "Local revision " + p.revision,
				read: read, readDetail: "The Queue was refreshed after the write",
				published: "Not yet", pubDetail: valueOr(d.waitingHold(), "Queued for the running service"), pubTone: tonePending,
			},
			actions: func() {
				ui.PrimaryButton("View waiting revision").Disabled(d.loading).OnClick(act(func() {
					d.back()
					d.syncState.setFilter(queuePending)
				}))
			},
		})
		return
	}
	pageHeader("Resolve conflict", "Keep one whole side, or replace the document with new content. The result is saved locally, then queued for publication.", func() {
		ui.Button("Refresh comparison").Disabled(p.loading || p.writing).OnClick(act(d.loadConflict))
	})
	if p.detail.ConflictID != "" {
		items := []scopeItem{{label: "Record", value: p.title(), id: p.id, icon: icFile}, {label: "Conflict token", value: shortID(p.detail.ConflictID), id: p.detail.ConflictID, icon: icKey}}
		if p.detail.Project != "" {
			items = append([]scopeItem{{label: "Project", value: p.detail.Project, icon: icFolder}}, items...)
		}
		scopeBar(items, nil)
	}
	if p.loading {
		muted("Reading base, local and remote versions…")
	}
	if p.err != "" {
		banner(toneAttention, "Comparison needs attention", p.err, nil)
	}
	if p.detail.ConflictID == "" {
		return
	}
	d.conflictComparison(p)
	d.conflictResolution(p)
}

func (p *conflictPage) title() string {
	for _, v := range []*app.ConflictVersion{p.detail.Local, p.detail.Remote, p.detail.Base} {
		if name := conflictVersionTitle(v); name != "" {
			return name
		}
	}
	return p.id
}

func (p *conflictPage) resolvedTitle() string {
	if p.choice == "edit" {
		return p.draft.input.Title
	}
	if title := conflictVersionTitle(p.version(p.choice)); title != "" {
		return title
	}
	return p.title()
}

func conflictVersionTitle(v *app.ConflictVersion) string {
	if v != nil {
		for _, field := range []string{"title", "name", "slug"} {
			if label, ok := payload(v)[field].(string); ok && label != "" {
				return label
			}
		}
	}
	return ""
}

func (p *conflictPage) description() string {
	kind := "Shared record"
	if v := p.detail.Local; v != nil {
		kind = v.Kind
		if kind == "context" {
			kind = "Context document"
		}
	}
	parts := []string{p.title(), kind}
	if p.detail.Project != "" {
		parts = append([]string{p.detail.Project}, parts...)
	}
	return strings.Join(parts, "  /  ")
}

type comparisonField struct {
	key     string
	label   string
	changed bool
}

func versionFields(v *app.ConflictVersion) map[string]any {
	if v == nil {
		return nil
	}
	fields := map[string]any{"record.deleted": "Active"}
	if v.Deleted {
		fields["record.deleted"] = "Deleted"
	}
	for key, value := range payload(v) {
		fields[key] = value
	}
	return fields
}

func comparisonFields(versions [3]map[string]any) []comparisonField {
	keys := make(map[string]bool)
	for _, fields := range versions {
		for key := range fields {
			keys[key] = true
		}
	}
	labels := map[string]string{
		"body": "Body", "summary": "Document summary", "title": "Title", "name": "Name", "record.deleted": "Record state",
	}
	order := []string{"body", "summary", "title", "name"}
	var remaining []string
	for key := range keys {
		if !slices.Contains(order, key) {
			remaining = append(remaining, key)
		}
	}
	slices.Sort(remaining)
	var fields []comparisonField
	for _, key := range append(order, remaining...) {
		if !keys[key] {
			continue
		}
		label := labels[key]
		if label == "" {
			label = key
		}
		value, present := versions[1][key]
		changed := false
		for _, side := range []int{0, 2} {
			if versions[side] != nil {
				other, otherPresent := versions[side][key]
				changed = changed || otherPresent != present || !reflect.DeepEqual(other, value)
			}
		}
		fields = append(fields, comparisonField{key, label, changed})
	}
	return fields
}

func (d *desktop) conflictComparison(p *conflictPage) {
	versions := [3]*app.ConflictVersion{p.detail.Base, p.detail.Local, p.detail.Remote}
	names := [3]string{"Common base", "Local version", "Remote version"}
	choices := [3]string{"", "local", "remote"}
	maps := [3]map[string]any{versionFields(versions[0]), versionFields(versions[1]), versionFields(versions[2])}
	fields := comparisonFields(maps)
	changed := 0
	for _, field := range fields {
		if field.changed {
			changed++
		}
	}
	ui.Row().Style(s.Width(s.Fill), s.Gap(sp2), s.Wrap(true)).Children(func() {
		section("Three-way comparison")
		muted(plural(changed, "visible field differs", "visible fields differ"))
		ui.Spacer()
		ui.Checkbox(bindValue(&p.all), "Show all fields")
	})
	narrow := width < stackedVersions
	cards := ui.Row().Style(s.Width(s.Fill), s.Align(s.Stretch), s.Gap(sp3))
	if narrow {
		cards.Style(s.Direction(s.Vertical))
	}
	cards.Children(func() {
		for i, v := range versions {
			border := conflictBorder
			selected := p.choice != "" && p.choice == choices[i]
			if selected {
				border = tk.Accent
			}
			card := ui.Column().Key(names[i]).Style(s.MinWidth(0), s.Gap(sp2), s.Padding(sp4), s.BorderWidth(1), s.BorderColor(border), s.Radius(radiusCard), s.Background(tk.Surface))
			if !narrow {
				card.Style(s.Grow(1), s.Basis(0))
			}
			card.Children(func() {
				d.conflictCard(names[i], v, selected, maps[i], fields, p.diffs[i], p.all)
			})
		}
	})
}

func (d *desktop) conflictCard(name string, v *app.ConflictVersion, selected bool, values map[string]any, fields []comparisonField, diffs map[string]*conflictTextDiff, all bool) {
	ui.Row().Style(s.Width(s.Fill), s.Gap(sp2)).Children(func() {
		h2(name)
		if selected {
			pill(toneAccent, "Selected")
		}
	})
	if v == nil {
		muted("This side does not exist")
		return
	}
	strong(d.conflictDevice(v.Provenance.DeviceID))
	monoMuted(v.Provenance.DeviceID).Selectable()
	muted(conflictTime(v.Provenance.UpdatedAt))
	identifier("Revision", v.Revision)
	if v.Deleted {
		pill(toneBlocked, "Deleted on this side")
	}
	ui.Divider()
	for _, field := range fields {
		if !all && !field.changed && !(field.key == "record.deleted" && v.Deleted) {
			continue
		}
		if diff := diffs[field.key]; diff != nil {
			diff.show(field.label)
			continue
		}
		value, present := values[field.key]
		label := field.label
		if field.changed {
			label += " · changed"
		}
		ui.Text(label).Style(s.FontSize(fsMeta), s.FontWeight(s.Bold), s.TextColor(tk.Muted))
		conflictValue(v, field, value, present)
	}
	if slices.Contains(v.Hidden, "body") {
		muted("Body not included in this version")
	}
}

func (d *desktop) conflictDevice(id string) string {
	if id == "" {
		return "Unknown device"
	}
	if local := d.data.Device; id == local.ID && local.Name != "" {
		return local.Name + " · " + local.OS + "/" + local.Arch
	}
	return "Unknown device environment"
}

func conflictTime(raw string) string {
	stamp, err := time.Parse(time.RFC3339Nano, raw)
	if err != nil {
		return raw
	}
	stamp = stamp.Local()
	if stamp.Format("2006-01-02") == time.Now().Format("2006-01-02") {
		return "today " + stamp.Format("15:04:05")
	}
	return stamp.Format("2006-01-02 15:04:05")
}

func conflictValue(v *app.ConflictVersion, field comparisonField, value any, present bool) {
	switch {
	case !present && slices.Contains(v.Hidden, field.key):
		muted("Not included in this version")
	case !present || value == nil:
		muted("Not set")
	case value == "":
		muted("(empty text)")
	default:
		body, ok := value.(string)
		if !ok {
			data, _ := json.MarshalIndent(value, "", "  ")
			body = string(data)
		}
		if len(body) > 1200 {
			textArea(&body, "conflict_view.body").Label(field.label).ReadOnly(true).Style(s.Height(148), s.Width(s.Fill))
		} else {
			ui.Text(body).Style(s.FontSize(fsBody), s.TextColor(tk.Text), s.LineHeight(1.45)).Selectable()
		}
	}
}

func choiceLabel(choice string, v *app.ConflictVersion) string {
	if choice == "edit" {
		return "Replace document"
	}
	if choice == "local" {
		if v != nil && v.Deleted {
			return "Apply local deletion"
		}
		return "Keep local version"
	}
	if v != nil && v.Deleted {
		return "Apply remote deletion"
	}
	return "Keep remote version"
}

func choiceDescription(choice string, v *app.ConflictVersion) string {
	if choice == "edit" {
		return "Writes new content in the same shared storage, then queues it for publication."
	}
	if v != nil && v.Deleted {
		return "Deletes the record on every device once the new revision is published."
	}
	return "Restores this side's complete visible revision as the new local result."
}

func (d *desktop) conflictResolution(p *conflictPage) {
	card().Children(func() {
		cardHeader(icMerge, "Resolution", "Compare all available evidence before choosing. Nothing is written until confirmation.", nil)
		chosen := bindValue(&p.choice)
		ui.RadioGroup(func() {
			for _, choice := range []string{"local", "remote"} {
				v := p.version(choice)
				ui.Radio(chosen, choice, choiceLabel(choice, v)).Disabled(p.loading || p.writing || p.review || v == nil)
			}
			if p.editSource() != nil {
				ui.Radio(chosen, "edit", choiceLabel("edit", nil)).Disabled(p.loading || p.writing || p.review)
			}
		}).Style(s.Direction(s.Horizontal), s.Wrap(true), s.Gap(sp3)).Label("Resolution choice")
		if p.choice != "" {
			muted(choiceDescription(p.choice, p.version(p.choice)))
		}
		switch p.choice {
		case "edit":
			if p.draft == nil {
				p.startDraft()
			}
			if p.draft != nil {
				p.editView()
			}
		case "local", "remote":
			if v := p.version(p.choice); v != nil {
				d.conflictPreview(v)
			}
		default:
			muted("Choose a whole side or replace an eligible Context document.")
		}
		if p.choice != "" && !d.compact {
			ui.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
				confirmToken(confirmSpec{tokenLabel: "conflict token", token: p.detail.ConflictID})
				ui.Spacer()
				ui.Button("Cancel").Disabled(p.writing).OnClick(act(d.back))
				ui.PrimaryButton(choiceLabel(p.choice, p.version(p.choice))).Label("Confirm " + choiceLabel(p.choice, p.version(p.choice))).Disabled(typed(func() bool { return !p.canConfirm() })).OnClick(act(func() { d.resolveConflict(p) }))
			})
			if p.writing {
				muted("Saving the local revision and rereading the Queue…")
			}
		}
	})
}

func (d *desktop) conflictPreview(v *app.ConflictVersion) {
	previewPanel("Result preview", choiceDescription(d.conflict.choice, v), []effect{
		{toneAccent, d.conflictDevice(v.Provenance.DeviceID), "Source revision " + v.Revision},
		{tonePending, "Publication", "Saved locally and queued; other devices receive it only after a confirmed commit."},
	}, nil, func() {
		if v.Kind == "context" {
			for _, field := range []comparisonField{{key: "summary", label: "Document summary"}, {key: "body", label: "Body"}} {
				value, present := payload(v)[field.key]
				if field.key == "summary" && !present {
					continue
				}
				conflictValue(v, field, value, present)
			}
		}
	})
}

func (p *conflictPage) editView() {
	draft := p.draft
	input := &draft.input
	well().Disabled(p.writing || p.loading || p.review).Children(func() {
		strong("Replacement body")
		muted("This input replaces the complete body. The document keeps its name and scope.")
		textArea(&input.Body, "conflict_view.input.Body").Label("Edit replacement body").Style(s.Width(s.Fill), s.Height(112))
		ui.Collapsible("Edit title and summary", bindValue(&p.metadata), func() {
			muted("Title")
			textInput(&input.Title, "conflict_view.input.Title").Label("Title").Style(s.Width(s.Fill))
			muted("Document summary")
			textArea(&draft.summary, "conflict_view.draft.summary").Label("Document summary").Style(s.Width(s.Fill), s.Height(70))
		})
	})
}

func (d *desktop) conflictConfirmation(p *conflictPage) {
	if !p.confirm {
		return
	}
	ui.Dialog(bindValue(&p.confirm), func(ui.Element) {
		ui.Column().Style(s.Width(420), s.Gap(sp3)).Children(func() {
			section("Confirm local revision")
			strong(p.description())
			muted("Resolution · " + choiceLabel(p.choice, p.version(p.choice)))
			confirmToken(confirmSpec{tokenLabel: "conflict token", token: p.detail.ConflictID})
			ui.Row().Style(s.Gap(sp2), s.Justify(s.End)).Children(func() {
				ui.Button("Cancel").AutoFocus().OnClick(act(func() { p.confirm = false }))
				ui.PrimaryButton("Confirm revision").OnClick(act(func() {
					p.confirm = false
					d.resolveConflict(p)
				}))
			})
		})
	})
}
