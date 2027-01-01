// Package store owns local persistence. It does not perform network operations.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

var ErrNotInitialized = errors.New("workspace is not initialized; run ctxferry init")
var ErrUnsupportedSchema = errors.New("unsupported local schema")
var ErrMigrationRequired = errors.New("local schema requires migration")

// SchemaVersion is the catalog schema this build reads and writes.
const SchemaVersion = 22

const schemaVersion = SchemaVersion

// legacySchemas[v] upgrades a catalog from version v to v+1. Each step is a
// plain SQL script that runs in one write transaction.
var legacySchemas = []string{schema, identificationSchema, contextSchema, syncSchema, roundSchema, conflictSchema,
	configurationSchema, resourceSchema, trustSchema, syncProgressSchema, artifactSchema, onboardingSchema,
	artifactSyncSchema, skillSchema}

// legacyVersion is the last version reached by legacySchemas alone.
const legacyVersion = 14

// CreateLegacy writes a catalog at an earlier schema version, exactly as that
// version created it, and then runs data. Migration tests outside this package
// use it to build the catalogs an upgrade starts from.
func CreateLegacy(ctx context.Context, root string, version int, data string) error {
	if version < 1 || version > 21 {
		return ErrUnsupportedSchema
	}
	path := Path(root)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	db, _, err := openCatalog(ctx, path, "rwc")
	if err != nil {
		return err
	}
	defer db.Close()
	for v := 0; v < min(version, legacyVersion); v++ {
		if _, err = db.ExecContext(ctx, legacySchemas[v]); err != nil {
			return err
		}
	}
	if version >= 15 {
		// An empty catalog needs no data conversion between the two parts.
		for _, script := range []string{profileSchema, profileCleanupSchema} {
			if _, err = db.ExecContext(ctx, script); err != nil {
				return err
			}
		}
	}
	if version >= 16 {
		for _, script := range []string{overlaySchema, overlayCleanupSchema} {
			if _, err = db.ExecContext(ctx, script); err != nil {
				return err
			}
		}
	}
	if version >= 17 {
		// overlaySchema already creates Projects as this build stores them.
		if _, err = db.ExecContext(ctx, "PRAGMA user_version=17"); err != nil {
			return err
		}
	}
	if version >= 18 {
		if _, err = db.ExecContext(ctx, artifactStoreSchema+artifactStoreCleanupSchema); err != nil {
			return err
		}
	}
	if version >= 19 {
		if _, err = db.ExecContext(ctx, deviceApprovalSchema); err != nil {
			return err
		}
	}
	if version >= 20 {
		if _, err = db.ExecContext(ctx, approvalRequestSchema); err != nil {
			return err
		}
	}
	if version >= 21 {
		if _, err = db.ExecContext(ctx, pluginSchema); err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, data)
	return err
}

// Migrations convert catalog data during a schema upgrade. The application core
// registers them so domain rules stay out of the storage package. Each runs in
// the upgrade's transaction, after the version's additive schema and before
// its destructive schema, so it can still read the tables the upgrade retires.
var Migrations = map[int]func(context.Context, *sql.Conn) error{}

func Path(root string) string { return filepath.Join(root, "workspaces", "default", "catalog.sqlite") }

func Open(ctx context.Context, root string, create bool) (*sql.DB, error) {
	return OpenCatalog(ctx, Path(root), create)
}

