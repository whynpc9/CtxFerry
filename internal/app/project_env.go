package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
)

// ADR 0003 binds exec's environment to the Project: Project.env holds env
// templates, and an optional variant overlays them for some branches or when
// selected with --variant.

const (
	envEntryLimit      = 128
	variantLimit       = 16
	branchPatternLimit = 16
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

func reservedEnv(name string) bool { return strings.HasPrefix(strings.ToUpper(name), "CTXFERRY_") }

// slugName reports a lowercase hyphenated slug of at most 63 characters.
func slugName(name string) bool { return len(name) <= 63 && validSlug.MatchString(name) }

func variantName(name string) bool { return slugName(name) }

type rowQuerier interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// validateEnv checks one env map: variable names outside the CTXFERRY_
// namespace, distinct without case (Windows matches names without case, and
// Projects reach every device), and single-line templates whose literal text
// holds no secret.
func validateEnv(env map[string]string) error {
	if len(env) > envEntryLimit {
		return Fail("invalid-env", "an env map has at most 128 entries")
	}
	folded := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		template := env[name]
		if !envName.MatchString(name) || reservedEnv(name) {
			return Fail("invalid-env", "env names must be environment variable names outside the CTXFERRY_ namespace")
		}
		if other, ok := folded[strings.ToUpper(name)]; ok {
			return &Error{Code: "invalid-env", Message: "env names " + other + " and " + name + " differ only in case",
				Details: map[string]any{"names": []string{other, name}}}
		}
		folded[strings.ToUpper(name)] = name
		if len(template) > 4096 || !plainText(template, 4096) || strings.ContainsRune(template, '\n') {
			return Fail("invalid-template", "an env template is a single line of at most 4096 bytes")
		}
		parts, err := parseTemplate(template)
		if err != nil {
			return err
		}
		// Scan only the literal text: a placeholder in a URL's password slot
		// is the intended way to compose a credentialed URL.
		var literal strings.Builder
		for _, p := range parts {
			literal.WriteString(p.literal)
		}
		if secretLike(literal.String()) {
			return Fail("secret-detected", "env "+name+" looks like it contains a secret; bind it with ctxferry secret bind and use {{secret.<alias>}}")
		}
	}
	return nil
}

func validateBranchPatterns(patterns []string) error {
	if len(patterns) > branchPatternLimit {
		return Fail("invalid-env", "a variant has at most 16 branch patterns")
	}
	for i, pattern := range patterns {
		if _, err := path.Match(pattern, ""); err != nil || pattern == "" || !plainText(pattern, 255) || slices.Contains(patterns[:i], pattern) {
			return Fail("invalid-env", "branch patterns must be distinct valid glob patterns")
		}
	}
	return nil
}

// validateProjectEnv checks a Project's env and variants.
func validateProjectEnv(p Project) error {
	if err := validateEnv(p.Env); err != nil {
		return err
	}
	if err := validateAutoExec(p.AutoExec); err != nil {
		return err
	}
	if len(p.Variants) > variantLimit {
		return Fail("invalid-env", "a Project has at most 16 variants")
	}
	for name, v := range p.Variants {
		if !variantName(name) {
			return Fail("invalid-variant", "variant names are lowercase slugs of at most 63 characters")
		}
		if err := validateBranchPatterns(v.BranchPatterns); err != nil {
			return err
		}
		if err := validateEnv(v.Env); err != nil {
			return err
		}
	}
	return nil
}

// SelectedVariant is the variant exec applies and why: explicit (--variant)
// or branch (its patterns match the current branch). Nil means base env only.
type SelectedVariant struct {
	Name   string `json:"name"`
	Origin string `json:"origin"`
}

