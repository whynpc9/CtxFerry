package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// deviceEvidence is what Home and This device report beyond the catalog
// snapshot: trust per Checkout, shims, agent delivery, the artifact store
// and its last site check, artifacts across subscribed Projects and the
// cache. Each read fails on its own; a failed read is never shown as empty.
type deviceEvidence struct {
	loading, loaded bool
	readID          uint64
	readAt          time.Time

	trust        []app.CheckoutTrust
	trustErr     error
	pending      app.PendingTrust
	pendingErr   error
	shims        app.ShimStatus
	shimsErr     error
	delivery     app.AgentDelivery
	deliveryErr  error
	store        app.ArtifactStoreView
	storeErr     error
	site         app.SiteCheck
	siteFound    bool
	siteErr      error
	artifacts    app.WorkspaceArtifacts
	artifactsErr error
	cache        app.ArtifactCache
	cacheErr     error
	devices      app.DeviceList
	devicesErr   error
	providers    app.ProviderList
	providersErr error
	pluginGaps   []app.PluginGap
	gapsErr      error
}

func (d *desktop) loadEvidence() {
	e := &d.evidence
	e.readID++
	readID := e.readID
	e.loading = true
	core := d.core
	desktopJobOn(d, d.sig().evidence, func(ctx context.Context) (deviceEvidence, error) {
		var out deviceEvidence
		out.trust, out.trustErr = core.ReadCheckoutTrust(ctx)
		out.pending, out.pendingErr = core.PendingTrust(ctx)
		out.shims, out.shimsErr = core.ShimStatus(ctx)
		out.delivery, out.deliveryErr = core.ReadAgentDelivery()
		out.store, out.storeErr = core.ShowArtifactStore(ctx)
		out.site, out.siteFound, out.siteErr = core.ReadSiteCheck(ctx)
		out.artifacts, out.artifactsErr = core.ListWorkspaceArtifacts(ctx, "", app.ArtifactFilter{})
		out.cache, out.cacheErr = core.ReadArtifactCache(ctx)
		out.devices, out.devicesErr = core.ListDevices(ctx)
		out.providers, out.providersErr = core.ListProviders(ctx)
		out.pluginGaps, out.gapsErr = core.ReadPluginGaps(ctx)
		out.readAt = time.Now()
		return out, nil
	}, func(out deviceEvidence, _ error) {
		if e.readID != readID {
			return
		}
		out.readID, out.loaded = readID, true
		*e = out
		d.selectFirstApproval()
	})
}

// cliShimTarget finds the ctxferry CLI that shims must run: next to the
// desktop first, then on PATH. When neither exists it still returns the
// path next to the desktop, never "": an empty target would make the core
// link shims to this process, the desktop. The missing path makes a rule
// save report the refresh as not done (shim-target-missing).
func cliShimTarget() string {
	name := "ctxferry"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	beside := name
	if self, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(self); err == nil {
			self = resolved
		}
		beside = filepath.Join(filepath.Dir(self), name)
		if info, err := os.Stat(beside); err == nil && !info.IsDir() {
			return beside
		}
	}
	if found, err := exec.LookPath(name); err == nil {
		if abs, err := filepath.Abs(found); err == nil {
			return abs
		}
	}
	return beside
}

// attentionItem is one line of Home's Attention list.
type attentionItem struct {
	owner         string // Sync, Trust, Artifacts, Plugins, This device
	tone          tone
	icon          *ui.SVG
	title, reason string
	count         int
	target        string
	projectID     string // the Project it belongs to, if any
	open          func()
}

var attentionOwners = []string{"Sync", "Trust", "Artifacts", "Plugins", "This device"}

// A row may summarize several requests, records or programs. Count the
// underlying items everywhere, including the compact Home shortcut.
func attentionTotal(items []attentionItem) int {
	total := 0
	for _, item := range items {
		total += item.count
	}
	return total
}

