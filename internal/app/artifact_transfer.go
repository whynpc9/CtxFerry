package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"filippo.io/age"
	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// artifactTreeLimit bounds a tree manifest. artifact add refuses a bundle
// whose manifest, with an encrypted object key per file, would exceed it.
const artifactTreeLimit = 64 << 20

// encryptedKeyBytes over-estimates what an encrypted object key adds to one
// manifest entry.
const encryptedKeyBytes = 128

// cachedBlob reads and verifies a cached blob of unknown size.
func (a App) cachedBlob(hash string) ([]byte, error) {
	if !validArtifactHash(hash) {
		return nil, Fail("artifact-invalid", "invalid blob identity")
	}
	f, size, err := openArtifactFile(a.cachePath(hash))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if size > artifactTreeLimit {
		return nil, Fail("size-limit", "an artifact tree manifest exceeds 64 MiB")
	}
	var b bytes.Buffer
	if err := verifyArtifact(f, &b, size, hash); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func decodeTree(data []byte, want ArtifactTreeRef, encrypted bool) (artifactTree, error) {
	var t artifactTree
	if err := strictJSON(data, &t); err != nil || !validTree(t, want, encrypted) {
		return t, Fail("artifact-invalid", "the artifact's tree manifest is invalid")
	}
	return t, nil
}

// uploadBlob puts a blob unless the store already holds one of that size.
func (s *artifactStore) uploadBlob(ctx context.Context, key string, body io.ReadSeeker, size int64, sha, contentType string) error {
	if got, err := s.client.Head(ctx, s.spec.Bucket, key); err == nil && got == size {
		return nil
	} else if err != nil && !errors.Is(err, objectstore.ErrNotFound) {
		return storeFailure(err, "check a blob")
	}
	if _, err := body.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if err := s.client.Put(ctx, s.spec.Bucket, key, body, size, sha, contentType); err != nil {
		return storeFailure(err, "upload a blob")
	}
	return nil
}

// encryptToTemp writes src encrypted to the store's recipient and returns
// the temporary file, its size and SHA-256.
func (s *artifactStore) encryptToTemp(src io.Reader) (*os.File, int64, string, error) {
	recipient, err := s.recipient()
	if err != nil {
		return nil, 0, "", err
	}
	tmp, err := os.CreateTemp("", "ctxferry-encrypt-*")
	if err != nil {
		return nil, 0, "", err
	}
	hash := sha256.New()
	counter := &countingWriter{w: io.MultiWriter(tmp, hash)}
	w, err := age.Encrypt(counter, recipient)
	if err == nil {
		_, err = io.Copy(w, src)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		closeTemp(tmp)
		return nil, 0, "", err
	}
	return tmp, counter.n, hex.EncodeToString(hash.Sum(nil)), nil
}

// closeTemp closes and removes a temporary file.
func closeTemp(f *os.File) {
	f.Close()
	os.Remove(f.Name())
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

func encryptedBlobKey(cipherHash string) string {
	return "blobs/age/" + cipherHash[:2] + "/" + cipherHash
}

// pushArtifact uploads one bundle and then publishes its record. Another
// device never sees a record whose bytes are missing. The warning reports
// a skipped site publication.
func (a App) pushArtifact(ctx context.Context, db *sql.DB, projectID, id string) error {
	_, err := a.pushArtifactWarning(ctx, db, projectID, id)
	return err
}

func (a App) pushArtifactWarning(ctx context.Context, db *sql.DB, projectID, id string) (string, error) {
	rows, err := projectArtifacts(ctx, db, projectID, true)
	if err != nil {
		return "", err
	}
	row, err := resolveArtifactRef(rows, id)
	if err != nil {
		return "", err
	}
	switch row.state {
	case "stored":
		return "", nil
	case "deleted":
		return "", Fail("artifact-deleted", "the artifact was deleted")
	}
	warning, err := a.uploadArtifact(ctx, db, projectID, row)
	if err != nil {
		_ = store.Write(ctx, db, func(c *sql.Conn) error {
			_, e := c.ExecContext(ctx, "UPDATE artifact_uploads SET error=? WHERE artifact_id=?", Classify(err).Message, id)
			return e
		})
	}
	return warning, err
}

func (a App) uploadArtifact(ctx context.Context, db *sql.DB, projectID string, row artifactRow) (string, error) {
	s, err := a.openArtifactStore(ctx, db)
	if err != nil {
		return "", err
	}
	spec := row.spec
	manifest, err := a.cachedBlob(spec.Tree.SHA256)
	if errors.Is(err, os.ErrNotExist) {
		return "", Fail("artifact-unavailable", "the artifact's files are missing from this device's cache")
	}
	if err != nil {
		return "", err
	}
	tree, err := decodeTree(manifest, spec.Tree, false)
	if err != nil {
		return "", err
	}
	for i, f := range tree.Files {
		file, err := a.openCached(f.SHA256, f.Size)
		if err != nil {
			return "", Fail("artifact-unavailable", "the artifact's files are missing from this device's cache")
		}
		if spec.Encrypted {
			sealed, size, sum, err := s.encryptToTemp(file)
			file.Close()
			if err != nil {
				return "", err
			}
			tree.Files[i].Object = encryptedBlobKey(sum)
			err = s.uploadBlob(ctx, tree.Files[i].Object, sealed, size, sum, "application/octet-stream")
			closeTemp(sealed)
			if err != nil {
				return "", err
			}
			continue
		}
		err = s.uploadBlob(ctx, plainBlobKey(f.SHA256), file, f.Size, f.SHA256, "application/octet-stream")
		file.Close()
		if err != nil {
			return "", err
		}
	}
	if spec.Encrypted {
		// The published tree names each sealed blob, so its hash differs
		// from the local manifest's.
		if manifest, err = json.Marshal(tree); err != nil {
			return "", err
		}
		if spec.Tree.SHA256, err = a.cacheData(ctx, db, manifest, row.env.ID); err != nil {
			return "", err
		}
		sealed, size, sum, err := s.encryptToTemp(bytes.NewReader(manifest))
		if err != nil {
			return "", err
		}
		spec.Tree.Object = encryptedBlobKey(sum)
		err = s.uploadBlob(ctx, spec.Tree.Object, sealed, size, sum, "application/octet-stream")
		closeTemp(sealed)
		if err != nil {
			return "", err
		}
	} else {
		spec.Tree.Object = plainBlobKey(spec.Tree.SHA256)
		if err := s.uploadBlob(ctx, spec.Tree.Object, bytes.NewReader(manifest), int64(len(manifest)), spec.Tree.SHA256, "application/json"); err != nil {
			return "", err
		}
	}
	warning := ""
	if s.spec.Site != nil && !spec.Encrypted && (spec.Kind == ArtifactReport || spec.Kind == ArtifactResult) {
		protected, problem, err := s.siteProtected(ctx, db)
		if err != nil {
			return "", err
		}
		if protected {
			page, err := a.publishSite(ctx, db, s, projectID, row.env.ID, spec, tree)
			if err != nil {
				return "", err
			}
			spec.Site = page
		} else {
			warning = "the report was stored but not published to the site: " + problem
		}
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		var raw []byte
		var state string
		if err := c.QueryRowContext(ctx, `SELECT r.metadata, u.state FROM records r JOIN artifact_uploads u ON u.artifact_id=r.id WHERE r.id=?`, row.env.ID).Scan(&raw, &state); err != nil {
			return false, err
		}
		if state == "stored" {
			return false, nil // Another upload published it first.
		}
		current, err := decodeRecord(raw)
		if err != nil {
			return false, err
		}
		if current.Deleted {
			return false, Fail("artifact-deleted", "the artifact was deleted during the upload")
		}
		env := current.publishedEnvelope
		env.Payload, env.Policy, env.Revision, env.PreviousRevision = spec, Policy{"shared", "full"}, "", ""
		if err := newRevision(ctx, c, &env); err != nil {
			return false, err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return false, err
		}
		if err := publishLocalRun(ctx, c, spec.RunID); err != nil {
			return false, err
		}
		for _, stmt := range []string{"UPDATE artifact_uploads SET state='stored', error='' WHERE artifact_id=?", "DELETE FROM artifact_pins WHERE artifact_id=?"} {
			if _, err := c.ExecContext(ctx, stmt, row.env.ID); err != nil {
				return false, err
			}
		}
		return true, nil
	})
	if err != nil {
		return "", err
	}
	if spec.Site != "" {
		if err := a.refreshSiteListings(ctx, db, s); err != nil {
			warning = "the report was published, but the site listings could not be refreshed: " + Classify(err).Message
		}
	}
	return warning, nil
}

// ArtifactPushResult reports an explicit push.
type ArtifactPushResult struct {
	Stored   []Artifact        `json:"stored"`
	Failed   []ArtifactFailure `json:"failed"`
	Warnings []string          `json:"warnings,omitempty"`
}

type ArtifactFailure struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Error *Error `json:"error"`
}

