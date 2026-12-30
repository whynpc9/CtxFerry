package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func init() { desktopPages[pageDevice] = (*desktop).devicePage }

var deviceSubtitles = []string{
	"This device's identity and capability tags, and the other devices in the Workspace.",
	"Shims let a bare command run through exec with its Project's env. Read in the desktop's environment.",
	"How the CtxFerry Skill, instructions and session hooks deliver context to agents.",
	"Secret delivery requests and decisions stay on this device, outside sync and backups.",
	"Named providers this Workspace uses. Settings only; values stay in each provider.",
	"Context documents kept on this device only. They never sync.",
	"Endpoints this device uses instead of a Resource's shared URI.",
	"Skills installed outside a single Project, with local packages, receipts and drift.",
	"Local copies of artifact bytes, and what cannot be evicted yet.",
}

type devicePage struct {
	busy bool
	err  error
	// Identity
	tagInput  string
	tagReview bool
	tagRemove string
	tagDone   string
	// Providers
	adopting, adopted string
	// Device context and endpoint overrides span Projects.
	extras       deviceExtras
	extrasLoaded bool
	extrasBusy   bool
	extrasReadID uint64
	shimsOff     bool
	approvals    approvalState
}

type deviceExtras struct {
	docs      []deviceDoc
	overrides []deviceOverride
	err       error
}

type deviceDoc struct {
	projectID, project string
	doc                app.ContextEntry
}

type deviceOverride struct {
	projectID, project string
	resource           app.DesktopResource
}

func (d *desktop) enterDevice(section int, refresh bool) {
	d.enterDeviceWith(section, refresh, refresh)
}

func (d *desktop) enterDeviceWith(section int, refresh, refreshEvidence bool) {
	p := &d.device
	if refresh {
		if refreshEvidence {
			d.loadEvidence()
		}
		p.extrasReadID++
		p.extrasLoaded, p.extrasBusy = false, false
	}
	switch section {
	case deviceApprovals:
		d.enterApprovals(refresh)
	case deviceContext, deviceOverrides:
		if !p.extrasLoaded && !p.extrasBusy {
			d.loadDeviceExtras()
		}
	case deviceSkills:
		d.enterSkills("", refresh)
	}
}

// loadDeviceExtras reads device-only Context and endpoint overrides across
// every Project subscribed on this device, with or without a Checkout.
// Unsubscribed Projects are not read: their records are not shown.
func (d *desktop) loadDeviceExtras() {
	p := &d.device
	readID := p.extrasReadID
	p.extrasBusy = true
	desktopJob(d, func(ctx context.Context) (deviceExtras, error) {
		var out deviceExtras
		projects, err := d.core.ReadDesktopProjects(ctx)
		if err != nil {
			return out, err
		}
		seen := map[string]bool{}
		for _, project := range projects {
			if !project.Subscribed {
				continue
			}
			cwd := d.core.DataDir // a Project without a Checkout is read by ID
			if len(project.Checkouts) > 0 {
				cwd = project.Checkouts[0].Path
			}
			for cursor := ""; ; {
				docs, err := d.core.ShowContext(ctx, project.ID, cwd, "", cursor)
				if err != nil && cwd != d.core.DataDir && app.Classify(err).Code == "invalid-path" {
					// The Checkout's directory is gone: read the Project by ID.
					cwd = d.core.DataDir
					docs, err = d.core.ShowContext(ctx, project.ID, cwd, "", cursor)
				}
				if err != nil {
					return out, err
				}
				for _, doc := range docs.Documents {
					switch {
					case doc.Scope == "device":
						// One document for every Project: list it once.
						if !seen["device/"+doc.Name] {
							seen["device/"+doc.Name] = true
							out.docs = append(out.docs, deviceDoc{project.ID, "", doc})
						}
					case doc.Local: // legacy --local keeps its Project
						out.docs = append(out.docs, deviceDoc{project.ID, project.Slug, doc})
					}
				}
				if !docs.Truncated || docs.NextCursor == "" || docs.NextCursor == cursor {
					break
				}
				cursor = docs.NextCursor
			}
			fleet, err := d.core.DesktopFleetView(ctx, project.ID, "")
			if err != nil {
				return out, err
			}
			for _, r := range fleet.Resources {
				if r.Override != "" {
					out.overrides = append(out.overrides, deviceOverride{project.ID, project.Slug, r})
				}
			}
		}
		return out, nil
	}, func(out deviceExtras, err error) {
		if p.extrasReadID != readID {
			return
		}
		out.err = err
		p.extras, p.extrasLoaded, p.extrasBusy = out, true, false
	})
}