// attention gathers the open items, grouped by owner in a fixed order. Each
// opens as a cross-link, so Back returns to Home.
func (d *desktop) attention() []attentionItem {
	var items []attentionItem
	add := func(item attentionItem) { items = append(items, item) }
	if d.data.SyncErr == nil {
		queue := func(f queueFilter) func() {
			return func() {
				d.syncState.tab = syncQueueTab
				d.syncState.setFilter(f)
				d.crossLink(desktopRoute{Page: pageSync})
			}
		}
		if n := d.conflictCount(); n > 0 {
			add(attentionItem{owner: "Sync", tone: toneConflict, icon: icMerge, count: n, title: plural(n, "conflict", "conflicts"),
				reason: "Keep a side or replace the document.", target: "Queue · Conflicts", open: queue(queueConflicts)})
		}
		if n := d.blockedCount(); n > 0 {
			add(attentionItem{owner: "Sync", tone: toneBlocked, icon: icBan, count: n, title: plural(n, "blocked record", "blocked records"),
				reason: "Needs a fix before it can publish.", target: "Queue · Blocked", open: queue(queueBlocked)})
		}
		if n := d.waitingCount(); n > 0 {
			add(attentionItem{owner: "Sync", tone: tonePending, icon: icClock, count: n, title: plural(n, "record waiting", "records waiting"),
				reason: "Saved here, not yet published.", target: "Queue · Waiting", open: queue(queuePending)})
		}
	}
	e := &d.evidence
	if e.pendingErr != nil {
		add(attentionItem{owner: "This device", tone: toneUnknown, icon: icShield, count: 1,
			title: "Approval requests unavailable", reason: "Refresh to check for unanswered requests.",
			target: "Approvals", open: func() { d.openApprovals("") }})
	} else if n := len(e.pending.Leases) + len(e.pending.Reviews); n > 0 {
		add(attentionItem{owner: "This device", tone: toneAttention, icon: icShield, count: n,
			title:  plural(n, "request needs approval", "requests need approval"),
			reason: plural(len(e.pending.Leases), "command", "commands") + " · " + plural(len(e.pending.Reviews), "trust review", "trust reviews") + " · last 24 hours",
			target: "Approvals", open: func() { d.openApprovals("") }})
	}
	for _, t := range e.trust {
		if t.Error != nil || t.Review.State != "execution-definition-changed" {
			continue
		}
		t := t
		fields := make([]string, 0, len(t.Review.Changes))
		for _, change := range t.Review.Changes {
			fields = append(fields, change.Field)
		}
		add(attentionItem{owner: "Trust", tone: toneAttention, icon: icShield, count: 1, projectID: t.ProjectID,
			title:  t.Project + " · " + runVariant(t.Review.Variant) + ": secret delivery needs review",
			reason: "Changed since trust was enabled: " + strings.Join(fields, ", ") + ". Commands that deliver secrets are refused until it is enabled again.",
			target: "Environment", open: func() {
				d.crossLink(desktopRoute{Page: pageProjects, ProjectID: t.ProjectID, Section: projectEnv, Checkout: t.Path})
			}})
	}
	if e.artifactsErr == nil {
		failed := 0
		for _, a := range e.artifacts.Artifacts {
			if a.State == "queued" && a.Error != "" {
				failed++
			}
		}
		if failed > 0 {
			add(attentionItem{owner: "Artifacts", tone: toneAttention, icon: icUpload, count: failed,
				title:  plural(failed, "upload failed", "uploads failed"),
				reason: "Queued with an error; Upload now retries under the same ID.", target: "Uploads",
				open: func() { d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsUploads}) }})
		}
	}
	if e.siteErr == nil && e.siteFound {
		if reason := siteAttention(e.site); reason != "" {
			add(attentionItem{owner: "Artifacts", tone: toneAttention, icon: icGlobe, count: 1, title: "Report site: " + siteStateLabel(e.site),
				reason: reason, target: "Store",
				open: func() { d.crossLink(desktopRoute{Page: pageArtifacts, Section: artifactsStore}) }})
		}
	}
	if e.gapsErr == nil {
		for _, g := range e.pluginGaps {
			g := g
			names := make([]string, len(g.Projects))
			for i, project := range g.Projects {
				names[i] = project.Slug
			}
			add(attentionItem{owner: "Plugins", tone: toneAttention, icon: icPuzzle, count: 1, title: "No room for " + g.Plugin,
				reason: "It is on for " + strings.Join(names, ", ") + ", but the other plugins there fill the limit, so agents do not get it.",
				target: "Plugins", open: func() {
					d.crossLink(desktopRoute{Page: pagePlugins, ProjectID: g.Projects[0].ID, RecordID: g.Plugin})
				}})
		}
	}
	if e.shimsErr == nil && len(e.shims.Shims) > 0 {
		toShims := func() { d.crossLink(desktopRoute{Page: pageDevice, Section: deviceShims}) }
		if !e.shims.Enabled {
			add(attentionItem{owner: "This device", tone: toneAttention, icon: icRoute, count: len(e.shims.Shims),
				title:  "Shims are off",
				reason: fmt.Sprintf("%s name %s; bare commands run without the Project's env here.", plural(ruleCount(e.shims), "rule", "rules"), plural(len(e.shims.Shims), "program", "programs")),
				target: "Shims", open: toShims})
		} else if n := notRouted(e.shims); n > 0 {
			add(attentionItem{owner: "This device", tone: toneAttention, icon: icRoute, count: n,
				title:  plural(n, "program not routed", "programs not routed"),
				reason: "In the desktop's environment PATH does not resolve it to its shim.", target: "Shims", open: toShims})
		}
	}
	// Incomplete agent delivery is not an Attention item: whenever it holds,
	// Home's setup card shows its step, which owns it (setup_checklist.go).
	slices.SortStableFunc(items, func(a, b attentionItem) int {
		return slices.Index(attentionOwners, a.owner) - slices.Index(attentionOwners, b.owner)
	})
	return items
}

