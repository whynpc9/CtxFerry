package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

var (
	ink    = tk.Text
	line   = tk.Border
	accent = tk.Accent
)

func section(s string)   { h2(s) }
func secondary(s string) { muted(s) }
func valueOr(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

func detail(label, value string) {
	ui.Row().Style(style.Width(style.Fill), style.Align(style.Start), style.Gap(12), style.Padding(4, 0)).Children(func() {
		ui.Text(label).Style(style.Width(136), style.TextColor(tk.Muted), style.FontSize(fsMeta))
		ui.Text(value).Style(style.Grow(1), style.TextColor(tk.Text), style.FontSize(fsBody), style.LineHeight(1.45))
	})
}

func notice(message string) {
	banner(toneAttention, "Attention", message, nil)
}

// view is the window's content. It runs once; the content is made anew
// from the desktop's state whenever invalidate changes rev, or the window's
// width crosses one of the widths the pages lay out by (widthSteps).
func (d *desktop) view() {
	c := ui.Current()
	c.SetTheme(theme())
	size := c.Size()
	type shown struct {
		rev  uint64
		step int
	}
	ui.DynamicOn(func() shown { return shown{rev.Get(), widthStep(size.Get().Width)} }, func(at shown) {
		width = size.Peek().Width
		render(c, func() { d.content(width < compactWidth) })
	})
}

// The widths the content lays out by: below compactWidth the window is
// compact, and below the others the Queue and the conflict comparison
// stack their columns.
const (
	compactWidth    = 1100
	stackedColumns  = 1000
	stackedVersions = 980
)

var widthSteps = []float32{stackedVersions, stackedColumns, compactWidth}

func widthStep(w float32) int {
	step := 0
	for step < len(widthSteps) && w >= widthSteps[step] {
		step++
	}
	return step
}

// width is the window's width as the content was last made.
var width float32

func (d *desktop) content(compact bool) {
	d.compact = compact
	ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Align(style.Stretch), style.Background(tk.Surface)).Children(func() {
		if compact {
			d.rail()
		} else {
			d.wideSidebar()
		}
		ui.Column().Style(style.Grow(1), style.Align(style.Stretch)).Children(func() {
			d.topBar(compact)
			key := d.route.Page
			switch d.route.Page {
			case pageSync:
				key = fmt.Sprintf("%s-%d", key, d.syncState.tab)
			case pageArtifacts, pageDevice:
				key = fmt.Sprintf("%s-%d", key, d.route.Section)
			case pageProjects:
				key = fmt.Sprintf("%s-%s-%d", key, d.route.ProjectID, d.route.Section)
			}
			// Each page keeps where it was scrolled while the content is made
			// anew; the pages that reset their scroll own their state.
			var scroll *ui.ScrollState
			switch d.route.Page {
			case pageSync:
				scroll = scrollOf(&d.syncState.scroll)
			case pageConflict:
				if d.conflict != nil {
					scroll = scrollOf(&d.conflict.scroll)
				}
			case pageProjects:
				switch {
				case d.onProjectTab(projectCredentials):
					scroll = scrollOf(&d.secrets.scroll)
				case d.onProjectTab(projectResources):
					scroll = scrollOf(&d.fleet.scroll)
				}
			}
			if scroll == nil {
				if d.scrolls == nil {
					d.scrolls = map[string]*ui.ScrollState{}
				}
				if scroll = d.scrolls[key]; scroll == nil {
					scroll = ui.NewScrollState()
					d.scrolls[key] = scroll
				}
			}
			ui.ScrollView().Key(key).TrackScroll(scroll).Style(style.Grow(1), style.Width(style.Fill), style.Background(tk.Page)).Label("Page content").Children(func() {
				var padding float32 = sp5
				var gap float32 = sp4
				if compact {
					padding, gap = sp4, sp3
				}
				ui.Column().Style(style.Width(style.Fill), style.Padding(padding, sp6), style.Gap(gap)).Children(func() {
					if d.data.ReadAt.IsZero() {
						d.catalogState()
						return
					}
					if d.err != nil {
						banner(toneAttention, "Refresh failed; showing a stale snapshot",
							"The last successful local read is preserved. Writes, backup and remote checks stay locked until Refresh succeeds.", nil)
					}
					if render := desktopPages[d.route.Page]; render != nil {
						render(d)
					}
				})
			})
			if compact {
				d.compactActionBar()
			}
		})
	})
}

