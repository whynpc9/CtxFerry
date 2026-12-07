package app

import (
	"encoding/json"
	"fmt"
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

// Valid variant definitions alone can exceed the budget: compaction keeps
// their names, then omits variants from the end and counts them.
func TestFitContextPageBoundsVariants(t *testing.T) {
	size := func(r ContextResult) (int, error) {
		b, err := json.Marshal(r)
		return len(b), err
	}
	r := ContextResult{Project: Project{ID: uuid.NewString(), Slug: "api", Subdir: "."}, Documents: []ContextEntry{}, Execution: &ExecutionIndex{Env: []string{}}}
	for i := range 3 {
		v := VariantEntry{Name: "v" + string(rune('a'+i))}
		for j := range 16 {
			v.BranchPatterns = append(v.BranchPatterns, strings.Repeat(string(rune('a'+j)), 195))
		}
		r.Execution.Variants = append(r.Execution.Variants, v)
	}
	fit, err := FitContextPage(r, ContextShowBudget, size)
	if err != nil || len(fit.Execution.Variants) != 3 || len(fit.Execution.Variants[0].BranchPatterns) != 0 || fit.Execution.VariantsOmitted != 0 {
		t.Fatalf("three variants: kept %d, first has %d patterns, omitted %d, %v", len(fit.Execution.Variants), len(fit.Execution.Variants[0].BranchPatterns), fit.Execution.VariantsOmitted, err)
	}
	if len(r.Execution.Variants[0].BranchPatterns) != 16 {
		t.Fatal("compaction changed the caller's variants")
	}
	r.Execution = &ExecutionIndex{Env: []string{}}
	for range 400 {
		r.Execution.Variants = append(r.Execution.Variants, VariantEntry{Name: strings.Repeat("v", 40) + uuid.NewString()[:8]})
	}
	fit, err = FitContextPage(r, ContextShowBudget, size)
	if n, _ := size(fit); err != nil || n > ContextShowBudget || fit.Execution.VariantsOmitted == 0 || len(fit.Execution.Variants)+fit.Execution.VariantsOmitted != 400 {
		t.Fatalf("400 variants: kept %d, omitted %d, %v", len(fit.Execution.Variants), fit.Execution.VariantsOmitted, err)
	}
}

// Valid base env names alone can exceed the budget: they are omitted from
// the end and counted, rather than making the page fail.
func TestFitContextPageBoundsEnvNames(t *testing.T) {
	size := func(r ContextResult) (int, error) {
		b, err := json.Marshal(r)
		return len(b), err
	}
	r := ContextResult{Project: Project{ID: uuid.NewString(), Slug: "api", Subdir: "."}, Documents: []ContextEntry{}, Execution: &ExecutionIndex{Env: []string{}}}
	for i := range 128 {
		r.Execution.Env = append(r.Execution.Env, fmt.Sprintf("%s_%03d", strings.Repeat("N", 96), i))
	}
	fit, err := FitContextPage(r, ContextShowBudget, size)
	if n, _ := size(fit); err != nil || n > ContextShowBudget || fit.Execution.EnvOmitted == 0 || len(fit.Execution.Env)+fit.Execution.EnvOmitted != 128 {
		t.Fatalf("128 long env names: kept %d, omitted %d, %v", len(fit.Execution.Env), fit.Execution.EnvOmitted, err)
	}
	if len(r.Execution.Env) != 128 {
		t.Fatal("fitting changed the caller's env names")
	}
}