// resolveVariant chooses the variant: an explicit name, else the one variant
// whose branch patterns match branch, else none. Several matches fail closed.
func resolveVariant(p Project, explicit, branch string) (*SelectedVariant, error) {
	names := slices.Sorted(maps.Keys(p.Variants))
	if explicit != "" {
		if !variantName(explicit) {
			return nil, Fail("invalid-variant", "variant names are lowercase slugs of at most 63 characters")
		}
		if _, ok := p.Variants[explicit]; !ok {
			return nil, &Error{Code: "variant-not-found", Message: "Project " + p.Slug + " has no variant " + explicit,
				Details: map[string]any{"variants": names}}
		}
		return &SelectedVariant{explicit, "explicit"}, nil
	}
	if branch == "" {
		return nil, nil
	}
	var matched []string
	for _, name := range names {
		if slices.ContainsFunc(p.Variants[name].BranchPatterns, func(pattern string) bool {
			ok, _ := path.Match(pattern, branch)
			return ok
		}) {
			matched = append(matched, name)
		}
	}
	switch len(matched) {
	case 0:
		return nil, nil
	case 1:
		return &SelectedVariant{matched[0], "branch"}, nil
	}
	return nil, &Error{Code: "ambiguous-variant", Message: "several variants match branch " + branch + "; pass --variant <name>",
		Details: map[string]any{"branch": branch, "variants": matched}}
}

// effectiveEnv is the base env with the variant's entries replacing those of
// the same name under envFold.
func effectiveEnv(p Project, v *SelectedVariant) map[string]string {
	out := maps.Clone(p.Env)
	if out == nil {
		out = map[string]string{}
	}
	if v == nil {
		return out
	}
	for name, template := range p.Variants[v.Name].Env {
		for existing := range out {
			if envFold(existing) == envFold(name) {
				delete(out, existing)
			}
		}
		out[name] = template
	}
	return out
}

