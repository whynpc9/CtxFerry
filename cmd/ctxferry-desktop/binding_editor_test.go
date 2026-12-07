package main

import "testing"

// A Resource named "standalone" is a valid name; picking it must attach the
// binding to that Resource rather than make it standalone.
func TestBindingDraftKeepsAResourceNamedStandalone(t *testing.T) {
	draft := bindingDraft{alias: "password", from: "infisical://team/#DB_PASSWORD", resource: "standalone"}
	if in := draft.input(); in.Resource != "standalone" {
		t.Fatalf("Resource standalone became %q", in.Resource)
	}
	draft.resource = standaloneBinding
	if in := draft.input(); in.Resource != "" {
		t.Fatalf("standalone option became Resource %q", in.Resource)
	}
}
