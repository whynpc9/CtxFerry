package main

import (
	"context"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// Project tabs, in reading order.
const (
	projectOverview = iota
	projectEnv
	projectContext
	projectResources
	projectCredentials
	projectRuns
	projectSkills
)

var projectTabs = []string{"Overview", "Environment", "Context", "Resources", "Credentials", "Runs & artifacts", "Skills"}

// projectTarget is the Project and the local Checkout the page reads from.
type projectTarget struct{ ProjectID, CheckoutID string }

type projectPage struct {
	host *desktop
	core app.App
	ctx  context.Context
	run  func(func() func())

	observedAt                    time.Time
	onSelect                      func(string)
	onTab                         func(int)
	onCheckout                    func(string)
	tabView                       func(*ui.Context, int)
	started, busy                 bool
	projectChoice, checkoutChoice string
	projects                      []app.DesktopProject
	target                        projectTarget
	env                           app.DesktopProjectEnv
	tab                           int
	catalogErr                    error
	envErr                        error
	actionErr                     error
	notice                        string

	related      projectRelated
	rule         ruleEditor
	ruleReceipt  *ruleReceipt
	trustHandoff bool
	editor       projectEditor
	overlay      overlayEditor
	receipt      *envReceiptState
	device       string
}

func (p *projectPage) work(read func() func()) {
	if p.busy {
		return
	}
	p.busy = true
	p.run(func() func() {
		finish := read()
		return func() {
			p.busy = false
			finish()
		}
	})
}

func (p *projectPage) currentProject() *app.DesktopProject {
	for i := range p.projects {
		if p.projects[i].ID == p.target.ProjectID {
			return &p.projects[i]
		}
	}
	return nil
}

func (p *projectPage) refresh() {
	if p.busy {
		return
	}
	p.started = true
	p.work(func() func() {
		projects, err := p.core.ReadDesktopProjects(p.ctx)
		return func() {
			p.catalogErr = err
			if err != nil {
				return
			}
			p.projects = projects
			project := p.currentProject()
			if project == nil {
				if p.target.ProjectID != "" {
					p.selectProject("")
				}
				return
			}
			if !slices.ContainsFunc(project.Checkouts, func(b app.Binding) bool { return b.ID == p.target.CheckoutID }) {
				p.target.CheckoutID = ""
			}
			p.readSelection()
		}
	})
}

func (p *projectPage) selectProject(id string) {
	p.selectProjectAt(id, "")
}

// selectProjectAt selects a Project and, when checkout names one of its
// Checkouts, that Checkout too, so the first read covers both.
func (p *projectPage) selectProjectAt(id, checkout string) {
	p.target = projectTarget{ProjectID: id}
	if p.onSelect != nil {
		p.onSelect(id)
	}
	p.tab = projectOverview
	p.notice, p.receipt, p.ruleReceipt, p.rule, p.trustHandoff = "", nil, nil, ruleEditor{}, false
	if project := p.currentProject(); project != nil && len(project.Checkouts) == 1 {
		p.target.CheckoutID = project.Checkouts[0].ID
	}
	if project := p.currentProject(); project != nil && checkout != "" {
		for _, b := range project.Checkouts {
			if b.Path == checkout {
				p.target.CheckoutID = b.ID
			}
		}
	}
	p.readSelection()
}

func (p *projectPage) readSelection() {
	p.actionErr = nil
	p.editor = projectEditor{}
	p.overlay = overlayEditor{}
	p.related = projectRelated{}
	p.env, p.envErr = app.DesktopProjectEnv{}, nil
	p.checkoutChoice = noProjectCheckout
	project := p.currentProject()
	if project != nil {
		p.projectChoice = p.projectLabel(*project)
		for _, binding := range project.Checkouts {
			if binding.ID == p.target.CheckoutID {
				p.checkoutChoice = binding.Path
			}
		}
	}
	if project == nil || !project.Subscribed {
		return
	}
	target, checkout := p.target, p.checkoutPath()
	p.work(func() func() {
		data, err := p.core.ReadDesktopProjectEnv(p.ctx, target.ProjectID, checkout)
		return func() {
			p.env, p.envErr = data, err
			if err == nil && p.receipt != nil && p.receipt.target == p.target {
				p.receipt.read = time.Now()
			}
			p.loadRelated()
		}
	})
}

// checkoutPath is the selected Checkout's directory, empty without one.
func (p *projectPage) checkoutPath() string {
	if project := p.currentProject(); project != nil {
		for _, binding := range project.Checkouts {
			if binding.ID == p.target.CheckoutID {
				return binding.Path
			}
		}
	}
	return ""
}

func (p *projectPage) view(c *ui.Context) {
	if !p.started {
		p.refresh()
	}
	if p.catalogErr != nil {
		pageHeader(c, "Projects", "Shared Project definitions and local Checkouts.", nil)
		banner(c, toneBlocked, "The Project list is unavailable", "Refresh to reread this Workspace.", nil)
		projectError(c, p.catalogErr)
		return
	}
	project := p.currentProject()
	if project == nil {
		p.projectList(c)
		return
	}
	p.projectDetail(c, *project)
}

func (p *projectPage) projectList(c *ui.Context) {
	pageHeader(c, "Projects", "What each Project uses on this device.", nil)
	if p.busy && len(p.projects) == 0 {
		card(c).Children(func() { muted(c, "Reading local Projects…") })
		return
	}
	if len(p.projects) == 0 {
		card(c).Children(func() {
			cardHeader(c, icFolder, "No Projects yet", "Bind a local directory to create the first Project. No remote is required.", nil)
			d := p.host
			if d != nil {
				d.commandBlock(c, desktopCommand(d.core.DataDir, "project", "bind", "."), true)
				d.afterRun(c, "After binding, Refresh reads the Project and its new Checkout.")
			}
		})
		return
	}
	muted(c, "Grouped by subscription, then by name")
	p.projectGroup(c, "SUBSCRIBED ON "+strings.ToUpper(p.device), true)
	p.projectGroup(c, "NOT SUBSCRIBED", false)
	if d := p.host; d != nil {
		d.handoffCard(c, handoff2{title: "Bind a directory…", why: "Binding a repository creates a Project, or adds a Checkout of one with --project.",
			commands: []string{desktopCommand(d.core.DataDir, "project", "bind", ".")}, steps: []string{"Run in the repository"}, after: "Then Refresh."})
	}
}

func (p *projectPage) projectGroup(c *ui.Context, label string, subscribed bool) {
	var projects []app.DesktopProject
	for _, project := range p.projects {
		if project.Subscribed == subscribed {
			projects = append(projects, project)
		}
	}
	if len(projects) == 0 {
		return
	}
	sectionLabel(c, fmt.Sprintf("%s · %d", label, len(projects)), nil)
	card(c).Padding(0).Clip().Children(func() {
		ui.Column(c).Dividers(1, tk.Border).Children(func() {
			for _, project := range projects {
				project := project
				ui.Row(c).Gap(sp3).Padding(sp3, sp4).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(30, 30).Radius(radiusControl).Background(tk.AccentSoft).Center().Children(func() {
						ico(c, icFolder, 15, tk.Accent)
					})
					ui.Column(c).Grow(1).Gap(3).Children(func() {
						ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
							strong(c, project.Slug)
							idChip(c, project.ID)
						})
						state := plural(len(project.Checkouts), "local Checkout", "local Checkouts") + " · subscribed on this device"
						if !project.Subscribed {
							state = "Shared records only · subscribe to receive content"
						}
						muted(c, state)
					})
					if n := p.attentionFor(project.ID); n > 0 {
						pill(c, toneAttention, plural(n, "item needs attention", "items need attention"))
					}
					ui.Button(c, "Open").Label("Open Project " + project.Slug).OnClick(func() { p.selectProject(project.ID) })
				})
			}
		})
	})
}