func (d *desktop) devicePage() {
	section := min(max(d.route.Section, 0), len(deviceSections)-1)
	pageHeader("This device", deviceSubtitles[section], nil)
	selected := section
	sectionPicker(&selected, "This device sections", deviceSections, true, func() {
		d.navigate(desktopRoute{Page: pageDevice, Section: selected})
	})
	e := &d.evidence
	if !e.loaded && section != deviceSkills {
		muted("Reading this device…")
		return
	}
	switch section {
	case deviceIdentity:
		d.identityView()
	case deviceShims:
		d.shimsView()
	case deviceDelivery:
		d.deliveryView()
	case deviceApprovals:
		d.approvalsView()
	case deviceProviders:
		d.providersView()
	case deviceContext:
		d.deviceContextView()
	case deviceOverrides:
		d.overridesView()
	case deviceSkills:
		d.skillsPage()
	case deviceCache:
		d.cacheView()
	}
}

// ---------- Identity ----------

func implicitTag(dev app.Device, tag string) bool {
	return tag == dev.OS || tag == dev.OS+"/"+dev.Arch
}

func (d *desktop) identityView() {
	e, p := &d.evidence, &d.device
	if e.devicesErr != nil {
		workMessage("Devices could not be read", e.devicesErr)
		return
	}
	dev := e.devices.Device
	split(1, 1, func() {
		stack(sp3, func() {
			panel(icLaptop, dev.Name, "This device", nil, func() {
				kvGrid([]kvRow{
					{k: "Device ID", v: dev.ID, mono: true},
					{k: "System", v: dev.OS + "/" + dev.Arch},
					{k: "Data root", v: d.core.DataDir, mono: true},
				})
			})
			panel(icTag, "Capability tags", "Tags describe what this device can do, to agents. They never gate execution.", nil, func() {
				ui.Row().Style(style.Gap(sp2), style.Wrap(true)).Children(func() {
					for _, t := range e.devices.Tags {
						t := t
						if implicitTag(dev, t) {
							chip(toneNeutral, icLock, t+" · implicit")
							continue
						}
						ui.Row().Key(t).Style(style.Gap(4), style.Align(style.Center)).Children(func() {
							tag(t)
							quietIcon(icX, "Remove tag "+t+"…").OnClick(act(func() {
								p.tagRemove, p.tagReview, p.tagDone, p.err = t, true, "", nil
							}))
						})
					}
				})
				ui.Row().Style(style.Gap(sp2), style.Align(style.End)).Children(func() {
					textInput(&p.tagInput, "device_page.p.tagInput").Placeholder("gpu").Label("New tag").Style(style.Grow(1)).Disabled(p.busy)
					legibleDisabled(ui.Button("Review…"), typed(func() bool { return strings.TrimSpace(p.tagInput) == "" || p.busy })).OnClick(act(func() {
						p.tagRemove, p.tagReview, p.tagDone, p.err = "", true, "", nil
					}))
				})
				if p.tagDone != "" {
					toneNote(toneOk, "", p.tagDone)
				}
				if p.tagReview {
					d.tagReviewView()
				}
			})
		})
		panel(icUser, "Other devices", "When each device's summary was last updated; not a presence signal.", nil, func() {
			others := 0
			facts(func() {
				for _, other := range e.devices.Devices {
					if other.ID == dev.ID {
						continue
					}
					others++
					fact(other.Name+" · "+shortID(other.ID), func() { subtle(other.OS + "/" + other.Arch) },
						valueOr(strings.Join(other.Tags, ", "), "No tags")+" · updated "+workTime(other.UpdatedAt))
				}
			})
			if others == 0 {
				muted("No other device has joined this Workspace.")
			}
		})
	})
}

