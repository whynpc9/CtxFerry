package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"path"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// defaultProfile is the Profile a Project falls back to when nothing else
// selects one (ADR 0001).
const defaultProfile = "default"

// SelectedProfile is the effective Profile and why it was chosen: explicit,
// selection, branch or default.
type SelectedProfile struct {
	Name   string `json:"name"`
	ID     string `json:"id"`
	Origin string `json:"origin"`
}

// Profile is a named execution environment of a Project.
type Profile struct {
	Name           string            `json:"profile"`
	ID             string            `json:"id"`
	BranchPatterns []string          `json:"branchPatterns"`
	Env            map[string]string `json:"env"`
	// Resources and Secrets are what the env templates reference.
	Resources []string `json:"resources"`
	Secrets   []string `json:"secrets"`
	UpdatedAt string   `json:"updatedAt"`
	Revision  string   `json:"revision"`
}

func profileFrom(id string, v configuration) Profile {
	p := Profile{Name: v.Profile, ID: id, BranchPatterns: slices.Clone(v.BranchPatterns), Env: maps.Clone(v.Env),
		Resources: []string{}, Secrets: []string{}, UpdatedAt: v.UpdatedAt, Revision: v.Revision}
	if p.BranchPatterns == nil {
		p.BranchPatterns = []string{}
	}
	if p.Env == nil {
		p.Env = map[string]string{}
	}
	for _, template := range p.Env {
		parts, _ := parseTemplate(template)
		for _, part := range parts {
			if part.ph == nil {
				continue
			}
			switch part.ph.kind {
			case "res":
				p.Resources = append(p.Resources, part.ph.resource)
			case "secret":
				ref := part.ph.alias
				if part.ph.resource != "" {
					ref = part.ph.resource + ":" + part.ph.alias
				}
				p.Secrets = append(p.Secrets, ref)
			}
		}
	}
	p.Resources, p.Secrets = sortedSet(p.Resources), sortedSet(p.Secrets)
	return p
}

