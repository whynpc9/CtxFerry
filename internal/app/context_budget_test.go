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

// Valid Profile definitions alone can exceed the budget: compaction keeps
// their names, then omits Profiles from the end and counts them.
func TestFitContextPageBoundsProfiles(t *testing.T) {
	size := func(r ContextResult) (int, error) {
		b, err := json.Marshal(r)
		return len(b), err
	}
	r := ContextResult{Project: Project{ID: uuid.NewString(), Slug: "api", Subdir: "."}, Documents: []ContextEntry{}}
	for i := range 3 {
		p := ProfileEntry{Name: "p" + string(rune('a'+i))}
		for j := range 16 {
			p.BranchPatterns = append(p.BranchPatterns, strings.Repeat(string(rune('a'+j)), 195))
		}
		r.Profiles = append(r.Profiles, p)
	}
	fit, err := FitContextPage(r, ContextShowBudget, size)
	if err != nil || len(fit.Profiles) != 3 || fit.Profiles[0].BranchPatterns != nil || fit.ProfilesOmitted != 0 {
		t.Fatalf("three Profiles: kept %d, first has %d patterns, omitted %d, %v", len(fit.Profiles), len(fit.Profiles[0].BranchPatterns), fit.ProfilesOmitted, err)
	}
	if len(r.Profiles[0].BranchPatterns) != 16 {
		t.Fatal("compaction changed the caller's Profiles")
	}
	r.Profiles = nil
	for range 400 {
		r.Profiles = append(r.Profiles, ProfileEntry{Name: strings.Repeat("p", 40) + uuid.NewString()[:8]})
	}
	fit, err = FitContextPage(r, ContextShowBudget, size)
	if n, _ := size(fit); err != nil || n > ContextShowBudget || fit.ProfilesOmitted == 0 || len(fit.Profiles)+fit.ProfilesOmitted != 400 {
		t.Fatalf("400 Profiles: kept %d, omitted %d, %v", len(fit.Profiles), fit.ProfilesOmitted, err)
	}
}
