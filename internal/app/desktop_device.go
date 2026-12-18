package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// Reads the desktop reform needs (plans/desktop-information-architecture.md,
// "Missing core reads"). Each reports what it finds and never writes.

// DeliveryEntry is one file of the agent delivery, as found on this device.
type DeliveryEntry struct {
	Path string `json:"path"`
	// State is installed, stale, missing or foreign for a Skill entry;
	// present, stale or missing for an instruction block or the hook; and
	// unreadable when the file cannot be parsed.
	State string `json:"state"`
	Error *Error `json:"error,omitempty"`
}

// AgentDelivery is how agents on this device learn about context inject:
// the CtxFerry Skill, the managed instruction blocks and the
// SessionStart hooks of Claude Code and Codex.
type AgentDelivery struct {
	Skill        []DeliveryEntry `json:"skill"`
	Instructions []DeliveryEntry `json:"instructions"`
	Hook         DeliveryEntry   `json:"hook"`
	// CodexHook is present when registered; whether the user trusted it is
	// recorded by Codex and not read.
	CodexHook DeliveryEntry `json:"codexHook"`
}

// ReadAgentDelivery reports the Skill, instruction blocks and hook without
// changing them. It uses the same planning bootstrap and hook install use.
func (a App) ReadAgentDelivery() (AgentDelivery, error) {
	out := AgentDelivery{Skill: []DeliveryEntry{}, Instructions: []DeliveryEntry{}}
	agents, err := skillTarget("codex")
	if err != nil {
		return out, err
	}
	claude, err := skillTarget("claude-code")
	if err != nil {
		return out, err
	}
	canonical := filepath.Join(agents, entrySkillName)
	slots := []entrySlot{{path: canonical}}
	if claude != agents {
		slots = append(slots, entrySlot{path: filepath.Join(claude, entrySkillName), link: true})
	}
	for _, slot := range slots {
		entry := DeliveryEntry{Path: slot.path}
		state, err := inspectEntry(slot.path, canonical, slot.link)
		switch {
		case err != nil:
			entry.State, entry.Error = "unreadable", Classify(err)
		case state == entryCurrent:
			entry.State = "installed"
		case state == entryStale:
			entry.State = "stale"
		case state == entryForeign:
			entry.State = "foreign"
		default:
			entry.State = "missing"
		}
		out.Skill = append(out.Skill, entry)
	}
	paths, err := instructionFiles()
	if err != nil {
		return out, err
	}
	for _, path := range paths {
		out.Instructions = append(out.Instructions, blockState(path, func() (string, error) {
			_, change, err := planInstructions(path, false)
			return change.Action, err
		}))
	}
	for _, target := range hookTargets {
		path, err := target.path()
		if err != nil {
			return out, err
		}
		entry := blockState(path, func() (string, error) {
			_, change, err := planHook(path, "install", target.entry)
			return change.Action, err
		})
		// Another hook or setting in the file does not make ours stale.
		if entry.State == "stale" {
			entry.State = "missing"
		}
		if target.name == "codex" {
			out.CodexHook = entry
		} else {
			out.Hook = entry
		}
	}
	return out, nil
}

// blockState turns the action an install would take into what is present:
// nothing to do means present, an update means stale, an insert missing.
func blockState(path string, plan func() (string, error)) DeliveryEntry {
	entry := DeliveryEntry{Path: path}
	action, err := plan()
	switch {
	case err != nil:
		entry.State, entry.Error = "unreadable", Classify(err)
	case action == "unchanged":
		entry.State = "present"
	case action == "update":
		entry.State = "stale"
	default:
		entry.State = "missing"
	}
	return entry
}

// CheckoutTrust is trust preview for one bound Checkout, with the variant
// its branch selects.
type CheckoutTrust struct {
	ProjectID string          `json:"projectId"`
	Project   string          `json:"project"`
	Path      string          `json:"path"`
	Review    ExecutionReview `json:"review"`
	// Error is set when the preview fails, for example ambiguous-variant or
	// an unavailable directory; Review is then empty.
	Error *Error `json:"error,omitempty"`
}

// ReadCheckoutTrust previews trust for every Checkout bound on this device.
// A failure of one Checkout is reported on it and does not stop the rest.
func (a App) ReadCheckoutTrust(ctx context.Context) ([]CheckoutTrust, error) {
	bindings, err := a.readBindings(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]CheckoutTrust, 0, len(bindings))
	for _, b := range bindings {
		item := CheckoutTrust{ProjectID: b.ProjectID, Project: b.Project, Path: b.Path}
		review, err := a.PreviewTrust(ctx, b.ProjectID, b.Path, "")
		if err != nil {
			item.Error = Classify(err)
		} else {
			item.Review = review
		}
		out = append(out, item)
	}
	return out, nil
}

