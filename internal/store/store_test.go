package store

import (
	"context"
	"database/sql"
	"errors"
	"testing"
)

func TestConnectionAndAtomicity(t *testing.T) {
	ctx := context.Background()
	db, e := Open(ctx, t.TempDir(), true)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	for key, want := range map[string]string{"journal_mode": "wal", "busy_timeout": "5000", "foreign_keys": "1", "synchronous": "2"} {
		var got string
		if e = db.QueryRowContext(ctx, "PRAGMA "+key).Scan(&got); e != nil || got != want {
			t.Fatalf("%s: %s %v", key, got, e)
		}
	}
	sentinel := errors.New("insertion failed")
	e = Write(ctx, db, func(c *sql.Conn) error {
		if _, e := c.ExecContext(ctx, "INSERT INTO projects(id,slug,created_at) VALUES('id','slug','time')"); e != nil {
			return e
		}
		return sentinel
	})
	if !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	var count int
	if e = db.QueryRowContext(ctx, "SELECT count(*) FROM projects").Scan(&count); e != nil || count != 0 {
		t.Fatal("transaction did not roll back", count, e)
	}
}

// legacyCatalog writes a catalog at an earlier schema version, exactly as that
// version created it, and returns its data root.
func legacyCatalog(t *testing.T, version int, data string) string {
	t.Helper()
	root := t.TempDir()
	if e := CreateLegacy(context.Background(), root, version, data); e != nil {
		t.Fatal(e)
	}
	return root
}