// attentionFor counts Home's Attention items owned by one Project.
func (p *projectPage) attentionFor(id string) int {
	if p.host == nil {
		return 0
	}
	n := 0
	for _, item := range p.host.attention() {
		if item.projectID == id {
			n += item.count
		}
	}
	return n
}

func (p *projectPage) projectDetail(c *ui.Context, project app.DesktopProject) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Wrap().Children(func() {
		title(c, project.Slug)
		idChip(c, project.ID)
		for _, t := range project.Tags {
			tag(c, t)
		}
		ui.Spacer(c)
		if project.Subscribed {
			chip(c, toneNeutral, icCheck, "Subscribed")
		} else {
			chip(c, toneUnknown, icDashed, "Not subscribed")
		}
	})
	if project.Summary != "" {
		muted(c, project.Summary)
	}
	if !project.Subscribed {
		card(c).Children(func() {
			cardHeader(c, icFolder, "Not subscribed on this device", "The shared Project identity remains inspectable without substituting another writable target.", nil)
			kvGrid(c, []kvRow{{k: "Project", v: project.Slug}, {k: "Project ID", v: project.ID, mono: true}, {k: "Local Checkouts", v: fmt.Sprint(len(project.Checkouts))}})
			if p.host != nil {
				p.host.commandBlock(c, desktopCommand(p.host.core.DataDir, "project", "subscribe", project.Slug), true)
				p.host.afterRun(c, "After subscribing, Refresh restores this Project selection and reads its shared records.")
			}
		})
		return
	}
	p.scopeLine(c, project)
	if p.ruleReceipt != nil && p.ruleReceipt.target == p.target && p.tab == projectEnv {
		p.ruleReceiptView(c)
	} else if p.receipt != nil && p.receipt.target == p.target {
		p.envReceiptView(c)
	} else if p.notice != "" {
		banner(c, toneOk, "Saved locally", p.notice, nil)
	}
	if !p.editor.open && p.actionErr != nil {
		projectError(c, p.actionErr)
	}
	tab := p.tab
	ui.Tabs(c, &tab, projectTabs...).Label("Project tabs").Disabled(p.busy || p.editor.open || p.overlay.open)
	if tab != p.tab {
		p.setTab(tab)
	}
	if p.tab == projectContext {
		p.loadRelated()
	}
	switch p.tab {
	case projectOverview:
		p.overviewView(c, project)
	case projectEnv:
		if p.envErr != nil {
			banner(c, toneBlocked, "The environment is unavailable", "Reread the selected Project and Checkout before writing.", nil)
			projectError(c, p.envErr)
		} else if p.busy && p.env.Project.ID == "" {
			muted(c, "Reading the environment…")
		} else {
			p.environmentView(c)
		}
	case projectContext:
		p.relatedView(c)
	default:
		if p.tabView != nil {
			p.tabView(c, p.tab)
		}
	}
}

