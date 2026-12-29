package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"

	"github.com/whynpc9/CtxFerry/internal/store"
)

type DesktopProject struct {
	Project
	Subscribed bool
	Checkouts  []Binding
}

// ReadDesktopProjects lists the local catalog, including unsubscribed Projects
// and Projects which have no Checkout on this device.
func (a App) ReadDesktopProjects(ctx context.Context) ([]DesktopProject, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, `SELECT `+prefixed("p", projectColumns)+`,coalesce(s.subscribed,1),
		coalesce(b.id,''),coalesce(b.path,''),coalesce(b.created_at,''),coalesce(b.device_id,''),coalesce(b.git_common_dir,'')
		FROM projects p LEFT JOIN project_subscriptions s ON s.project_id=p.id
		LEFT JOIN checkout_bindings b ON b.project_id=p.id AND b.device_id=(SELECT id FROM device WHERE singleton=1)
		WHERE `+live("p.id")+`
		ORDER BY p.slug,p.id,b.path`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var projects []DesktopProject
	for rows.Next() {
		var p DesktopProject
		var b Binding
		var remotes, tags, links, env, variants, autoExec string
		if err := rows.Scan(&p.ID, &p.Slug, &p.Summary, &remotes, &p.Subdir, &tags, &links, &env, &variants, &autoExec, &p.CreatedAt, &p.Subscribed,
			&b.ID, &b.Path, &b.CreatedAt, &b.DeviceID, &b.CommonDir); err != nil {
			return nil, err
		}
		_ = json.Unmarshal([]byte(remotes), &p.Remotes)
		_ = json.Unmarshal([]byte(tags), &p.Tags)
		_ = json.Unmarshal([]byte(links), &p.Links)
		_ = json.Unmarshal([]byte(env), &p.Env)
		_ = json.Unmarshal([]byte(variants), &p.Variants)
		_ = json.Unmarshal([]byte(autoExec), &p.AutoExec)
		p.normalize()
		if len(projects) == 0 || projects[len(projects)-1].ID != p.ID {
			projects = append(projects, p)
		}
		if b.ID != "" {
			i := len(projects) - 1
			b.ProjectID = p.ID
			projects[i].Checkouts = append(projects[i].Checkouts, b)
		}
	}
	return projects, rows.Err()
}

// ReadProjectSkills reads the project's shared selection without generating an
// install plan, querying a source, or inspecting another project's selection.
func (a App) ReadProjectSkills(ctx context.Context, projectID string) (SkillGroup, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return SkillGroup{}, err
	}
	defer db.Close()
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return SkillGroup{}, err
	}
	defer tx.Rollback()
	project, err := selectProject(ctx, tx, projectID)
	if err != nil {
		return SkillGroup{}, err
	}
	var workspace string
	if err := tx.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
		return SkillGroup{}, err
	}
	scope := Scope{"project", project.ID}
	id := skillRecordID(workspace, skillGroupKind, scope, "project")
	if err := requireNoConflict(ctx, tx, id); err != nil {
		return SkillGroup{}, err
	}
	r, err := loadSkillRecord(ctx, tx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && r.Deleted {
		return SkillGroup{}, nil
	}
	if err != nil {
		return SkillGroup{}, err
	}
	if err := r.validateSkillRecord(workspace); err != nil {
		return SkillGroup{}, err
	}
	return r.SkillGroup, nil
}

// DesktopProjectEnv is one Project's execution environment as seen from one
// local Checkout, or from no Checkout: its env and variants, the variant that
// applies there, and the private AGENTS.md overlay context inject renders.
type DesktopProjectEnv struct {
	Project Project
	Branch  string
	// Active is the variant exec applies without --variant, nil for base
	// env. ActiveProblem is ambiguous-variant when several match.
	Active        *SelectedVariant
	ActiveProblem string
	// CheckoutProblem is checkout-unavailable when the bound directory is
	// missing; the Project is then read without a Checkout.
	CheckoutProblem string
	// Links are the Project's links resolved on this device.
	Links   []LinkStatus
	Overlay ContextInjection
}

// ReadDesktopProjectEnv reads a Project's env for a Checkout. An empty
// checkout reads the Project without one.
func (a App) ReadDesktopProjectEnv(ctx context.Context, projectID, checkout string) (DesktopProjectEnv, error) {
	var out DesktopProjectEnv
	cwd := a.DataDir
	if checkout != "" {
		if info, err := os.Stat(checkout); err != nil || !info.IsDir() {
			out.CheckoutProblem = "checkout-unavailable"
		} else {
			cwd = checkout
		}
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := locateProject(ctx, db, projectID, cwd)
	if err != nil {
		return out, err
	}
	out.Project, out.Branch = loc.project, loc.branch
	if out.Active, err = resolveVariant(loc.project, "", loc.branch); err != nil {
		out.ActiveProblem = Classify(err).Code
	}
	if out.Links, err = projectTopology(ctx, db, loc.device.ID, loc.project); err != nil {
		return out, err
	}
	out.Overlay, err = renderInjection(ctx, db, &loc.project, cwd, a.ShimDir(), "")
	return out, err
}