// scrollOf returns the scroll state *p holds, made at the start when nil.
func scrollOf(p **ui.ScrollState) *ui.ScrollState {
	if *p == nil {
		*p = ui.NewScrollState()
	}
	return *p
}

func (d *desktop) wideSidebar() {
	ui.Column().Style(style.Width(sidebarW), style.NoShrink(true), style.Background(tk.Canvas), style.BorderColor(tk.Border), style.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Padding(sp4, sp4, sp3, sp4), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(26), style.Height(26), style.Radius(7), style.Background(tk.Accent), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ico(icMark, 16, tk.AccentText)
			})
			ui.Text("CtxFerry").Style(style.FontSize(15), style.FontWeight(650))
		})
		ui.Column().Style(style.Margin(0, sp3, sp3, sp3), style.Padding(sp1, sp2), style.Gap(3)).Children(func() {
			overline("WORKSPACE")
			if d.data.ReadAt.IsZero() {
				ui.Text("Not opened").Style(style.FontSize(fsBody), style.FontWeight(600), style.TextColor(tk.Muted))
			} else {
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					cut(ui.Text("Local Workspace").Style(style.FontSize(fsBody), style.FontWeight(600), style.Grow(1)))
					idChip(d.data.Workspace.ID)
				})
			}
			cut(mono(d.core.DataDir).Style(style.FontSize(fsMono-1), style.TextColor(tk.Muted))).Tooltip(d.core.DataDir)
		})
		d.sidebar()
		ui.Column().Style(style.Padding(sp3, sp4, sp4, sp4), style.Gap(sp2), style.BorderColor(tk.Border), style.BorderWidth(1, 0, 0, 0)).Children(func() {
			ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
				ico(icLaptop, 14, tk.Muted)
				ui.Text(valueOr(d.data.Device.Name, "This device")).Style(style.FontSize(fsMeta), style.FontWeight(600), style.Grow(1))
				if d.data.Device.ID != "" {
					idChip(d.data.Device.ID)
				}
			})
			if d.data.ReadAt.IsZero() {
				footLine(toneUnknown, "No readable catalog at this data root")
				return
			}
			footLine(d.serviceTone(), "Sync service "+d.serviceLabel())
			if d.publicationUnknown() {
				footLine(toneAttention, "Publication outcome unknown")
			} else if d.data.Sync.Head == "" {
				footLine(toneUnknown, "No confirmed publication yet")
			} else {
				footLine(toneNeutral, "Confirmed "+shortCommit(d.data.Sync.Head)+" · "+observedTime(d.data.Sync.LastSyncAt))
			}
		})
	})
}

func footLine(t tone, s string) {
	col, _ := t.colors()
	ui.Row().Style(style.Gap(sp2), style.Align(style.Start)).Children(func() {
		if t == toneNeutral {
			dot(tk.Muted).Style(style.Margin(3, 0, 0, 0))
		} else {
			ico(t.icon(), 12, col).Style(style.Margin(2, 0, 0, 0))
		}
		ui.Text(s).Style(style.FontSize(fsMeta), style.TextColor(tk.Muted), style.LineHeight(1.35), style.Grow(1), style.Shrink(1))
	})
}

