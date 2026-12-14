package main

import (
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"github.com/sergi/go-diff/diffmatchpatch"
	"github.com/whynpc9/CtxFerry/internal/app"
)

type conflictTextDiff struct {
	base, version string
	parts         []diffmatchpatch.Diff
	open          bool
	viewer        *editor.DiffState
}

// Compute short inline differences before updating the UI. Longer texts use
// MyGo's virtualized diff viewer on demand to keep the three cards compact.
func conflictTextDiffs(detail app.ConflictDetail) [3]map[string]*conflictTextDiff {
	var diffs [3]map[string]*conflictTextDiff
	baseline := versionFields(detail.Base)
	match := diffmatchpatch.New()
	match.DiffTimeout = 25 * time.Millisecond
	for i, version := range [3]*app.ConflictVersion{nil, detail.Local, detail.Remote} {
		diffs[i] = make(map[string]*conflictTextDiff)
		for key, value := range versionFields(version) {
			if key == "record.deleted" {
				continue
			}
			before, haveBase := baseline[key].(string)
			after, haveVersion := value.(string)
			if !haveBase || !haveVersion || before == after {
				continue
			}
			diff := &conflictTextDiff{base: before, version: after}
			if len(before) <= 1200 && len(after) <= 1200 {
				parts := match.DiffCleanupSemantic(match.DiffMain(before, after, false))
				if len(parts) <= 30 {
					diff.parts = parts
				}
			}
			diffs[i][key] = diff
		}
	}
	return diffs
}

func (diff *conflictTextDiff) show(label string) {
	if diff.parts == nil {
		ui.Text(label+" · changed").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(tk.Muted))
		ui.TextArea(ui.NewSignal(diff.version)).ReadOnly(true).Label(label).Style(s.Height(112), s.Width(s.Fill))
		ui.Collapsible("View line additions and removals", bindValue(&diff.open), func() {
			if diff.viewer == nil {
				diff.viewer = &editor.DiffState{
					Old: editor.NewBuffer(diff.base), New: editor.NewBuffer(diff.version),
					Layout: editor.DiffUnified, Wrap: true, Indicators: editor.DiffClassic,
				}
			}
			editor.DiffView(diff.viewer).Style(s.Height(180), s.Width(s.Fill))
		})
		return
	}

	var spans []ui.Span
	var removed []string
	added := false
	for _, part := range diff.parts {
		span := ui.Span{Text: part.Text}
		switch part.Type {
		case diffmatchpatch.DiffDelete:
			removed = append(removed, part.Text)
			continue
		case diffmatchpatch.DiffInsert:
			span.Style = s.Background(s.Hex("#c5e6c1"))
			added = true
		}
		spans = append(spans, span)
	}
	ui.Row().Style(s.Gap(8)).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(tk.Muted))
		if added {
			ui.Text("+ Added").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Hex("#256042")))
		}
	})
	if diff.version == "" {
		ui.Text("(empty text)").Style(s.TextColor(tk.Muted))
	} else {
		ui.Spans(spans).Style(s.FontSize(15), s.TextColor(ink)).Selectable()
	}
	if len(removed) > 0 {
		ui.Text("− Removed").Style(s.FontSize(13), s.FontWeight(s.Bold), s.TextColor(s.Hex("#823632")))
		for _, text := range removed {
			ui.Text(text).Style(s.TextColor(s.Hex("#823632")), s.Strikethrough(true)).Selectable()
		}
	}
}