// OpenCatalog opens a catalog at an explicit path, including staged snapshots.
func OpenCatalog(ctx context.Context, path string, create bool) (*sql.DB, error) {
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return nil, err
		}
		if err = f.Close(); err != nil {
			return nil, err
		}
	} else if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotInitialized
		}
		return nil, err
	}
	db, version, err := openCatalog(ctx, path, "rw")
	if err != nil {
		return nil, err
	}
	fail := func(err error) (*sql.DB, error) { db.Close(); return nil, err }
	if version == 0 && !create {
		return fail(ErrNotInitialized)
	}
	var mode string
	if err = db.QueryRowContext(ctx, "PRAGMA journal_mode=WAL").Scan(&mode); err != nil {
		return fail(err)
	}
	if mode != "wal" {
		return fail(fmt.Errorf("WAL unavailable: %s", mode))
	}
	if version < legacyVersion {
		err = Write(ctx, db, func(c *sql.Conn) error {
			var v int
			if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
				return err
			}
			if v > schemaVersion {
				return ErrUnsupportedSchema
			}
			for ; v < legacyVersion; v++ {
				if _, err := c.ExecContext(ctx, legacySchemas[v]); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return fail(err)
		}
	}
	if version < 15 {
		if err = migrateV15(ctx, db); err != nil {
			return fail(err)
		}
	}
	if version < 16 {
		if err = migrateV16(ctx, db); err != nil {
			return fail(err)
		}
	}
	if version < 17 {
		if err = migrateV17(ctx, db); err != nil {
			return fail(err)
		}
	}
	if version < 18 {
		if err = migrateV18(ctx, db); err != nil {
			return fail(err)
		}
	}
	for _, step := range []struct {
		version int
		script  string
	}{{19, deviceApprovalSchema}, {20, approvalRequestSchema}, {21, pluginSchema}, {22, sharedPluginSchema}} {
		if version < step.version {
			if err = applySchema(ctx, db, step.version, step.script); err != nil {
				return fail(err)
			}
		}
	}
	return db, nil
}

// applySchema runs a script that needs no data conversion, unless another
// process already brought the catalog to its version.
func applySchema(ctx context.Context, db *sql.DB, version int, script string) error {
	return Write(ctx, db, func(c *sql.Conn) error {
		var v int
		if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v > schemaVersion {
			return ErrUnsupportedSchema
		}
		if v >= version {
			return nil
		}
		_, err := c.ExecContext(ctx, script)
		return err
	})
}

// These approvals and sync preferences belong exclusively to this device.
const deviceApprovalSchema = `
ALTER TABLE trust_leases ADD COLUMN command_digest TEXT NOT NULL DEFAULT '';
ALTER TABLE trust_leases ADD COLUMN scope_token TEXT NOT NULL DEFAULT '';
CREATE TABLE pending_trust_reviews (
 digest TEXT PRIMARY KEY,
 device_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 variant TEXT NOT NULL,
 repo_scope TEXT NOT NULL,
 checkout_dir TEXT NOT NULL,
 state TEXT NOT NULL,
 definition TEXT NOT NULL,
 changes TEXT NOT NULL,
 requested_at TEXT NOT NULL
);
ALTER TABLE sync_config ADD COLUMN auto INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sync_progress ADD COLUMN last_success_at TEXT NOT NULL DEFAULT '';
PRAGMA user_version=19;`

// approvalRequestSchema adds ADR 0007: a request keeps its ID until someone
// answers it, denials last a while, and answers are logged with the surface
// they came from. All of it stays on this device.
const approvalRequestSchema = `
ALTER TABLE trust_leases ADD COLUMN request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE trust_leases ADD COLUMN denied_at TEXT NOT NULL DEFAULT '';
UPDATE trust_leases SET request_id=lower(hex(randomblob(16)));
ALTER TABLE pending_trust_reviews ADD COLUMN denied_at TEXT NOT NULL DEFAULT '';
CREATE TABLE trust_decisions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 device_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 variant TEXT NOT NULL,
 repo_scope TEXT NOT NULL,
 subject TEXT NOT NULL,
 decision TEXT NOT NULL,
 via TEXT NOT NULL,
 expires_at TEXT NOT NULL DEFAULT '',
 request TEXT NOT NULL DEFAULT '',
 decided_at TEXT NOT NULL
);
PRAGMA user_version=20;`

// pluginSchema adds ADR 0008: plugins with the text they carry, where each is
// enabled, and this device's settings. None of it syncs.
const pluginSchema = `
CREATE TABLE plugins (
 name TEXT PRIMARY KEY,
 package TEXT NOT NULL,
 files TEXT NOT NULL,
 settings TEXT NOT NULL DEFAULT '{}',
 muted INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE plugin_scopes (
 plugin TEXT NOT NULL REFERENCES plugins(name) ON DELETE CASCADE,
 kind TEXT NOT NULL CHECK(kind IN ('workspace','tag','project')),
 id TEXT NOT NULL,
 PRIMARY KEY(plugin,kind,id)
);
PRAGMA user_version=21;`

