package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

// chrome describes the application shell around a page.
type chrome struct {
	nav    string   // "home", "projects", "artifacts", "device", "sync"
	crumbs []string // location trail; the last item is the current view
	back   string   // origin restored by Back; "" at a destination root
	s      snap

	compact bool
	// actions is a bar pinned under the scrolling page (compact reviews).
	actions func()
}

type dest struct {
	key, label string
	icon       *ui.SVG
}

var dests = []dest{
	{"home", "Home", icHome},
	{"projects", "Projects", icFolder},
	{"artifacts", "Artifacts", icPackage},
	{"device", "This device", icLaptop},
	{"sync", "Sync", icSync},
}

// badge is the number of open attention items a destination owns. Home
// shows the list itself, so it carries no badge.
func (s snap) badge(key string) int {
	switch key {
	case "projects":
		return s.projects
	case "artifacts":
		return s.artifacts
	case "device":
		return s.device
	case "sync":
		return s.sync
	}
	return 0
}

func badgeDetail(key string, n int) string {
	return fmt.Sprintf("%s: %s on Home", dests[indexOf(key)].label, plural(n, "attention item", "attention items"))
}

func indexOf(key string) int {
	for i, d := range dests {
		if d.key == key {
			return i
		}
	}
	return 0
}

func shell(c *ui.Context, ch chrome, page func()) {
	c.SetTheme(theme())
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(tk.Surface).Children(func() {
		if ch.compact {
			rail(c, ch)
		} else {
			sidebar(c, ch)
		}
		ui.Column(c).Grow(1).AlignItems(ui.Stretch).Children(func() {
			topBar(c, ch)
			ui.Scroll(c).Grow(1).Background(tk.Page).Label("Page content").Children(func() {
				col := ui.Column(c).Padding(sp5, sp6, sp6, sp6).Gap(sp4)
				if ch.compact {
					col.Padding(sp4, sp4, sp4, sp4).Gap(sp3)
				}
				col.Children(page)
			})
			if ch.actions != nil {
				ui.Row(c).Shrink(0).Gap(sp2).Padding(sp3, sp4).AlignItems(ui.Center).Background(tk.Sunken).
					BorderWidth(1, 0, 0, 0).BorderColor(tk.BorderStrong).Label("Confirmation actions").Children(ch.actions)
			}
		})
	})
}

// countBadge: the count of open attention items. Attention items always
// ask for an action, so the badge uses the attention tone; information
// alone never gets a badge.
func countBadge(c *ui.Context, n int, label string) ui.Element {
	return ui.Row(c).Padding(1, 7).Radius(radiusPill).Background(tk.ConflictSoft).Shrink(0).Label(label).Tooltip(label).Children(func() {
		ui.Text(c, fmt.Sprint(n)).FontSize(fsMeta - 0.5).FontWeight(650).TextColor(tk.Conflict)
	})
}

func sidebar(c *ui.Context, ch chrome) {
	s := ch.s
	ui.Column(c).Width(sidebarW).Shrink(0).Background(tk.Canvas).BorderWidth(0, 1, 0, 0).BorderColor(tk.Border).Children(func() {
		ui.Row(c).Gap(sp2).Padding(sp4, sp4, sp3, sp4).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(26, 26).Radius(7).Background(tk.Accent).Center().Children(func() {
				ico(c, icMark, 16, tk.AccentText)
			})
			ui.Text(c, "CtxFerry").FontSize(15).FontWeight(650)
		})
		ui.Column(c).Margin(0, sp3, sp3, sp3).Padding(sp1, sp2).Gap(3).Children(func() {
			overline(c, "WORKSPACE")
			if s.gate {
				ui.Text(c, "Not opened").FontSize(fsBody).FontWeight(600).TextColor(tk.Muted)
			} else {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					cut(ui.Text(c, wsName).FontSize(fsBody).FontWeight(600).Grow(1))
					idChip(c, wsID)
				})
			}
			cut(mono(c, "~/.local/share/ctxferry").FontSize(fsMono - 1).TextColor(tk.Muted)).Tooltip(dataRoot)
		})
		sel := ch.nav
		ui.Sidebar(c, &sel, func() {
			ui.SidebarSection(c, "", nil, func() {
				for _, d := range dests {
					n := s.badge(d.key)
					it := ui.SidebarItem(c, d.key, d.icon, d.label).Disabled(s.gate)
					if n > 0 {
						it.Children(func() { countBadge(c, n, badgeDetail(d.key, n)) })
					}
				}
			})
		}).Grow(1).Padding(0, sp2)

		ui.Column(c).Padding(sp3, sp4, sp4, sp4).Gap(sp2).BorderWidth(1, 0, 0, 0).BorderColor(tk.Border).Children(func() {
			ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
				ico(c, icLaptop, 14, tk.Muted)
				ui.Text(c, deviceName).FontSize(fsMeta).FontWeight(600).Grow(1)
				idChip(c, deviceID)
			})
			footLine(c, toneNeutral, deviceOSArc)
			if s.gate {
				footLine(c, toneUnknown, "Catalog not opened")
				return
			}
			if s.stale {
				footLine(c, toneAttention, "Last refresh failed")
			} else {
				footLine(c, toneOk, "Sync service running")
			}
			footLine(c, toneNeutral, "Confirmed "+s.confirmed+" · "+s.confAt)
		})
	})
}