func (d *desktop) tagReviewView() {
	p := &d.device
	tag := strings.TrimSpace(p.tagInput)
	verb, add, remove := "Add tag "+tag, []string{tag}, []string(nil)
	if p.tagRemove != "" {
		verb, add, remove = "Remove tag "+p.tagRemove, nil, []string{p.tagRemove}
	}
	previewPanelWith(verb, "This device's summary", []effect{
		{t: toneNeutral, target: "Device summary", detail: "Shared: other devices and agents see this device's tags after the next sync."},
		{t: toneNeutral, target: "Execution", detail: "Unchanged. Tags never gate a command."},
	}, nil, func() {
		if p.err != nil {
			workMessage("The tags were not changed", p.err)
		}
		reviewFooter("Cancel writes nothing.", "Cancel", verb, p.busy, func() { p.tagReview = false }, func() {
			p.busy, p.err = true, nil
			desktopJob(d, func(ctx context.Context) (app.DeviceList, error) { return d.core.ChangeDeviceTags(ctx, add, remove) },
				func(list app.DeviceList, err error) {
					p.busy, p.err = false, err
					if err == nil {
						p.tagReview, p.tagInput, p.tagRemove = false, "", ""
						p.tagDone = "Saved locally. Tags now: " + strings.Join(list.Tags, ", ") + ". The summary waits for publication."
						d.loadEvidence()
					}
				})
		})
	}, effectRows)
}

// ---------- Shims ----------

func (d *desktop) shimsView() {
	e, p := &d.evidence, &d.device
	if e.shimsErr != nil {
		workMessage("Shim status could not be read", e.shimsErr)
		return
	}
	s := e.shims
	home, _ := os.UserHomeDir()
	profile := shellProfile(runtime.GOOS, os.Getenv("SHELL"), home, documentsDir(home))
	if !s.Enabled {
		d.handoffCard(handoff2{
			title: "Shims are off",
			why:   fmt.Sprintf("%s name %s. Until shims are on, bare commands run without the Project's env here.", plural(ruleCount(s), "rule", "rules"), plural(len(s.Shims), "program", "programs")),
			commands: []string{desktopCommand(d.core.DataDir, "shim", "enable", "--profile", profile, "--dry-run"),
				desktopCommand(d.core.DataDir, "shim", "enable", "--profile", profile)},
			steps: []string{"See what changes in the profile", "Turn shims on and put the shim directory first on PATH"},
			after: "Then relaunch the desktop from an environment that reads the new PATH, such as a terminal. Its PATH was fixed when it started.",
		})
	}
	panel(icRoute, "Shims", s.Dir, func() {
		if s.Enabled {
			pill(toneOk, "Enabled")
		} else {
			pill(toneNeutral, "Disabled")
		}
	}, func() {
		fact("On PATH", func() {
			if s.OnPath {
				pill(toneOk, "Yes")
			} else {
				pill(toneAttention, "No")
			}
		}, "In the desktop's environment, fixed when it started; a profile edit shows only after relaunching it.")
		if len(s.Shims) == 0 {
			muted("No subscribed Project has auto-exec rules, so no shim is needed.")
			return
		}
		facts(func() {
			for _, shim := range s.Shims {
				shim := shim
				ui.Column().Key(shim.Program).Style(style.Gap(sp2), style.Padding(sp2, 0)).Children(func() {
					ui.Row().Style(style.Gap(sp3), style.Align(style.Center)).Children(func() {
						mono(shim.Program).Style(style.FontWeight(600), style.Width(120), style.NoShrink(true))
						muted(strings.Join(shim.Rules, " · ")).Style(style.Grow(1), style.Shrink(1))
						switch {
						case !s.Enabled:
							chip(toneNeutral, icRoute, "No shim · disabled")
						case !shim.Installed:
							chip(toneAttention, icRoute, "No shim")
						case shim.Routed:
							chipRouted()
						default:
							chipNotRout()
						}
					})
					if s.Enabled && shim.Installed && !shim.Routed {
						// The fix sits under the row it fixes.
						well().Children(func() {
							body("PATH resolves " + shim.Program + " before its shim. Put the shim directory first, relaunch the desktop, then check in a terminal:")
							if s.PathLine != "" {
								d.commandBlock(s.PathLine, true)
							}
							d.commandBlock(desktopCommand(d.core.DataDir, "shim", "status"), false)
						})
					}
				})
			}
		})
		note("A terminal's PATH can differ from the desktop's, especially on macOS. ctxferry shim status reports what a terminal sees.")
	})
	if s.Enabled {
		if !p.shimsOff {
			ui.Button("Turn shims off…").Style(style.AlignSelf(style.Start)).OnClick(act(func() { p.shimsOff = true }))
		} else {
			d.handoffCard(handoff2{
				title:    "Turn shims off",
				why:      "Removes the shims and the profile block; bare commands then run unchanged.",
				commands: []string{desktopCommand(d.core.DataDir, "shim", "disable", "--profile", profile)},
				after:    "Then Refresh.",
			})
		}
	}
}

