package app

import (
	"context"
	"database/sql"
)

// projectLocation is where a command runs: the Project, this device, and the
// checkout and Git branch the caller is in, when any.
type projectLocation struct {
	project   Project
	device    Device
	workspace string
	checkout  *checkoutLocation
	branch    string
}

func locateProject(ctx context.Context, db *sql.DB, selector, cwd string) (projectLocation, error) {
	r, err := resolveProject(ctx, db, selector, cwd)
	if err != nil {
		return projectLocation{}, err
	}
	return locateAt(ctx, db, r, selector != "")
}

// locateAt completes a location for a resolved Project. A missing checkout
// is not an error here; commands that need one require it.
func locateAt(ctx context.Context, db projectReader, r Resolution, explicit bool) (projectLocation, error) {
	loc := projectLocation{project: *r.Project, device: r.Device}
	if err := db.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&loc.workspace); err != nil {
		return loc, err
	}
	if err := requireSubscription(ctx, db, loc.project.ID); err != nil {
		return loc, err
	}
	checkout, err := resolveCheckout(ctx, db, loc.project, r.Directory, explicit)
	if err == nil {
		loc.checkout = &checkout
		loc.branch = gitBranch(ctx, checkout.Root)
	} else if code := Classify(err).Code; code != "checkout-not-found" && code != "ambiguous-checkout" {
		return loc, err
	}
	return loc, nil
}

func requireCheckout(ctx context.Context, db projectReader, loc projectLocation, cwd string, explicit bool) (checkoutLocation, error) {
	if loc.checkout != nil {
		return *loc.checkout, nil
	}
	return resolveCheckout(ctx, db, loc.project, cwd, explicit)
}