// PushArtifacts uploads the named artifacts, every queued one in the
// Project, or with allLocal also those kept on this device.
func (a App) PushArtifacts(ctx context.Context, selector, cwd string, refs []string, allLocal bool) (ArtifactPushResult, error) {
	out := ArtifactPushResult{Stored: []Artifact{}, Failed: []ArtifactFailure{}}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	projectID := resolution.Project.ID
	rows, err := projectArtifacts(ctx, db, projectID, false)
	if err != nil {
		return out, err
	}
	var targets []artifactRow
	if len(refs) > 0 {
		for _, ref := range refs {
			row, err := resolveArtifactRef(rows, ref)
			if err != nil {
				return out, err
			}
			targets = append(targets, row)
		}
	} else {
		for _, row := range rows {
			if row.state == "queued" || allLocal && row.state == "local" {
				targets = append(targets, row)
			}
		}
	}
	for _, row := range targets {
		warning, err := a.pushArtifactWarning(ctx, db, projectID, row.env.ID)
		if err != nil {
			out.Failed = append(out.Failed, ArtifactFailure{ID: row.env.ID, Name: row.spec.Name, Error: Classify(err)})
			if code := Classify(err).Code; code == "artifact-store-missing" || code == "authentication-required" {
				break // Every other upload would fail the same way.
			}
			continue
		}
		if warning != "" {
			out.Warnings = append(out.Warnings, row.spec.Name+": "+warning)
		}
		artifact, err := a.readArtifact(ctx, db, projectID, row.env.ID)
		if err != nil {
			return out, err
		}
		out.Stored = append(out.Stored, artifact)
	}
	return out, nil
}

