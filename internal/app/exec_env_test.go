package app

import (
	"reflect"
	"testing"
)

// A variant's entry replaces the base entry it names, without case where the
// platform's environment folds case.
func TestEffectiveEnvFoldsNamesWhereThePlatformDoes(t *testing.T) {
	p := Project{
		Env:      map[string]string{"Region": "eu", "FEED": "https://feed"},
		Variants: map[string]Variant{"us": {Env: map[string]string{"REGION": "us", "DB_PASSWORD": "{{secret.db}}"}}},
	}
	defer func(old bool) { foldEnvCase = old }(foldEnvCase)

	foldEnvCase = true
	got := effectiveEnv(p, &SelectedVariant{Name: "us"})
	if want := map[string]string{"REGION": "us", "FEED": "https://feed", "DB_PASSWORD": "{{secret.db}}"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("folded: %v", got)
	}
	foldEnvCase = false
	if got = effectiveEnv(p, &SelectedVariant{Name: "us"}); len(got) != 4 {
		t.Fatalf("case-sensitive platform keeps every name: %v", got)
	}
	if got = effectiveEnv(p, nil); !reflect.DeepEqual(got, p.Env) {
		t.Fatalf("base env: %v", got)
	}
	// One env cannot name a variable twice, whatever the platform.
	if err := validateEnv(map[string]string{"A": "1", "a": "2"}); err == nil {
		t.Fatal("names differing only in case were accepted")
	}
}

func TestResolveVariant(t *testing.T) {
	p := Project{Variants: map[string]Variant{
		"dameng": {BranchPatterns: []string{"dameng", "dameng/*"}, Env: map[string]string{"A": "1"}},
		"both":   {BranchPatterns: []string{"shared/*"}, Env: map[string]string{"A": "2"}},
		"other":  {BranchPatterns: []string{"shared/x"}, Env: map[string]string{"A": "3"}},
	}}
	cases := []struct {
		explicit, branch, want, origin, code string
	}{
		{"", "main", "", "", ""},
		{"", "", "", "", ""},
		{"", "dameng/fix", "dameng", "branch", ""},
		{"dameng", "main", "dameng", "explicit", ""},
		{"", "shared/x", "", "", "ambiguous-variant"},
		{"other", "shared/x", "other", "explicit", ""},
		{"missing", "main", "", "", "variant-not-found"},
	}
	for _, c := range cases {
		v, err := resolveVariant(p, c.explicit, c.branch)
		if c.code != "" {
			if Classify(err).Code != c.code {
				t.Errorf("%q on %q: %v, want %s", c.explicit, c.branch, err, c.code)
			}
			continue
		}
		if err != nil || (v == nil) != (c.want == "") || v != nil && (v.Name != c.want || v.Origin != c.origin) {
			t.Errorf("%q on %q: %+v %v", c.explicit, c.branch, v, err)
		}
	}
}
