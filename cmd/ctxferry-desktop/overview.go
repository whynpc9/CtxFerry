package main

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

type overviewState struct {
	list     ui.ListState
	selected int
	// setupCommands unfolds the delivery step's handoff in the setup card.
	setupCommands, revealSetup bool
}

type overviewProject struct {
	id, name           string
	paths              []string
	pending, conflicts int
}

func (d *desktop) overview(c *ui.Context) {
	pageHeader(c, "Home", "What needs attention on "+valueOr(d.data.Device.Name, "this device")+".", nil)
	if d.data.SyncErr != nil {
		banner(c, toneAttention, "Sync evidence is unavailable", "Queue counts are unknown until Refresh succeeds; no empty state is inferred.", nil)
	} else if message := syncProblem(d.data.LastOutcome); message != "" {
		banner(c, toneAttention, "Publication needs attention", message, nil)
	}
	if d.setupVisible() { // the most prescriptive card goes first (issue #89)
		d.setupCard(c)
	}
	d.attentionCard(c)
	if d.compact { // reports keep their place after Attention (frame C1)
		stack(c, sp3, func() {
			d.recentReports(c)
			d.boundProjects(c)
			d.deviceSummary(c)
		})
		return
	}
	split(c, 1.3, 1, func() {
		stack(c, sp3, func() { d.recentReports(c) })
		stack(c, sp3, func() {
			d.boundProjects(c)
			d.deviceSummary(c)
		})
	})
}