func footLine(c *ui.Context, t tone, s string) {
	col, _ := t.colors()
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		if strings.HasPrefix(s, "Confirmed") {
			ico(c, icCommit, 12, tk.Muted)
		} else if t == toneNeutral {
			ico(c, icInfo, 12, tk.Muted)
		} else {
			ico(c, t.icon(), 12, col)
		}
		ui.Text(c, s).FontSize(fsMeta).TextColor(tk.Muted).LineHeight(1.35).Grow(1).Shrink(1)
	})
}

func topBar(c *ui.Context, ch chrome) {
	pad := float32(sp6)
	if ch.compact {
		pad = sp4
	}
	ui.Row(c).Height(52).Shrink(0).Padding(0, pad).Gap(sp3).AlignItems(ui.Center).Background(tk.Surface).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
		if ch.back != "" {
			ui.Button(c, "").Label("Back to " + ch.back).Tooltip("Back restores the calling scope, filters and selection").Children(func() {
				ui.Icon(c, icArrowL).FontSize(14)
				cut(ui.Text(c, ch.back))
			})
			ui.Box(c).Width(1).Height(20).Background(tk.Border)
		}
		if len(ch.crumbs) > 0 {
			crumbs := ch.crumbs
			if ch.compact && len(crumbs) > 3 {
				crumbs = []string{crumbs[0], "…", crumbs[len(crumbs)-1]}
			}
			chosen := len(crumbs) - 1
			ui.Breadcrumbs(c, crumbs, &chosen).Label("Location").Tooltip(strings.Join(ch.crumbs, " › ")).Grow(1).Shrink(1)
		} else {
			ui.Spacer(c)
		}
		if ch.s.gate {
			subtle(c, ch.s.readLabel()).Shrink(0)
			iconButton(c, icSync, "Refresh", false).Shrink(0)
			return
		}
		if ch.s.stale {
			pill(c, toneAttention, "Stale · "+ch.s.readLabel())
		} else {
			subtle(c, ch.s.readLabel()).Shrink(0)
		}
		if ch.compact {
			ui.Button(c, "").Label("Refresh").Tooltip("Refresh · reread this data root").Shrink(0).Children(func() {
				ui.Icon(c, icSync).FontSize(14)
			})
			return
		}
		iconButton(c, icSync, "Refresh", false).Shrink(0)
	})
}

// rail is the compact sidebar: the same five destinations, in the same
// order, as labelled icon buttons with their count badges.
func rail(c *ui.Context, ch chrome) {
	s := ch.s
	ui.Column(c).Width(railW).Shrink(0).Background(tk.Canvas).BorderWidth(0, 1, 0, 0).BorderColor(tk.Border).AlignItems(ui.Center).Padding(sp3, 0).Gap(sp1).Children(func() {
		ui.Box(c).Size(30, 30).Radius(8).Background(tk.Accent).Center().Margin(0, 0, sp3, 0).
			Tooltip(wsName + " · " + dataRoot).Children(func() { ico(c, icMark, 18, tk.AccentText) })
		for _, d := range dests {
			on := ch.nav == d.key
			n := s.badge(d.key)
			label := d.label
			if n > 0 {
				label = badgeDetail(d.key, n)
			}
			b := ui.ButtonBase(c).Size(40, 40).Radius(radiusControl).Center().Label(label).Tooltip(label)
			if on {
				b.Background(tk.AccentSoft).AccessSelected(true)
			}
			b.Children(func() {
				col := tk.Muted
				if on {
					col = tk.Accent
				}
				ico(c, d.icon, 18, col)
				if n > 0 {
					ui.Box(c).Absolute().Top(1).Right(0).Size(16, 16).Radius(8).Background(tk.Conflict).Border(1.5, tk.Canvas).Center().Children(func() {
						ui.Text(c, fmt.Sprint(n)).FontSize(10).FontWeight(650).TextColor(tk.Surface)
					})
				}
			})
		}
		ui.Spacer(c)
		ui.Box(c).Size(40, 40).Center().Tooltip(deviceName + " · " + deviceOSArc).Children(func() {
			ico(c, icLaptop, 18, tk.Muted)
		})
	})
}