// sharedPluginSchema keeps out builds from before plugins could be shared. They
// would change a shared plugin without changing its records.
const sharedPluginSchema = `PRAGMA user_version=22;`

// migrateV17 applies ADR 0004: a Project carries its auto-exec rules.
func migrateV17(ctx context.Context, db *sql.DB) error {
	return Write(ctx, db, func(c *sql.Conn) error {
		var v int
		if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v > schemaVersion {
			return ErrUnsupportedSchema
		}
		if v >= 17 {
			return nil // Another process upgraded the catalog first.
		}
		// A catalog this build upgraded from before v16 has the column already:
		// the v16 data migration reads Projects as this build stores them.
		var present int
		if err := c.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('projects') WHERE name='auto_exec'").Scan(&present); err != nil {
			return err
		}
		schema := autoExecSchema
		if present > 0 {
			schema = "PRAGMA user_version=17;"
		}
		_, err := c.ExecContext(ctx, schema)
		return err
	})
}

// migrateV18 applies ADR 0005: artifact bytes move to the object store and
// artifacts, runs and the store become records. The registered migration
// turns local registrations into bundles waiting for upload.
func migrateV18(ctx context.Context, db *sql.DB) error {
	return Write(ctx, db, func(c *sql.Conn) error {
		var v int
		if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v > schemaVersion {
			return ErrUnsupportedSchema
		}
		if v >= 18 {
			return nil // Another process upgraded the catalog first.
		}
		if _, err := c.ExecContext(ctx, artifactStoreSchema); err != nil {
			return err
		}
		if migrate := Migrations[18]; migrate != nil {
			if err := migrate(ctx, c); err != nil {
				return err
			}
		}
		_, err := c.ExecContext(ctx, artifactStoreCleanupSchema)
		return err
	})
}

// artifactStoreSchema holds this device's upload state. Records hold the
// artifacts themselves; blobs live in the cache directory.
const artifactStoreSchema = `
CREATE TABLE artifact_uploads (
  artifact_id TEXT PRIMARY KEY,
  state TEXT NOT NULL CHECK(state IN ('local','queued','stored')),
  error TEXT NOT NULL DEFAULT ''
);
CREATE TABLE artifact_pins (
  artifact_id TEXT NOT NULL,
  sha256 TEXT NOT NULL,
  PRIMARY KEY(artifact_id,sha256)
);
CREATE INDEX artifact_pins_hash ON artifact_pins(sha256);
CREATE TABLE artifact_site_checks (
  url TEXT PRIMARY KEY,
  state TEXT NOT NULL,
  checked_at TEXT NOT NULL
);`

const artifactStoreCleanupSchema = `
DROP TABLE artifact_observations;
DROP TABLE artifacts;
DROP TABLE artifact_runs;
PRAGMA user_version=18;`

// migrateV16 applies ADR 0003: Project env and variants replace Profiles and
// layered configuration, named providers become their own records, and a
// Resource keeps one endpoint with a device-local override. The registered
// migration converts the retired data between the additive and the
// destructive schema, in one write transaction.
func migrateV16(ctx context.Context, db *sql.DB) error {
	return Write(ctx, db, func(c *sql.Conn) error {
		var v int
		if err := c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
			return err
		}
		if v > schemaVersion {
			return ErrUnsupportedSchema
		}
		if v >= 16 {
			return nil // Another process upgraded the catalog first.
		}
		if _, err := c.ExecContext(ctx, overlaySchema); err != nil {
			return err
		}
		if migrate := Migrations[16]; migrate != nil {
			if err := migrate(ctx, c); err != nil {
				return err
			}
		}
		_, err := c.ExecContext(ctx, overlayCleanupSchema)
		return err
	})
}

