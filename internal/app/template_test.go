package app

import (
	"encoding/json"
	"testing"
)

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

func TestGuardedConfigurationChange(t *testing.T) {
	v := configuration{Values: map[string]json.RawMessage{"workflow.test": json.RawMessage(`"make test"`)}}
	for name, tc := range map[string]struct {
		change ConfigurationChange
		ok     bool
	}{
		"unguarded":       {ConfigurationChange{Key: "workflow.test"}, true},
		"same value":      {ConfigurationChange{Key: "workflow.test", Guarded: true, Expected: json.RawMessage(`"make test"`)}, true},
		"changed value":   {ConfigurationChange{Key: "workflow.test", Guarded: true, Expected: json.RawMessage(`"go test"`)}, false},
		"expected unset":  {ConfigurationChange{Key: "workflow.test", Guarded: true}, false},
		"unset as review": {ConfigurationChange{Key: "workflow.lint", Guarded: true}, true},
	} {
		err := tc.change.check(v)
		if (err == nil) != tc.ok || err != nil && Classify(err).Code != "revision-conflict" {
			t.Errorf("%s: %v", name, err)
		}
	}
}
