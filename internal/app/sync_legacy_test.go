package app

import (
	"maps"
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// A snapshot still holding records of retired kinds was last published by a
// client before ADR 0002. A new device cannot convert it, so it waits until a
// device that has the Workspace syncs and publishes it without them.
func TestJoinWaitsForAConvertedSnapshot(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	head := remote.heads["main"]
	files := maps.Clone(remote.commits[head].files)
	files["records/0a1b2c3d-0000-4000-8000-000000000001.json"] = []byte(`{"kind":"repository","id":"0a1b2c3d-0000-4000-8000-000000000001"}`)
	legacy, err := remote.Stage(t.Context(), files, head)
	if err != nil {
		t.Fatal(err)
	}
	remote.heads["main"] = legacy
	// The first device last synced this snapshot before it upgraded.
	confirmAt(t, first, legacy)

	second := App{DataDir: t.TempDir(), backend: remote}
	if _, err := second.Join(t.Context(), memoryRemoteURL, "main", nil, true); Classify(err).Code != "migration-required" {
		t.Fatalf("join from an unconverted snapshot: %v", err)
	}
	if r, err := first.Sync(t.Context()); err != nil || r.State != "synced" {
		t.Fatalf("sync: %+v %v", r, err)
	}
	for path, b := range remote.commits[remote.heads["main"]].files {
		if strings.HasPrefix(path, "records/") && retiredRecord(path, b) {
			t.Fatalf("sync kept %s", path)
		}
	}
	joinWorkspace(t, remote)
}

func confirmAt(t *testing.T, a App, head string) {
	t.Helper()
	db, err := store.Open(t.Context(), a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec("UPDATE sync_state SET confirmed_head=?", head); err != nil {
		t.Fatal(err)
	}
}

// A client before ADR 0002 published new topology after this device last
// synced. The upgrade never saw it, so sync stops instead of republishing the
// snapshot without it.
func TestSyncRefusesLegacyChangesItNeverMigrated(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	head := remote.heads["main"]
	files := maps.Clone(remote.commits[head].files)
	files["records/0a1b2c3d-0000-4000-8000-000000000001.json"] = []byte(`{"kind":"repository","id":"0a1b2c3d-0000-4000-8000-000000000001"}`)
	legacy, err := remote.Stage(t.Context(), files, head)
	if err != nil {
		t.Fatal(err)
	}
	confirmAt(t, first, legacy)
	files = maps.Clone(files)
	files["records/0a1b2c3d-0000-4000-8000-000000000002.json"] = []byte(`{"kind":"membership","id":"0a1b2c3d-0000-4000-8000-000000000002"}`)
	later, err := remote.Stage(t.Context(), files, legacy)
	if err != nil {
		t.Fatal(err)
	}
	remote.heads["main"] = later
	if _, err := first.Sync(t.Context()); err == nil || Classify(err).Code != "migration-required" {
		t.Fatalf("sync over an unmigrated membership: %v", err)
	}
	if remote.heads["main"] != later {
		t.Fatal("sync published over the unmigrated change")
	}
}

func TestLegacyChangesCovered(t *testing.T) {
	config := func(mappings string) []byte {
		return []byte(`{"kind":"configuration","payload":{"profile":"dev","secretMappings":` + mappings + `}}`)
	}
	repo := []byte(`{"kind":"repository","id":"r"}`)
	base := map[string][]byte{"records/r.json": repo, "records/c.json": config(`[]`), "records/d.json": []byte(`{"kind":"context","v":1}`)}
	for name, tc := range map[string]struct {
		change  func(map[string][]byte)
		covered bool
	}{
		"unchanged":          {func(map[string][]byte) {}, true},
		"document edited":    {func(f map[string][]byte) { f["records/d.json"] = []byte(`{"kind":"context","v":2}`) }, true},
		"retired removed":    {func(f map[string][]byte) { delete(f, "records/r.json") }, false},
		"retired added":      {func(f map[string][]byte) { f["records/m.json"] = []byte(`{"kind":"membership","id":"m"}`) }, false},
		"mappings changed":   {func(f map[string][]byte) { f["records/c.json"] = config(`[{"bindingId":"b"}]`) }, false},
		"new mapped Profile": {func(f map[string][]byte) { f["records/n.json"] = config(`[{"bindingId":"b"}]`) }, false},
		// ADR 0003 retired configuration records too.
		"other config change": {func(f map[string][]byte) {
			f["records/c.json"] = []byte(`{"kind":"configuration","payload":{"profile":"ops","secretMappings":[]}}`)
		}, false},
	} {
		head := maps.Clone(base)
		tc.change(head)
		if got := legacyChangesCovered(base, head); got != tc.covered {
			t.Errorf("%s: covered %v", name, got)
		}
	}
}

// Retired records this device already migrated stay covered when a later
// commit leaves them unchanged.
func TestSyncConvertsLegacyRecordsItMigrated(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	head := remote.heads["main"]
	files := maps.Clone(remote.commits[head].files)
	files["records/0a1b2c3d-0000-4000-8000-000000000001.json"] = []byte(`{"kind":"repository","id":"0a1b2c3d-0000-4000-8000-000000000001"}`)
	legacy, err := remote.Stage(t.Context(), files, head)
	if err != nil {
		t.Fatal(err)
	}
	confirmAt(t, first, legacy)
	later, err := remote.Stage(t.Context(), maps.Clone(files), legacy)
	if err != nil {
		t.Fatal(err)
	}
	remote.heads["main"] = later
	if r, err := first.Sync(t.Context()); err != nil || r.State != "synced" {
		t.Fatalf("sync over unchanged legacy records: %+v %v", r, err)
	}
	if retiredRecords(remote.commits[remote.heads["main"]].files) {
		t.Fatal("sync kept the retired records")
	}
}

// A client before ADR 0002 added a retired record on top of a converted
// snapshot this device confirmed.
func TestSyncRefusesLegacyRecordsAddedAfterConversion(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	head := remote.heads["main"]
	files := maps.Clone(remote.commits[head].files)
	files["records/0a1b2c3d-0000-4000-8000-000000000002.json"] = []byte(`{"kind":"membership","id":"0a1b2c3d-0000-4000-8000-000000000002"}`)
	later, err := remote.Stage(t.Context(), files, head)
	if err != nil {
		t.Fatal(err)
	}
	remote.heads["main"] = later
	if _, err := first.Sync(t.Context()); err == nil || Classify(err).Code != "migration-required" {
		t.Fatalf("sync over a membership added after conversion: %v", err)
	}
	if remote.heads["main"] != later {
		t.Fatal("sync published over the unmigrated change")
	}
}
