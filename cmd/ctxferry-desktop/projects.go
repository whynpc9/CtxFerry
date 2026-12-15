package main

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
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
	tabView                       func(int)
	started, busy                 bool
	projectChoice, checkoutChoice string
	projects                      []app.DesktopProject
	target                        projectTarget
	loadedTarget                  projectTarget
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
			if !p.busy && p.host != nil && p.host.route.Page == pageProjects {
				if !p.editor.open && !p.observedAt.Equal(p.host.data.ReadAt) {
					p.observedAt = p.host.data.ReadAt
					p.refresh()
					return
				}
				p.host.applyProjectRoute()
			}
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

func (p *projectPage) readProject() uint64 {
	if p.host != nil {
		return p.host.read(p.host.sig().project)
	}
	return rev.Get()
}

func (p *projectPage) busyBinding() func() bool {
	return func() bool {
		p.readProject()
		return p.busy
	}
}

func (p *projectPage) overlayBusyBinding() func() bool {
	return func() bool {
		p.readProject()
		return p.overlayBusy()
	}
}

func (p *projectPage) tabsDisabledBinding() func() bool {
	return func() bool {
		p.readProject()
		return p.busy || p.editor.open || p.overlay.open
	}
}

func (p *projectPage) refresh() {
	if p.busy {
		return
	}
	p.started = true
	p.work(func() func() {
		projects, err := p.core.ReadDesktopProjects(p.ctx)
		var dirs map[string]bool
		if err == nil {
			var paths []string
			for _, proj := range projects {
				for _, b := range proj.Checkouts {
					paths = append(paths, b.Path)
				}
			}
			dirs = probeDirs(paths)
		}
		return func() {
			p.catalogErr = err
			if err != nil {
				return
			}
			p.projects = projects
			if p.host != nil {
				p.host.mergeDirCache(dirs)
				if p.host.route.Page == pageProjects && p.host.route.ProjectID != "" && p.host.route.ProjectID != p.target.ProjectID {
					p.host.applyProjectRoute()
					return
				}
			}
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
	target := p.target
	// Keep the currently displayed environment during same-scope readbacks
	// (such as saving an entry) so existing cards and rows stay mounted.
	sameTarget := p.env.Project.ID != "" && p.loadedTarget == target
	p.envErr = nil
	if !sameTarget {
		p.env = app.DesktopProjectEnv{}
		p.loadedTarget = projectTarget{}
	}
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
	checkout := p.checkoutPath()
	p.work(func() func() {
		data, err := p.core.ReadDesktopProjectEnv(p.ctx, target.ProjectID, checkout)
		return func() {
			if p.target != target {
				return
			}
			p.env, p.envErr = data, err
			if err == nil {
				p.loadedTarget = target
				if p.receipt != nil && p.receipt.target == p.target {
					p.receipt.read = time.Now()
				}
			}
			if p.tab == projectContext {
				p.loadRelated()
			}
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

type projectViewKey struct {
	catalogErr     string
	projectID      string
	subscribed     bool
	unsubCheckouts int
	slug           string
	summary        string
	tags           string
	remotes        string
	subdir         string
	tab            int
}

func (p *projectPage) viewKey() projectViewKey {
	p.readProject()
	if p.host != nil {
		p.host.sig().snapshot.Get()
	}
	k := projectViewKey{tab: p.tab}
	if p.catalogErr != nil {
		k.catalogErr = p.catalogErr.Error()
		return k
	}
	project := p.currentProject()
	if project == nil {
		return k
	}
	k.projectID = project.ID
	k.subscribed = project.Subscribed
	if !project.Subscribed {
		k.unsubCheckouts = len(project.Checkouts)
	}
	k.slug = project.Slug
	k.summary = project.Summary
	k.tags = strings.Join(project.Tags, "\x00")
	k.remotes = strings.Join(project.Remotes, "\x00")
	k.subdir = project.Subdir
	return k
}

func (p *projectPage) viewScoped(c *ui.Context, size ui.Reader[ui.Size]) {
	if !p.started {
		p.refresh()
	}
	ui.DynamicOn(p.viewKey, func(k projectViewKey) {
		render(c, func() {
			if k.catalogErr != "" {
				pageHeader("Projects", "Shared Project definitions and local Checkouts.", nil)
				banner(toneBlocked, "The Project list is unavailable", "Refresh to reread this Workspace.", nil)
				projectError(p.catalogErr)
				return
			}
			project := p.currentProject()
			if project == nil {
				ui.DynamicOn(func() uint64 {
					if p.host != nil {
						return p.host.read(p.host.sig().snapshot, p.host.sig().evidence, p.host.sig().project)
					}
					return rev.Get()
				}, func(uint64) {
					render(c, p.projectList)
				})
				return
			}
			p.projectDetailScoped(c, size, *project)
		})
	})
}

func (p *projectPage) view() {
	if !p.started {
		p.refresh()
	}
	if p.catalogErr != nil {
		pageHeader("Projects", "Shared Project definitions and local Checkouts.", nil)
		banner(toneBlocked, "The Project list is unavailable", "Refresh to reread this Workspace.", nil)
		projectError(p.catalogErr)
		return
	}
	project := p.currentProject()
	if project == nil {
		p.projectList()
		return
	}
	p.projectDetail(*project)
}

func (p *projectPage) projectList() {
	pageHeader("Projects", "What each Project uses on this device.", nil)
	if p.busy && len(p.projects) == 0 {
		card().Children(func() { muted("Reading local Projects…") })
		return
	}
	if len(p.projects) == 0 {
		card().Children(func() {
			cardHeader(icFolder, "No Projects yet", "Bind a local directory to create the first Project. No remote is required.", nil)
			d := p.host
			if d != nil {
				d.commandBlock(desktopCommand(d.core.DataDir, "project", "bind", "."), true)
				d.afterRun("After binding, Refresh reads the Project and its new Checkout.")
			}
		})
		return
	}
	muted("Grouped by subscription, then by name")
	attentionCounts := p.attentionByProject()
	p.projectGroup("SUBSCRIBED ON "+strings.ToUpper(p.device), true, attentionCounts)
	p.projectGroup("NOT SUBSCRIBED", false, attentionCounts)
	if d := p.host; d != nil {
		d.handoffCard(handoff2{title: "Bind a directory…", why: "Binding a repository creates a Project, or adds a Checkout of one with --project.",
			commands: []string{desktopCommand(d.core.DataDir, "project", "bind", ".")}, steps: []string{"Run in the repository"}, after: "Then Refresh."})
	}
}

func (p *projectPage) attentionByProject() map[string]int {
	if p.host == nil {
		return nil
	}
	counts := map[string]int{}
	for _, item := range p.host.attention() {
		if item.projectID != "" {
			counts[item.projectID] += item.count
		}
	}
	return counts
}

func (p *projectPage) projectGroup(label string, subscribed bool, attentionCounts map[string]int) {
	var projects []app.DesktopProject
	for _, project := range p.projects {
		if project.Subscribed == subscribed {
			projects = append(projects, project)
		}
	}
	if len(projects) == 0 {
		return
	}
	sectionLabel(fmt.Sprintf("%s · %d", label, len(projects)), nil)
	card().Style(s.Padding(0), s.Overflow(s.Clip)).Children(func() {
		ui.Column().Dividers(s.Rule{Width: 1, Color: tk.Border}).Children(func() {
			for _, project := range projects {
				project := project
				ui.Row().Style(s.Gap(sp3), s.Padding(sp3, sp4), s.Align(s.Center)).Children(func() {
					ui.Box().Style(s.Width(30), s.Height(30), s.Radius(radiusControl), s.Background(tk.AccentSoft), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						ico(icFolder, 15, tk.Accent)
					})
					ui.Column().Style(s.Grow(1), s.Gap(3)).Children(func() {
						ui.Row().Style(s.Gap(sp2), s.Align(s.Center)).Children(func() {
							strong(project.Slug)
							idChip(project.ID)
						})
						state := plural(len(project.Checkouts), "local Checkout", "local Checkouts") + " · subscribed on this device"
						if !project.Subscribed {
							state = "Shared records only · subscribe to receive content"
						}
						muted(state)
					})
					if n := attentionCounts[project.ID]; n > 0 {
						pill(toneAttention, plural(n, "item needs attention", "items need attention"))
					}
					ui.Button("Open").Label("Open Project " + project.Slug).OnClick(act(func() { p.selectProject(project.ID) }))
				})
			}
		})
	})
}

// attentionFor counts Home's Attention items owned by one Project.
func (p *projectPage) attentionFor(id string) int {
	return p.attentionByProject()[id]
}

type scopeLineKey struct {
	checkoutID    string
	checkoutPath  string
	branch        string
	activeName    string
	activeOrigin  string
	activeProblem string
	originText    string
	compact       bool
	checkoutCount int
}

func (p *projectPage) scopeKey() scopeLineKey {
	p.readProject()
	checkouts := 0
	if cur := p.currentProject(); cur != nil {
		checkouts = len(cur.Checkouts)
	}
	k := scopeLineKey{
		checkoutID:    p.target.CheckoutID,
		checkoutPath:  p.checkoutChoice,
		branch:        p.env.Branch,
		activeProblem: p.env.ActiveProblem,
		originText:    p.variantOrigin(),
		compact:       p.host != nil && p.host.compact,
		checkoutCount: checkouts,
	}
	if p.env.Active != nil {
		k.activeName = p.env.Active.Name
		k.activeOrigin = p.env.Active.Origin
	}
	return k
}

type projectStatusKey struct {
	showRuleReceipt bool
	ruleWritten     int64
	ruleTarget      projectTarget
	showEnvReceipt  bool
	envWritten      int64
	envSummary      string
	envTarget       projectTarget
	notice          string
	actionErr       string
}

func (p *projectPage) statusKey() projectStatusKey {
	p.readProject()
	k := projectStatusKey{}
	switch {
	case p.ruleReceipt != nil && p.ruleReceipt.target == p.target && p.tab == projectEnv:
		k.showRuleReceipt = true
		k.ruleWritten = p.ruleReceipt.written.UnixNano()
		k.ruleTarget = p.ruleReceipt.target
	case p.receipt != nil && p.receipt.target == p.target:
		k.showEnvReceipt = true
		k.envWritten = p.receipt.written.UnixNano()
		k.envSummary = p.receipt.summary
		k.envTarget = p.receipt.target
	default:
		k.notice = p.notice
	}
	if !p.editor.open && p.actionErr != nil {
		k.actionErr = p.actionErr.Error()
	}
	return k
}

func (p *projectPage) projectStatusView() {
	if p.ruleReceipt != nil && p.ruleReceipt.target == p.target && p.tab == projectEnv {
		p.ruleReceiptView()
	} else if p.receipt != nil && p.receipt.target == p.target {
		p.envReceiptView()
	} else if p.notice != "" {
		banner(toneOk, "Saved locally", p.notice, nil)
	}
	if !p.editor.open && p.actionErr != nil {
		projectError(p.actionErr)
	}
}

func (p *projectPage) projectDetailScoped(c *ui.Context, size ui.Reader[ui.Size], project app.DesktopProject) {
	ui.Row().Style(s.Gap(sp3), s.Align(s.Center), s.Wrap(true)).Children(func() {
		title(project.Slug)
		idChip(project.ID)
		for _, t := range project.Tags {
			tag(t)
		}
		ui.Spacer()
		if project.Subscribed {
			chip(toneNeutral, icCheck, "Subscribed")
		} else {
			chip(toneUnknown, icDashed, "Not subscribed")
		}
	})
	if project.Summary != "" {
		muted(project.Summary)
	}
	if !project.Subscribed {
		card().Children(func() {
			cardHeader(icFolder, "Not subscribed on this device", "The shared Project identity remains inspectable without substituting another writable target.", nil)
			kvGrid([]kvRow{{k: "Project", v: project.Slug}, {k: "Project ID", v: project.ID, mono: true}, {k: "Local Checkouts", v: fmt.Sprint(len(project.Checkouts))}})
			if p.host != nil {
				p.host.commandBlock(desktopCommand(p.host.core.DataDir, "project", "subscribe", project.Slug), true)
				p.host.afterRun("After subscribing, Refresh restores this Project selection and reads its shared records.")
			}
		})
		return
	}
	ui.DynamicOn(p.scopeKey, func(_ scopeLineKey) {
		render(c, func() {
			if cur := p.currentProject(); cur != nil {
				p.scopeLine(*cur)
			}
		})
	})
	ui.DynamicOn(p.statusKey, func(_ projectStatusKey) {
		render(c, p.projectStatusView)
	})
	tab := p.tab
	ui.Tabs(bindChoice(&tab, func() { p.setTab(tab) }), projectTabs...).Label("Project tabs").Disabled(p.tabsDisabledBinding())
	if p.tab == projectContext {
		p.loadRelated()
	}
	switch p.tab {
	case projectOverview:
		p.overviewViewScoped(c, project)
	case projectEnv:
		p.environmentViewScoped(c, size, project)
	case projectContext:
		p.relatedViewScoped(c, project)
	default:
		if p.tabView != nil {
			type tabRevKey struct {
				rev  uint64
				step int
			}
			ui.DynamicOn(func() tabRevKey {
				var r uint64
				if p.host != nil {
					r = p.host.read(p.host.sig().snapshot, p.host.sig().evidence, p.host.sig().project, p.host.sig().other)
				} else {
					r = rev.Get()
				}
				return tabRevKey{rev: r, step: widthStep(size.Get().Width)}
			}, func(_ tabRevKey) {
				width = size.Peek().Width
				render(c, func() { p.tabView(p.tab) })
			})
		}
	}
}

func (p *projectPage) projectDetail(project app.DesktopProject) {
	ui.Row().Style(s.Gap(sp3), s.Align(s.Center), s.Wrap(true)).Children(func() {
		title(project.Slug)
		idChip(project.ID)
		for _, t := range project.Tags {
			tag(t)
		}
		ui.Spacer()
		if project.Subscribed {
			chip(toneNeutral, icCheck, "Subscribed")
		} else {
			chip(toneUnknown, icDashed, "Not subscribed")
		}
	})
	if project.Summary != "" {
		muted(project.Summary)
	}
	if !project.Subscribed {
		card().Children(func() {
			cardHeader(icFolder, "Not subscribed on this device", "The shared Project identity remains inspectable without substituting another writable target.", nil)
			kvGrid([]kvRow{{k: "Project", v: project.Slug}, {k: "Project ID", v: project.ID, mono: true}, {k: "Local Checkouts", v: fmt.Sprint(len(project.Checkouts))}})
			if p.host != nil {
				p.host.commandBlock(desktopCommand(p.host.core.DataDir, "project", "subscribe", project.Slug), true)
				p.host.afterRun("After subscribing, Refresh restores this Project selection and reads its shared records.")
			}
		})
		return
	}
	p.scopeLine(project)
	p.projectStatusView()
	tab := p.tab
	ui.Tabs(bindChoice(&tab, func() { p.setTab(tab) }), projectTabs...).Label("Project tabs").Disabled(p.tabsDisabledBinding())
	if p.tab == projectContext {
		p.loadRelated()
	}
	switch p.tab {
	case projectOverview:
		p.overviewView(project)
	case projectEnv:
		if p.envErr != nil {
			banner(toneBlocked, "The environment is unavailable", "Reread the selected Project and Checkout before writing.", nil)
			projectError(p.envErr)
		} else if p.busy && p.env.Project.ID == "" {
			muted("Reading the environment…")
		} else {
			p.environmentView()
		}
	case projectContext:
		p.relatedView()
	default:
		if p.tabView != nil {
			p.tabView(p.tab)
		}
	}
}

// scopeLine is the Checkout every tab uses, its branch and the variant
// the branch selects, with how it was chosen.
func (p *projectPage) scopeLine(project app.DesktopProject) {
	if p.target.CheckoutID == "" {
		items := []scopeItem{{label: "Checkout", value: "None selected", icon: icFolder}}
		scopeBar(items, func() {
			if len(project.Checkouts) > 0 {
				linkButton("Choose a Checkout", nil).OnClick(act(func() { p.setTab(projectOverview) }))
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
	scopeBar(items, func() {
		if why := p.variantOrigin(); why != "" && (p.host == nil || !p.host.compact) {
			subtle(why)
		}
		if len(project.Checkouts) > 1 {
			linkButton("Change Checkout", nil).OnClick(act(func() { p.setTab(projectOverview) }))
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

func (p *projectPage) checkoutDirAvailable(path string) bool {
	if p.host != nil {
		return p.host.dirExists(path)
	}
	return probeDirs([]string{path})[path]
}

type overviewCheckoutsKey struct {
	checkoutID string
	checkouts  string
	trust      string
}

func (p *projectPage) checkoutsKey() overviewCheckoutsKey {
	p.readProject()
	if p.host != nil {
		p.host.sig().evidence.Get()
	}
	cur := p.currentProject()
	if cur == nil {
		return overviewCheckoutsKey{checkoutID: p.target.CheckoutID}
	}
	var cb, tb strings.Builder
	for _, checkout := range cur.Checkouts {
		cb.WriteString(checkout.ID)
		cb.WriteByte('\x00')
		cb.WriteString(checkout.Path)
		cb.WriteByte('\x00')
		if p.checkoutDirAvailable(checkout.Path) {
			cb.WriteByte('1')
		} else {
			cb.WriteByte('0')
		}
		cb.WriteByte('\n')
		if t, ok := p.checkoutTrust(checkout.Path); ok {
			tb.WriteString(checkout.Path)
			tb.WriteByte('\x00')
			tb.WriteString(t.Review.Variant)
			tb.WriteByte('\x00')
			tb.WriteString(t.Review.State)
			if t.Error != nil {
				tb.WriteByte('\x00')
				tb.WriteString(t.Error.Code)
			}
			tb.WriteByte('\n')
		}
	}
	return overviewCheckoutsKey{
		checkoutID: p.target.CheckoutID,
		checkouts:  cb.String(),
		trust:      tb.String(),
	}
}

func (p *projectPage) linksKey() string {
	p.readProject()
	if len(p.env.Links) == 0 {
		return ""
	}
	var b strings.Builder
	for _, link := range p.env.Links {
		b.WriteString(link.TargetProjectID)
		b.WriteByte('\x00')
		b.WriteString(link.TargetSlug)
		b.WriteByte('\x00')
		b.WriteString(link.Purpose)
		b.WriteByte('\x00')
		b.WriteString(link.Status)
		b.WriteByte('\x00')
		b.WriteString(strings.Join(link.Paths, "\x01"))
		b.WriteByte('\n')
	}
	return b.String()
}

func (p *projectPage) overviewViewScoped(c *ui.Context, project app.DesktopProject) {
	columns(p.host != nil && p.host.compact, 1.15, 1, func() {
		ui.DynamicOn(p.checkoutsKey, func(_ overviewCheckoutsKey) {
			render(c, func() {
				if cur := p.currentProject(); cur != nil {
					p.checkoutsCard(*cur)
				}
			})
		})
	}, func() {
		p.topologyCardScoped(c, project)
	})
}

func (p *projectPage) checkoutsCard(project app.DesktopProject) {
	card().Children(func() {
		cardHeader(icFolder, "Checkouts on this device", "Every tab uses the selected Checkout. Its branch chooses the env variant.", nil)
		if len(project.Checkouts) == 0 {
			muted("No local Checkout. Shared records stay readable; Environment trust and branch, and the Context injection preview, need one.")
			if p.host != nil {
				p.host.commandBlock(desktopCommand(p.host.core.DataDir, "project", "bind", ".", "--project", project.ID), true)
				p.host.afterRun("Run it in the repository's directory, then Refresh.")
			}
		}
		ui.Column().Style(s.Gap(sp1)).Children(func() {
			for _, checkout := range project.Checkouts {
				checkout := checkout
				selected := checkout.ID == p.target.CheckoutID
				available := p.checkoutDirAvailable(checkout.Path)
				row := listRow(selected, func() {
					ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(3)).Children(func() {
						cut(mono(checkout.Path)).Tooltip(checkout.Path)
						ui.Row().Style(s.Gap(sp2), s.Align(s.Center), s.Wrap(true)).Children(func() {
							if !available {
								pill(toneAttention, "Directory unavailable")
								return
							}
							if t, ok := p.checkoutTrust(checkout.Path); ok {
								chip(toneNeutral, icLayers, runVariant(t.Review.Variant))
								trustChip(t)
							}
						})
					})
				})
				if available {
					row.Style(s.Cursor(s.CursorPointer)).Label("Select Checkout " + checkout.Path).OnClick(act(func() {
						if p.busy {
							return
						}
						p.target.CheckoutID = checkout.ID
						if p.onCheckout != nil {
							p.onCheckout(checkout.Path)
						}
						p.readSelection()
					}))
				}
			}
		})
	})
}

func (p *projectPage) overviewView(project app.DesktopProject) {
	columns(p.host != nil && p.host.compact, 1.15, 1, func() {
		p.checkoutsCard(project)
	}, func() {
		p.topologyCard(project)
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
func trustChip(t app.CheckoutTrust) ui.Element {
	if t.Error != nil {
		return chip(toneAttention, icShield, t.Error.Code)
	}
	switch t.Review.State {
	case "enabled":
		return chip(toneOk, icShield, "Trust enabled")
	case "not-enabled":
		return chip(toneNeutral, icShield, "Trust not enabled")
	case "execution-definition-changed":
		return chip(toneAttention, icShield, "Secret delivery needs review")
	case "not-required":
		return chip(toneNeutral, icShield, "No secrets delivered")
	}
	return chip(toneUnknown, icShield, t.Review.State)
}

// topologyCard shows where the Project lives: its summary, tags, remotes and
// the linked Projects with their state on this device.
func (p *projectPage) topologyCard(project app.DesktopProject) {
	p.topologyCardWith(project, p.linkedProjectsView)
}

func (p *projectPage) topologyCardScoped(c *ui.Context, project app.DesktopProject) {
	p.topologyCardWith(project, func() {
		ui.DynamicOn(p.linksKey, func(_ string) {
			render(c, p.linkedProjectsView)
		})
	})
}

func (p *projectPage) topologyCardWith(project app.DesktopProject, links func()) {
	card().Children(func() {
		cardHeader(icLayers, "Topology", valueOr(project.Summary, "No Project summary recorded"), nil)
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
		kvGrid(rows)
		ui.Divider()
		ui.Text("Linked Projects").Style(s.FontSize(fsMeta), s.TextColor(tk.Muted))
		links()
	})
}

func (p *projectPage) linkedProjectsView() {
	if len(p.env.Links) == 0 {
		muted("No linked Projects. Add one with ctxferry project link add <project>.")
		return
	}
	ui.Column().Style(s.Width(s.Fill)).Dividers(s.Rule{Width: 1, Color: tk.Border}).Children(func() {
		for _, link := range p.env.Links {
			link := link
			ui.Row().Style(s.Width(s.Fill), s.Gap(sp3), s.Padding(sp2, 0), s.Align(s.Center)).Children(func() {
				ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
					strong(valueOr(link.TargetSlug, link.TargetProjectID))
					detail := valueOr(link.Purpose, "No purpose recorded")
					if len(link.Paths) > 0 {
						detail += " · " + strings.Join(link.Paths, ", ")
					}
					muted(detail)
				})
				if p.host != nil && link.TargetProjectID != "" {
					target := link.TargetProjectID
					linkButton("Open", icChevR).Label("Open linked Project " + valueOr(link.TargetSlug, target)).OnClick(act(func() {
						p.host.crossLink(desktopRoute{Page: pageProjects, ProjectID: target})
					}))
				}
				switch link.Status {
				case "bound":
					pill(toneOk, "Checked out")
				case "not-checked-out":
					pill(toneUnknown, "Not checked out")
				default:
					pill(toneAttention, "Not subscribed")
				}
			})
		}
	})
}

func projectBindingStatus(p app.DesktopProject) string {
	state := "Subscribed on this device"
	if !p.Subscribed {
		state = "Not subscribed on this device"
	}
	return state + " · " + plural(len(p.Checkouts), "local Checkout", "local Checkouts")
}

func (p *projectPage) projectPicker() {
	ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(5)).Children(func() {
		ui.Text("Project").Style(s.TextColor(tk.Muted))
		slugCounts := make(map[string]int, len(p.projects))
		for _, item := range p.projects {
			slugCounts[item.Slug]++
		}
		labels := make([]string, 0, len(p.projects))
		for _, item := range p.projects {
			label := item.Slug
			if slugCounts[item.Slug] > 1 {
				label = item.Slug + " · " + item.ID
			}
			labels = append(labels, label)
		}
		ui.Select(bindChoice(&p.projectChoice, func() {
			for i, item := range p.projects {
				if labels[i] == p.projectChoice {
					p.selectProject(item.ID)
					break
				}
			}
		}), labels).Style(s.MinWidth(0), s.Width(s.Fill)).Label("Select Project").Disabled(p.busyBinding())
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

func (p *projectPage) checkoutPicker(project app.DesktopProject) {
	ui.Column().Style(s.Grow(2), s.MinWidth(0), s.Gap(5)).Children(func() {
		ui.Text("Checkout").Style(s.TextColor(tk.Muted))
		choices := []string{noProjectCheckout}
		for _, binding := range project.Checkouts {
			choices = append(choices, binding.Path)
		}
		ui.Select(bindChoice(&p.checkoutChoice, func() {
			p.target.CheckoutID = ""
			for _, binding := range project.Checkouts {
				if binding.Path == p.checkoutChoice {
					p.target.CheckoutID = binding.ID
					break
				}
			}
			p.notice = ""
			p.readSelection()
		}), choices).Style(s.MinWidth(0), s.Width(s.Fill)).Label("Select Checkout").Disabled(p.busy || len(project.Checkouts) == 0)
		if p.env.CheckoutProblem == "checkout-unavailable" {
			ui.Text("The bound directory is unavailable").Style(s.TextColor(tk.Muted))
		}
	})
}

func projectError(err error) {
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
	ui.Text(message + " (" + problem.Code + ")").Multiline(true).Style(s.TextColor(tk.Blocked))
}
