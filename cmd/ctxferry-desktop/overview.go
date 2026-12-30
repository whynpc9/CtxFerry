package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

type overviewState struct {
	selected int
	// setupCommands unfolds the delivery step's handoff in the setup card.
	setupCommands, revealSetup bool
}

type overviewProject struct {
	id, name           string
	paths              []string
	pending, conflicts int
}

func (d *desktop) overview() {
	pageHeader("Home", "What needs attention on "+valueOr(d.data.Device.Name, "this device")+".", nil)
	if d.data.SyncErr != nil {
		banner(toneAttention, "Sync evidence is unavailable", "Queue counts are unknown until Refresh succeeds; no empty state is inferred.", nil)
	} else if message := syncProblem(d.data.LastOutcome); message != "" {
		banner(toneAttention, "Publication needs attention", message, nil)
	}
	if d.setupVisible() { // the most prescriptive card goes first (issue #89)
		d.setupCard()
	}
	d.attentionCard()
	if d.compact { // reports keep their place after Attention (frame C1)
		stack(sp3, func() {
			d.recentReports()
			d.boundProjects()
			d.deviceSummary()
		})
		return
	}
	split(1.3, 1, func() {
		stack(sp3, func() { d.recentReports() })
		stack(sp3, func() {
			d.boundProjects()
			d.deviceSummary()
		})
	})
}

// attentionCard is the one Attention list, grouped by owner.
func (d *desktop) attentionCard() {
	items := d.attention()
	read := d.data.ReadAt.Local().Format("15:04:05")
	card().Style(style.Padding(0)).Children(func() {
		ui.Row().Style(style.Padding(sp4), style.Gap(sp3), style.Align(style.Center), style.BorderColor(tk.Border), style.BorderWidth(0, 0, 1, 0)).Children(func() {
			icon, t := icAlert, toneAttention
			if !d.evidence.loaded {
				icon, t = icClock, tonePending
			} else if len(items) == 0 {
				icon, t = icCheckCircle, toneOk
			}
			strongC, soft := t.colors()
			ui.Box().Style(style.Width(32), style.Height(32), style.Radius(radiusControl), style.Background(soft), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ico(icon, 17, strongC) })
			h2("Attention").Style(style.Grow(1))
			switch {
			case !d.evidence.loaded:
				subtle("reading device evidence…")
			case len(items) == 0 && d.setupVisible():
				subtle("Nothing else needs attention · read " + read)
			default:
				subtle(plural(attentionTotal(items), "item", "items") + " · grouped by owner · read " + read)
			}
		})
		if len(items) == 0 && (!d.evidence.loaded || d.setupVisible()) {
			// Under the setup card the empty list is one header line, so
			// Recent reports stays where it was.
			return
		}
		if len(items) == 0 {
			ui.Column().Style(style.Padding(sp4), style.Gap(sp1)).Children(func() {
				strong("Nothing needs attention on this device")
				muted("Last read " + read + ". Items clear here after Refresh, without a receipt.")
			})
			return
		}
		ui.Column().Dividers(style.Rule{Width: 1, Color: tk.Border}).Children(func() {
			for _, owner := range attentionOwners {
				var group []attentionItem
				for _, item := range items {
					if item.owner == owner {
						group = append(group, item)
					}
				}
				if len(group) == 0 {
					continue
				}
				ui.Row().Key(owner).Style(style.Padding(sp3, sp4), style.Gap(sp3), style.Align(style.Start)).Children(func() {
					ui.Row().Style(style.Width(152), style.NoShrink(true), style.Gap(sp2), style.Padding(4, 0, 0, 0)).Children(func() {
						overline(strings.ToUpper(owner))
						ui.Text(strconv.Itoa(attentionTotal(group))).Style(style.FontSize(fsOverline), style.FontWeight(650), style.TextColor(tk.Conflict))
					})
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(sp3)).Children(func() {
						for i, item := range group {
							item := item
							strongC, soft := item.tone.colors()
							ui.Row().Key(i).Style(style.Gap(sp3), style.Align(style.Start)).Children(func() {
								ui.Box().Style(style.Width(28), style.Height(28), style.NoShrink(true), style.Radius(radiusControl), style.Background(soft), style.Align(style.Center), style.Justify(style.Center)).Children(func() { ico(item.icon, 15, strongC) })
								ui.Column().Style(style.Grow(1), style.Shrink(1), style.MinWidth(0), style.Gap(2)).Children(func() {
									strong(item.title)
									muted(item.reason)
								})
								linkButton(item.target, icArrowR).Style(style.NoShrink(true)).Tooltip(item.title).OnClick(act(item.open))
							})
						}
					})
				})
			}
		})
	})
}