func (a App) readBindings(ctx context.Context) ([]DesktopBinding, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	device, err := readDevice(ctx, tx)
	if err != nil {
		return nil, err
	}
	return desktopBindings(ctx, tx, device.ID)
}

// WorkspaceArtifacts is the artifact list across subscribed Projects.
type WorkspaceArtifacts struct {
	Artifacts []Artifact `json:"artifacts"`
	// Projects maps each listed Project ID to its slug.
	Projects map[string]string `json:"projects"`
}

// ListWorkspaceArtifacts lists the artifacts of every subscribed Project, or
// of one when projectID is set, newest first within each Project. The
// filter applies as in artifact list.
func (a App) ListWorkspaceArtifacts(ctx context.Context, projectID string, f ArtifactFilter) (WorkspaceArtifacts, error) {
	out := WorkspaceArtifacts{Artifacts: []Artifact{}, Projects: map[string]string{}}
	if f.Kind != "" && !slices.Contains(artifactKinds, f.Kind) {
		return out, Fail("usage", "--kind must be report, result, trace or fixture")
	}
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return out, err
	}
	defer db.Close()
	// A Project without a subscription row is subscribed, as in
	// requireSubscription; only an explicit unsubscribe excludes it.
	rows, err := db.QueryContext(ctx, `SELECT p.id,p.slug FROM projects p LEFT JOIN project_subscriptions s ON s.project_id=p.id
		WHERE COALESCE(s.subscribed,1)=1 AND `+live("p.id")+` ORDER BY p.slug`)
	if err != nil {
		return out, err
	}
	type project struct{ id, slug string }
	var projects []project
	for rows.Next() {
		var p project
		if err := rows.Scan(&p.id, &p.slug); err != nil {
			rows.Close()
			return out, err
		}
		if projectID == "" || p.id == projectID {
			projects = append(projects, p)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	if projectID != "" && len(projects) == 0 {
		return out, Fail("not-subscribed", "the Project is not subscribed on this device")
	}
	for _, p := range projects {
		list, err := a.listArtifacts(ctx, db, p.id, f)
		if err != nil {
			return out, err
		}
		out.Projects[p.id] = p.slug
		out.Artifacts = append(out.Artifacts, list.Artifacts...)
	}
	return out, nil
}

// SiteCheck is the last privacy check of the report site on this device.
type SiteCheck struct {
	URL string `json:"url"`
	// State is protected, public, failed or unverified; empty when no check
	// has run on this device.
	State     string `json:"state,omitempty"`
	CheckedAt string `json:"checkedAt,omitempty"`
	// Stale is true when the last check is older than the uploader's
	// recheck interval, so the next upload checks again before publishing.
	Stale bool `json:"stale,omitempty"`
}

// ReadSiteCheck returns the last site check for the configured site. found
// is false when the store has no site.
func (a App) ReadSiteCheck(ctx context.Context) (SiteCheck, bool, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return SiteCheck{}, false, err
	}
	defer db.Close()
	spec, _, found, err := readArtifactStore(ctx, db)
	if err != nil || !found || spec.Site == nil {
		return SiteCheck{}, false, err
	}
	out := SiteCheck{URL: spec.Site.URL}
	err = db.QueryRowContext(ctx, "SELECT state,checked_at FROM artifact_site_checks WHERE url=?", out.URL).Scan(&out.State, &out.CheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return out, true, nil
	}
	if err != nil {
		return out, true, err
	}
	if at, err := time.Parse(time.RFC3339Nano, out.CheckedAt); err != nil || time.Since(at) >= siteRecheck {
		out.Stale = true
	}
	return out, true, nil
}

// ArtifactCache is the local artifact cache's use.
type ArtifactCache struct {
	Dir   string `json:"dir"`
	Bytes int64  `json:"bytes"`
	Limit int64  `json:"limit"`
	// PinnedBytes are blobs of artifacts that have not reached the store;
	// they are never evicted.
	PinnedBytes int64 `json:"pinnedBytes"`
	Blobs       int   `json:"blobs"`
}

// ReadArtifactCache measures the cache without evicting anything.
func (a App) ReadArtifactCache(ctx context.Context) (ArtifactCache, error) {
	out := ArtifactCache{Dir: a.cacheDir()}
	limit, err := artifactCacheLimit()
	if err != nil {
		return out, err
	}
	out.Limit = limit
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return out, err
	}
	defer db.Close()
	pinned := map[string]bool{}
	rows, err := db.QueryContext(ctx, "SELECT DISTINCT sha256 FROM artifact_pins")
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			rows.Close()
			return out, err
		}
		pinned[hash] = true
	}
	rows.Close()
	entries, err := os.ReadDir(out.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	for _, entry := range entries {
		if !validArtifactHash(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		out.Blobs++
		out.Bytes += info.Size()
		if pinned[entry.Name()] {
			out.PinnedBytes += info.Size()
		}
	}
	return out, nil
}