// scopeLine is the Checkout every tab uses, its branch and the variant
// the branch selects, with how it was chosen.
func (p *projectPage) scopeLine(c *ui.Context, project app.DesktopProject) {
	if p.target.CheckoutID == "" {
		items := []scopeItem{{label: "Checkout", value: "None selected", icon: icFolder}}
		scopeBar(c, items, func() {
			if len(project.Checkouts) > 0 {
				linkButton(c, "Choose a Checkout", nil).OnClick(func() { p.setTab(projectOverview) })
			}
		})
		return
	}
	items := []scopeItem{{label: "Checkout", value: p.checkoutChoice, id: p.target.CheckoutID, icon: icFolder}}
	if p.env.Branch != "" {
		items = append(items, scopeItem{label: "Branch", value: p.env.Branch, icon: icBranch})
	}
	variant := "Base env"
	switch {
	case p.env.ActiveProblem == "ambiguous-variant":
		variant = "Ambiguous"
	case p.env.Active != nil:
		variant = p.env.Active.Name
	}
	items = append(items, scopeItem{label: "Variant", value: variant, icon: icLayers})
	scopeBar(c, items, func() {
		if why := p.variantOrigin(); why != "" && (p.host == nil || !p.host.compact) {
			subtle(c, why)
		}
		if len(project.Checkouts) > 1 {
			linkButton(c, "Change Checkout", nil).OnClick(func() { p.setTab(projectOverview) })
		}
	})
}

// variantOrigin says why the variant applies: chosen explicitly, or the
// branch pattern that matched, as resolveVariant decides.
func (p *projectPage) variantOrigin() string {
	v := p.env.Active
	if v == nil {
		return ""
	}
	if v.Origin == "explicit" {
		return "chosen explicitly"
	}
	for _, pattern := range p.env.Project.Variants[v.Name].BranchPatterns {
		if ok, _ := path.Match(pattern, p.env.Branch); ok {
			return "matches " + pattern
		}
	}
	return v.Origin
}

func (p *projectPage) setTab(tab int) {
	p.applyTab(tab)
	if p.onTab != nil {
		p.onTab(tab)
	}
}

func (p *projectPage) applyTab(tab int) {
	if tab != p.tab {
		// A notice or receipt belongs to the tab whose change it reports.
		p.notice, p.receipt = "", nil
		p.tab = tab
	}
}