// shellProfile is the absolute path of the profile the shim commands name:
// the shell passes a quoted path through unexpanded, so no ~. Windows gets
// the profile of Windows PowerShell (powershell.exe), which every Windows
// has, under the Documents folder however it is redirected; its .ps1 name
// tells ctxferry to write PowerShell.
func shellProfile(goos, shell, home, documents string) string {
	switch {
	case goos == "windows":
		return filepath.Join(documents, "WindowsPowerShell", "Microsoft.PowerShell_profile.ps1")
	case strings.HasSuffix(shell, "/bash"):
		return filepath.Join(home, ".bashrc")
	case strings.HasSuffix(shell, "/fish"):
		return filepath.Join(home, ".config", "fish", "config.fish")
	}
	return filepath.Join(home, ".zshrc")
}

// ---------- Agent delivery ----------

func deliveryTone(state string) tone {
	switch state {
	case "installed", "present":
		return toneOk
	case "stale", "unreadable", "foreign":
		return toneAttention
	}
	return toneNeutral
}

func (d *desktop) deliveryView() {
	e := &d.evidence
	if e.deliveryErr != nil {
		workMessage("Agent delivery could not be read", e.deliveryErr)
		return
	}
	del := e.delivery
	mode := deliveryMode(del)
	active := "Active delivery: " + deliveryModeLabel(mode)
	if waiting := waitingAgents(del, false); mode != "none" && len(waiting) > 0 {
		active += " · no delivery yet: " + strings.Join(waiting, ", ")
	}
	split(1, 1, func() {
		panel(icBot, "As found on this device", active, nil, func() {
			d.approvalMethodsLink()
			facts(func() {
				for _, s := range del.Skill {
					deliveryFile(deliveryLabel(s.Path), s)
				}
				for _, h := range del.Harnesses {
					if !h.Relevant() {
						continue
					}
					ui.Column().Key(h.Name).Style(style.Padding(sp2, 0), style.Gap(sp2)).Children(func() {
						strong(h.Label)
						if i := h.Instructions; i != nil {
							deliveryFile("Instructions", *i)
						}
						if k := h.Hook; k != nil {
							deliveryFile("Session hook", *k)
						}
					})
				}
			})
			note("Registration does not confirm that the agent ran the hook. For Codex, check /hooks. Reload Pi after updating its extension.")
		})
		stack(sp3, func() {
			add, remove := deviceDeliveryPlan(del)
			panel(icSync, "Context at session start", "", nil, func() {
				muted("Current managed hooks use context inject --auto-sync. Plain context inject stays offline. The desktop never edits agent files.")
				linkButton("Sync settings", icArrowR).Style(style.AlignSelf(style.Start)).OnClick(act(func() {
					d.syncState.tab = syncRepositoryTab
					d.crossLink(desktopRoute{Page: pageSync})
				}))
			})
			if foreign := foreignSkill(del); foreign != "" {
				commands, steps := d.deliveryCommands(add)
				d.handoffCard(handoff2{title: "Replace the other ctxferry Skill",
					why:      "CtxFerry did not install the Skill at " + foreign + ", and every install stops at it. Move it aside and Refresh, or replace it: these commands carry --force and overwrite it. Run the preview first.",
					commands: commands, steps: steps, after: "Then Refresh."})
			} else if len(add) > 0 {
				commands, steps := d.deliveryCommands(add)
				d.handoffCard(handoff2{title: "Install or update delivery", why: "Preview each optional change before running it in your terminal.", commands: commands, steps: steps, after: "Then Refresh."})
			}
			commands, steps := d.deliveryCommands(remove)
			d.handoffCard(handoff2{title: "Remove delivery", why: "A hook can be removed on its own. Full uninstall also removes the Skill and the instruction blocks.", commands: commands, steps: steps, after: "Then Refresh."})
		})
	})
}

