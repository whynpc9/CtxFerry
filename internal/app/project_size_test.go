package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// Every link fits its own limit, but JSON escapes each "<" as <, so the
// encoded Project would exceed what a published record may hold.
func TestEditedProjectMustFitAPublishedRecord(t *testing.T) {
	ctx := t.Context()
	a := App{DataDir: filepath.Join(t.TempDir(), "data")}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	p := Project{ID: uuid.NewString(), Slug: "api", CreatedAt: now(), Subdir: "."}
	for range 64 {
		p.Links = append(p.Links, ProjectLink{TargetProjectID: uuid.NewString(), TargetSlug: "web", Purpose: strings.Repeat("<", 1024)})
	}
	if err := validateProject(p); err != nil {
		t.Fatalf("each field is valid: %v", err)
	}
	if err := saveEditedProject(ctx, c, p); err == nil || Classify(err).Code != "size-limit" {
		t.Fatalf("oversized Project: %v", err)
	}
	p.Links = p.Links[:8]
	if err := saveEditedProject(ctx, c, p); err != nil {
		t.Fatalf("Project that fits: %v", err)
	}
}
