package app

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMergeEnvFoldsNamesWhereThePlatformDoes(t *testing.T) {
	value := func(key, scope, v string) EffectiveValue {
		raw, _ := json.Marshal(v)
		return EffectiveValue{Key: key, Value: raw, Origin: ConfigOrigin{Scope: scope}}
	}
	values := map[string]EffectiveValue{
		"env.db_password": value("env.db_password", "project", "literal"),
		"env.Region":      value("env.Region", "global", "eu"),
		"env.REGION":      value("env.REGION", "local", "us"),
	}
	profile := map[string]string{"DB_PASSWORD": "{{secret.db}}"}
	defer func(old bool) { foldEnvCase = old }(foldEnvCase)

	foldEnvCase = true
	got, literal, err := mergeEnv(values, profile)
	if err != nil {
		t.Fatal(err)
	}
	// The Profile replaces the configuration value it names, and the local
	// scope replaces the global one.
	if want := map[string]string{"DB_PASSWORD": "{{secret.db}}", "REGION": "us"}; !reflect.DeepEqual(got, want) || literal["DB_PASSWORD"] || !literal["REGION"] {
		t.Fatalf("folded: %v %v", got, literal)
	}
	values["env.region"] = value("env.region", "local", "ap")
	if _, _, err := mergeEnv(values, nil); Classify(err).Code != "ambiguous-config" {
		t.Fatalf("one scope, two cases: %v", err)
	}
	if _, _, err := mergeEnv(nil, map[string]string{"A": "1", "a": "2"}); Classify(err).Code != "invalid-config" {
		t.Fatalf("Profile names differing in case: %v", err)
	}

	foldEnvCase = false
	delete(values, "env.region")
	got, _, err = mergeEnv(values, profile)
	if err != nil || len(got) != 4 {
		t.Fatalf("case-sensitive platform keeps every name: %v %v", got, err)
	}
}
