package app

import (
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// A provider a workspace restore deleted keeps its tombstone, and its ID
// derives from its name, so adding the name again is refused rather than
// writing a provider that stays hidden.
func TestAddProviderRefusesADeletedName(t *testing.T) {
	ctx := t.Context()
	a := App{DataDir: t.TempDir()}
	if _, err := a.Init(ctx); err != nil {
		t.Fatal(err)
	}
	team := NamedProvider{Provider: "infisical", Method: "universal-auth", ProjectID: "backend", Environment: "dev"}
	if _, err := a.AddProvider(ctx, "team", team); err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	var workspace string
	if err := db.QueryRow("SELECT id FROM workspace").Scan(&workspace); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO sync_tombstones VALUES(?,?)", providerID(workspace, "team"), []byte(`{"deleted":true}`)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if _, err := a.AddProvider(ctx, "team", team); Classify(err).Code != "provider-deleted" {
		t.Fatalf("adding a deleted provider name: %v", err)
	}
	if _, err := a.AddProvider(ctx, "team-2", team); err != nil {
		t.Fatalf("another name: %v", err)
	}
}
