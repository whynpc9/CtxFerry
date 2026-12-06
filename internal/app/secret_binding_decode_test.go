package app

import "testing"

func TestDecodeSecretBindingKeepsCurrentAliases(t *testing.T) {
	locator := `"providerProfile":{"provider":"infisical","name":"team","method":"universal-auth"},"locator":{"path":"/","key":"DB_PASSWORD"}`
	var current SecretBindingSpec
	if err := decodeSecretBinding([]byte(`{"alias":"db_password","trustMode":"confirm-each-run",`+locator+`}`), &current); err != nil {
		t.Fatal(err)
	}
	if current.Alias != "db_password" || current.TrustMode != "confirm-each-run" {
		t.Fatalf("current binding changed on decode: %+v", current)
	}
	var legacy SecretBindingSpec
	if err := decodeSecretBinding([]byte(`{"alias":"DB_Password","type":"password",`+locator+`}`), &legacy); err != nil {
		t.Fatal(err)
	}
	if legacy.Alias != "db-password" || legacy.TrustMode != trustPersistent {
		t.Fatalf("legacy binding did not convert: %+v", legacy)
	}
}
