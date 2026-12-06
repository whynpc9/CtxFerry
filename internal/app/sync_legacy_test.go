package app

import (
	"maps"
	"strings"
	"testing"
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
