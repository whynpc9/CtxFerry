package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The Project repeats its links next to their Topology status; eight valid
// 1024-byte purposes in both places must still fit once compacted.
func TestFitContextPageCompactsProjectLinks(t *testing.T) {
	r := ContextResult{Project: Project{ID: uuid.NewString(), Slug: "api", Subdir: "."}, Topology: &Topology{}, Documents: []ContextEntry{}}
	for range 8 {
		link := ProjectLink{TargetProjectID: uuid.NewString(), TargetSlug: "web", Purpose: strings.Repeat("p", 1024)}
		r.Project.Links = append(r.Project.Links, link)
		r.Topology.Links = append(r.Topology.Links, LinkStatus{ProjectLink: link, Status: "not-checked-out"})
	}
	size := func(r ContextResult) (int, error) {
		b, err := json.Marshal(r)
		return len(b), err
	}
	fit, err := FitContextPage(r, ContextShowBudget, size)
	if err != nil {
		t.Fatalf("links alone exceed the show budget: %v", err)
	}
	if len(fit.Project.Links) != 8 || len(fit.Project.Links[0].Purpose) > 64+len("…") {
		t.Fatalf("Project links: %+v", fit.Project.Links)
	}
	if len(r.Project.Links[0].Purpose) != 1024 {
		t.Fatal("compaction changed the caller's Project")
	}
}