func (d *desktop) rail() {
	ui.Column().Style(style.Width(railW), style.NoShrink(true), style.Background(tk.Canvas), style.BorderColor(tk.Border), style.Align(style.Center), style.Padding(sp3, 0), style.Gap(sp1), style.BorderWidth(0, 1, 0, 0)).Children(func() {
		ui.Box().Style(style.Width(30), style.Height(30), style.Radius(8), style.Background(tk.Accent), style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, sp3, 0)).
			Tooltip("CtxFerry · " + d.core.DataDir).Children(func() { ico(icMark, 18, tk.AccentText) })
		counts := d.attentionByPage()
		for _, item := range navItems {
			item := item
			on := primaryPage(d.route.Page) == item.page
			label := item.title
			n, badgeTone := d.navBadge(item.page, counts)
			if n > 0 {
				label += " · " + plural(n, "item needs attention", "items need attention")
			}
			b := ui.ButtonBase().Style(style.Width(40), style.Height(40), style.Radius(radiusControl), style.Align(style.Center), style.Justify(style.Center)).Label(label).Tooltip(label).Disabled(d.data.ReadAt.IsZero())
			if on {
				b.Style(style.Background(tk.AccentSoft)).AccessSelected(true)
			}
			b.Children(func() {
				col := tk.Muted
				if on {
					col = tk.Accent
				}
				ico(item.icon, 18, col)
				if n > 0 {
					strongC, _ := badgeTone.colors()
					ui.Box().Style(style.Position(style.Absolute), style.Top(3), style.Right(2), style.Width(16), style.Height(16), style.Radius(8), style.Background(strongC), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
						ui.Text(fmt.Sprint(n)).Style(style.FontSize(10), style.FontWeight(650), style.TextColor(tk.Surface))
					})
				}
			}).OnClick(act(func() { d.navigateRoot(item.page) }))
		}
		ui.Spacer()
		ui.Box().Style(style.Width(40), style.Height(40), style.Align(style.Center), style.Justify(style.Center)).Tooltip(valueOr(d.data.Device.Name, "This device") + " · " + shortID(d.data.Device.ID)).Children(func() {
			ico(icLaptop, 18, tk.Muted)
		})
	})
}

func (d *desktop) topBar(compact bool) {
	ui.Row().Style(style.Height(52), style.NoShrink(true), style.Padding(0, sp6), style.Gap(sp3), style.Align(style.Center), style.Background(tk.Surface), style.BorderColor(tk.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
		if back := d.backLabel(); back != "" && d.data.ReadAt.IsZero() == false {
			ui.Button("").Label("Back to " + back).Tooltip("Back restores the calling scope, filter and selection").Children(func() {
				ui.Icon(icArrowL).Style(style.FontSize(14))
				cut(ui.Text(back))
			}).OnClick(act(d.back))
			ui.Box().Style(style.Width(1), style.Height(20), style.Background(tk.Border))
		}
		crumbs := d.breadcrumbs()
		if len(crumbs) > 0 {
			if compact && d.backLabel() != "" {
				crumbs = crumbs[len(crumbs)-1:]
			} else if compact && len(crumbs) > 3 {
				crumbs = []string{crumbs[0], "…", crumbs[len(crumbs)-1]}
			}
			// The path is where the page is: Back, not a crumb, goes up it.
			ui.Breadcrumbs(crumbs, func(int) {}).Label("Location").Tooltip(strings.Join(d.breadcrumbs(), " › ")).Style(style.Grow(1), style.Shrink(1))
		} else {
			ui.Spacer()
		}
		if d.data.ReadAt.IsZero() {
			return
		}
		// Compact hides the rail labels: the pill counts Home's Attention
		// items, the same list, and opens it.
		if n := len(d.attention()) + d.openSetupSteps(); compact && d.route.Page != pageOverview && n > 0 {
			text := plural(n, "item needs attention", "items need attention")
			ui.Row().Style(style.NoShrink(true), style.Gap(5), style.Padding(4, sp2+2), style.Radius(radiusPill), style.Background(tk.ConflictSoft), style.Align(style.Center), style.Cursor(style.CursorPointer)).Label("Home: " + text).OnClick(act(func() { d.navigate(desktopRoute{Page: pageOverview}) })).Children(func() {
				ico(icAlert, 12, tk.Conflict)
				cut(ui.Text(text).Style(style.FontSize(fsMeta), style.FontWeight(560), style.TextColor(tk.Conflict)))
			})
		}
		if d.err != nil {
			pill(toneAttention, "Stale · read "+d.data.ReadAt.Local().Format("15:04:05"))
		} else if !compact {
			subtle("Read " + d.data.ReadAt.Local().Format("15:04:05")).Style(style.NoShrink(true))
		}
		label := "Refresh"
		if d.loading {
			label = "Refreshing…"
		}
		iconButton(icSync, label, false).Style(style.NoShrink(true)).Label("Refresh local view").Disabled(d.loading || d.syncState.backingUp).OnClick(act(func() {
			d.refresh()
			if d.onProjectTab(projectCredentials) || d.onProjectTab(projectResources) {
				d.refreshManagement()
			}
		}))
	})
}