func deliveryFile(label string, entry app.DeliveryEntry) {
	ui.Row().Style(style.Align(style.Center), style.Gap(sp2), style.Padding(sp1, 0)).Children(func() {
		body(label).Style(style.Width(112))
		monoMuted(homePath(entry.Path)).Style(style.Grow(1), style.Shrink(1), style.MinWidth(0)).Selectable().Tooltip(entry.Path)
		pill(deliveryTone(entry.State), entry.State)
	})
}

// ---------- Providers ----------

func (d *desktop) providersView() {
	e, p := &d.evidence, &d.device
	if e.providersErr != nil {
		workMessage("Providers could not be read", e.providersErr)
		return
	}
	split(1.3, 1, func() {
		panel(icPlug, "Named providers", "Shared settings. No secret value is stored here.", nil, func() {
			if len(e.providers.Providers) == 0 {
				muted("No providers yet.")
			}
			facts(func() {
				for _, pr := range e.providers.Providers {
					pr := pr
					ui.Row().Key(pr.Name).Style(style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center)).Children(func() {
						ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
							strong(pr.Name)
							settings := pr.Provider + " · " + pr.Method
							if pr.ProjectID != "" {
								settings += " · project " + pr.ProjectID + "/" + pr.Environment
							}
							muted(settings)
						})
						ui.Button("Adopt session…").Disabled(p.busy).OnClick(act(func() { p.adopting, p.adopted, p.err = pr.Name, "", nil }))
					})
				}
			})
			note("Session checks need an entry to read, so they run per binding in a Project's Credentials tab.")
		})
		stack(sp3, func() {
			if p.adopting != "" {
				name := p.adopting
				previewPanelWith("Adopt the "+name+" session", "This device only", []effect{
					{t: toneNeutral, target: "Provider CLI session", detail: "CtxFerry stores a reference to the session the provider's own CLI already holds here. No value is shown."},
					{t: toneNeutral, target: "Other devices", detail: "Unaffected; each adopts its own."},
				}, nil, func() {
					if p.err != nil {
						workMessage("The session was not adopted", p.err)
					}
					reviewFooter("Cancel writes nothing.", "Cancel", "Adopt session", p.busy, func() { p.adopting = "" }, func() {
						p.busy, p.err = true, nil
						desktopJob(d, func(ctx context.Context) (app.ProviderLoginResult, error) {
							return d.core.LoginNamedProvider(ctx, name)
						},
							func(_ app.ProviderLoginResult, err error) {
								p.busy, p.err = false, err
								if err == nil {
									p.adopting, p.adopted = "", "Adopted the "+name+" session on this device."
								}
							})
					})
				}, effectRows)
			}
			if p.adopted != "" {
				toneNote(toneOk, "", p.adopted)
			}
			d.handoffCard(handoff2{
				title: "Add a provider or sign in",
				why:   "Adding a provider and an interactive sign-in run in a terminal.",
				commands: []string{desktopCommand(d.core.DataDir, "provider", "add", "<name>", "--provider", "<type>", "--method", "<method>"),
					desktopCommand(d.core.DataDir, "provider", "login", "<name>")},
				steps: []string{"Add a named provider", "Sign in where the provider needs a terminal"},
				after: "Then Refresh.",
			})
		})
	})
}