// ArtifactUploads summarizes the uploads a sync drained.
type ArtifactUploads struct {
	Stored int    `json:"stored"`
	Queued int    `json:"queued"`
	Error  *Error `json:"error,omitempty"`
}

// drainUploads uploads queued artifacts before a sync round, so their
// records join it. Failures stay queued and never fail the sync.
func (a App) drainUploads(ctx context.Context, db *sql.DB) *ArtifactUploads {
	stored, err := a.pushQueuedArtifacts(ctx, db)
	var queued int
	if e := db.QueryRowContext(ctx, "SELECT count(*) FROM artifact_uploads WHERE state='queued'").Scan(&queued); e != nil && err == nil {
		err = e
	}
	if stored == 0 && queued == 0 && err == nil {
		return nil
	}
	out := &ArtifactUploads{Stored: stored, Queued: queued}
	if err != nil {
		out.Error = Classify(err)
	}
	return out
}

// pushQueuedArtifacts drains every queued upload in the Workspace. It stops at
// the first failure; the rest stay queued.
func (a App) pushQueuedArtifacts(ctx context.Context, db *sql.DB) (int, error) {
	rows, err := db.QueryContext(ctx, `SELECT u.artifact_id, r.project_id FROM artifact_uploads u JOIN records r ON r.id=u.artifact_id WHERE u.state='queued'`)
	if err != nil {
		return 0, err
	}
	type pending struct{ id, project string }
	var queued []pending
	for rows.Next() {
		var p pending
		if err := rows.Scan(&p.id, &p.project); err != nil {
			rows.Close()
			return 0, err
		}
		queued = append(queued, p)
	}
	rows.Close()
	if len(queued) == 0 {
		return 0, nil
	}
	if _, _, found, err := readArtifactStore(ctx, db); err != nil || !found {
		return 0, err
	}
	stored := 0
	for _, p := range queued {
		if err := a.pushArtifact(ctx, db, p.project, p.id); err != nil {
			return stored, err
		}
		stored++
	}
	return stored, nil
}

// fetcher opens the store only when bytes are missing locally.
type fetcher struct {
	app   App
	db    *sql.DB
	store *artifactStore
}

func (f *fetcher) open(ctx context.Context) (*artifactStore, error) {
	if f.store == nil {
		s, err := f.app.openArtifactStore(ctx, f.db)
		if err != nil {
			return nil, err
		}
		f.store = s
	}
	return f.store, nil
}