func (d *desktop) catalogState() {
	d.readinessView()
}

func pageHeading(title, subtitle string) {
	pageHeader(title, subtitle, nil)
}

func metrics(children func()) {
	card().Style(style.Width(style.Fill), style.Padding(sp3, sp4)).Children(children)
}

func metric(label, value string, action func()) {
	ui.Column().Style(style.Basis(0), style.Grow(1), style.Gap(4)).Children(func() {
		secondary(label)
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Text(value).Style(style.FontSize(fsStat), style.FontWeight(650), style.TextColor(tk.Text))
			if action != nil {
				action()
			}
		})
	})
}

func observedTime(stamp *string) string {
	if stamp == nil {
		return "Not confirmed"
	}
	t, err := time.Parse(time.RFC3339Nano, *stamp)
	if err != nil {
		return "Time unavailable"
	}
	t = t.Local()
	if t.Format(time.DateOnly) == time.Now().Format(time.DateOnly) {
		return "today " + t.Format("15:04")
	}
	return t.Format("2006-01-02 15:04")
}

func shortCommit(head string) string {
	if len(head) > 7 {
		return head[:7]
	}
	return head
}

func (d *desktop) attentionCount() int {
	return d.conflictCount() + d.blockedCount()
}

func (d *desktop) conflictCount() int {
	if d.data.SyncErr != nil {
		return 0
	}
	seen := map[string]bool{}
	for _, record := range d.data.Queue {
		if record.Conflict {
			seen[record.ID] = true
		}
	}
	if len(seen) == 0 {
		return len(d.data.Sync.Conflicts)
	}
	return len(seen)
}

func (d *desktop) blockedCount() int {
	if d.data.SyncErr != nil {
		return 0
	}
	seen := map[string]bool{}
	for _, record := range d.data.Queue {
		if record.Blocked && !record.Conflict {
			seen[record.ID] = true
		}
	}
	if len(seen) == 0 && len(d.data.Queue) == 0 {
		return len(d.data.Sync.Blocked)
	}
	return len(seen)
}

func (d *desktop) waitingCount() int {
	if d.data.SyncErr != nil {
		return 0
	}
	return d.data.QueuePending
}

func plural(n int, singular, plural string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", singular)
	}
	return fmt.Sprintf("%d %s", n, plural)
}

func (d *desktop) serviceLabel() string {
	switch d.data.BackgroundSync.Status {
	case "running":
		return "running"
	case "installed":
		return "stopped"
	case "foreground-only":
		return "not installed"
	case "unavailable":
		return "unavailable"
	}
	return "unknown"
}

func (d *desktop) serviceTone() tone {
	if d.data.LastOutcome == "offline" {
		return toneUnknown
	}
	if d.data.BackgroundSync.Status == "running" {
		return toneOk
	}
	return toneUnknown
}

func (d *desktop) publicationUnknown() bool {
	return d.data.PublicationPending
}

func (d *desktop) waitingHold() string {
	switch {
	case d.publicationUnknown():
		return "Held until the uncertain publication is reconciled."
	case d.data.LastOutcome == "offline":
		return "Held while the remote is unreachable."
	case d.data.Sync.Head == "" && d.data.Sync.Config != nil:
		return "Held until the first publication."
	case d.data.BackgroundSync.Status != "running":
		return "Held until Sync runs."
	default:
		return ""
	}
}

func readinessError(err error) (string, string) {
	switch app.ClassifyCatalog(err) {
	case app.CatalogReady:
		return "", ""
	case app.CatalogUninitialized:
		return "Welcome to CtxFerry", "Set up this device by creating a Workspace or joining one. Nothing is written until you confirm."
	case app.CatalogMigrationRequired:
		return "This catalog needs migration", "Open it once with a matching CtxFerry CLI, then Refresh. The desktop will not migrate it implicitly."
	case app.CatalogUnsupportedSchema:
		return "This catalog is from a newer CtxFerry", "Update CtxFerry before opening this data root. Your existing catalog is preserved."
	default:
		return "The local catalog is unavailable", "Run ctxferry doctor for this data root, resolve the reported problem, then Refresh."
	}
}