// ---------- Device context and endpoint overrides ----------

func (d *desktop) deviceContextView() {
	p := &d.device
	switch {
	case !p.extrasLoaded:
		muted("Reading device-only Context…")
		return
	case p.extras.err != nil:
		workMessage("Context could not be read", p.extras.err)
		return
	}
	panel(icFile, "Documents on this device only", "device scope, and legacy --local documents. Editing keeps them local; they never sync.", nil, func() {
		if len(p.extras.docs) == 0 {
			muted("None. Create one from a Project's Context tab with device scope.")
		}
		if len(p.extras.docs) > 0 {
			docs := p.extras.docs
			ui.List(docs, func(item deviceDoc) string { return item.projectID + "/" + item.doc.Scope + "/" + item.doc.Name }, func(item deviceDoc, row ui.ListRow) {
				ui.Row().Style(
					style.Width(style.Fill), style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center),
					style.BorderColor(tk.Border),
					style.When(func() bool { return row.Index() > 0 }, style.BorderWidth(1, 0, 0, 0)),
				).Children(func() {
					ui.Column().Style(style.Grow(1), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(sp2), style.Align(style.Center)).Children(func() {
							strong(valueOr(item.doc.Title, item.doc.Name))
							tag(item.doc.Scope)
							if item.doc.Local && item.doc.Scope != "device" {
								tag("legacy --local")
							}
							if item.doc.Overlay {
								tag("overlay")
							}
						})
						if item.project == "" {
							muted("Applies to every Project on " + valueOr(d.data.Device.Name, "this device") + " · " + item.doc.Name)
						} else {
							muted(item.project + " · " + item.doc.Name)
						}
					})
					linkButton("Open in Context", icArrowR).OnClick(act(func() {
						d.crossLink(desktopRoute{Page: pageProjects, ProjectID: item.projectID, Section: projectContext})
					}))
				})
			}).RowStyle(style.Radius(0)).EstimatedRowHeight(56).MadeWhileShown(func(deviceDoc) bool { return true }).
				RowLabel(func(item deviceDoc) string { return valueOr(item.doc.Title, item.doc.Name) }).
				Label("Device-only documents").
				Style(style.Width(style.Fill))
		}
	})
}

