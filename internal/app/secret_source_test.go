package app

import (
	"testing"

	"github.com/whynpc9/CtxFerry/internal/provider/bitwarden"
	"github.com/whynpc9/CtxFerry/internal/provider/infisical"
)

// A formatted source parses back to the same provider entry, with and
// without a provider's default project and environment.
func TestFormatSecretSourceRoundTrips(t *testing.T) {
	providers := map[string]NamedProvider{
		"team":  {Provider: infisical.Name, Method: "personal"},
		"app":   {Provider: infisical.Name, Method: "personal", ProjectID: "p1", Environment: "prod"},
		"vault": {Provider: bitwarden.Name, Method: "personal"},
	}
	for _, raw := range []string{
		"infisical://team/p1/staging/r2#ACCESS_KEY",
		"infisical://team/p1/staging#ACCESS_KEY",
		"infisical://app/r2/keys#SECRET",
		"infisical://app#SECRET",
		"bitwarden://vault/0b5b1b56-6b4f-4f67-9b53-0c3c1c1d1e1f",
	} {
		profile, loc, err := parseSecretSource(raw, providers)
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		formatted, ok := FormatSecretSource(profile, loc, providers)
		again, loc2, err := parseSecretSource(formatted, providers)
		if !ok || err != nil || again != profile || loc2 != loc {
			t.Fatalf("%s → %s (ok %v) → %+v %+v %v", raw, formatted, ok, again, loc2, err)
		}
	}
}

// A locator that no URI reads back to is reported, never spelled as one
// that would resolve elsewhere: after the provider's defaults change, or
// when the provider is not known here.
func TestFormatSecretSourceRefusesWhatCannotRoundTrip(t *testing.T) {
	stored := map[string]NamedProvider{"app": {Provider: infisical.Name, Method: "personal", ProjectID: "p1", Environment: "prod"}}
	profile, loc, err := parseSecretSource("infisical://app/r2#SECRET", stored)
	if err != nil {
		t.Fatal(err)
	}
	for name, providers := range map[string]map[string]NamedProvider{
		"defaults changed": {"app": {Provider: infisical.Name, Method: "personal", ProjectID: "p2", Environment: "prod"}},
		"unknown provider": {},
		"other type":       {"app": {Provider: bitwarden.Name, Method: "personal"}},
	} {
		if uri, ok := FormatSecretSource(profile, loc, providers); ok {
			t.Errorf("%s: %s reported as exact", name, uri)
		}
	}
}

// Characters that mean something in a URI are escaped, so the source still
// names the same path and key.
func TestFormatSecretSourceEscapes(t *testing.T) {
	providers := map[string]NamedProvider{"app": {Provider: infisical.Name, Method: "personal", ProjectID: "p1", Environment: "prod"}}
	profile, loc, err := parseSecretSource("infisical://app/r2%23backup/a%20b#KEY%23ONE", providers)
	if err != nil {
		t.Fatal(err)
	}
	if loc.Path != "/r2#backup/a b" || loc.Key != "KEY#ONE" {
		t.Fatalf("parsed %+v", loc)
	}
	uri, ok := FormatSecretSource(profile, loc, providers)
	if !ok {
		t.Fatalf("%s not reported as exact", uri)
	}
	if _, back, err := parseSecretSource(uri, providers); err != nil || back != loc {
		t.Fatalf("%s → %+v %v", uri, back, err)
	}
}