// projectProfiles lists the Project's Profiles by name.
func projectProfiles(ctx context.Context, q projectReader, workspace, projectID string) ([]Profile, error) {
	rows, err := q.QueryContext(ctx, `SELECT id,payload FROM configurations WHERE project_id=?
		AND coalesce(json_extract(payload,'$.profile'),'')<>'' AND `+live("configurations.id"), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Profile{}
	for rows.Next() {
		var id, raw string
		if err := rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		v, err := decodeConfiguration([]byte(raw), false)
		if err != nil {
			return nil, err
		}
		if id != configID(workspace, Scope{"project", projectID}, v.Profile) {
			continue
		}
		out = append(out, profileFrom(id, v))
	}
	slices.SortFunc(out, func(a, b Profile) int { return strings.Compare(a.Name, b.Name) })
	return out, rows.Err()
}

func profileSelection(ctx context.Context, q rowQuerier, loc configurationLocation) (string, error) {
	if loc.checkout == nil {
		return "", nil
	}
	var name string
	err := q.QueryRowContext(ctx, `SELECT profile FROM profile_selections WHERE device_id=? AND project_id=? AND checkout=?`,
		loc.device.ID, loc.project.ID, loc.checkout.Root).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return name, err
}

// resolveProfile chooses the effective Profile: an explicit name, this
// checkout's selection, the one Profile whose branch patterns match the
// current branch, or the Profile named default. It returns nil when none applies.
func resolveProfile(ctx context.Context, q projectReader, loc configurationLocation, explicit string) (*SelectedProfile, error) {
	profiles, err := projectProfiles(ctx, q, loc.workspace, loc.project.ID)
	if err != nil {
		return nil, err
	}
	find := func(name, origin string) (*SelectedProfile, error) {
		for _, p := range profiles {
			if p.Name == name {
				return &SelectedProfile{p.Name, p.ID, origin}, nil
			}
		}
		return nil, &Error{Code: "profile-not-found", Message: "Profile " + name + " was not found in Project " + loc.project.Slug,
			Details: map[string]any{"profiles": profileNames(profiles)}}
	}
	if explicit != "" {
		if !profileName(explicit) {
			return nil, Fail("invalid-profile", "Profile name must be a slug of up to 63 characters")
		}
		return find(explicit, "explicit")
	}
	selected, err := profileSelection(ctx, q, loc)
	if err != nil {
		return nil, err
	}
	if selected != "" {
		return find(selected, "selection")
	}
	if loc.branch != "" {
		var matched []Profile
		for _, p := range profiles {
			if slices.ContainsFunc(p.BranchPatterns, func(pattern string) bool {
				ok, _ := path.Match(pattern, loc.branch)
				return ok
			}) {
				matched = append(matched, p)
			}
		}
		switch len(matched) {
		case 0:
		case 1:
			return &SelectedProfile{matched[0].Name, matched[0].ID, "branch"}, nil
		default:
			return nil, &Error{Code: "ambiguous-profile", Message: "several Profiles match branch " + loc.branch + "; pass --profile or run ctxferry profile select",
				Details: map[string]any{"branch": loc.branch, "profiles": profileNames(matched)}}
		}
	}
	for _, p := range profiles {
		if p.Name == defaultProfile {
			return &SelectedProfile{p.Name, p.ID, "default"}, nil
		}
	}
	return nil, nil
}

func profileNames(profiles []Profile) []string {
	names := make([]string, 0, len(profiles))
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	return names
}

type ProfileList struct {
	Project  Project          `json:"project"`
	Profile  *SelectedProfile `json:"active"`
	Branch   string           `json:"branch,omitempty"`
	Profiles []Profile        `json:"profiles"`
}

func (a App) ListProfiles(ctx context.Context, selector, cwd string) (ProfileList, error) {
	out := ProfileList{Profiles: []Profile{}}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := configLocation(ctx, db, selector, cwd)
	if err != nil {
		return out, err
	}
	out.Project, out.Branch = loc.project, loc.branch
	if out.Profiles, err = projectProfiles(ctx, db, loc.workspace, loc.project.ID); err != nil {
		return out, err
	}
	out.Profile, err = resolveProfile(ctx, db, loc, "")
	return out, err
}

// ProfileChange edits one Profile. Exactly one change applies.
type ProfileChange struct {
	Create         bool
	SetEnv         map[string]string
	UnsetEnv       []string
	BranchPatterns *[]string
}

type ProfileReceipt struct {
	Profile Profile `json:"profile"`
	Changed bool    `json:"changed"`
}

// ChangeProfile creates or edits a Profile. Without a name it edits the
// effective Profile, creating default when the Project has none.
func (a App) ChangeProfile(ctx context.Context, selector, cwd, name string, change ProfileChange) (ProfileReceipt, error) {
	var out ProfileReceipt
	if name != "" && !profileName(name) {
		return out, Fail("invalid-profile", "Profile name must be a slug of up to 63 characters")
	}
	for key, template := range change.SetEnv {
		probe := configuration{Profile: "probe", Env: map[string]string{key: template}}
		if err := validateProfileShape(probe); err != nil {
			return out, err
		}
	}
	if change.BranchPatterns != nil {
		if err := validateProfileShape(configuration{Profile: "probe", BranchPatterns: *change.BranchPatterns}); err != nil {
			return out, err
		}
	}
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := configLocation(ctx, db, selector, cwd)
	if err != nil {
		return out, err
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		target := name
		if target == "" && !change.Create {
			p, err := resolveProfile(ctx, c, loc, "")
			if err != nil {
				return false, err
			}
			target = defaultProfile
			if p != nil {
				target = p.Name
			}
		}
		scope := Scope{"project", loc.project.ID}
		id := configID(loc.workspace, scope, target)
		if err := requireNoConflict(ctx, c, id); err != nil {
			return false, err
		}
		v, exists, err := loadConfiguration(ctx, c, id)
		if err != nil {
			return false, err
		}
		if change.Create && exists {
			return false, Fail("profile-exists", "Profile "+target+" already exists in this Project")
		}
		if !exists && !change.Create && target != defaultProfile {
			return false, Fail("profile-not-found", "Profile "+target+" was not found in this Project")
		}
		before, _ := json.Marshal(v)
		v.Profile = target
		if v.Env == nil {
			v.Env = map[string]string{}
		}
		maps.Copy(v.Env, change.SetEnv)
		for _, key := range change.UnsetEnv {
			delete(v.Env, key)
		}
		if change.BranchPatterns != nil {
			v.BranchPatterns = sortedSet(*change.BranchPatterns)
		}
		if len(v.Env) == 0 {
			v.Env = nil
		}
		if len(v.BranchPatterns) == 0 {
			v.BranchPatterns = nil
		}
		if err := validateProfileShape(v); err != nil {
			return false, err
		}
		// Windows matches variable names without case, and Profiles reach
		// every device, so names must differ by more than case.
		folded := map[string]string{}
		for name := range v.Env {
			if other, ok := folded[strings.ToUpper(name)]; ok {
				return false, &Error{Code: "invalid-config", Message: "Profile env names " + other + " and " + name + " differ only in case",
					Details: map[string]any{"names": []string{other, name}}}
			}
			folded[strings.ToUpper(name)] = name
		}
		if err := checkTemplateReferences(ctx, c, loc.project.ID, change.SetEnv); err != nil {
			return false, err
		}
		after, _ := json.Marshal(v)
		out.Profile = profileFrom(id, v)
		if exists && string(before) == string(after) {
			return false, nil
		}
		v.UpdatedAt, v.Revision = now(), uuid.NewString()
		if err := checkRecordSize(v); err != nil {
			return false, err
		}
		out.Profile, out.Changed = profileFrom(id, v), true
		return true, saveConfiguration(ctx, c, id, scope, v)
	})
	return out, err
}