// attentionCard is the one Attention list, grouped by owner.
func (d *desktop) attentionCard(c *ui.Context) {
	items := d.attention()
	read := d.data.ReadAt.Local().Format("15:04:05")
	card(c).Padding(0).Children(func() {
		ui.Row(c).Padding(sp4).Gap(sp3).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(tk.Border).Children(func() {
			icon, t := icAlert, toneAttention
			if len(items) == 0 {
				icon, t = icCheckCircle, toneOk
			}
			strongC, soft := t.colors()
			ui.Box(c).Size(32, 32).Radius(radiusControl).Background(soft).Center().Children(func() { ico(c, icon, 17, strongC) })
			h2(c, "Attention").Grow(1)
			switch {
			case !d.evidence.loaded:
				subtle(c, "reading device evidence…")
			case len(items) == 0 && d.setupVisible():
				subtle(c, "Nothing else needs attention · read "+read)
			default:
				subtle(c, plural(len(items), "item", "items")+" · grouped by owner · read "+read)
			}
		})
		if len(items) == 0 && d.setupVisible() {
			// Under the setup card the empty list is one header line, so
			// Recent reports stays where it was.
			return
		}
		if len(items) == 0 {
			ui.Column(c).Padding(sp4).Gap(sp1).Children(func() {
				strong(c, "Nothing needs attention on this device")
				muted(c, "Last read "+read+". Items clear here after Refresh, without a receipt.")
			})
			return
		}
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, owner := range attentionOwners {
				var group []attentionItem
				total := 0
				for _, item := range items {
					if item.owner == owner {
						group = append(group, item)
						total += item.count
					}
				}
				if len(group) == 0 {
					continue
				}
				ui.Row(c.Key(owner)).Padding(sp3, sp4).Gap(sp3).AlignItems(ui.Start).Children(func() {
					ui.Row(c).Width(152).Shrink(0).Gap(sp2).Padding(4, 0, 0, 0).Children(func() {
						overline(c, strings.ToUpper(owner))
						ui.Text(c, strconv.Itoa(total)).FontSize(fsOverline).FontWeight(650).TextColor(tk.Conflict)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(sp3).Children(func() {
						for i, item := range group {
							item := item
							strongC, soft := item.tone.colors()
							ui.Row(c.Key(i)).Gap(sp3).AlignItems(ui.Start).Children(func() {
								ui.Box(c).Size(28, 28).Shrink(0).Radius(radiusControl).Background(soft).Center().Children(func() { ico(c, item.icon, 15, strongC) })
								ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(2).Children(func() {
									strong(c, item.title)
									muted(c, item.reason)
								})
								linkButton(c, item.target, icArrowR).Shrink(0).Tooltip(item.title).OnClick(item.open)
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
func (d *desktop) recentReports(c *ui.Context) {
	e := &d.evidence
	panel(c, icFile, "Recent reports", "Newest version of up to five report names, all subscribed Projects", func() {
		linkButton(c, "Library", icArrowR).OnClick(func() { d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsLibrary}) })
	}, func() {
		switch {
		case !e.loaded:
			muted(c, "Reading artifacts…")
			return
		case e.artifactsErr != nil:
			workMessage(c, "Artifacts could not be read", e.artifactsErr)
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
			muted(c, "No reports yet. Agents add them with ctxferry artifact add <path> in a Project.")
			return
		}
		if d.artifacts.actionErr != nil {
			workMessage(c, "The report could not be opened", d.artifacts.actionErr)
		}
		facts(c, func() {
			for _, a := range reports {
				a := a
				ui.Row(c.Key(a.ID)).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Row(c).Grow(1).MinWidth(0).Gap(sp2).AlignItems(ui.Baseline).Children(func() {
						cut(strong(c, a.Name))
						cut(muted(c, e.artifacts.Projects[a.ProjectID]))
					})
					if !d.compact {
						muted(c, workTime(a.CreatedAt)).Shrink(0)
					}
					switch {
					case a.URL != "":
						chipPage(c)
					case a.Encrypted:
						chipEnc(c)
					case a.State == "stored":
						chip(c, toneNeutral, icCloudOff, "No hosted page")
					default:
						chipState(c, a.State)
					}
					if a.URL != "" {
						linkButton(c, "Open page", icExternal).Shrink(0).Label("Open the hosted page of " + a.Name).OnClick(func() { d.openArtifact(a, false) })
					} else {
						linkButton(c, "Local copy", icFolderOp).Shrink(0).Label("Open a local copy of " + a.Name).Disabled(d.artifacts.busy).OnClick(func() { d.openArtifact(a, true) })
					}
				})
			}
		})
	})
}

func (d *desktop) boundProjects(c *ui.Context) {
	panel(c, icFolder, "Bound Projects", "Checkouts on this device · variant · trust", func() {
		linkButton(c, "All Projects", icArrowR).OnClick(func() { d.navigateRoot(pageProjects) })
	}, func() {
		switch {
		case d.data.BindingsErr != nil:
			banner(c, toneBlocked, "Project bindings could not be read", "Refresh to retry. No Project list has been substituted.", nil)
			return
		case len(d.data.Bindings) == 0:
			strong(c, "No bound directories yet")
			if d.setupVisible() { // the setup card above carries the handoff
				muted(c, "Bind a repository from the setup steps above, then Refresh.")
				return
			}
			muted(c, "Bind a repository to create or join a Project, then Refresh.")
			d.commandBlock(c, desktopCommand(d.core.DataDir, "project", "bind", "."), true)
			return
		}
		for _, b := range d.data.Bindings {
			b := b
			well(c.Key(b.Path)).Cursor(ui.CursorPointer).Label("Open " + b.Project + " at " + b.Path).OnClick(func() {
				d.crossLink(desktopRoute{Page: pageProjects, ProjectID: b.ProjectID, Checkout: b.Path})
			}).Children(func() {
				// Name and path on one line, chips below: the card is narrow.
				ui.Column(c).Gap(sp1).MinWidth(0).Children(func() {
					ui.Row(c).Gap(sp2).AlignItems(ui.Baseline).MinWidth(0).Children(func() {
						strong(c, b.Project).Shrink(0)
						cut(monoMuted(c, b.Path)).MinWidth(0).Tooltip(b.Path)
					})
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Wrap().Children(func() {
						if info, err := os.Stat(b.Path); err != nil || !info.IsDir() {
							pill(c, toneAttention, "Directory missing")
						}
						for _, t := range d.evidence.trust {
							if t.Path == b.Path && t.ProjectID == b.ProjectID {
								if t.Error == nil {
									chip(c, toneNeutral, icLayers, runVariant(t.Review.Variant))
								}
								trustChip(c, t)
							}
						}
					})
				})
			})
		}
	})
}

func (d *desktop) deviceSummary(c *ui.Context) {
	e := &d.evidence
	panel(c, icLaptop, "This device", d.data.Device.Name+" · "+d.data.Device.OS+"/"+d.data.Device.Arch, func() {
		linkButton(c, "Open", icChevR).OnClick(func() { d.navigateRoot(pageDevice) })
	}, func() {
		if !e.loaded {
			muted(c, "Reading…")
			return
		}
		ui.Row(c).Gap(sp2).Wrap().Children(func() {
			switch {
			case e.shimsErr != nil:
				chip(c, toneUnknown, icRoute, "Shims unknown")
			case len(e.shims.Shims) == 0:
				chip(c, toneNeutral, icRoute, "No rules need shims")
			case !e.shims.Enabled:
				chip(c, toneAttention, icRoute, "Shims disabled · "+plural(ruleCount(e.shims), "rule", "rules"))
			case notRouted(e.shims) > 0:
				chip(c, toneAttention, icRoute, plural(notRouted(e.shims), "program not routed", "programs not routed"))
			default:
				chipRouted(c)
			}
			if d.deliveryStep().state == stepUnreadable {
				// Never derive a mode from a delivery that could not be read.
				chip(c, toneUnknown, icBot, "Agent delivery: unreadable")
			} else if e.deliveryErr == nil {
				mode := deliveryMode(e.delivery)
				t := toneOk
				if deliveryAttention(e.delivery) != "" {
					t = toneAttention
				}
				chip(c, t, icBot, "Agent delivery: "+mode)
			}
			if e.siteFound && e.siteErr == nil {
				t := toneOk
				if siteAttention(e.site) != "" {
					t = toneAttention
				}
				chip(c, t, icGlobe, "Site "+siteStateLabel(e.site))
			}
		})
		kvGrid(c, []kvRow{
			{k: "Data root", v: d.core.DataDir, mono: true},
			{k: "Local catalog", v: "Schema " + strconv.Itoa(store.SchemaVersion) + " · compatible"},
			{k: "Sync service", fn: func() { pill(c, d.serviceTone(), d.serviceLabel()) }},
		})
	})
}

func (d *desktop) homeAttentionTile(c *ui.Context, t tone, count int, label, description string, filter queueFilter) {
	strongC, soft := t.colors()
	card(c).Grow(1).Basis(0).Gap(sp2).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(28, 28).Radius(radiusControl).Background(soft).Center().Children(func() {
				ico(c, t.icon(), 15, strongC)
			})
			strong(c, label)
		})
		value := strconv.Itoa(count)
		if d.data.SyncErr != nil {
			value = "—"
		}
		ui.Text(c, value).FontSize(fsStat).FontWeight(650).FontFeatures("tnum")
		muted(c, description)
		linkButton(c, "Queue · "+label, icArrowR).OnClick(func() {
			d.syncState.tab = syncQueueTab
			d.syncState.setFilter(filter)
			d.navigate(desktopRoute{Page: pageSync})
		})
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

func (d *desktop) queueLink(c *ui.Context, filter queueFilter, project, label string, visible bool) func() {
	if !visible {
		return nil
	}
	return func() {
		linkButton(c, label, icArrowR).OnClick(func() {
			d.syncState.tab = syncQueueTab
			d.syncState.setFilter(filter)
			d.navigate(desktopRoute{Page: pageSync, ProjectID: project})
		})
	}
}

func (d *desktop) connectionDetails(c *ui.Context) {
	s := d.data
	switch {
	case s.SyncErr != nil:
		detail(c, "Git authentication", "Unknown · sync evidence is unavailable")
	case s.Sync.Config == nil:
		detail(c, "Git authentication", "No sync repository configured")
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
		detail(c, "Git authentication", git)
	}
	switch {
	case s.ProvidersErr != nil:
		detail(c, "Provider authentication", "Unknown · bindings could not be read")
	case len(s.Providers) == 0:
		detail(c, "Provider authentication", "No provider profiles referenced by bound Projects")
	default:
		for _, p := range s.Providers {
			detail(c, p.Profile.Provider, p.Profile.Name+" · "+providerStatus(p))
		}
	}
	detail(c, "Background sync", d.serviceLabel())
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

func (d *desktop) syncSummary(c *ui.Context) {
	ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
		if d.conflictCount() > 0 {
			ico(c, icMerge, 14, tk.Conflict)
			strong(c, fmt.Sprint(d.conflictCount())).TextColor(tk.Conflict)
			muted(c, map[bool]string{true: "conflict", false: "conflicts"}[d.conflictCount() == 1])
		}
		if d.blockedCount() > 0 {
			ico(c, icBan, 14, tk.Blocked)
			strong(c, fmt.Sprint(d.blockedCount())).TextColor(tk.Blocked)
			muted(c, "blocked")
		}
		if d.waitingCount() > 0 {
			ico(c, icClock, 14, tk.Pending)
			strong(c, fmt.Sprint(d.waitingCount())).TextColor(tk.Pending)
			muted(c, "waiting")
		}
		if d.attentionCount() == 0 && d.waitingCount() == 0 {
			ico(c, icCheckCircle, 14, tk.Ok)
			muted(c, "All published")
		}
		if hold := d.waitingHold(); hold != "" && d.waitingCount() > 0 {
			ui.Box(c).Width(1).Height(16).Background(tk.BorderStrong)
			muted(c, hold)
		}
	})
}