func (p *projectPage) overviewView(c *ui.Context, project app.DesktopProject) {
	columns(c, p.host != nil && p.host.compact, 1.15, 1, func() {
		card(c).Children(func() {
			cardHeader(c, icFolder, "Checkouts on this device", "Every tab uses the selected Checkout. Its branch chooses the env variant.", nil)
			if len(project.Checkouts) == 0 {
				muted(c, "No local Checkout. Shared records stay readable; Environment trust and branch, and the Context injection preview, need one.")
				if p.host != nil {
					p.host.commandBlock(c, desktopCommand(p.host.core.DataDir, "project", "bind", ".", "--project", project.ID), true)
					p.host.afterRun(c, "Run it in the repository's directory, then Refresh.")
				}
			}
			ui.Column(c).Gap(sp1).Children(func() {
				for _, checkout := range project.Checkouts {
					checkout := checkout
					selected := checkout.ID == p.target.CheckoutID
					info, statErr := os.Stat(checkout.Path)
					available := statErr == nil && info.IsDir()
					row := listRow(c.Key(checkout.ID), selected, func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
							cut(mono(c, checkout.Path)).Tooltip(checkout.Path)
							ui.Row(c).Gap(sp2).AlignItems(ui.Center).Wrap().Children(func() {
								if !available {
									pill(c, toneAttention, "Directory unavailable")
									return
								}
								if t, ok := p.checkoutTrust(checkout.Path); ok {
									chip(c, toneNeutral, icLayers, runVariant(t.Review.Variant))
									trustChip(c, t)
								}
							})
						})
					})
					if available {
						row.Cursor(ui.CursorPointer).Label("Select Checkout " + checkout.Path).OnClick(func() {
							if p.busy {
								return
							}
							p.target.CheckoutID = checkout.ID
							if p.onCheckout != nil {
								p.onCheckout(checkout.Path)
							}
							p.readSelection()
						})
					}
				}
			})
		})
	}, func() {
		p.topologyCard(c, project)
	})
}

// checkoutTrust is the device evidence's trust preview for a Checkout.
func (p *projectPage) checkoutTrust(path string) (app.CheckoutTrust, bool) {
	if p.host == nil {
		return app.CheckoutTrust{}, false
	}
	for _, t := range p.host.evidence.trust {
		if t.Path == path && t.ProjectID == p.target.ProjectID {
			return t, true
		}
	}
	return app.CheckoutTrust{}, false
}

// trustChip states execution trust for commands that deliver secrets.
func trustChip(c *ui.Context, t app.CheckoutTrust) ui.Element {
	if t.Error != nil {
		return chip(c, toneAttention, icShield, t.Error.Code)
	}
	switch t.Review.State {
	case "enabled":
		return chip(c, toneOk, icShield, "Trust enabled")
	case "not-enabled":
		return chip(c, toneNeutral, icShield, "Trust not enabled")
	case "execution-definition-changed":
		return chip(c, toneAttention, icShield, "Secret delivery needs review")
	case "not-required":
		return chip(c, toneNeutral, icShield, "No secrets delivered")
	}
	return chip(c, toneUnknown, icShield, t.Review.State)
}

// topologyCard shows where the Project lives: its summary, tags, remotes and
// the linked Projects with their state on this device.
func (p *projectPage) topologyCard(c *ui.Context, project app.DesktopProject) {
	card(c).Children(func() {
		cardHeader(c, icLayers, "Topology", valueOr(project.Summary, "No Project summary recorded"), nil)
		rows := []kvRow{{k: "Tags", v: valueOr(strings.Join(project.Tags, ", "), "None")}}
		for i, remote := range project.Remotes {
			k := ""
			if i == 0 {
				k = "Remotes"
			}
			rows = append(rows, kvRow{k: k, v: remote, mono: true})
		}
		if len(project.Remotes) == 0 {
			rows = append(rows, kvRow{k: "Remotes", v: "None"})
		}
		if project.Subdir != "" && project.Subdir != "." {
			rows = append(rows, kvRow{k: "Repository subdirectory", v: project.Subdir, mono: true})
		}
		kvGrid(c, rows)
		ui.Divider(c)
		ui.Text(c, "Linked Projects").FontSize(fsMeta).TextColor(tk.Muted)
		if len(p.env.Links) == 0 {
			muted(c, "No linked Projects. Add one with ctxferry project link add <project>.")
			return
		}
		ui.Column(c).FillWidth().Dividers(1, tk.Border).Children(func() {
			for _, link := range p.env.Links {
				ui.Row(c).FillWidth().Gap(sp3).Padding(sp2, 0).AlignItems(ui.Center).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						strong(c, valueOr(link.TargetSlug, link.TargetProjectID))
						detail := valueOr(link.Purpose, "No purpose recorded")
						if len(link.Paths) > 0 {
							detail += " · " + strings.Join(link.Paths, ", ")
						}
						muted(c, detail)
					})
					if p.host != nil && link.TargetProjectID != "" {
						target := link.TargetProjectID
						linkButton(c, "Open", icChevR).Label("Open linked Project " + valueOr(link.TargetSlug, target)).OnClick(func() {
							p.host.crossLink(desktopRoute{Page: pageProjects, ProjectID: target})
						})
					}
					switch link.Status {
					case "bound":
						pill(c, toneOk, "Checked out")
					case "not-checked-out":
						pill(c, toneUnknown, "Not checked out")
					default:
						pill(c, toneAttention, "Not subscribed")
					}
				})
			}
		})
	})
}

