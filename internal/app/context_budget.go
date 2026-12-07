package app

import (
	"unicode/utf8"
)

// ContextShowBudget is the agent-facing byte budget of one context show page.
const ContextShowBudget = 8192

// FitContextPage trims a context show page until size reports that it fits
// within budget. size measures the caller's complete representation of the
// page, never a fragment, because escaping can expand metadata severalfold.
//
// Index entries are dropped from the end and NextCursor points at the last
// entry kept, so the next page resumes after it. When the page still does not
// fit, long strings are compacted, variants keep only their names and peer
// devices are dropped; then variants are dropped from the end and counted in
// VariantsOmitted, then base env names likewise in EnvOmitted. The rest of
// the header (project, environment and topology) is never dropped, and a page
// that still does not fit fails with size-limit.
func FitContextPage(r ContextResult, budget int, size func(ContextResult) (int, error)) (ContextResult, error) {
	compact := false
	for {
		n, err := size(r)
		if err != nil {
			return r, err
		}
		if n <= budget {
			return r, nil
		}
		if len(r.Documents)+len(r.Resources) <= 1 {
			switch {
			case !compact:
				compact = true
				compactContextPage(&r)
			case r.Execution != nil && len(r.Execution.Variants) > 0:
				e := *r.Execution
				e.Variants = e.Variants[:len(e.Variants)-1]
				e.VariantsOmitted++
				r.Execution = &e
			case r.Execution != nil && len(r.Execution.Env) > 0:
				e := *r.Execution
				e.Env = e.Env[:len(e.Env)-1]
				e.EnvOmitted++
				r.Execution = &e
			default:
				return r, Fail("size-limit", "required context metadata exceeds the 8192-byte show budget")
			}
			continue
		}
		if len(r.Resources) > 0 {
			r.Resources = r.Resources[:len(r.Resources)-1]
			r.resourceKey = r.resourceKey[:len(r.Resources)]
		} else {
			r.Documents = r.Documents[:len(r.Documents)-1]
		}
		r.Truncated = true
		r.NextCursor = r.lastKey()
	}
}

// compactContextPage copies the values it shortens, leaving the caller's intact.
func compactContextPage(r *ContextResult) {
	compactPtr := func(s *string) *string {
		if s == nil {
			return nil
		}
		c := CompactText(*s)
		return &c
	}
	r.Project.Summary = CompactText(r.Project.Summary)
	// The Project repeats its links next to their Topology status.
	r.Project.Links = append([]ProjectLink(nil), r.Project.Links...)
	for i := range r.Project.Links {
		r.Project.Links[i].Purpose = CompactText(r.Project.Links[i].Purpose)
	}
	r.Documents = append([]ContextEntry(nil), r.Documents...)
	for i := range r.Documents {
		r.Documents[i].Title = CompactText(r.Documents[i].Title)
		r.Documents[i].Summary = compactPtr(r.Documents[i].Summary)
	}
	r.Resources = append([]ResourceEntry(nil), r.Resources...)
	for i := range r.Resources {
		r.Resources[i].Purpose = CompactText(r.Resources[i].Purpose)
	}
	for i := range r.Resources {
		r.Resources[i].Endpoint = CompactText(r.Resources[i].Endpoint)
	}
	// The active variant is in Environment; the rest keep their names, and
	// env list shows their branches and templates.
	if r.Execution != nil {
		e := *r.Execution
		e.Variants = make([]VariantEntry, len(r.Execution.Variants))
		for i, v := range r.Execution.Variants {
			e.Variants[i] = VariantEntry{Name: v.Name, BranchPatterns: []string{}}
		}
		if r.Execution.Variants == nil {
			e.Variants = nil
		}
		r.Execution = &e
	}
	// device list shows them.
	r.Devices = nil
	if r.Topology != nil {
		t := *r.Topology
		t.Links = append([]LinkStatus(nil), t.Links...)
		for i := range t.Links {
			t.Links[i].Purpose = CompactText(t.Links[i].Purpose)
		}
		r.Topology = &t
	}
}

// CompactText shortens s to at most 64 bytes of valid UTF-8 plus an ellipsis.
func CompactText(s string) string {
	if len(s) <= 64 {
		return s
	}
	s = s[:64]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