// object reads a stored blob, decrypting a sealed one.
func (f *fetcher) object(ctx context.Context, key string, encrypted bool) (io.ReadCloser, error) {
	s, err := f.open(ctx)
	if err != nil {
		return nil, err
	}
	body, _, err := s.client.Get(ctx, s.spec.Bucket, key)
	if errors.Is(err, objectstore.ErrNotFound) {
		return nil, Fail("artifact-unavailable", "the object store no longer holds part of this artifact")
	}
	if err != nil {
		return nil, storeFailure(err, "download a blob")
	}
	if !encrypted {
		return body, nil
	}
	identity, err := s.decryptionIdentity(ctx)
	if err != nil {
		body.Close()
		return nil, err
	}
	plain, err := age.Decrypt(body, identity)
	if err != nil {
		body.Close()
		return nil, Fail("artifact-invalid", "an encrypted blob could not be decrypted")
	}
	return readCloser{plain, body}, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

func (f *fetcher) tree(ctx context.Context, row artifactRow) (artifactTree, error) {
	spec := row.spec
	if data, err := f.app.cachedBlob(spec.Tree.SHA256); err == nil {
		return decodeTree(data, spec.Tree, spec.Encrypted && spec.Tree.Object != "")
	}
	if spec.Tree.Object == "" {
		return artifactTree{}, Fail("artifact-unavailable", "the artifact's files are missing from this device's cache")
	}
	body, err := f.object(ctx, spec.Tree.Object, spec.Encrypted)
	if err != nil {
		return artifactTree{}, err
	}
	defer body.Close()
	data, err := io.ReadAll(io.LimitReader(body, artifactTreeLimit+1))
	if err != nil {
		return artifactTree{}, storeFailure(err, "download the tree manifest")
	}
	if digest(data) != spec.Tree.SHA256 {
		return artifactTree{}, Fail("artifact-hash-mismatch", "the stored tree manifest does not match the record")
	}
	tree, err := decodeTree(data, spec.Tree, spec.Encrypted)
	if err != nil {
		return tree, err
	}
	_, err = f.app.cacheData(ctx, f.db, data, "")
	return tree, err
}

// file makes sure one file of a bundle is in the local cache.
func (f *fetcher) file(ctx context.Context, file artifactFile, encrypted bool) error {
	if cached, err := f.app.openCached(file.SHA256, file.Size); err == nil {
		cached.Close()
		return nil
	}
	key := plainBlobKey(file.SHA256)
	if encrypted {
		key = file.Object
	}
	body, err := f.object(ctx, key, encrypted)
	if err != nil {
		return err
	}
	defer body.Close()
	return f.app.cacheReader(ctx, f.db, body, file.Size, file.SHA256, "")
}

// materialize writes a verified copy of the bundle into a new directory.
func (a App) materialize(ctx context.Context, f *fetcher, row artifactRow, dest string) (artifactTree, error) {
	tree, err := f.tree(ctx, row)
	if err != nil {
		return tree, err
	}
	encrypted := row.spec.Encrypted && row.spec.Tree.Object != ""
	if _, err := os.Lstat(dest); err == nil {
		return tree, Fail("output-exists", "the destination already exists: "+dest)
	}
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0700); err != nil {
		return tree, err
	}
	staging, err := os.MkdirTemp(parent, ".ctxferry-pull-*")
	if err != nil {
		return tree, err
	}
	defer os.RemoveAll(staging)
	// Each file is copied right after it is fetched: a bundle larger than the
	// cache evicts its earlier files while later ones download.
	for _, file := range tree.Files {
		if err := f.file(ctx, file, encrypted); err != nil {
			return tree, err
		}
		target := filepath.Join(staging, filepath.FromSlash(file.Path))
		if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
			return tree, err
		}
		in, err := a.openCached(file.SHA256, file.Size)
		if err != nil {
			return tree, err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			err = finishArtifactCopy(in, out, file.Size, file.SHA256)
		}
		in.Close()
		if err != nil {
			return tree, err
		}
	}
	if err := os.Rename(staging, dest); err != nil {
		if _, statErr := os.Lstat(dest); statErr == nil {
			return tree, Fail("output-exists", "the destination already exists: "+dest)
		}
		return tree, err
	}
	return tree, nil
}