// migrateV15 rebuilds tables whose constraints change, which SQLite allows
// only with foreign key enforcement off. Enforcement is a connection setting
// that cannot change inside a transaction, so the upgrade owns its connection
// and checks every foreign key before it commits.
func migrateV15(ctx context.Context, db *sql.DB) error {
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err = c.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return err
	}
	defer c.ExecContext(context.Background(), "PRAGMA foreign_keys=ON")
	if _, err = c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer c.ExecContext(context.Background(), "ROLLBACK")
	var v int
	if err = c.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	if v > schemaVersion {
		return ErrUnsupportedSchema
	}
	if v >= 15 {
		return nil // Another process upgraded the catalog first.
	}
	if _, err = c.ExecContext(ctx, profileSchema); err != nil {
		return err
	}
	if migrate := Migrations[15]; migrate != nil {
		if err = migrate(ctx, c); err != nil {
			return err
		}
	}
	if _, err = c.ExecContext(ctx, profileCleanupSchema); err != nil {
		return err
	}
	rows, err := c.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return err
	}
	violation := rows.Next()
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if violation {
		return ErrMigrationRequired
	}
	_, err = c.ExecContext(ctx, "COMMIT")
	return err
}

// Write serializes short read/modify/write operations before reading their baseline.
func Write(ctx context.Context, db *sql.DB, fn func(*sql.Conn) error) error {
	c, err := db.Conn(ctx)
	if err != nil {
		return err
	}
	defer c.Close()
	if _, err = c.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return err
	}
	defer c.ExecContext(context.Background(), "ROLLBACK")
	if err = fn(c); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, "COMMIT")
	return err
}

// OpenReadOnly observes the current catalog without creating or migrating it.
func OpenReadOnly(ctx context.Context, root string) (*sql.DB, error) {
	return openCatalogReadOnly(ctx, Path(root), schemaVersion)
}

// OpenBackupCatalog accepts earlier catalogs written by the workspace backup format.
func OpenBackupCatalog(ctx context.Context, path string) (*sql.DB, error) {
	return openCatalogReadOnly(ctx, path, 10)
}

func openCatalogReadOnly(ctx context.Context, path string, minimum int) (*sql.DB, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, ErrNotInitialized
		}
		return nil, err
	}
	db, version, err := openCatalog(ctx, path, "ro")
	if err != nil {
		return nil, err
	}
	if version < minimum {
		db.Close()
		if version == 0 {
			return nil, ErrNotInitialized
		}
		return nil, ErrMigrationRequired
	}
	return db, nil
}

func openCatalog(ctx context.Context, path, mode string) (*sql.DB, int, error) {
	uriPath := filepath.ToSlash(path)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	u := url.URL{Scheme: "file", Path: uriPath}
	q := u.Query()
	q.Set("mode", mode)
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "foreign_keys(1)")
	q.Add("_pragma", "synchronous(FULL)")
	u.RawQuery = q.Encode()
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, 0, err
	}
	db.SetMaxOpenConns(1)
	fail := func(err error) (*sql.DB, int, error) { db.Close(); return nil, 0, err }
	var version int
	if err = db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fail(err)
	}
	if version > schemaVersion {
		return fail(ErrUnsupportedSchema)
	}
	return db, version, nil
}

const schema = `
CREATE TABLE IF NOT EXISTS workspace (singleton INTEGER PRIMARY KEY CHECK(singleton=1), id TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS device (singleton INTEGER PRIMARY KEY CHECK(singleton=1), id TEXT NOT NULL, name TEXT NOT NULL, os TEXT NOT NULL, arch TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS projects (id TEXT PRIMARY KEY, slug TEXT NOT NULL UNIQUE, created_at TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS checkout_bindings (id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), device_id TEXT NOT NULL, path TEXT NOT NULL, created_at TEXT NOT NULL, UNIQUE(device_id,path));
PRAGMA user_version=1;`

const identificationSchema = `
CREATE TABLE repositories (id TEXT PRIMARY KEY, created_at TEXT NOT NULL);
CREATE TABLE repository_aliases (repository_id TEXT NOT NULL REFERENCES repositories(id), remote TEXT NOT NULL, PRIMARY KEY(repository_id,remote));
CREATE TABLE memberships (id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), repository_id TEXT NOT NULL REFERENCES repositories(id), subdirectory TEXT NOT NULL, UNIQUE(project_id,repository_id,subdirectory));
ALTER TABLE checkout_bindings ADD COLUMN membership_id TEXT REFERENCES memberships(id);
ALTER TABLE checkout_bindings ADD COLUMN checkout_root TEXT;
ALTER TABLE checkout_bindings ADD COLUMN git_dir TEXT;
ALTER TABLE checkout_bindings ADD COLUMN git_common_dir TEXT;
PRAGMA user_version=2;`

