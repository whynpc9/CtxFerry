package app

import "testing"

func TestParseTemplate(t *testing.T) {
	for _, tc := range []struct {
		template string
		want     []templatePart
	}{
		{"plain", []templatePart{{literal: "plain"}}},
		{"{{res.db.attr.database}}", []templatePart{{ph: &placeholder{kind: "res", resource: "db", field: "attr", attr: "database"}}}},
		{"a{{secret.db:password}}b", []templatePart{
			{literal: "a"},
			{ph: &placeholder{kind: "secret", resource: "db", alias: "password", field: "secret"}},
			{literal: "b"},
		}},
		{"{{use.cache.port}}", []templatePart{{ph: &placeholder{kind: "use", use: "cache", field: "port"}}}},
	} {
		got, err := parseTemplate(tc.template)
		if err != nil || len(got) != len(tc.want) {
			t.Fatalf("%q: %+v, %v", tc.template, got, err)
		}
		for i := range got {
			if got[i].literal != tc.want[i].literal || (got[i].ph == nil) != (tc.want[i].ph == nil) ||
				got[i].ph != nil && *got[i].ph != *tc.want[i].ph {
				t.Fatalf("%q part %d: %+v, want %+v", tc.template, i, got[i], tc.want[i])
			}
		}
	}
	for _, bad := range []string{"{{", "}}", "a}}{{res.db.host}}", "{{res.db.password}}", "{{env.HOME}}", "{{secret.}}"} {
		if _, err := parseTemplate(bad); err == nil || Classify(err).Code != "invalid-template" {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestProfileEnvSecretScanIgnoresPlaceholders(t *testing.T) {
	ok := configuration{Env: map[string]string{
		"DATABASE_URL": "postgres://app:{{secret.db:password}}@{{res.db.endpoint}}/{{res.db.attr.database}}",
		"LOG_LEVEL":    "debug",
	}}
	if err := validateProfileShape(ok); err != nil {
		t.Fatal(err)
	}
	literal := configuration{Env: map[string]string{"DATABASE_URL": "postgres://app:hunter2-literal@{{res.db.endpoint}}/app"}}
	if err := validateProfileShape(literal); err == nil || Classify(err).Code != "secret-detected" {
		t.Fatalf("literal credential accepted: %v", err)
	}
	for _, env := range []map[string]string{
		{"CTXFERRY_DATA_DIR": "x"},
		{"lower-case": "x"},
		{"MULTI": "a\nb"},
	} {
		if err := validateProfileShape(configuration{Env: env}); err == nil {
			t.Fatalf("%v accepted", env)
		}
	}
}
