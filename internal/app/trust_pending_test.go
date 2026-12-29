package app

import (
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

func TestLegacyPendingLeaseRequiresFreshRequest(t *testing.T) {
	ctx := t.Context()
	a := App{DataDir: t.TempDir()}
	initRes, err := a.Init(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	proj, err := a.BindProjectWith(ctx, dir, "app", "", "App")
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx,
		`INSERT INTO trust_leases(token,device_id,project_id,variant,repo_scope,request,requested_at,granted_at,expires_at,remaining,command_digest,scope_token)
		 VALUES('legacy000000000000000001',?,?,?,'repo','{"command":["echo","hi"],"bindings":[]}',?,'','',0,'','')`,
		initRes.Device.ID, proj.Project.ID, "", trustStamp(time.Now())); err != nil {
		t.Fatal(err)
	}
	pending, err := a.PendingTrust(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending.Leases) != 0 {
		t.Fatalf("legacy ungranted lease should not appear in pending list: %+v", pending.Leases)
	}
	if _, err := a.GrantLease(ctx, "legacy000000000000000001", 0); err == nil || Classify(err).Code != "lease-not-found" {
		t.Fatalf("got %v, want lease-not-found", err)
	}
}