type ArtifactPullResult struct {
	Artifact Artifact `json:"artifact"`
	Path     string   `json:"path"`
	Files    int      `json:"files"`
	Bytes    int64    `json:"bytes"`
}

// PullArtifact downloads and verifies a bundle, then writes it into a new
// directory (default: <cwd>/<name>).
func (a App) PullArtifact(ctx context.Context, selector, cwd, ref, to string) (ArtifactPullResult, error) {
	var out ArtifactPullResult
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	projectID := resolution.Project.ID
	rows, err := projectArtifacts(ctx, db, projectID, false)
	if err != nil {
		return out, err
	}
	row, err := resolveArtifactRef(rows, ref)
	if err != nil {
		return out, err
	}
	if to == "" {
		to = row.spec.Name
	}
	if !filepath.IsAbs(to) {
		to = filepath.Join(cwd, to)
	}
	if err := a.outsideDataDir(to); err != nil {
		return out, err
	}
	tree, err := a.materialize(ctx, &fetcher{app: a, db: db}, row, to)
	if err != nil {
		return out, err
	}
	out.Artifact, err = a.readArtifact(ctx, db, projectID, row.env.ID)
	out.Path, out.Files, out.Bytes = to, len(tree.Files), row.spec.Tree.Bytes
	return out, err
}

func (a App) outsideDataDir(target string) error {
	root, err := canonical(a.DataDir)
	if err != nil {
		return err
	}
	dir := filepath.Dir(target)
	for {
		if c, err := canonical(dir); err == nil {
			if contains(root, c) {
				return Fail("invalid-path", "the destination must be outside the application data directory")
			}
			return nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

// ArtifactOpenResult is where to read an artifact: its site URL, or a local
// copy with Markdown rendered to HTML.
type ArtifactOpenResult struct {
	Artifact Artifact `json:"artifact"`
	URL      string   `json:"url,omitempty"`
	Path     string   `json:"path,omitempty"`
}

func (a App) OpenArtifact(ctx context.Context, selector, cwd, ref string, local bool) (ArtifactOpenResult, error) {
	var out ArtifactOpenResult
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	projectID := resolution.Project.ID
	rows, err := projectArtifacts(ctx, db, projectID, false)
	if err != nil {
		return out, err
	}
	row, err := resolveArtifactRef(rows, ref)
	if err != nil {
		return out, err
	}
	if out.Artifact, err = a.readArtifact(ctx, db, projectID, row.env.ID); err != nil {
		return out, err
	}
	if out.Artifact.URL != "" && !local {
		out.URL = out.Artifact.URL
		return out, nil
	}
	dir := filepath.Join(a.artifactRoot(), "open", row.env.ID)
	if _, err := os.Stat(dir); err != nil {
		tree, err := a.materialize(ctx, &fetcher{app: a, db: db}, row, dir)
		if err != nil {
			return out, err
		}
		if err := renderLocalPages(dir, row.env.ID, tree, row.spec, out.Artifact.Run); err != nil {
			return out, err
		}
	}
	out.Path = dir
	if page := localPage(row.spec); page != "" {
		out.Path = filepath.Join(dir, filepath.FromSlash(page))
	}
	return out, nil
}

// localPage is the file to open in a local copy.
func localPage(spec ArtifactSpec) string {
	if spec.Entry == "" {
		return ""
	}
	if strings.HasSuffix(strings.ToLower(spec.Entry), ".md") || strings.HasSuffix(strings.ToLower(spec.Entry), ".markdown") {
		return markdownPage(spec.Entry)
	}
	return spec.Entry
}

// publishLocalRun shares a migrated run once one of its artifacts is stored.
func publishLocalRun(ctx context.Context, c *sql.Conn, id string) error {
	if id == "" {
		return nil
	}
	var raw []byte
	err := c.QueryRowContext(ctx, "SELECT metadata FROM records WHERE id=? AND kind=?", id, runKind).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	r, err := decodeRecord(raw)
	if err != nil || r.Policy.Storage == "shared" {
		return err
	}
	env := r.publishedEnvelope
	env.Policy, env.Revision, env.PreviousRevision = Policy{"shared", "full"}, "", ""
	if err := newRevision(ctx, c, &env); err != nil {
		return err
	}
	return saveEnvelope(ctx, c, env)
}