func TestV1MigrationPreservesBindings(t *testing.T) {
	ctx := context.Background()
	root := legacyCatalog(t, 1, `INSERT INTO projects VALUES('project','old','time');
 INSERT INTO checkout_bindings VALUES('binding','project','device','/old/path','time');`)
	db, e := Open(ctx, root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var id, path, subdir string
	if e = db.QueryRow("SELECT id,path FROM checkout_bindings WHERE project_id='project'").Scan(&id, &path); e != nil || id != "binding" || path != "/old/path" {
		t.Fatal(id, path, e)
	}
	if e = db.QueryRow("SELECT subdir FROM projects WHERE id='project'").Scan(&subdir); e != nil || subdir != "." {
		t.Fatal(subdir, e)
	}
	var v int
	if e = db.QueryRow("PRAGMA user_version").Scan(&v); e != nil || v != schemaVersion {
		t.Fatal(v, e)
	}
}

func TestV5MigrationPreservesPendingOperations(t *testing.T) {
	ctx := context.Background()
	root := legacyCatalog(t, 5, `INSERT INTO sync_state(singleton,epoch,pending) VALUES(1,'epoch','pinned candidate');
 INSERT INTO sync_outbox VALUES('record',x'62617365',x'6c6f63616c','operation','epoch');`)
	db, e := Open(ctx, root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var base, local []byte
	var pending string
	if e = db.QueryRow("SELECT base,proposed FROM sync_outbox WHERE id='record'").Scan(&base, &local); e != nil || string(base) != "base" || string(local) != "local" {
		t.Fatal(e, string(base), string(local))
	}
	if e = db.QueryRow("SELECT pending FROM sync_state").Scan(&pending); e != nil || pending != "pinned candidate" {
		t.Fatal(e, pending)
	}
}

// A v14 store loses its v1 approvals: trust v2 is keyed by repository scope.
func TestV14MigrationStartsWithoutApprovals(t *testing.T) {
	ctx := context.Background()
	root := legacyCatalog(t, 14, `INSERT INTO sync_state(singleton,epoch,pending) VALUES(1,'epoch','');
 INSERT INTO sync_outbox VALUES('record',x'62617365',x'6c6f63616c','operation','epoch');
 INSERT INTO execution_trust VALUES('device','task','profile','/root','/root','digest','{}','time');`)
	db, e := Open(ctx, root, false)
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var v, approvals int
	var local []byte
	if e = db.QueryRow("PRAGMA user_version").Scan(&v); e != nil || v != schemaVersion {
		t.Fatal(v, e)
	}
	if e = db.QueryRow("SELECT count(*) FROM execution_trust").Scan(&approvals); e != nil || approvals != 0 {
		t.Fatal(approvals, e)
	}
	if e = db.QueryRow("SELECT count(*) FROM trust_leases").Scan(&approvals); e != nil || approvals != 0 {
		t.Fatal(approvals, e)
	}
	if e = db.QueryRow("SELECT proposed FROM sync_outbox WHERE id='record'").Scan(&local); e != nil || string(local) != "local" {
		t.Fatal(e, string(local))
	}
}

// A catalog an earlier build left at v16 gains auto-exec rules, empty.
func TestV17AddsAutoExecRules(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	if e := CreateLegacy(ctx, root, 16, ""); e != nil {
		t.Fatal(e)
	}
	db, _, e := openCatalog(ctx, Path(root), "rw")
	if e != nil {
		t.Fatal(e)
	}
	for _, stmt := range []string{"INSERT INTO projects(id,slug,created_at) VALUES('id','slug','time')",
		"ALTER TABLE projects DROP COLUMN auto_exec"} {
		if _, e = db.ExecContext(ctx, stmt); e != nil {
			t.Fatal(stmt, e)
		}
	}
	db.Close()
	if _, e = OpenReadOnly(ctx, root); !errors.Is(e, ErrMigrationRequired) {
		t.Fatal("a v16 catalog read before its upgrade:", e)
	}
	if db, e = Open(ctx, root, false); e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	var version int
	var rules string
	if e = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); e != nil || version != SchemaVersion {
		t.Fatal(version, e)
	}
	if e = db.QueryRowContext(ctx, "SELECT auto_exec FROM projects").Scan(&rules); e != nil || rules != "[]" {
		t.Fatal(rules, e)
	}
}

func TestV19DeviceApprovalsAndSyncDefaults(t *testing.T) {
	root := legacyCatalog(t, 18, `INSERT INTO sync_config VALUES(1,'remote','workspace','branch','id');
 INSERT INTO trust_leases VALUES('token','device','project','','repo','{}','request','grant','expiry',1);
 UPDATE sync_progress SET requested=7;`)
	db, err := Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, n int
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != SchemaVersion {
		t.Fatal(v, err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM trust_leases,sync_config,sync_progress
 WHERE command_digest='' AND scope_token='' AND remaining=1 AND auto=0 AND requested=7 AND last_success_at=''
 AND NOT EXISTS (SELECT 1 FROM pending_trust_reviews)`).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Requests an earlier build left pending can be answered after the upgrade,
// so each needs an ID of its own.
func TestV20IdentifiesExistingRequests(t *testing.T) {
	root := legacyCatalog(t, 19, `INSERT INTO trust_leases(token,device_id,project_id,variant,repo_scope,request,requested_at,scope_token)
 VALUES('a','device','project','','repo','{}','time','scope'),('b','device','project','','repo','{}','time','scope');
 INSERT INTO pending_trust_reviews VALUES('digest','device','project','','repo','path','trust-required','{}','[]','time');`)
	db, err := Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var n int
	if err := db.QueryRow("SELECT count(DISTINCT request_id) FROM trust_leases WHERE length(request_id)=32 AND denied_at=''").Scan(&n); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := db.QueryRow("SELECT count(*) FROM pending_trust_reviews WHERE denied_at=''").Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
}

// Builds that would change a shared plugin without its records stay out.
func TestV22KeepsPlugins(t *testing.T) {
	root := legacyCatalog(t, 21, `INSERT INTO plugins(name,package,files) VALUES('demo','{}','{}');
 INSERT INTO plugin_scopes VALUES('demo','tag','web');`)
	db, err := Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, plugins int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM plugins)+(SELECT count(*) FROM plugin_scopes)").Scan(&plugins); err != nil || plugins != 2 {
		t.Fatal(plugins, err)
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != 22 {
		t.Fatal(v, err)
	}
}

// A catalog from before plugins opens with none, and keeps its data.
func TestV21AddsPlugins(t *testing.T) {
	root := legacyCatalog(t, 20, `INSERT INTO projects(id,slug,created_at) VALUES('id','slug','time');`)
	db, err := Open(t.Context(), root, false)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v, projects, plugins int
	if err := db.QueryRow("SELECT (SELECT count(*) FROM projects),(SELECT count(*) FROM plugins)+(SELECT count(*) FROM plugin_scopes)").Scan(&projects, &plugins); err != nil || projects != 1 || plugins != 0 {
		t.Fatal(projects, plugins, err)
	}
	if err := db.QueryRow("PRAGMA user_version").Scan(&v); err != nil || v != SchemaVersion {
		t.Fatal(v, err)
	}
}