func ruleCount(s app.ShimStatus) int {
	n := 0
	for _, shim := range s.Shims {
		n += len(shim.Rules)
	}
	return n
}

func notRouted(s app.ShimStatus) int {
	n := 0
	for _, shim := range s.Shims {
		if !shim.Routed {
			n++
		}
	}
	return n
}

// siteAttention returns why the last site check needs attention, or "".
func siteAttention(s app.SiteCheck) string {
	switch {
	case s.State == "":
		return "The site was never checked on this device. Reports are stored without pages until a check passes."
	case s.State != "protected":
		return "Reports uploaded now are stored without pages, and stay without them after the site passes."
	case s.Stale:
		return "The last passing check is older than a day; the next upload checks again."
	}
	return ""
}

func siteStateLabel(s app.SiteCheck) string {
	switch s.State {
	case "":
		return "never checked here"
	case "protected":
		if s.Stale {
			return "protected, check older than a day"
		}
		return "protected"
	}
	return s.State
}

// deliveryAttention names what agent delivery lacks: the Skill, or both
// the instruction blocks and the hook.
func deliveryAttention(d app.AgentDelivery) string {
	for _, s := range d.Skill {
		if s.State != "installed" {
			return "The CtxFerry Skill is " + s.State + " at " + s.Path + "."
		}
	}
	if deliveryMode(d) == "none" {
		return "No instruction block or session hook delivers context inject to agents."
	}
	return ""
}

// deliveryMode is which delivery is active for any agent: instructions, hook,
// both or none.
func deliveryMode(d app.AgentDelivery) string {
	instructions := slices.ContainsFunc(d.Harnesses, app.HarnessDelivery.InstructionsPresent)
	hook := len(presentHooks(d)) > 0
	switch {
	case instructions && hook:
		return "both"
	case instructions:
		return "instructions"
	case hook:
		return "hook"
	}
	return "none"
}

// deliveryModeLabel is the mode in words; not every agent need have both.
func deliveryModeLabel(mode string) string {
	switch mode {
	case "both":
		return "instructions and hooks"
	case "hook":
		return "hooks"
	}
	return mode
}

// presentHooks names the agents whose session hook is registered.
func presentHooks(d app.AgentDelivery) []string {
	var out []string
	for _, h := range d.Harnesses {
		if h.HookPresent() {
			out = append(out, h.Name)
		}
	}
	return out
}

// waitingAgents are the agents found here that nothing reaches yet, as
// labels. withFile limits them to those that read an instruction file.
func waitingAgents(d app.AgentDelivery, withFile bool) []string {
	var out []string
	for _, h := range d.Harnesses {
		if h.Detected && !h.Delivered() && (!withFile || h.Instructions != nil) {
			out = append(out, h.Label)
		}
	}
	return out
}

// attentionByPage counts open items per primary destination, for the
// rail and sidebar badges: Attention items and open setup steps.
func (d *desktop) attentionByPage() map[string]int {
	out := d.setupByPage()
	for _, item := range d.attention() {
		switch item.owner {
		case "Sync":
			out[pageSync] += item.count
		case "Trust":
			out[pageProjects] += item.count
		case "Artifacts":
			out[pageArtifacts] += item.count
		case "Plugins":
			out[pagePlugins] += item.count
		case "This device":
			out[pageDevice] += item.count
		}
	}
	return out
}