// recentReports is the newest version of up to five report names across
// subscribed Projects.
func (d *desktop) recentReports() {
	e := &d.evidence
	panel(icFile, "Recent reports", "Newest version of up to five report names, all subscribed Projects", func() {
		linkButton("Library", icArrowR).OnClick(act(func() { d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary}) }))
	}, func() {
		switch {
		case !e.loaded:
			muted("Reading artifacts…")
			return
		case e.artifactsErr != nil:
			workMessage("Artifacts could not be read", e.artifactsErr)
			return
		}
		seen := map[string]bool{}
		var reports []app.Artifact
		list := slices.Clone(e.artifacts.Artifacts)
		slices.SortStableFunc(list, func(x, y app.Artifact) int { return strings.Compare(y.CreatedAt, x.CreatedAt) })
		for _, a := range list {
			key := a.ProjectID + "/" + a.Name
			if a.Kind != "report" || seen[key] || len(reports) == 5 {
				continue
			}
			seen[key] = true
			reports = append(reports, a)
		}
		if len(reports) == 0 {
			muted("No reports yet. Agents add them with ctxferry artifact add <path> in a Project.")
			return
		}
		if d.artifacts.actionErr != nil {
			workMessage("The report could not be opened", d.artifacts.actionErr)
		}
		facts(func() {
			for _, a := range reports {
				a := a
				ui.Row().Key(a.ID).Style(style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
					ui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(sp2), style.Align(style.Baseline)).Children(func() {
						cut(strong(a.Name))
						cut(muted(e.artifacts.Projects[a.ProjectID]))
					})
					if !d.compact {
						muted(workTime(a.CreatedAt)).Style(style.NoShrink(true))
					}
					switch {
					case a.URL != "":
						chipPage()
					case a.Encrypted:
						chipEnc()
					case a.State == "stored":
						chip(toneNeutral, icCloudOff, "No hosted page")
					default:
						chipState(a.State)
					}
					if a.URL != "" {
						linkButton("Open page", icExternal).Style(style.NoShrink(true)).Label("Open the hosted page of " + a.Name).OnClick(act(func() { d.openArtifact(a, false) }))
					} else {
						linkButton("Local copy", icFolderOp).Style(style.NoShrink(true)).Label("Open a local copy of " + a.Name).Disabled(d.artifacts.busy).OnClick(act(func() { d.openArtifact(a, true) }))
					}
				})
			}
		})
	})
}

func (d *desktop) boundProjects() {
	panel(icFolder, "Bound Projects", "Checkouts on this device · variant · trust", func() {
		linkButton("All Projects", icArrowR).OnClick(act(func() { d.navigateRoot(pageProjects) }))
	}, func() {
		switch {
		case d.data.BindingsErr != nil:
			banner(toneBlocked, "Project bindings could not be read", "Refresh to retry. No Project list has been substituted.", nil)
			return
		case len(d.data.Bindings) == 0:
			strong("No bound directories yet")
			if d.setupVisible() { // the setup card above carries the handoff
				muted("Bind a repository from the setup steps above, then Refresh.")
				return
			}
			muted("Bind a repository to create or join a Project, then Refresh.")
			d.commandBlock(desktopCommand(d.core.DataDir, "project", "bind", "."), true)
			return
		}
		for _, b := range d.data.Bindings {
			b := b
			well().Style(style.Cursor(style.CursorPointer)).Label("Open " + b.Project + " at " + b.Path).OnClick(act(func() {
				d.crossLink(desktopRoute{Page: pageProjects, ProjectID: b.ProjectID, Checkout: b.Path})
			})).Children(func() {
				// Name and path on one line, chips below: the card is narrow.
				ui.Column().Style(style.Gap(sp1), style.MinWidth(0)).Children(func() {
					ui.Row().Style(style.Gap(sp2), style.Align(style.Baseline), style.MinWidth(0)).Children(func() {
						strong(b.Project).Style(style.NoShrink(true))
						cut(monoMuted(b.Path)).Style(style.MinWidth(0)).Tooltip(b.Path)
					})
					ui.Row().Style(style.Gap(sp2), style.Align(style.Center), style.Wrap(true)).Children(func() {
						if !d.dirExists(b.Path) {
							pill(toneAttention, "Directory missing")
						}
						for _, t := range d.evidence.trust {
							if t.Path == b.Path && t.ProjectID == b.ProjectID {
								if t.Error == nil {
									chip(toneNeutral, icLayers, runVariant(t.Review.Variant))
								}
								trustChip(t)
							}
						}
					})
				})
			})
		}
	})
}