const contextSchema = `
CREATE TABLE records (id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), kind TEXT NOT NULL, metadata TEXT NOT NULL);
CREATE INDEX records_project ON records(project_id,id);
CREATE TABLE context_bodies (record_id TEXT PRIMARY KEY REFERENCES records(id), body TEXT NOT NULL);
CREATE VIRTUAL TABLE context_fts USING fts5(id UNINDEXED, project_id UNINDEXED, content);
PRAGMA user_version=3;`

const syncSchema = `
CREATE TABLE sync_config (singleton INTEGER PRIMARY KEY CHECK(singleton=1), remote TEXT NOT NULL, workspace_id TEXT NOT NULL, branch TEXT NOT NULL, identity TEXT NOT NULL);
CREATE TABLE sync_state (singleton INTEGER PRIMARY KEY CHECK(singleton=1), epoch TEXT NOT NULL, confirmed_head TEXT NOT NULL DEFAULT '', pending TEXT NOT NULL DEFAULT '');
CREATE TABLE sync_previews (id TEXT PRIMARY KEY, fingerprint TEXT NOT NULL, files TEXT NOT NULL);
CREATE TABLE export_identities (id TEXT PRIMARY KEY, revision TEXT NOT NULL, operation_id TEXT NOT NULL, fingerprint TEXT NOT NULL, previous_revision TEXT NOT NULL);
PRAGMA user_version=4;`

const roundSchema = `
CREATE TABLE sync_baselines (path TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE sync_outbox (id TEXT PRIMARY KEY, base BLOB, proposed BLOB NOT NULL, operation_id TEXT NOT NULL, epoch TEXT NOT NULL);
CREATE TABLE project_subscriptions (project_id TEXT PRIMARY KEY REFERENCES projects(id), subscribed INTEGER NOT NULL);
ALTER TABLE sync_state ADD COLUMN last_sync_at TEXT NOT NULL DEFAULT '';
ALTER TABLE sync_state ADD COLUMN outcome TEXT NOT NULL DEFAULT '';
PRAGMA user_version=5;`

const conflictSchema = `
CREATE TABLE IF NOT EXISTS sync_conflicts (token TEXT PRIMARY KEY, id TEXT NOT NULL, base BLOB, local BLOB NOT NULL, remote BLOB NOT NULL, head TEXT NOT NULL, active INTEGER NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS active_conflict ON sync_conflicts(id) WHERE active=1;
CREATE TABLE IF NOT EXISTS sync_objects (path TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS sync_tombstones (id TEXT PRIMARY KEY, data BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS sync_blocked (id TEXT PRIMARY KEY, reason TEXT NOT NULL);
PRAGMA user_version=6;`

const configurationSchema = `
CREATE TABLE IF NOT EXISTS configurations (id TEXT PRIMARY KEY, project_id TEXT REFERENCES projects(id), payload TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS local_configurations (
    device_id TEXT NOT NULL, project_id TEXT NOT NULL REFERENCES projects(id), checkout TEXT NOT NULL,
    payload TEXT NOT NULL, PRIMARY KEY(device_id,project_id,checkout)
);
CREATE TABLE IF NOT EXISTS profile_selections (
    device_id TEXT NOT NULL, project_id TEXT NOT NULL REFERENCES projects(id), checkout TEXT NOT NULL,
    profile TEXT NOT NULL, selected_at TEXT NOT NULL, PRIMARY KEY(device_id,project_id,checkout)
);
PRAGMA user_version=7;`

const resourceSchema = `
CREATE TABLE resource_routes (
  resource_id TEXT NOT NULL REFERENCES records(id),
  device_id TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  proxy TEXT NOT NULL,
  network TEXT NOT NULL,
  PRIMARY KEY(resource_id,device_id)
);
CREATE TABLE resource_observations (
  seq INTEGER PRIMARY KEY,
  resource_id TEXT NOT NULL REFERENCES records(id),
  device_id TEXT NOT NULL,
  data TEXT NOT NULL
);
CREATE INDEX resource_observation_history ON resource_observations(resource_id,device_id,seq);
PRAGMA user_version=8;`