func (d *desktop) overridesView() {
	p := &d.device
	switch {
	case !p.extrasLoaded:
		muted("Reading endpoint overrides…")
		return
	case p.extras.err != nil:
		workMessage("Overrides could not be read", p.extras.err)
		return
	}
	panel(icServer, "Endpoint overrides on this device", "Inheriting child Resources follow an override.", nil, func() {
		if len(p.extras.overrides) == 0 {
			muted("No overrides: every Resource uses its shared URI here.")
		}
		if len(p.extras.overrides) > 0 {
			overrides := p.extras.overrides
			ui.List(overrides, func(o deviceOverride) string { return o.resource.ID }, func(o deviceOverride, row ui.ListRow) {
				ui.Row().Style(
					style.Width(style.Fill), style.Gap(sp3), style.Padding(sp2, 0), style.Align(style.Center),
					style.BorderColor(tk.Border),
					style.When(func() bool { return row.Index() > 0 }, style.BorderWidth(1, 0, 0, 0)),
				).Children(func() {
					ui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
						strong(o.project + " · " + o.resource.Identity)
						cut(mono(o.resource.Override))
						cut(monoMuted("replaces " + valueOr(o.resource.Resource.Endpoint, "the endpoint inherited from "+valueOr(o.resource.Parent, "its parent")))) // the shared URI, not the effective one
					})
					linkButton("Open Resource", icArrowR).OnClick(act(func() {
						d.crossLink(desktopRoute{Page: pageProjects, ProjectID: o.projectID, Section: projectResources, RecordID: o.resource.ID})
					}))
				})
			}).RowStyle(style.Radius(0)).EstimatedRowHeight(68).MadeWhileShown(func(deviceOverride) bool { return true }).
				RowLabel(func(o deviceOverride) string { return o.project + " · " + o.resource.Identity }).
				Label("Endpoint overrides").
				Style(style.Width(style.Fill))
		}
	})
}

// ---------- Artifact cache ----------

func (d *desktop) cacheView() {
	e := &d.evidence
	if e.cacheErr != nil {
		workMessage("The cache could not be measured", e.cacheErr)
		return
	}
	k := e.cache
	panel(icDrive, "Artifact cache", k.Dir, nil, func() {
		kvGrid([]kvRow{
			{k: "Used", v: fmt.Sprintf("%s of %s · %s", artifactSize(k.Bytes), artifactSize(k.Limit), plural(k.Blobs, "blob", "blobs"))},
			{k: "Pinned", v: artifactSize(k.PinnedBytes) + " not yet in the store; never evicted"},
			{k: "Evictable", v: artifactSize(k.Bytes-k.PinnedBytes) + ", least recently used first"},
		})
		note("Read-only. When pinned bytes fill the cache, a capture fails with artifact-cache-full rather than evicting an artifact that has not reached the store. Upload them, or raise CTXFERRY_ARTIFACT_CACHE_BYTES.")
	})
}

// deliveryStep is one change: what its --dry-run form is called, what the
// change is called, and its arguments.
type deliveryStep struct {
	preview, label string
	args           []string
}

// A working delivery for one agent can coexist with a pre-auto-sync hook
// for another. Offer a targeted update even when the aggregate mode is both.
func deviceDeliveryPlan(del app.AgentDelivery) (add, remove []deliveryStep) {
	add, remove = deliveryPlan(deliveryMode(del), presentHooks(del), waitingAgents(del, true), skillCondition(del))
	if foreignSkill(del) != "" {
		return add, remove
	}
	includesInstructions := slices.ContainsFunc(add, func(s deliveryStep) bool {
		return slices.Contains(s.args, "--instructions")
	})
	var updates []deliveryStep
	for _, h := range del.Harnesses {
		if !includesInstructions && h.Instructions != nil && h.Instructions.State == "stale" {
			updates = append(updates, deliveryStep{"Preview the " + h.Label + " instruction update", "Update the " + h.Label + " instructions",
				[]string{"skill", "bootstrap", "install", "--instructions", "--agent", h.Name}})
		}
		if h.Hook == nil {
			continue
		}
		switch {
		case h.Hook.State == "stale":
			updates = append(updates, deliveryStep{"Preview the " + h.Label + " hook update", "Update the " + h.Label + " hook", []string{"hook", "install", h.Name}})
		case h.Detected && h.Instructions == nil && h.Hook.State == "missing":
			// Hook-only agents such as Cursor require an explicit install.
			updates = append(updates, deliveryStep{"Preview the " + h.Label + " hook", "Install the " + h.Label + " hook", []string{"hook", "install", h.Name}})
		}
	}
	return append(updates, add...), remove
}