func (d *desktop) deviceSummary() {
	e := &d.evidence
	panel(icLaptop, "This device", d.data.Device.Name+" · "+d.data.Device.OS+"/"+d.data.Device.Arch, func() {
		linkButton("Open", icChevR).OnClick(act(func() { d.navigateRoot(pageDevice) }))
	}, func() {
		if !e.loaded {
			muted("Reading…")
			return
		}
		ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
			switch {
			case e.shimsErr != nil:
				chip(toneUnknown, icRoute, "Shims unknown")
			case len(e.shims.Shims) == 0:
				chip(toneNeutral, icRoute, "No rules need shims")
			case !e.shims.Enabled:
				chip(toneAttention, icRoute, "Shims disabled · "+plural(ruleCount(e.shims), "rule", "rules"))
			case notRouted(e.shims) > 0:
				chip(toneAttention, icRoute, plural(notRouted(e.shims), "program not routed", "programs not routed"))
			default:
				chipRouted()
			}
			if d.deliveryStep().state == stepUnreadable {
				// Never derive a mode from a delivery that could not be read.
				chip(toneUnknown, icBot, "Agent delivery: unreadable")
			} else if e.deliveryErr == nil {
				mode := deliveryMode(e.delivery)
				t := toneOk
				if deliveryAttention(e.delivery) != "" {
					t = toneAttention
				}
				chip(t, icBot, "Agent delivery: "+deliveryModeLabel(mode))
			}
			if e.siteFound && e.siteErr == nil {
				t := toneOk
				if siteAttention(e.site) != "" {
					t = toneAttention
				}
				chip(t, icGlobe, "Site "+siteStateLabel(e.site))
			}
		})
		rows := []kvRow{
			{k: "Data root", v: d.core.DataDir, mono: true},
			{k: "Local catalog", v: "Schema " + strconv.Itoa(store.SchemaVersion) + " · compatible"},
		}
		if d.data.Sync.Config != nil && d.data.SyncErr == nil {
			rows = append(rows, kvRow{k: "Auto-sync", fn: func() { pill(d.autoSyncStatus()) }})
		}
		kvGrid(append(rows, kvRow{k: "Sync service", fn: func() { pill(d.serviceTone(), d.serviceLabel()) }}))
	})
}

func (d *desktop) homeAttentionTile(t tone, count int, label, description string, filter queueFilter) {
	strongC, soft := t.colors()
	card().Style(style.Grow(1), style.Basis(0), style.Gap(sp2)).Children(func() {
		ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
			ui.Box().Style(style.Width(28), style.Height(28), style.Radius(radiusControl), style.Background(soft), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
				ico(t.icon(), 15, strongC)
			})
			strong(label)
		})
		value := strconv.Itoa(count)
		if d.data.SyncErr != nil {
			value = "—"
		}
		ui.Text(value).Style(style.FontSize(fsStat), style.FontWeight(650), style.FontFeatures("tnum"))
		muted(description)
		linkButton("Queue · "+label, icArrowR).OnClick(act(func() {
			d.syncState.tab = syncQueueTab
			d.syncState.setFilter(filter)
			d.navigate(desktopRoute{Page: pageSync})
		}))
	})
}