// Execution trust is device-local: it is never exported to the sync repository.
const trustSchema = `
CREATE TABLE IF NOT EXISTS execution_trust (
  device_id TEXT NOT NULL,
  task_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  checkout_root TEXT NOT NULL,
  membership_root TEXT NOT NULL,
  digest TEXT NOT NULL,
  definition TEXT NOT NULL,
  enabled_at TEXT NOT NULL,
  PRIMARY KEY(device_id,task_id,profile_id,checkout_root,membership_root)
);
PRAGMA user_version=9;`

const syncProgressSchema = `
CREATE TABLE IF NOT EXISTS sync_progress (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    requested INTEGER NOT NULL DEFAULT 0,
    completed INTEGER NOT NULL DEFAULT 0,
    receipt TEXT NOT NULL DEFAULT ''
);
INSERT OR IGNORE INTO sync_progress(singleton) VALUES (1);
PRAGMA user_version=10;`

// Artifact manifests are local catalog data. Payload bytes live in the object cache.
const artifactSchema = `
CREATE TABLE IF NOT EXISTS artifact_runs (
    id TEXT PRIMARY KEY,
    project_id TEXT NOT NULL REFERENCES projects(id),
    provenance TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS artifact_run_project ON artifact_runs(project_id,id);
CREATE TABLE IF NOT EXISTS artifacts (
    id TEXT PRIMARY KEY,
    run_id TEXT NOT NULL REFERENCES artifact_runs(id),
    created_at TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS artifacts_run ON artifacts(run_id);
CREATE INDEX IF NOT EXISTS artifacts_hash ON artifacts(sha256);
PRAGMA user_version=11;`

const onboardingSchema = `
CREATE TABLE IF NOT EXISTS onboarding (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1),
 directory TEXT NOT NULL,
 project_id TEXT NOT NULL DEFAULT '',
 completed INTEGER NOT NULL DEFAULT 0 CHECK(completed IN (0,1))
);
CREATE TABLE IF NOT EXISTS onboarding_notes (
 path TEXT PRIMARY KEY,
 fingerprint TEXT NOT NULL,
 document_id TEXT NOT NULL UNIQUE
);
PRAGMA user_version=12;`

const artifactSyncSchema = `
ALTER TABLE sync_state ADD COLUMN history_bytes INTEGER;
CREATE TABLE artifact_observations (
    artifact_id TEXT NOT NULL REFERENCES records(id),
    device_id TEXT NOT NULL,
    sha256 TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    PRIMARY KEY(artifact_id,device_id,sha256)
);
PRAGMA user_version=13;`

const skillSchema = `
CREATE TABLE IF NOT EXISTS skill_records (id TEXT PRIMARY KEY, metadata TEXT NOT NULL);
PRAGMA user_version=14;`

// profileSchema is the additive part of ADR 0002: Projects carry their
// identity and topology, configuration and context records may be scoped to
// the workspace or a tag, Devices carry capability tags, and execution trust
// is keyed by Profile and repository scope.
const profileSchema = `
ALTER TABLE projects ADD COLUMN summary TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN remotes TEXT NOT NULL DEFAULT '[]';
ALTER TABLE projects ADD COLUMN subdir TEXT NOT NULL DEFAULT '.';
ALTER TABLE projects ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
ALTER TABLE projects ADD COLUMN links TEXT NOT NULL DEFAULT '[]';
ALTER TABLE device ADD COLUMN tags TEXT NOT NULL DEFAULT '[]';
CREATE TABLE devices (id TEXT PRIMARY KEY, name TEXT NOT NULL, os TEXT NOT NULL, arch TEXT NOT NULL, tags TEXT NOT NULL, updated_at TEXT NOT NULL);
CREATE TABLE records_v15 (id TEXT PRIMARY KEY, project_id TEXT REFERENCES projects(id), kind TEXT NOT NULL, metadata TEXT NOT NULL);
INSERT INTO records_v15 SELECT id,project_id,kind,metadata FROM records;
DROP TABLE records;
ALTER TABLE records_v15 RENAME TO records;
CREATE INDEX records_project ON records(project_id,id);
DROP TABLE context_fts;
CREATE VIRTUAL TABLE context_fts USING fts5(id UNINDEXED, scope UNINDEXED, content);
ALTER TABLE resource_routes DROP COLUMN network;
ALTER TABLE local_configurations RENAME TO local_configurations_v14;
CREATE TABLE local_configurations (device_id TEXT PRIMARY KEY, payload TEXT NOT NULL);
DROP TABLE execution_trust;
CREATE TABLE execution_trust (
  device_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  repo_scope TEXT NOT NULL,
  digest TEXT NOT NULL,
  definition TEXT NOT NULL,
  enabled_at TEXT NOT NULL,
  PRIMARY KEY(device_id,profile_id,repo_scope)
);
CREATE TABLE trust_leases (
  token TEXT PRIMARY KEY,
  device_id TEXT NOT NULL,
  profile_id TEXT NOT NULL,
  repo_scope TEXT NOT NULL,
  request TEXT NOT NULL,
  requested_at TEXT NOT NULL,
  granted_at TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL DEFAULT '',
  remaining INTEGER NOT NULL DEFAULT 0
);`

