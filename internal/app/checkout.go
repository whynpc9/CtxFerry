package app

import (
	"context"
	"path/filepath"
	"slices"
)

// checkoutLocation is the local Checkout of a Project that a command runs in.
type checkoutLocation struct {
	// Root is the Project directory: the checkout root joined with the
	// Project's subdir.
	Root         string `json:"root"`
	CheckoutRoot string `json:"checkoutRoot"`
	CommonDir    string `json:"gitCommonDir,omitempty"`
	// Source is path-binding, git-common-dir or single-binding.
	Source string `json:"source"`
}

// repoScope keys execution trust: every worktree of one local clone shares it,
// a separate clone or a non-Git directory gets its own.
func (l checkoutLocation) repoScope() string {
	if l.CommonDir != "" {
		return "git-common-dir:" + l.CommonDir
	}
	return "path:" + l.Root
}

// resolveCheckout chooses the checkout from the caller's directory: a bound
// path containing it, else a worktree of a bound clone containing it. Only an
// explicitly selected Project falls back to its single bound checkout.
func resolveCheckout(ctx context.Context, q projectReader, project Project, cwd string, explicit bool) (checkoutLocation, error) {
	device, err := readDevice(ctx, q)
	if err != nil {
		return checkoutLocation{}, err
	}
	bindings, err := projectCheckouts(ctx, q, device.ID, project.ID)
	if err != nil {
		return checkoutLocation{}, err
	}
	dir := cwd
	if resolved, err := canonical(cwd); err == nil {
		dir = resolved
	}
	var best *Binding
	for i, b := range bindings {
		if contains(b.Path, dir) && (best == nil || len(b.Path) > len(best.Path)) {
			best = &bindings[i]
		}
	}
	g := discoverGit(ctx, dir)
	// A worktree nested inside a bound checkout (<repo>/.worktrees/feature)
	// is its own checkout of the same clone: the binding contains the
	// directory, but the worktree does not contain the binding.
	nested := best != nil && best.CommonDir != "" && g.CommonDir == best.CommonDir && g.CheckoutRoot != "" && !contains(g.CheckoutRoot, best.Path)
	if best != nil && !nested {
		loc := checkoutLocation{Root: best.Path, CheckoutRoot: best.Path, CommonDir: best.CommonDir, Source: "path-binding"}
		if best.CommonDir != "" && g.CommonDir == best.CommonDir && g.CheckoutRoot != "" {
			loc.CheckoutRoot = g.CheckoutRoot
		}
		return loc, nil
	}
	if g.CommonDir != "" && g.CheckoutRoot != "" &&
		slices.ContainsFunc(bindings, func(b Binding) bool { return b.CommonDir == g.CommonDir }) {
		rel, err := filepath.Localize(project.Subdir)
		if err != nil {
			return checkoutLocation{}, Fail("invalid-reference", "Project subdir is invalid on this platform")
		}
		root, err := canonical(filepath.Join(g.CheckoutRoot, rel))
		if err == nil && contains(g.CheckoutRoot, root) {
			return checkoutLocation{Root: root, CheckoutRoot: g.CheckoutRoot, CommonDir: g.CommonDir, Source: "git-common-dir"}, nil
		}
	}
	var usable []Binding
	for _, b := range bindings {
		if _, err := canonical(b.Path); err == nil {
			usable = append(usable, b)
		}
	}
	if explicit && len(usable) == 1 {
		b := usable[0]
		return checkoutLocation{Root: b.Path, CheckoutRoot: b.Path, CommonDir: b.CommonDir, Source: "single-binding"}, nil
	}
	if len(usable) == 0 {
		return checkoutLocation{}, Fail("checkout-not-found", "no local checkout of Project "+project.Slug+" is bound on this device; run ctxferry project bind in one")
	}
	paths := make([]string, 0, len(usable))
	for _, b := range usable {
		paths = append(paths, b.Path)
	}
	return checkoutLocation{}, &Error{Code: "ambiguous-checkout", Message: "run from inside one of the Project's checkouts", Details: map[string]any{"paths": paths}}
}