// envReferences lists the Resources and secret refs ([resource:]alias) the
// templates name, sorted.
func envReferences(env map[string]string) (resources, secrets []string) {
	for _, template := range env {
		parts, _ := parseTemplate(template)
		for _, part := range parts {
			if part.ph == nil {
				continue
			}
			switch part.ph.kind {
			case "res":
				resources = append(resources, part.ph.resource)
			case "secret":
				ref := part.ph.alias
				if part.ph.resource != "" {
					ref = part.ph.resource + ":" + part.ph.alias
				}
				secrets = append(secrets, ref)
			}
		}
	}
	return sortedSet(resources), sortedSet(secrets)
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
	for _, name := range slices.Sorted(maps.Keys(env)) {
		parts, err := parseTemplate(env[name])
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

// VariantEntry is one variant as env list and context show present it.
type VariantEntry struct {
	Name           string            `json:"name"`
	BranchPatterns []string          `json:"branchPatterns"`
	Env            map[string]string `json:"env,omitempty"`
	Resources      []string          `json:"resources,omitempty"`
	Secrets        []string          `json:"secrets,omitempty"`
}

func variantEntries(p Project, withEnv bool) []VariantEntry {
	out := []VariantEntry{}
	for _, name := range slices.Sorted(maps.Keys(p.Variants)) {
		v := p.Variants[name]
		e := VariantEntry{Name: name, BranchPatterns: slices.Clone(v.BranchPatterns)}
		if e.BranchPatterns == nil {
			e.BranchPatterns = []string{}
		}
		e.Resources, e.Secrets = envReferences(v.Env)
		if withEnv {
			e.Env = maps.Clone(v.Env)
		}
		out = append(out, e)
	}
	return out
}

// EnvList is env list: the Project's env, its variants and the variant that
// applies in the current checkout.
type EnvList struct {
	Project  Project           `json:"project"`
	Branch   string            `json:"branch,omitempty"`
	Active   *SelectedVariant  `json:"active"`
	Env      map[string]string `json:"env"`
	Variants []VariantEntry    `json:"variants"`
	// Effective is the env exec renders here: base env plus the active variant.
	Effective map[string]string `json:"effective"`
}

func (a App) ListEnv(ctx context.Context, selector, cwd, variant string) (EnvList, error) {
	out := EnvList{Env: map[string]string{}, Variants: []VariantEntry{}, Effective: map[string]string{}}
	db, err := a.openStore(ctx)
	if err != nil {
		return out, err
	}
	defer db.Close()
	loc, err := locateProject(ctx, db, selector, cwd)
	if err != nil {
		return out, err
	}
	out.Project, out.Branch = loc.project, loc.branch
	out.Env, out.Variants = maps.Clone(loc.project.Env), variantEntries(loc.project, true)
	if out.Active, err = resolveVariant(loc.project, variant, loc.branch); err != nil {
		return out, err
	}
	out.Effective = effectiveEnv(loc.project, out.Active)
	return out, nil
}

// EnvChange edits Project.env, or one variant with Variant set.
type EnvChange struct {
	Variant string
	Set     map[string]string
	Unset   []string
	// BranchPatterns replaces the variant's patterns when non-nil.
	BranchPatterns *[]string
	// RemoveVariant deletes the variant.
	RemoveVariant bool
	// Expected, when set, is the edited scope as the caller read it: the base
	// env, or the variant (empty for one that does not exist yet). A scope
	// that changed since fails with revision-conflict instead of being
	// overwritten.
	Expected *Variant
}

func sameScope(a, b Variant) bool {
	return maps.Equal(a.Env, b.Env) && slices.Equal(a.BranchPatterns, b.BranchPatterns)
}

type EnvReceipt struct {
	Project Project `json:"project"`
	Variant string  `json:"variant,omitempty"`
	Changed bool    `json:"changed"`
}

// ChangeEnv edits the Project's env or one of its variants. A variant is
// created by its first entry or branch pattern and removed when it has
// neither left.
func (a App) ChangeEnv(ctx context.Context, selector, cwd string, change EnvChange) (EnvReceipt, error) {
	out := EnvReceipt{Variant: change.Variant}
	if change.Variant != "" && !variantName(change.Variant) {
		return out, Fail("invalid-variant", "variant names are lowercase slugs of at most 63 characters")
	}
	if change.Variant == "" && (change.BranchPatterns != nil || change.RemoveVariant) {
		return out, Fail("usage", "--branch and removing a variant need --variant <name>")
	}
	if err := validateEnv(change.Set); err != nil {
		return out, err
	}
	if change.BranchPatterns != nil {
		if err := validateBranchPatterns(sortedSet(*change.BranchPatterns)); err != nil {
			return out, err
		}
	}
	release, err := a.syncOwner(ctx)
	if err != nil {
		return out, err
	}
	defer release()
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		p, err := selectProject(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		if err := requireNoConflict(ctx, c, p.ID); err != nil {
			return false, err
		}
		before, _ := json.Marshal(p)
		env := p.Env
		v, exists := p.Variants[change.Variant]
		if change.Expected != nil {
			current := v
			if change.Variant == "" {
				current = Variant{Env: p.Env}
			}
			if !sameScope(current, *change.Expected) {
				return false, Fail("revision-conflict", "the env changed since it was read; read it again before changing it")
			}
		}
		if change.Variant != "" {
			if !exists && (change.RemoveVariant || len(change.Set) == 0 && change.BranchPatterns == nil) {
				return false, &Error{Code: "variant-not-found", Message: "Project " + p.Slug + " has no variant " + change.Variant,
					Details: map[string]any{"variants": slices.Sorted(maps.Keys(p.Variants))}}
			}
			if v.Env == nil {
				v.Env = map[string]string{}
			}
			env = v.Env
		}
		for _, name := range change.Unset {
			delete(env, name)
		}
		for name, template := range change.Set {
			// Replace an entry that names the same variable on Windows.
			for existing := range env {
				if strings.EqualFold(existing, name) {
					delete(env, existing)
				}
			}
			env[name] = template
		}
		if change.Variant != "" {
			if change.BranchPatterns != nil {
				v.BranchPatterns = sortedSet(*change.BranchPatterns)
				if len(v.BranchPatterns) == 0 {
					v.BranchPatterns = nil
				}
			}
			if p.Variants == nil {
				p.Variants = map[string]Variant{}
			}
			p.Variants[change.Variant] = v
			if change.RemoveVariant || len(v.Env) == 0 && len(v.BranchPatterns) == 0 {
				delete(p.Variants, change.Variant)
			}
		}
		p.normalize()
		if err := validateProject(p); err != nil {
			return false, err
		}
		if err := checkTemplateReferences(ctx, c, p.ID, change.Set); err != nil {
			return false, err
		}
		out.Project = p
		after, _ := json.Marshal(p)
		if string(before) == string(after) {
			return false, nil
		}
		out.Changed = true
		return true, saveEditedProject(ctx, c, p)
	})
	return out, err
}