// deliveryPlan is the terminal steps that add the missing delivery and
// remove it, for the delivery found: the active mode, the agents whose hooks are
// registered, those still waiting for a block, and the Skill's condition. A missing or
// stale Skill beside a working delivery gets a plain install, which leaves
// the instruction blocks and hook as they are. A foreign Skill makes every
// bootstrap command fail without --force, so the plan offers only forced
// commands, each named as replacing it: never a command that cannot succeed.
func deliveryPlan(mode string, hooks, waiting []string, skill string) (add, remove []deliveryStep) {
	for _, name := range hooks {
		label := app.HarnessLabel(name)
		remove = append(remove, deliveryStep{"Preview removing only the " + label + " hook", "Remove only the " + label + " hook", []string{"hook", "uninstall", name}})
	}
	if skill == skillForeign {
		if mode == "none" {
			add = append(add,
				deliveryStep{"Preview replacing it, with instruction delivery", "Replace it: the CtxFerry Skill with instruction blocks (no hooks)", []string{"skill", "bootstrap", "install", "--instructions", "--force"}},
				deliveryStep{"Or preview replacing it, with hook delivery", "Replace it: the CtxFerry Skill with session hooks", []string{"skill", "bootstrap", "install", "--hook", "--force"}})
		} else {
			add = append(add, deliveryStep{"Preview replacing it", "Replace it with the CtxFerry Skill", []string{"skill", "bootstrap", "install", "--force"}})
		}
		remove = append(remove, deliveryStep{"Preview removing everything, including the other Skill", "Remove everything, including the other Skill: instruction blocks and hooks too", []string{"skill", "bootstrap", "uninstall", "--force"}})
		return add, remove
	}
	if skill == skillInstall && mode != "none" {
		add = append(add, deliveryStep{"Preview the Skill reinstall", "Reinstall the CtxFerry Skill", []string{"skill", "bootstrap", "install"}})
	}
	instructions := []string{"skill", "bootstrap", "install", "--instructions"}
	switch mode {
	case "none":
		// Two alternatives: some people want no hooks.
		add = append(add,
			deliveryStep{"Preview instruction delivery", "Install instruction delivery: the Skill with instruction blocks (no hooks)", instructions},
			deliveryStep{"Or preview hook delivery", "Install hook delivery: the Skill with session hooks", []string{"skill", "bootstrap", "install", "--hook"}})
	case "hook":
		add = append(add, deliveryStep{"Preview adding the instruction blocks", "Add the instruction blocks", instructions})
	default:
		if len(waiting) > 0 {
			names := strings.Join(waiting, ", ")
			add = append(add, deliveryStep{"Preview adding the instruction blocks for " + names, "Add the instruction blocks for " + names, instructions})
		}
		if mode == "instructions" {
			add = append(add, deliveryStep{"Preview adding session hooks", "Add session hooks", []string{"skill", "bootstrap", "install", "--hook"}})
		}
	}
	remove = append(remove, deliveryStep{"Preview removing everything", "Remove everything: Skill, instruction blocks and hooks", []string{"skill", "bootstrap", "uninstall"}})
	return add, remove
}

// deliveryCommands puts each step's --dry-run form first.
func (d *desktop) deliveryCommands(plan []deliveryStep) (commands, steps []string) {
	for _, s := range plan {
		steps = append(steps, s.preview, s.label)
		commands = append(commands, desktopCommand(d.core.DataDir, append(slices.Clone(s.args), "--dry-run")...), desktopCommand(d.core.DataDir, s.args...))
	}
	return commands, steps
}

// deliveryLabel tells apart the Skill's two places: the canonical copy in
// ~/.agents and Claude Code's link to it.
func deliveryLabel(path string) string {
	if strings.Contains(filepath.ToSlash(path), "/.agents/") {
		return "CtxFerry Skill"
	}
	return "Claude Code link"
}
