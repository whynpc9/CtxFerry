package app

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// A backup with local-only data keeps the blobs of artifacts that have not
// reached the object store; stored ones can be pulled again.
const backupArtifactQuery = "SELECT DISTINCT sha256 FROM artifact_pins"

// legacyBackupArtifactQuery lists the payloads of a backup taken before
// ADR 0005, which the upgrade turns into pinned blobs.
const legacyBackupArtifactQuery = "SELECT DISTINCT sha256 FROM artifacts"

func copyBackupArtifacts(rows *sql.Rows, source, destination string) error {
	defer rows.Close()
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return err
		}
		if !validArtifactHash(hash) {
			return Fail("artifact-invalid", "backup artifact blob has an invalid identity")
		}
		if err := copyBackupArtifact(filepath.Join(source, hash), filepath.Join(destination, hash), hash); err != nil {
			return err
		}
	}
	return rows.Err()
}

func copyBackupArtifact(source, destination, hash string) error {
	in, size, err := openArtifactFile(source)
	if os.IsNotExist(err) {
		return Fail("artifact-unavailable", "a blob of an artifact that has not been uploaded is missing")
	}
	if err != nil {
		return err
	}
	defer in.Close()
	if err = os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
		return err
	}
	out, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if os.IsExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return finishArtifactCopy(in, out, size, hash)
}

func (a App) recoverBackupArtifacts(ctx context.Context, catalog, source string) error {
	db, err := store.OpenBackupCatalog(ctx, catalog)
	if err != nil {
		return err
	}
	defer db.Close()
	query := ""
	for _, candidate := range []struct{ table, query string }{{"artifact_pins", backupArtifactQuery}, {"artifacts", legacyBackupArtifactQuery}} {
		var exists bool
		if err = db.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type='table' AND name=?)", candidate.table).Scan(&exists); err != nil {
			return err
		}
		if exists {
			query = candidate.query
			break
		}
	}
	if query == "" {
		return nil // Format-1 catalogs saved before the artifact schema have no blobs.
	}
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return err
	}
	return copyBackupArtifacts(rows, filepath.Join(source, backupArtifacts, "objects", "sha256"), a.cacheDir())
}