func projectBindingStatus(p app.DesktopProject) string {
	state := "Subscribed on this device"
	if !p.Subscribed {
		state = "Not subscribed on this device"
	}
	return state + " · " + plural(len(p.Checkouts), "local Checkout", "local Checkouts")
}

func (p *projectPage) projectPicker(c *ui.Context) {
	ui.Column(c).Grow(1).MinWidth(0).Gap(5).Children(func() {
		ui.Text(c, "Project").TextColor(tk.Muted)
		labels := make([]string, 0, len(p.projects))
		for _, item := range p.projects {
			labels = append(labels, p.projectLabel(item))
		}
		if ui.Select(c, &p.projectChoice, labels).MinWidth(0).FillWidth().Label("Select Project").Disabled(p.busy).Changed() {
			for _, item := range p.projects {
				if p.projectLabel(item) == p.projectChoice {
					p.selectProject(item.ID)
					break
				}
			}
		}
	})
}

func (p *projectPage) projectLabel(item app.DesktopProject) string {
	if slices.ContainsFunc(p.projects, func(other app.DesktopProject) bool {
		return other.ID != item.ID && other.Slug == item.Slug
	}) {
		return item.Slug + " · " + item.ID
	}
	return item.Slug
}

const noProjectCheckout = "No Checkout selected"

func (p *projectPage) checkoutPicker(c *ui.Context, project app.DesktopProject) {
	ui.Column(c).Grow(2).MinWidth(0).Gap(5).Children(func() {
		ui.Text(c, "Checkout").TextColor(tk.Muted)
		choices := []string{noProjectCheckout}
		for _, binding := range project.Checkouts {
			choices = append(choices, binding.Path)
		}
		if ui.Select(c, &p.checkoutChoice, choices).MinWidth(0).FillWidth().Label("Select Checkout").Disabled(p.busy || len(project.Checkouts) == 0).Changed() {
			p.target.CheckoutID = ""
			for _, binding := range project.Checkouts {
				if binding.Path == p.checkoutChoice {
					p.target.CheckoutID = binding.ID
					break
				}
			}
			p.notice = ""
			p.readSelection()
		}
		if p.env.CheckoutProblem == "checkout-unavailable" {
			ui.Text(c, "The bound directory is unavailable").TextColor(tk.Muted)
		}
	})
}

func projectError(c *ui.Context, err error) {
	problem := app.Classify(err)
	message := problem.Message
	switch problem.Code {
	case "store-error":
		message = "The local Workspace could not be read or written. Refresh and retry."
	case "conflict", "conflict-unresolved":
		message = "The Project has an unresolved sync conflict. Resolve it before changing its env."
	case "document-exists":
		message = "A document with this name already exists in this scope, possibly a reference document. Choose another name, or open that document to edit it."
	case "revision-conflict":
		message = "This changed on another device or in the CLI since you opened it. Cancel, check the current value, and edit again."
	case "binding-missing":
		message = problem.Message + ". Add the Resource or SecretBinding the template names first."
	case "store-busy":
		message = "The local Workspace is busy. Retry after the current writer finishes."
	}
	ui.Text(c, message+" ("+problem.Code+")").Multiline(true).TextColor(tk.Blocked)
}