// profileCleanupSchema retires Repository, Membership and onboarding state
// once their data has been folded into Projects.
const profileCleanupSchema = `
DROP TABLE local_configurations_v14;
CREATE TABLE checkout_bindings_v15 (id TEXT PRIMARY KEY, project_id TEXT NOT NULL REFERENCES projects(id), device_id TEXT NOT NULL, path TEXT NOT NULL, created_at TEXT NOT NULL, checkout_root TEXT, git_dir TEXT, git_common_dir TEXT, UNIQUE(device_id,path));
INSERT INTO checkout_bindings_v15 SELECT id,project_id,device_id,path,created_at,checkout_root,git_dir,git_common_dir FROM checkout_bindings;
DROP TABLE checkout_bindings;
ALTER TABLE checkout_bindings_v15 RENAME TO checkout_bindings;
DROP TABLE repository_aliases;
DROP TABLE memberships;
DROP TABLE repositories;
DROP TABLE onboarding;
DROP TABLE onboarding_notes;
PRAGMA user_version=15;`

// overlaySchema is the additive part of ADR 0003: Projects carry their env
// and variants, named providers are workspace records, and a Resource has at
// most one device-local endpoint override.
const overlaySchema = `
ALTER TABLE projects ADD COLUMN env TEXT NOT NULL DEFAULT '{}';
ALTER TABLE projects ADD COLUMN variants TEXT NOT NULL DEFAULT '{}';
ALTER TABLE projects ADD COLUMN auto_exec TEXT NOT NULL DEFAULT '[]';
CREATE TABLE providers (id TEXT PRIMARY KEY, name TEXT NOT NULL UNIQUE, payload TEXT NOT NULL);
CREATE TABLE resource_overrides (
  resource_id TEXT NOT NULL REFERENCES records(id),
  device_id TEXT NOT NULL,
  endpoint TEXT NOT NULL,
  PRIMARY KEY(resource_id,device_id)
);`

// overlayCleanupSchema retires layered configuration, Profile selections,
// routes and probes, and keys execution trust by Project and variant.
const overlayCleanupSchema = `
DROP TABLE configurations;
DROP TABLE local_configurations;
DROP TABLE profile_selections;
DROP TABLE resource_routes;
DROP TABLE resource_observations;
DROP TABLE execution_trust;
DROP TABLE trust_leases;
CREATE TABLE execution_trust (
  device_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  variant TEXT NOT NULL,
  repo_scope TEXT NOT NULL,
  digest TEXT NOT NULL,
  definition TEXT NOT NULL,
  enabled_at TEXT NOT NULL,
  PRIMARY KEY(device_id,project_id,variant,repo_scope)
);
CREATE TABLE trust_leases (
  token TEXT PRIMARY KEY,
  device_id TEXT NOT NULL,
  project_id TEXT NOT NULL,
  variant TEXT NOT NULL,
  repo_scope TEXT NOT NULL,
  request TEXT NOT NULL,
  requested_at TEXT NOT NULL,
  granted_at TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL DEFAULT '',
  remaining INTEGER NOT NULL DEFAULT 0
);
PRAGMA user_version=16;`

// autoExecSchema adds ADR 0004's auto-exec rules to Projects.
const autoExecSchema = `
ALTER TABLE projects ADD COLUMN auto_exec TEXT NOT NULL DEFAULT '[]';
PRAGMA user_version=17;`
