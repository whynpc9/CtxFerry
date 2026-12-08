package app

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"github.com/whynpc9/CtxFerry/internal/store"
)

// DefaultArtifactCacheBytes bounds the local blob cache. Blobs of artifacts
// that have not reached the store are pinned and never evicted.
const DefaultArtifactCacheBytes int64 = 5 << 30

func artifactCacheLimit() (int64, error) {
	raw, ok := os.LookupEnv("CTXFERRY_ARTIFACT_CACHE_BYTES")
	if !ok {
		return DefaultArtifactCacheBytes, nil
	}
	limit, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || limit <= 0 {
		return 0, Fail("usage", "CTXFERRY_ARTIFACT_CACHE_BYTES must be a positive byte count")
	}
	return limit, nil
}

func (a App) cacheDir() string { return filepath.Join(a.artifactRoot(), "objects", "sha256") }

func (a App) cachePath(hash string) string { return filepath.Join(a.cacheDir(), hash) }

// openCached opens a cached blob of the expected size and marks it used.
func (a App) openCached(hash string, size int64) (*os.File, error) {
	if !validArtifactHash(hash) {
		return nil, Fail("artifact-invalid", "invalid blob identity")
	}
	f, got, err := openArtifactFile(a.cachePath(hash))
	if err != nil {
		return nil, err
	}
	if got != size {
		f.Close()
		return nil, Fail("artifact-hash-mismatch", "a cached artifact file has the wrong size")
	}
	t := time.Now()
	_ = os.Chtimes(a.cachePath(hash), t, t)
	return f, nil
}

func (a App) cachedBytes(hash string, size int64) ([]byte, error) {
	f, err := a.openCached(hash, size)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var b bytes.Buffer
	if err := verifyArtifact(f, &b, size, hash); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// cacheReader stores size bytes from src as blob hash, verifying them. An
// existing blob of the right size is kept. pin names the artifact that needs
// the blob until it is stored remotely.
func (a App) cacheReader(ctx context.Context, db *sql.DB, src io.Reader, size int64, hash, pin string) error {
	if !validArtifactHash(hash) {
		return Fail("artifact-invalid", "invalid blob identity")
	}
	limit, err := artifactCacheLimit()
	if err != nil {
		return err
	}
	if size > limit {
		return Fail("artifact-cache-full", "a file is larger than the local artifact cache; raise CTXFERRY_ARTIFACT_CACHE_BYTES")
	}
	return store.Write(ctx, db, func(c *sql.Conn) error {
		if pin != "" {
			if _, err := c.ExecContext(ctx, "INSERT OR IGNORE INTO artifact_pins(artifact_id,sha256) VALUES(?,?)", pin, hash); err != nil {
				return err
			}
		}
		path := a.cachePath(hash)
		if existing, got, err := openArtifactFile(path); err == nil {
			existing.Close()
			if got == size {
				t := time.Now()
				return os.Chtimes(path, t, t)
			}
			if err := os.Remove(path); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err := os.MkdirAll(a.cacheDir(), 0700); err != nil {
			return err
		}
		if err := a.makeCacheRoom(ctx, c, size, limit); err != nil {
			return err
		}
		out, err := os.CreateTemp(a.cacheDir(), ".incoming-*")
		if err != nil {
			return err
		}
		defer os.Remove(out.Name())
		if err := finishArtifactCopy(src, out, size, hash); err != nil {
			return err
		}
		return os.Rename(out.Name(), path)
	})
}

func (a App) cacheData(ctx context.Context, db *sql.DB, data []byte, pin string) (string, error) {
	hash := digest(data)
	return hash, a.cacheReader(ctx, db, bytes.NewReader(data), int64(len(data)), hash, pin)
}

// makeCacheRoom evicts the least recently used unpinned blobs until need
// more bytes fit under limit. It runs under the catalog write lock, which
// also guards pins.
func (a App) makeCacheRoom(ctx context.Context, c *sql.Conn, need, limit int64) error {
	entries, err := os.ReadDir(a.cacheDir())
	if err != nil {
		return err
	}
	pinned := map[string]bool{}
	rows, err := c.QueryContext(ctx, "SELECT DISTINCT sha256 FROM artifact_pins")
	if err != nil {
		return err
	}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			rows.Close()
			return err
		}
		pinned[hash] = true
	}
	rows.Close()
	type blob struct {
		hash string
		size int64
		used time.Time
	}
	var total int64
	var evictable []blob
	for _, entry := range entries {
		if !validArtifactHash(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		total += info.Size()
		if !pinned[entry.Name()] {
			evictable = append(evictable, blob{entry.Name(), info.Size(), info.ModTime()})
		}
	}
	sort.Slice(evictable, func(i, j int) bool { return evictable[i].used.Before(evictable[j].used) })
	for _, b := range evictable {
		if total+need <= limit {
			break
		}
		if err := os.Remove(a.cachePath(b.hash)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		total -= b.size
	}
	if total+need > limit {
		return Fail("artifact-cache-full", "the local artifact cache is full of artifacts that have not reached the store; push them or raise CTXFERRY_ARTIFACT_CACHE_BYTES")
	}
	return nil
}
