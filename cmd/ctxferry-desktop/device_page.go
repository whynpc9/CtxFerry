package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

func init() { desktopPages[pageDevice] = (*desktop).devicePage }

var deviceSubtitles = []string{
	"This device's identity and capability tags, and the other devices in the Workspace.",
	"Shims let a bare command run through exec with its Project's env. Read in the desktop's environment.",
	"How agents on this device learn about context inject: the CtxFerry Skill, instruction blocks and the SessionStart hook.",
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
	p := &d.device
	if refresh {
		d.loadEvidence()
		p.extrasReadID++
		p.extrasLoaded, p.extrasBusy = false, false
	}
	switch section {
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

func (d *desktop) devicePage(c *ui.Context) {
	section := min(max(d.route.Section, 0), len(deviceSections)-1)
	pageHeader(c, "This device", deviceSubtitles[section], nil)
	selected := section
	sectionPicker(c, &selected, "This device sections", deviceSections, true, func() {
		d.navigate(desktopRoute{Page: pageDevice, Section: selected})
	})
	e := &d.evidence
	if !e.loaded && section != deviceSkills {
		muted(c, "Reading this device…")
		return
	}
	switch section {
	case deviceIdentity:
		d.identityView(c)
	case deviceShims:
		d.shimsView(c)
	case deviceDelivery:
		d.deliveryView(c)
	case deviceProviders:
		d.providersView(c)
	case deviceContext:
		d.deviceContextView(c)
	case deviceOverrides:
		d.overridesView(c)
	case deviceSkills:
		d.skillsPage(c)
	case deviceCache:
		d.cacheView(c)
	}
}

// ---------- Identity ----------

func implicitTag(dev app.Device, tag string) bool {
	return tag == dev.OS || tag == dev.OS+"/"+dev.Arch
}

func (d *desktop) identityView(c *ui.Context) {
	e, p := &d.evidence, &d.device
	if e.devicesErr != nil {
		workMessage(c, "Devices could not be read", e.devicesErr)
		return
	}
	dev := e.devices.Device
	split(c, 1, 1, func() {
		stack(c, sp3, func() {
			panel(c, icLaptop, dev.Name, "This device", nil, func() {
				kvGrid(c, []kvRow{
					{k: "Device ID", v: dev.ID, mono: true},
					{k: "System", v: dev.OS + "/" + dev.Arch},
					{k: "Data root", v: d.core.DataDir, mono: true},
				})
			})
			panel(c, icTag, "Capability tags", "Tags describe what this device can do, to agents. They never gate execution.", nil, func() {
				ui.Row(c).Gap(sp2).Wrap().Children(func() {
					for _, t := range e.devices.Tags {
						t := t
						if implicitTag(dev, t) {
							chip(c, toneNeutral, icLock, t+" · implicit")
							continue
						}
						ui.Row(c.Key(t)).Gap(4).AlignItems(ui.Center).Children(func() {
							tag(c, t)
							quietIcon(c, icX, "Remove tag "+t+"…").OnClick(func() {
								p.tagRemove, p.tagReview, p.tagDone, p.err = t, true, "", nil
							})
						})
					}
				})
				ui.Row(c).Gap(sp2).AlignItems(ui.End).Children(func() {
					ui.TextInput(c, &p.tagInput).Label("New tag").Placeholder("gpu").Grow(1).Disabled(p.busy)
					legibleDisabled(ui.Button(c, "Review…"), strings.TrimSpace(p.tagInput) == "" || p.busy).OnClick(func() {
						p.tagRemove, p.tagReview, p.tagDone, p.err = "", true, "", nil
					})
				})
				if p.tagDone != "" {
					toneNote(c, toneOk, "", p.tagDone)
				}
				if p.tagReview {
					d.tagReviewView(c)
				}
			})
		})
		panel(c, icUser, "Other devices", "When each device's summary was last updated; not a presence signal.", nil, func() {
			others := 0
			facts(c, func() {
				for _, other := range e.devices.Devices {
					if other.ID == dev.ID {
						continue
					}
					others++
					fact(c.Key(other.ID), other.Name+" · "+shortID(other.ID), func() { subtle(c, other.OS+"/"+other.Arch) },
						valueOr(strings.Join(other.Tags, ", "), "No tags")+" · updated "+workTime(other.UpdatedAt))
				}
			})
			if others == 0 {
				muted(c, "No other device has joined this Workspace.")
			}
		})
	})
}

func (d *desktop) tagReviewView(c *ui.Context) {
	p := &d.device
	tag := strings.TrimSpace(p.tagInput)
	verb, add, remove := "Add tag "+tag, []string{tag}, []string(nil)
	if p.tagRemove != "" {
		verb, add, remove = "Remove tag "+p.tagRemove, nil, []string{p.tagRemove}
	}
	previewPanelWith(c, verb, "This device's summary", []effect{
		{t: toneNeutral, target: "Device summary", detail: "Shared: other devices and agents see this device's tags after the next sync."},
		{t: toneNeutral, target: "Execution", detail: "Unchanged. Tags never gate a command."},
	}, nil, func() {
		if p.err != nil {
			workMessage(c, "The tags were not changed", p.err)
		}
		reviewFooter(c, "Cancel writes nothing.", "Cancel", verb, p.busy, func() { p.tagReview = false }, func() {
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

func (d *desktop) shimsView(c *ui.Context) {
	e, p := &d.evidence, &d.device
	if e.shimsErr != nil {
		workMessage(c, "Shim status could not be read", e.shimsErr)
		return
	}
	s := e.shims
	home, _ := os.UserHomeDir()
	profile := shellProfile(runtime.GOOS, os.Getenv("SHELL"), home, documentsDir(home))
	if !s.Enabled {
		d.handoffCard(c, handoff2{
			title: "Shims are off",
			why:   fmt.Sprintf("%s name %s. Until shims are on, bare commands run without the Project's env here.", plural(ruleCount(s), "rule", "rules"), plural(len(s.Shims), "program", "programs")),
			commands: []string{desktopCommand(d.core.DataDir, "shim", "enable", "--profile", profile, "--dry-run"),
				desktopCommand(d.core.DataDir, "shim", "enable", "--profile", profile)},
			steps: []string{"See what changes in the profile", "Turn shims on and put the shim directory first on PATH"},
			after: "Then relaunch the desktop from an environment that reads the new PATH, such as a terminal. Its PATH was fixed when it started.",
		})
	}
	panel(c, icRoute, "Shims", s.Dir, func() {
		if s.Enabled {
			pill(c, toneOk, "Enabled")
		} else {
			pill(c, toneNeutral, "Disabled")
		}
	}, func() {
		fact(c, "On PATH", func() {
			if s.OnPath {
				pill(c, toneOk, "Yes")
			} else {
				pill(c, toneAttention, "No")
			}
		}, "In the desktop's environment, fixed when it started; a profile edit shows only after relaunching it.")
		if len(s.Shims) == 0 {
			muted(c, "No subscribed Project has auto-exec rules, so no shim is needed.")
			return
		}
		facts(c, func() {
			for _, shim := range s.Shims {
				shim := shim
				ui.Column(c.Key(shim.Program)).Gap(sp2).Padding(sp2, 0).Children(func() {
					ui.Row(c).Gap(sp3).AlignItems(ui.Center).Children(func() {
						mono(c, shim.Program).FontWeight(600).Width(120).Shrink(0)
						muted(c, strings.Join(shim.Rules, " · ")).Grow(1).Shrink(1)
						switch {
						case !s.Enabled:
							chip(c, toneNeutral, icRoute, "No shim · disabled")
						case !shim.Installed:
							chip(c, toneAttention, icRoute, "No shim")
						case shim.Routed:
							chipRouted(c)
						default:
							chipNotRout(c)
						}
					})
					if s.Enabled && shim.Installed && !shim.Routed {
						// The fix sits under the row it fixes.
						well(c).Children(func() {
							body(c, "PATH resolves "+shim.Program+" before its shim. Put the shim directory first, relaunch the desktop, then check in a terminal:")
							if s.PathLine != "" {
								d.commandBlock(c.Key("path"), s.PathLine, true)
							}
							d.commandBlock(c.Key("status"), desktopCommand(d.core.DataDir, "shim", "status"), false)
						})
					}
				})
			}
		})
		note(c, "A terminal's PATH can differ from the desktop's, especially on macOS. ctxferry shim status reports what a terminal sees.")
	})
	if s.Enabled {
		if !p.shimsOff {
			ui.Button(c, "Turn shims off…").AlignSelf(ui.Start).OnClick(func() { p.shimsOff = true })
		} else {
			d.handoffCard(c, handoff2{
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

func (d *desktop) deliveryView(c *ui.Context) {
	e := &d.evidence
	if e.deliveryErr != nil {
		workMessage(c, "Agent delivery could not be read", e.deliveryErr)
		return
	}
	del := e.delivery
	mode := deliveryMode(del)
	split(c, 1, 1, func() {
		panel(c, icBot, "As found on this device", "Active delivery: "+mode, nil, func() {
			facts(c, func() {
				for _, s := range del.Skill {
					fact(c.Key(s.Path), deliveryLabel("CtxFerry Skill", s.Path), func() { pill(c, deliveryTone(s.State), s.State) }, s.Path)
				}
				for _, i := range del.Instructions {
					fact(c.Key(i.Path), deliveryLabel("Instruction block", i.Path), func() { pill(c, deliveryTone(i.State), i.State) }, i.Path)
				}
				fact(c, "SessionStart hook", func() { pill(c, deliveryTone(del.Hook.State), del.Hook.State) }, del.Hook.Path)
			})
			note(c, "The desktop writes none of these files. Each change below is a terminal step, with --dry-run first.")
		})
		stack(c, sp3, func() {
			add, remove := deliveryPlan(mode, del.Hook.State == "present", skillCondition(del))
			if foreign := foreignSkill(del); foreign != "" {
				commands, steps := d.deliveryCommands(add)
				d.handoffCard(c, handoff2{title: "Replace the other ctxferry Skill",
					why:      "CtxFerry did not install the Skill at " + foreign + ", and every install stops at it. Move it aside and Refresh, or replace it: these commands carry --force and overwrite it. Run the preview first.",
					commands: commands, steps: steps, after: "Then Refresh."})
			} else if len(add) > 0 {
				commands, steps := d.deliveryCommands(add)
				d.handoffCard(c, handoff2{title: "Add delivery", why: "Choose one delivery; run its preview first. Nothing is installed silently.", commands: commands, steps: steps, after: "Then Refresh."})
			}
			commands, steps := d.deliveryCommands(remove)
			d.handoffCard(c, handoff2{title: "Remove delivery", why: "The instruction blocks cannot be removed alone; uninstall removes all three.", commands: commands, steps: steps, after: "Then Refresh."})
		})
	})
}

// ---------- Providers ----------

func (d *desktop) providersView(c *ui.Context) {
	e, p := &d.evidence, &d.device
	if e.providersErr != nil {
		workMessage(c, "Providers could not be read", e.providersErr)
		return
	}
	split(c, 1.3, 1, func() {
		panel(c, icPlug, "Named providers", "Shared settings. No secret value is stored here.", nil, func() {
			if len(e.providers.Providers) == 0 {
				muted(c, "No providers yet.")
			}
			facts(c, func() {
				for _, pr := range e.providers.Providers {
					pr := pr
					ui.Row(c.Key(pr.Name)).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
						ui.Column(c).Grow(1).Gap(2).Children(func() {
							strong(c, pr.Name)
							settings := pr.Provider + " · " + pr.Method
							if pr.ProjectID != "" {
								settings += " · project " + pr.ProjectID + "/" + pr.Environment
							}
							muted(c, settings)
						})
						ui.Button(c, "Adopt session…").Disabled(p.busy).OnClick(func() { p.adopting, p.adopted, p.err = pr.Name, "", nil })
					})
				}
			})
			note(c, "Session checks need an entry to read, so they run per binding in a Project's Credentials tab.")
		})
		stack(c, sp3, func() {
			if p.adopting != "" {
				name := p.adopting
				previewPanelWith(c, "Adopt the "+name+" session", "This device only", []effect{
					{t: toneNeutral, target: "Provider CLI session", detail: "CtxFerry stores a reference to the session the provider's own CLI already holds here. No value is shown."},
					{t: toneNeutral, target: "Other devices", detail: "Unaffected; each adopts its own."},
				}, nil, func() {
					if p.err != nil {
						workMessage(c, "The session was not adopted", p.err)
					}
					reviewFooter(c, "Cancel writes nothing.", "Cancel", "Adopt session", p.busy, func() { p.adopting = "" }, func() {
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
				toneNote(c, toneOk, "", p.adopted)
			}
			d.handoffCard(c, handoff2{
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

func (d *desktop) deviceContextView(c *ui.Context) {
	p := &d.device
	switch {
	case !p.extrasLoaded:
		muted(c, "Reading device-only Context…")
		return
	case p.extras.err != nil:
		workMessage(c, "Context could not be read", p.extras.err)
		return
	}
	panel(c, icFile, "Documents on this device only", "device scope, and legacy --local documents. Editing keeps them local; they never sync.", nil, func() {
		if len(p.extras.docs) == 0 {
			muted(c, "None. Create one from a Project's Context tab with device scope.")
		}
		facts(c, func() {
			for _, item := range p.extras.docs {
				item := item
				ui.Row(c.Key(item.project+"/"+item.doc.Scope+"/"+item.doc.Name)).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).Gap(2).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, valueOr(item.doc.Title, item.doc.Name))
							tag(c, item.doc.Scope)
							if item.doc.Local && item.doc.Scope != "device" {
								tag(c, "legacy --local")
							}
							if item.doc.Overlay {
								tag(c, "overlay")
							}
						})
						if item.project == "" {
							muted(c, "Applies to every Project on "+valueOr(d.data.Device.Name, "this device")+" · "+item.doc.Name)
						} else {
							muted(c, item.project+" · "+item.doc.Name)
						}
					})
					linkButton(c, "Open in Context", icArrowR).OnClick(func() {
						d.crossLink(desktopRoute{Page: pageProjects, ProjectID: item.projectID, Section: projectContext})
					})
				})
			}
		})
	})
}

func (d *desktop) overridesView(c *ui.Context) {
	p := &d.device
	switch {
	case !p.extrasLoaded:
		muted(c, "Reading endpoint overrides…")
		return
	case p.extras.err != nil:
		workMessage(c, "Overrides could not be read", p.extras.err)
		return
	}
	panel(c, icServer, "Endpoint overrides on this device", "Inheriting child Resources follow an override.", nil, func() {
		if len(p.extras.overrides) == 0 {
			muted(c, "No overrides: every Resource uses its shared URI here.")
		}
		facts(c, func() {
			for _, o := range p.extras.overrides {
				o := o
				ui.Row(c.Key(o.resource.ID)).Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						strong(c, o.project+" · "+o.resource.Identity)
						cut(mono(c, o.resource.Override))
						cut(monoMuted(c, "replaces "+valueOr(o.resource.Resource.Endpoint, "the endpoint inherited from "+valueOr(o.resource.Parent, "its parent")))) // the shared URI, not the effective one
					})
					linkButton(c, "Open Resource", icArrowR).OnClick(func() {
						d.crossLink(desktopRoute{Page: pageProjects, ProjectID: o.projectID, Section: projectResources, RecordID: o.resource.ID})
					})
				})
			}
		})
	})
}

// ---------- Artifact cache ----------

func (d *desktop) cacheView(c *ui.Context) {
	e := &d.evidence
	if e.cacheErr != nil {
		workMessage(c, "The cache could not be measured", e.cacheErr)
		return
	}
	k := e.cache
	panel(c, icDrive, "Artifact cache", k.Dir, nil, func() {
		kvGrid(c, []kvRow{
			{k: "Used", v: fmt.Sprintf("%s of %s · %s", artifactSize(k.Bytes), artifactSize(k.Limit), plural(k.Blobs, "blob", "blobs"))},
			{k: "Pinned", v: artifactSize(k.PinnedBytes) + " not yet in the store; never evicted"},
			{k: "Evictable", v: artifactSize(k.Bytes-k.PinnedBytes) + ", least recently used first"},
		})
		note(c, "Read-only. When pinned bytes fill the cache, a capture fails with artifact-cache-full rather than evicting an artifact that has not reached the store. Upload them, or raise CTXFERRY_ARTIFACT_CACHE_BYTES.")
	})
}

// deliveryStep is one change: what its --dry-run form is called, what the
// change is called, and its arguments.
type deliveryStep struct {
	preview, label string
	args           []string
}

// deliveryPlan is the terminal steps that add the missing delivery and
// remove it, for the delivery found and the Skill's condition. A missing or
// stale Skill beside a working delivery gets a plain install, which leaves
// the instruction blocks and hook as they are. A foreign Skill makes every
// bootstrap command fail without --force, so the plan offers only forced
// commands, each named as replacing it: never a command that cannot succeed.
func deliveryPlan(mode string, hookPresent bool, skill string) (add, remove []deliveryStep) {
	if skill == skillForeign {
		if mode == "none" {
			add = append(add,
				deliveryStep{"Preview replacing it, with instruction delivery", "Replace it: the CtxFerry Skill with instruction blocks (no hooks)", []string{"skill", "bootstrap", "install", "--instructions", "--force"}},
				deliveryStep{"Or preview replacing it, with hook delivery", "Replace it: the CtxFerry Skill with the Claude Code SessionStart hook", []string{"skill", "bootstrap", "install", "--hook", "--force"}})
		} else {
			add = append(add, deliveryStep{"Preview replacing it", "Replace it with the CtxFerry Skill", []string{"skill", "bootstrap", "install", "--force"}})
		}
		if hookPresent {
			remove = append(remove, deliveryStep{"Preview removing only the hook", "Remove only the hook", []string{"hook", "uninstall", "claude-code"}})
		}
		remove = append(remove, deliveryStep{"Preview removing everything, including the other Skill", "Remove everything, including the other Skill: instruction blocks and hook too", []string{"skill", "bootstrap", "uninstall", "--force"}})
		return add, remove
	}
	if skill == skillInstall && mode != "none" {
		add = append(add, deliveryStep{"Preview the Skill reinstall", "Reinstall the CtxFerry Skill", []string{"skill", "bootstrap", "install"}})
	}
	switch mode {
	case "none":
		// Two alternatives: harnesses without hooks read the instructions.
		add = append(add,
			deliveryStep{"Preview instruction delivery", "Install instruction delivery: the Skill with instruction blocks (no hooks)", []string{"skill", "bootstrap", "install", "--instructions"}},
			deliveryStep{"Or preview hook delivery", "Install hook delivery: the Skill with the Claude Code SessionStart hook", []string{"skill", "bootstrap", "install", "--hook"}})
	case "instructions":
		add = append(add, deliveryStep{"Preview adding the Claude Code hook", "Add the Claude Code hook", []string{"skill", "bootstrap", "install", "--hook"}})
	case "hook":
		add = append(add, deliveryStep{"Preview adding the instruction blocks", "Add the instruction blocks", []string{"skill", "bootstrap", "install", "--instructions"}})
	}
	if hookPresent {
		remove = append(remove, deliveryStep{"Preview removing only the hook", "Remove only the hook", []string{"hook", "uninstall", "claude-code"}})
	}
	remove = append(remove, deliveryStep{"Preview removing everything", "Remove everything: Skill, instruction blocks and hook", []string{"skill", "bootstrap", "uninstall"}})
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

// deliveryLabel tells apart the same item in each harness by its path:
// the canonical Skill in ~/.agents and its Claude link, the Codex and
// Claude instruction blocks.
func deliveryLabel(item, path string) string {
	switch {
	case strings.Contains(path, "/.agents/"):
		return item + " · canonical"
	case strings.Contains(path, "/.claude/"):
		return item + " · Claude"
	case strings.Contains(path, "/.codex/"):
		return item + " · Codex"
	}
	return item
}