func overviewProjects(data app.DesktopSnapshot) []overviewProject {
	indices := map[string]int{}
	var projects []overviewProject
	for _, b := range data.Bindings {
		i, ok := indices[b.ProjectID]
		if !ok {
			i = len(projects)
			indices[b.ProjectID] = i
			projects = append(projects, overviewProject{id: b.ProjectID, name: b.Project})
		}
		projects[i].paths = append(projects[i].paths, b.Path)
	}
	for _, r := range data.Queue {
		if i, ok := indices[r.ProjectID]; ok {
			if r.Waiting() {
				projects[i].pending++
			}
			if r.Conflict {
				projects[i].conflicts++
			}
		}
	}
	return projects
}

func (d *desktop) queueLink(filter queueFilter, project, label string, visible bool) func() {
	if !visible {
		return nil
	}
	return func() {
		linkButton(label, icArrowR).OnClick(act(func() {
			d.syncState.tab = syncQueueTab
			d.syncState.setFilter(filter)
			d.navigate(desktopRoute{Page: pageSync, ProjectID: project})
		}))
	}
}

func (d *desktop) connectionDetails() {
	s := d.data
	switch {
	case s.SyncErr != nil:
		detail("Git authentication", "Unknown · sync evidence is unavailable")
	case s.Sync.Config == nil:
		detail("Git authentication", "No sync repository configured")
	default:
		git := "Current authentication not checked · check the remote from Sync"
		switch s.LastOutcome {
		case "auth-required":
			git = "The last sync required authentication"
		case "unlock-required":
			git = "The last sync required an unlocked credential helper"
		}
		if check := d.currentRemoteCheck(); check != nil {
			switch {
			case check.GitReachable:
				git = "Remote read succeeded · authentication mechanism not inferred"
			case check.Failure == "auth-required":
				git = "Remote check requires authentication"
			case check.Failure == "unlock-required":
				git = "Remote check requires an unlocked credential helper"
			default:
				git = "Remote read unavailable · authentication not verified"
			}
		}
		detail("Git authentication", git)
	}
	switch {
	case s.ProvidersErr != nil:
		detail("Provider authentication", "Unknown · bindings could not be read")
	case len(s.Providers) == 0:
		detail("Provider authentication", "No provider profiles referenced by bound Projects")
	default:
		for _, p := range s.Providers {
			detail(p.Profile.Provider, p.Profile.Name+" · "+providerStatus(p))
		}
	}
	detail("OS sync service", d.serviceLabel())
}

func providerStatus(p app.DoctorProvider) string {
	switch {
	case p.Headless == "scoped-runtime-session-configured":
		return "Scoped runtime session configured · login not verified"
	case p.Status == "unavailable" && p.StoredSession == provider.CredentialAbsent && p.Headless == "not-configured":
		return "No saved session · sign in if access is needed"
	case p.StoredSession == provider.CredentialPresent:
		return "Local session record present · login not verified"
	case p.Status == "unavailable":
		return "Local authentication unavailable · run ctxferry doctor"
	default:
		return "Local login state unknown"
	}
}

func (d *desktop) syncSummary() {
	ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
		if d.data.SyncErr != nil {
			pill(toneUnknown, "Queue unavailable")
			return
		}
		if d.conflictCount() > 0 {
			ico(icMerge, 14, tk.Conflict)
			strong(fmt.Sprint(d.conflictCount())).Style(style.TextColor(tk.Conflict))
			muted(map[bool]string{true: "conflict", false: "conflicts"}[d.conflictCount() == 1])
		}
		if d.blockedCount() > 0 {
			ico(icBan, 14, tk.Blocked)
			strong(fmt.Sprint(d.blockedCount())).Style(style.TextColor(tk.Blocked))
			muted("blocked")
		}
		if d.waitingCount() > 0 {
			ico(icClock, 14, tk.Pending)
			strong(fmt.Sprint(d.waitingCount())).Style(style.TextColor(tk.Pending))
			muted("waiting")
		}
		switch {
		case d.publicationUnknown():
			pill(toneAttention, "Outcome unknown")
		case d.data.Sync.Paused:
			pill(toneAttention, "Sync paused")
		case d.attentionCount() == 0 && d.waitingCount() == 0:
			muted("Queue empty")
		}
	})
}