// checkTemplateReferences fails closed when a template names a Resource or
// SecretBinding the Project does not have.
func checkTemplateReferences(ctx context.Context, q projectReader, projectID string, env map[string]string) error {
	if len(env) == 0 {
		return nil
	}
	resources, err := projectResources(ctx, q, projectID)
	if err != nil {
		return err
	}
	bindings, err := projectBindings(ctx, q, projectID)
	if err != nil {
		return err
	}
	for name, template := range env {
		parts, err := parseTemplate(template)
		if err != nil {
			return err
		}
		for _, part := range parts {
			ph := part.ph
			if ph == nil || ph.kind == "use" {
				continue
			}
			if ph.resource != "" {
				r, err := findResource(resources, ph.resource)
				if err != nil {
					return &Error{Code: "binding-missing", Message: "env " + name + " references unknown Resource " + ph.resource}
				}
				if ph.kind == "secret" {
					if _, err := findBinding(bindings, resources, r.ID, ph.alias); err != nil {
						return &Error{Code: "binding-missing", Message: "env " + name + " references unknown secret " + ph.resource + ":" + ph.alias}
					}
				}
				continue
			}
			if ph.kind == "secret" {
				if _, err := findBinding(bindings, resources, "", ph.alias); err != nil {
					return &Error{Code: "binding-missing", Message: "env " + name + " references unknown secret " + ph.alias}
				}
			}
		}
	}
	return nil
}

type ProfileSelection struct {
	Checkout checkoutLocation `json:"checkout"`
	Profile  *SelectedProfile `json:"profile"`
}

// SelectProfile records this checkout's Profile; an empty name clears it.
func (a App) SelectProfile(ctx context.Context, selector, cwd, name string) (ProfileSelection, error) {
	var out ProfileSelection
	if name != "" && !profileName(name) {
		return out, Fail("invalid-profile", "Profile name must be a slug of up to 63 characters")
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := configLocation(ctx, db, selector, cwd)
	if err != nil {
		return out, err
	}
	checkout, err := requireCheckout(ctx, db, loc, cwd, selector != "")
	if err != nil {
		return out, err
	}
	loc.checkout, out.Checkout = &checkout, checkout
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		if name == "" {
			_, err := c.ExecContext(ctx, "DELETE FROM profile_selections WHERE device_id=? AND project_id=? AND checkout=?", loc.device.ID, loc.project.ID, checkout.Root)
			if err != nil {
				return err
			}
			// Report what now applies; an ambiguous result is left for exec
			// to report, since clearing itself succeeded.
			if p, err := resolveProfile(ctx, c, loc, ""); err == nil {
				out.Profile = p
			} else if Classify(err).Code != "ambiguous-profile" {
				return err
			}
			return nil
		}
		p, err := resolveProfile(ctx, c, loc, name)
		if err != nil {
			return err
		}
		if _, err = c.ExecContext(ctx, `INSERT INTO profile_selections VALUES(?,?,?,?,?)
			ON CONFLICT(device_id,project_id,checkout) DO UPDATE SET profile=excluded.profile,selected_at=excluded.selected_at`,
			loc.device.ID, loc.project.ID, checkout.Root, name, now()); err != nil {
			return err
		}
		p.Origin = "selection"
		out.Profile = p
		return nil
	})
	return out, err
}
