package app

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

// Two devices that migrate one published record get the same revision, but
// may fold different legacy data into it.
func TestSameRevisionWithDifferentContentConflicts(t *testing.T) {
	const id, project = "0a1b2c3d-0000-4000-8000-000000000001", "0a1b2c3d-0000-4000-8000-000000000002"
	record := func(device string, endpoints ...string) []byte {
		env := publishedEnvelope{SchemaVersion: 1, ID: id, Kind: "resource", WorkspaceID: "0a1b2c3d-0000-4000-8000-000000000003",
			Scope: Scope{"project", project}, Revision: "0a1b2c3d-0000-4000-8000-0000000000a1", PreviousRevision: "0a1b2c3d-0000-4000-8000-0000000000a0",
			OperationID: "0a1b2c3d-0000-4000-8000-0000000000a2", Policy: Policy{"shared", "full"},
			Payload: ResourceSpec{Identity: "db", Endpoints: endpoints, Tags: []string{}, Attributes: map[string]string{}}}
		env.Provenance.DeviceID, env.Provenance.UpdatedAt = device, "2026-01-01T00:00:00Z"
		b, err := json.Marshal(env)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	base := record("0a1b2c3d-0000-4000-8000-0000000000d0", "tcp://old.internal:5432")
	path := recordPath(id)

	// The same content stamped by another device is already published.
	remote := map[string][]byte{path: record("0a1b2c3d-0000-4000-8000-0000000000d1", "tcp://db.internal:5432")}
	ops := []operation{{id: id, base: base, proposed: record("0a1b2c3d-0000-4000-8000-0000000000d2", "tcp://db.internal:5432"), op: "op"}}
	merged, _, conflicts, _, err := planOperations(remote, nil, ops)
	if err != nil || conflicts[id] || !bytes.Equal(merged[path], remote[path]) {
		t.Fatalf("same content: conflicts %v, err %v, kept remote %v", conflicts, err, bytes.Equal(merged[path], remote[path]))
	}

	// Different content under the same revision must not overwrite either.
	ops[0].proposed = record("0a1b2c3d-0000-4000-8000-0000000000d2", "tcp://other.internal:5432")
	merged, _, conflicts, _, err = planOperations(remote, nil, ops)
	if err != nil || !conflicts[id] || !bytes.Equal(merged[path], remote[path]) {
		t.Fatalf("different content: conflicts %v, err %v", conflicts, err)
	}
}

// Two devices that create one document name concurrently publish only the
// first; the second creation is held instead of publishing a duplicate.
func TestConcurrentDocumentCreationsDoNotPublishDuplicates(t *testing.T) {
	remote := newMemoryRemote()
	first := publishWorkspace(t, remote)
	second := joinWorkspace(t, remote)
	putShared(t, first, "runbook", "", "from first")
	putShared(t, second, "runbook", "", "from second")
	if r, err := first.Sync(t.Context()); err != nil || r.State != "synced" {
		t.Fatalf("first sync: %+v %v", r, err)
	}
	r, err := second.Sync(t.Context())
	if err != nil || r.State != "pending" || r.Pending != 1 {
		t.Fatalf("second sync must hold its creation: %+v %v", r, err)
	}
	named := 0
	for path, b := range remote.commits[remote.heads["main"]].files {
		if rec, err := decodeRecord(b); err == nil && strings.HasPrefix(path, "records/") && rec.Kind == "context" && rec.Value.Name == "runbook" {
			named++
		}
	}
	if named != 1 {
		t.Fatalf("published %d documents named runbook", named)
	}
}
