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
		formatted := FormatSecretSource(profile, loc, providers)
		again, loc2, err := parseSecretSource(formatted, providers)
		if err != nil || again != profile || loc2 != loc {
			t.Fatalf("%s → %s → %+v %+v %v", raw, formatted, again, loc2, err)
		}
	}
}
