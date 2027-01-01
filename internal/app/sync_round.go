package app

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"maps"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

type workspaceFormat struct {
	Format       int    `json:"format"`
	WorkspaceID  string `json:"workspaceId"`
	Epoch        string `json:"epoch"`
	StorageMode  string `json:"storageMode"`
	RestoredFrom string `json:"restoredFrom,omitempty"`
}

// recordPayload is the published payload of a ContextDoc.
type recordPayload struct {
	Name    string          `json:"name"`
	Title   string          `json:"title"`
	Summary *string         `json:"summary,omitempty"`
	Overlay bool            `json:"overlay,omitempty"`
	Body    *objectManifest `json:"body,omitempty"`
}
type objectManifest struct {
	Type   string `json:"type"`
	Size   int    `json:"size"`
	SHA256 string `json:"sha256"`
}
type remoteRecord struct {
	publishedEnvelope
	Data          json.RawMessage   `json:"-"`
	Value         recordPayload     `json:"-"`
	Project       Project           `json:"-"`
	Device        DeviceSummary     `json:"-"`
	Provider      providerRecord    `json:"-"`
	Resource      ResourceSpec      `json:"-"`
	SecretBinding SecretBindingSpec `json:"-"`
	ArtifactStore ArtifactStoreSpec `json:"-"`
	Run           RunSpec           `json:"-"`
	Artifact      ArtifactSpec      `json:"-"`
	// legacyProject marks a Project record published before ADR 0002, and
	// legacyEnv one published before ADR 0003.
	legacyProject bool
	legacyEnv     bool
	SkillPin      SkillPackage       `json:"-"`
	SkillGroup    SkillGroup         `json:"-"`
	Plugin        SharedPlugin       `json:"-"`
	PluginScope   pluginScopePayload `json:"-"`
}

// publishedObjectPaths are the Git objects a record needs. Artifact bytes
// never enter Git (ADR 0005).
func (r remoteRecord) publishedObjectPaths() []string {
	if r.Value.Body != nil {
		return []string{"objects/" + r.Value.Body.SHA256}
	}
	return append(r.skillObjects(), r.pluginObjects()...)
}

func strictJSON(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		if strings.HasPrefix(err.Error(), "json: unknown field ") {
			return Fail("unsupported-schema", "unknown catalog field")
		}
		return Fail("incomplete", "malformed or partial catalog JSON")
	}
	if d.Decode(new(any)) != io.EOF {
		return Fail("incomplete", "malformed or partial catalog JSON")
	}
	return nil
}
func recordPath(id string) string {
	return "records/" + strings.ReplaceAll(id, "-", "")[:2] + "/" + id + ".json"
}
func validUUID(id string) bool { u, e := uuid.Parse(id); return e == nil && u.String() == id }
func decodeRecord(b []byte) (remoteRecord, error) {
	var r remoteRecord
	fields, err := objectFields(b)
	if err != nil {
		return r, Fail("incomplete", "invalid catalog record envelope")
	}
	seen := make(map[string]bool, len(fields))
	for field := range fields {
		key := strings.ToLower(field)
		if seen[key] {
			return r, Fail("incomplete", "duplicate catalog record envelope field")
		}
		seen[key] = true
	}
	wire := struct {
		*publishedEnvelope
		Payload json.RawMessage `json:"payload"`
	}{publishedEnvelope: &r.publishedEnvelope}
	if err := strictJSON(b, &wire); err != nil {
		return r, err
	}
	if r.SchemaVersion != 1 {
		return r, Fail("unsupported-schema", "unsupported record schema")
	}
	if wire.Payload != nil {
		if err := json.Unmarshal(wire.Payload, &r.Payload); err != nil {
			return r, err
		}
	}
	raw, err := json.Marshal(r.Payload)
	if err != nil {
		return r, err
	}
	r.Data = raw
	if k, ok := lookupKind(r.Kind); ok && k.decode != nil {
		return r, k.decode(&r, wire.Payload, fields)
	}
	return r, strictJSON(raw, &r.Value)
}
func validateSnapshot(files map[string][]byte, wid, epoch string) (workspaceFormat, map[string]remoteRecord, error) {
	var w workspaceFormat
	records := map[string]remoteRecord{}
	invalid := func() (workspaceFormat, map[string]remoteRecord, error) {
		return w, nil, Fail("incomplete", "catalog hash or reference validation failed")
	}
	if err := strictJSON(files["workspace.json"], &w); err != nil {
		return w, nil, err
	}
	if w.Format != 1 {
		return w, nil, Fail("unsupported-schema", "unsupported workspace format")
	}
	if !validUUID(w.WorkspaceID) || !validUUID(w.Epoch) || w.StorageMode != "plaintext" || w.RestoredFrom != "" && !validCommitID(w.RestoredFrom) || wid != "" && w.WorkspaceID != wid || epoch != "" && w.Epoch != epoch {
		return invalid()
	}
	if len(files["README.md"]) == 0 {
		return invalid()
	}
	dropRetiredRecords(files)
	unique := map[string]bool{}
	ordinaryObjects := map[string]bool{}
	check := &snapshotCheck{workspace: w, files: files}
	for path, b := range files {
		if path == "workspace.json" || path == "README.md" {
			continue
		}
		if strings.HasPrefix(path, "objects/") {
			if len(path) != 72 || digest(b) != strings.TrimPrefix(path, "objects/") || len(b) > legacyObjectLimit {
				return invalid()
			}
			continue
		}
		if !strings.HasPrefix(path, "records/") || len(b) > MetadataLimit {
			return invalid()
		}
		r, err := decodeRecord(b)
		kind, known := lookupKind(r.Kind)
		if err != nil {
			if known && kind.detailedDecodeErrors && Classify(err).Code != "unsupported-schema" {
				return w, nil, Fail("incomplete", "invalid "+r.Kind+" record: "+Classify(err).Message)
			}
			return w, nil, err
		}
		if r.SchemaVersion != 1 {
			return w, nil, Fail("unsupported-schema", "unsupported record schema")
		}
		if !validUUID(r.ID) || path != recordPath(r.ID) || r.WorkspaceID != w.WorkspaceID || !validUUID(r.Revision) || !validUUID(r.OperationID) || !validUUID(r.Provenance.DeviceID) || r.PreviousRevision != "" && !validUUID(r.PreviousRevision) || r.Policy.Storage != "shared" || !validPolicy(r.Policy) {
			return invalid()
		}
		if _, err = time.Parse(time.RFC3339Nano, r.Provenance.UpdatedAt); err != nil {
			return invalid()
		}
		if !known {
			return w, nil, Fail("unsupported-schema", "unsupported catalog record kind")
		}
		if err := kind.validate(r, check); err != nil {
			return w, nil, err
		}
		if key := uniquenessKey(r); key != "" && !r.Deleted {
			if unique[key] {
				return invalid()
			}
			unique[key] = true
		}
		for _, path := range r.publishedObjectPaths() {
			ordinaryObjects[path] = true
		}
		records[r.ID] = r
	}
	// Objects no record references are payloads published before ADR 0005;
	// the next publication prunes them.
	var ordinaryBytes, legacyBytes int
	for path, b := range files {
		if strings.HasPrefix(path, "objects/") && !ordinaryObjects[path] {
			legacyBytes += len(b)
			continue
		}
		if strings.HasPrefix(path, "objects/") && len(b) > BodyLimit {
			return invalid()
		}
		ordinaryBytes += len(b)
	}
	if ordinaryBytes > 64*BodyLimit || legacyBytes > legacyObjectBudget {
		return w, nil, Fail("size-limit", "catalog exceeds staging limit")
	}
	for _, r := range records {
		if r.Deleted {
			continue
		}
		if r.Scope.Kind == "project" && !liveRecord(records, r.Scope.ID, "project") {
			return invalid()
		}
		if k, _ := lookupKind(r.Kind); k.references != nil && !k.references(r, records) {
			return invalid()
		}
	}
	return w, records, nil
}

// dropRetiredRecords removes records of kinds ADR 0002 retired, so they
// leave the published snapshot at the next publication.
func dropRetiredRecords(files map[string][]byte) {
	for path, b := range files {
		if retiredRecord(path, b) {
			delete(files, path)
		}
	}
}

// retiredRecords reports a snapshot that still holds records of retired kinds.
// Only a device's local migration can fold them (repository remotes, membership
// subdirectories, Task credential mappings) into Projects and Profiles: a
// device that already has the catalog migrates it and publishes the result,
// so a new device must not join from the unconverted snapshot.
func retiredRecords(files map[string][]byte) bool {
	for path, b := range files {
		if retiredRecord(path, b) {
			return true
		}
	}
	return false
}

// legacyChangesCovered reports whether every retired record (repository
// remotes, membership subdirectories, Task credential requirements and
// configuration) is the same in head as in base. Only a local migration can
// convert those, and snapshot decoding drops them, so a change to them since
// base would be lost.
func legacyChangesCovered(base, head map[string][]byte) bool {
	for _, files := range []map[string][]byte{base, head} {
		for path, b := range files {
			if retiredRecord(path, b) && !bytes.Equal(base[path], head[path]) {
				return false
			}
		}
	}
	return true
}

func retiredRecord(path string, b []byte) bool {
	if !strings.HasPrefix(path, "records/") {
		return false
	}
	if retiredArtifactRecord(b) {
		return true
	}
	var head struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(b, &head) == nil && slices.Contains(retiredKinds, head.Kind)
}

type snapshotBlob struct {
	path string
	oid  string
	size int
}

func readSnapshot(ctx context.Context, dir, head string) (map[string][]byte, error) {
	listing, err := syncGitRaw(ctx, dir, nil, "ls-tree", "-r", "-l", "-z", head)
	if err != nil {
		return nil, err
	}
	if listing == "" || !strings.HasSuffix(listing, "\x00") {
		return nil, Fail("incomplete", "partial Git tree listing")
	}
	var blobs []snapshotBlob
	var total int
	for line := range strings.SplitSeq(strings.TrimSuffix(listing, "\x00"), "\x00") {
		header, path, found := strings.Cut(line, "\t")
		meta := strings.Fields(header)
		if !found || len(meta) != 4 || meta[0] != "100644" || meta[1] != "blob" || !validCommitID(meta[2]) {
			return nil, Fail("incomplete", "catalog requires regular files")
		}
		n, err := strconv.Atoi(meta[3])
		if err != nil || n < 0 {
			return nil, Fail("incomplete", "catalog blob size is missing or invalid")
		}
		limit := BodyLimit
		if strings.HasPrefix(path, "objects/") {
			limit = legacyObjectLimit
		}
		if n > limit {
			return nil, Fail("size-limit", "catalog file exceeds limits")
		}
		total += n
		if total > legacyObjectBudget+64*BodyLimit {
			return nil, Fail("size-limit", "catalog exceeds staging limit")
		}
		blobs = append(blobs, snapshotBlob{path: path, oid: meta[2], size: n})
	}
	files := make(map[string][]byte, len(blobs))
	// Git process startup is particularly expensive on Windows. Batch small
	// blobs together while bounding the temporary cat-file output.
	const batchLimit = 16 << 20
	for len(blobs) > 0 {
		var batchBytes, count int
		var input strings.Builder
		for _, blob := range blobs {
			batchBytes += blob.size + 100 // Include the batch response header.
			if batchBytes > batchLimit {
				break
			}
			input.WriteString(blob.oid)
			input.WriteByte('\n')
			count++
		}
		out, err := syncGitRaw(ctx, dir, []byte(input.String()), "cat-file", "--batch")
		if err != nil {
			return nil, err
		}
		for _, blob := range blobs[:count] {
			header, data, found := strings.Cut(out, "\n")
			if !found || header != blob.oid+" blob "+strconv.Itoa(blob.size) ||
				len(data) <= blob.size || data[blob.size] != '\n' {
				return nil, Fail("incomplete", "partial or invalid Git blob")
			}
			if _, exists := files[blob.path]; exists {
				return nil, Fail("incomplete", "duplicate Git snapshot path")
			}
			files[blob.path] = []byte(data[:blob.size])
			out = data[blob.size+1:]
		}
		if out != "" {
			return nil, Fail("incomplete", "unexpected Git blob data")
		}
		blobs = blobs[count:]
	}
	return files, nil
}
func baselineRecords(ctx context.Context, c *sql.Conn) (map[string][]byte, error) {
	return readBaseline(ctx, c, "SELECT path,data FROM sync_baselines WHERE path LIKE 'records/%'")
}

func baselineFiles(ctx context.Context, c *sql.Conn) (map[string][]byte, error) {
	return readBaseline(ctx, c, "SELECT path,data FROM sync_baselines")
}

func readBaseline(ctx context.Context, c *sql.Conn, query string) (map[string][]byte, error) {
	files := map[string][]byte{}
	rows, err := c.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var b []byte
		if err = rows.Scan(&p, &b); err != nil {
			return nil, err
		}
		files[p] = b
	}
	return files, rows.Err()
}

// Queue a complete desired record against its original published base in the same local transaction.
func queueChanges(ctx context.Context, c *sql.Conn) error {
	var conf SyncConfig
	err := c.QueryRowContext(ctx, "SELECT remote,workspace_id,branch,identity FROM sync_config WHERE singleton=1").Scan(&conf.Remote, &conf.WorkspaceID, &conf.Branch, &conf.Identity)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	var pending, epoch, head string
	if err = c.QueryRowContext(ctx, "SELECT pending,epoch,confirmed_head FROM sync_state").Scan(&pending, &epoch, &head); err != nil {
		return err
	}
	if pending != "" {
		return Fail("push-pending", "reconcile the pending push before editing shared catalog")
	}
	base, err := baselineRecords(ctx, c)
	if err != nil {
		return err
	}
	var hasBaseline bool
	if err := c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sync_baselines)").Scan(&hasBaseline); err != nil {
		return err
	}
	if head != "" && !hasBaseline {
		return Fail("sync-required", "run sync once to upgrade the published baseline before editing")
	}
	files, _, err := exportConn(ctx, c, conf)
	if err != nil {
		return err
	}
	// Withdraw unpublished records that the user reclassified as local-only.
	pendingRows, err := c.QueryContext(ctx, "SELECT id FROM sync_outbox WHERE base IS NULL OR length(base)=0")
	if err != nil {
		return err
	}
	withdrawn := []string{}
	for pendingRows.Next() {
		var id string
		if err = pendingRows.Scan(&id); err != nil {
			pendingRows.Close()
			return err
		}
		if files[recordPath(id)] == nil {
			withdrawn = append(withdrawn, id)
		}
	}
	err = pendingRows.Err()
	pendingRows.Close()
	if err != nil {
		return err
	}
	for _, id := range withdrawn {
		if _, err = c.ExecContext(ctx, "DELETE FROM sync_outbox WHERE id=?", id); err != nil {
			return err
		}
	}
	for path, old := range base {
		if strings.HasPrefix(path, "records/") && files[path] == nil && len(old) > 0 {
			return Fail("published-policy-change", "published shared records require explicit deletion before changing storage")
		}
	}
	for path, b := range files {
		if !strings.HasPrefix(path, "records/") {
			continue
		}
		r, err := decodeRecord(b)
		if err != nil {
			return err
		}
		var active int
		if err = c.QueryRowContext(ctx, "SELECT count(*) FROM sync_conflicts WHERE id=? AND active=1", r.ID).Scan(&active); err != nil {
			return err
		}
		if active > 0 {
			continue
		}
		old := base[path]
		if len(old) > 0 {
			prior, err := decodeRecord(old)
			if err != nil {
				return err
			}
			if prior.Revision == r.Revision {
				if _, err = c.ExecContext(ctx, "DELETE FROM sync_outbox WHERE id=?", r.ID); err != nil {
					return err
				}
				continue
			}
		}
		if _, err = c.ExecContext(ctx, "INSERT INTO sync_outbox(id,base,proposed,operation_id,epoch) VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET proposed=excluded.proposed,operation_id=excluded.operation_id", r.ID, old, b, r.OperationID, epoch); err != nil {
			return err
		}
	}
	return nil
}
func saveBaseline(ctx context.Context, c *sql.Conn, files map[string][]byte, head string, clear bool) error {
	rows, err := c.QueryContext(ctx, "SELECT path FROM sync_baselines")
	if err != nil {
		return err
	}
	var removed []string
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			rows.Close()
			return err
		}
		if _, exists := files[path]; !exists {
			removed = append(removed, path)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, path := range removed {
		if _, err := c.ExecContext(ctx, "DELETE FROM sync_baselines WHERE path=?", path); err != nil {
			return err
		}
	}
	for path, b := range files {
		if _, err := c.ExecContext(ctx, `INSERT INTO sync_baselines VALUES(?,COALESCE(?,X'')) ON CONFLICT(path)
			DO UPDATE SET data=excluded.data WHERE sync_baselines.data IS NOT excluded.data`, path, b); err != nil {
			return err
		}
	}
	if clear {
		if _, err := c.ExecContext(ctx, "DELETE FROM sync_outbox"); err != nil {
			return err
		}
	}
	_, err = c.ExecContext(ctx, "UPDATE sync_state SET confirmed_head=?,pending='',last_sync_at=?,outcome='synced' WHERE singleton=1", head, now())
	return err
}
func installSnapshot(ctx context.Context, c *sql.Conn, files map[string][]byte, records map[string]remoteRecord) error {
	var err error
	records, err = installableRecords(ctx, c, records)
	if err != nil {
		return err
	}
	for _, kind := range recordKinds {
		for id, r := range records {
			if r.Kind != kind.name {
				continue
			}
			if r.Deleted {
				b, _ := json.Marshal(r.publishedEnvelope)
				if _, err := c.ExecContext(ctx, "INSERT INTO sync_tombstones VALUES(?,?) ON CONFLICT(id) DO UPDATE SET data=excluded.data", id, b); err != nil {
					return err
				}
			} else {
				if _, err := c.ExecContext(ctx, "DELETE FROM sync_tombstones WHERE id=?", id); err != nil {
					return err
				}
			}
			if err := kind.install(ctx, c, files, r); err != nil {
				return err
			}
			if kind.exportIdentity {
				b, _ := json.Marshal(r.Payload)
				if _, err = c.ExecContext(ctx, "INSERT INTO export_identities VALUES(?,?,?,?,?) ON CONFLICT(id) DO UPDATE SET revision=excluded.revision,operation_id=excluded.operation_id,fingerprint=excluded.fingerprint,previous_revision=excluded.previous_revision", id, r.Revision, r.OperationID, digest(b), r.PreviousRevision); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func (a App) Join(ctx context.Context, remote, branch string, subscriptions []string, all bool) (SyncResult, error) {
	r := SyncResult{Boundary: plaintextBoundary, State: "pending"}
	remote, _, err := syncRemote(remote)
	if err != nil {
		return r, err
	}
	if branch == "" || strings.HasPrefix(branch, "-") {
		return r, Fail("usage", "invalid sync branch")
	}
	db, err := store.Open(ctx, a.DataDir, true)
	if err != nil {
		return r, err
	}
	defer db.Close()
	finish, err := a.syncPublication(ctx)
	if err != nil {
		return r, err
	}
	defer finish()
	var count int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM workspace").Scan(&count); err != nil {
		return r, err
	}
	if count != 0 {
		return r, Fail("already-initialized", "join requires a fresh application data directory")
	}
	dir, err := a.managedGit(ctx)
	if err != nil {
		return r, err
	}
	if _, err = syncGit(ctx, dir, nil, "check-ref-format", "refs/heads/"+branch); err != nil {
		return r, Fail("usage", "invalid sync branch")
	}
	conf := SyncConfig{Remote: remote, Branch: branch}
	backend, err := a.openSyncBackend(ctx)
	if err != nil {
		return r, err
	}
	check := backend.Check(ctx, conf)
	r.Check = &check
	if !check.GitReachable || check.Privacy != "private" {
		return r, Fail("privacy-unconfirmed", "join requires reachable Git and confirmed private repository identity")
	}
	conf.Identity = check.Identity
	head, files, err := backend.Fetch(ctx, conf)
	if err != nil {
		return r, err
	}
	if retiredRecords(files) {
		return r, Fail("migration-required", "the Workspace was last published by an earlier CtxFerry version; upgrade a device that already has it and sync once, then join")
	}
	w, records, err := validateSnapshot(files, "", "")
	if err != nil {
		return r, err
	}
	conf.WorkspaceID = w.WorkspaceID
	selected := map[string]bool{}
	for _, selector := range subscriptions {
		found := false
		for id, r := range records {
			if r.Kind == "project" && !r.Deleted && (id == selector || r.Project.Slug == selector) {
				selected[id] = true
				found = true
			}
		}
		if !found {
			return r, Fail("project-not-found", "subscription project was not found")
		}
	}
	history, err := backend.History(ctx, head)
	if err != nil {
		return r, err
	}
	r.History = syncHistory(history)
	release, err := a.syncOwner(ctx)
	if err != nil {
		return r, err
	}
	defer release()
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		var n int
		if err := c.QueryRowContext(ctx, "SELECT count(*) FROM workspace").Scan(&n); err != nil {
			return err
		}
		if n != 0 {
			return Fail("already-initialized", "workspace already initialized")
		}
		stamp := now()
		name, _ := os.Hostname()
		if _, err := c.ExecContext(ctx, "INSERT INTO workspace VALUES(1,?,?)", w.WorkspaceID, stamp); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,?,?,?,?,?)", uuid.NewString(), name, runtime.GOOS, runtime.GOARCH, stamp); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO sync_state(singleton,epoch) VALUES(1,?)", w.Epoch); err != nil {
			return err
		}
		if _, err := c.ExecContext(ctx, "INSERT INTO sync_config(singleton,remote,workspace_id,branch,identity) VALUES(1,?,?,?,?)", remote, w.WorkspaceID, branch, conf.Identity); err != nil {
			return err
		}
		if err := installSnapshot(ctx, c, files, records); err != nil {
			return err
		}
		for id, r := range records {
			if r.Kind == "project" {
				if _, err := c.ExecContext(ctx, "INSERT INTO project_subscriptions VALUES(?,?)", id, all || selected[id]); err != nil {
					return err
				}
			}
		}
		if err := reindex(ctx, c); err != nil {
			return err
		}
		if err := saveSyncHistory(ctx, c, history); err != nil {
			return err
		}
		if err := saveBaseline(ctx, c, files, head, true); err != nil {
			return err
		}
		if err := markSyncSuccess(ctx, c); err != nil {
			return err
		}
		// Publish this device's summary with the next sync.
		device, err := readDevice(ctx, c)
		if err != nil {
			return err
		}
		if err := saveDeviceSummary(ctx, c, device); err != nil {
			return err
		}
		return queueChanges(ctx, c)
	})
	r.Config = &conf
	r.Hint = autoSyncHint
	r.Head = head
	r.State = "synced"
	return r, err
}
func fetchSnapshot(ctx context.Context, dir string, c SyncConfig) (string, map[string][]byte, error) {
	_, remote := syncEndpoints(c.Remote)
	if _, err := syncGit(ctx, dir, nil, "fetch", "--no-tags", "--no-recurse-submodules", "--", remote, "refs/heads/"+c.Branch); err != nil {
		return "", nil, err
	}
	head, err := syncGit(ctx, dir, nil, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return "", nil, err
	}
	files, err := readSnapshot(ctx, dir, head)
	return head, files, err
}

func (a App) syncRound(ctx context.Context, db *sql.DB, work syncWork, covered *int64) (result SyncResult, err error) {
	result = SyncResult{Boundary: plaintextBoundary, State: "pending"}

	finish, err := a.syncPublication(ctx)
	for work.requested && err != nil && Classify(err).Code == "sync-busy" && ctx.Err() == nil {
		finish, err = a.syncPublication(ctx)
	}
	if err != nil {
		return result, err
	}
	defer finish()

	// The driver serializes network rounds. Only take the catalog owner
	// after fetching, then read the latest local state under that lock.
	var release func()
	defer func() {
		if release != nil {
			defer release()
		}
		// Include requests received during the fetch, but never a request made
		// after a later local edit could have committed.
		if e := db.QueryRowContext(ctx, "SELECT requested FROM sync_progress").Scan(covered); e != nil && err == nil {
			err = e
		}
		if err != nil {
			persistSyncFailure(db, err)
		}
	}()
	conf, err := loadSync(ctx, db)
	if err != nil {
		return result, err
	}
	result.Config = &conf
	backend, err := a.openSyncBackend(ctx)
	if err != nil {
		return result, err
	}
	check := backend.Privacy(ctx, conf)
	result.Check = &check
	if check.Privacy != "private" {
		code := check.Failure
		if code == "" {
			code = "privacy-unconfirmed"
		}
		return result, Fail(code, "authenticated private repository identity could not be confirmed")
	}
	head, remote, err := backend.Fetch(ctx, conf)
	if err != nil {
		return result, err
	}
	release, err = a.lockFetchedRound(ctx, db, work)
	if err != nil {
		return result, err
	}
	current, err := loadSync(ctx, db)
	if err != nil {
		return result, err
	}
	if current != conf {
		return result, Fail("sync-busy", "sync configuration changed during fetch")
	}
	var epoch, confirmed, pending string
	var previousHistory sql.NullInt64
	if err = db.QueryRowContext(ctx, "SELECT epoch,confirmed_head,pending,history_bytes FROM sync_state").Scan(&epoch, &confirmed, &pending, &previousHistory); err != nil {
		return result, err
	}

	// A snapshot from a client before ADR 0002 is republished without its
	// retired records even when nothing else changed, so new devices can join.
	retired := retiredRecords(remote)
	var fetched map[string][]byte
	if retired {
		// validateSnapshot drops retired records from remote; the legacy
		// coverage check below needs them.
		fetched = maps.Clone(remote)
	}
	workspace, records, err := validateSnapshot(remote, conf.WorkspaceID, "")
	if err != nil {
		return result, err
	}
	if confirmed == "" {
		return result, Fail("initialization-required", "use explicit sync init for first publication")
	}
	extends, err := backend.Ancestor(ctx, confirmed, head)
	if err != nil {
		return result, err
	}
	if !extends {
		return result, Fail("history-rewritten", "remote head no longer extends confirmed history")
	}
	if retired && head != confirmed {
		// This device's upgrade folded only the legacy records it had at
		// its confirmed head; a client before ADR 0002 published after it.
		base, err := backend.Snapshot(ctx, confirmed)
		if err != nil {
			return result, err
		}
		if !legacyChangesCovered(base, fetched) {
			return result, Fail("migration-required", "a device running an earlier CtxFerry version published records this version retired (such as configuration) after this device last synced; upgrade that device and sync it first")
		}
	}
	epochChanged := workspace.Epoch != epoch
	if epochChanged {
		if workspace.RestoredFrom == "" {
			return result, Fail("incomplete", "workspace epoch changed without a restore marker")
		}
		extends, err := backend.Ancestor(ctx, workspace.RestoredFrom, head)
		if err != nil {
			return result, err
		}
		if !extends {
			return result, Fail("incomplete", "workspace restore source is outside published history")
		}
	}
	history := previousHistory.Int64
	if !previousHistory.Valid || confirmed != head {
		history, err = backend.History(ctx, head)
		if err != nil {
			return result, err
		}
	} else {
		history = syncHistorySize(history)
	}
	result.History = syncHistory(history)
	result.Epoch = workspace.Epoch
	refreshOutbox := true
	if pending != "" {
		var attempt pendingPush
		if json.Unmarshal([]byte(pending), &attempt) != nil || attempt.ExpectedHead == "" || attempt.RestoredFrom == "" && attempt.Epoch != epoch {
			return result, Fail("push-pending", "pending initialization requires its explicit preview retry")
		}
		accepted, e := backend.Ancestor(ctx, attempt.Candidate, head)
		if e != nil {
			return result, e
		}
		if accepted && !epochChanged && attempt.RestoredFrom == "" {
			candidateFiles, e := backend.Snapshot(ctx, attempt.Candidate)
			if e != nil {
				return result, e
			}
			if _, _, e := validateSnapshot(candidateFiles, conf.WorkspaceID, epoch); e != nil {
				return result, e
			}
			err = store.Write(ctx, db, func(c *sql.Conn) error {
				if e := saveBaseline(ctx, c, candidateFiles, attempt.Candidate, false); e != nil {
					return e
				}
				if _, e := c.ExecContext(ctx, "UPDATE sync_state SET history_bytes=NULL"); e != nil {
					return e
				}
				for _, id := range attempt.OperationIDs {
					if _, e := c.ExecContext(ctx, "DELETE FROM sync_outbox WHERE operation_id=?", id); e != nil {
						return e
					}
				}
				return nil
			})
			if err != nil {
				return result, err
			}
		} else if !epochChanged && attempt.RestoredFrom == "" {
			if _, err = db.ExecContext(ctx, "UPDATE sync_state SET pending=''"); err != nil {
				return result, err
			}
		} else {
			// Keep the journal until the new baseline commits. An acknowledged
			// old-generation edit may still have been rolled back by the restore.
			// Shared writes were blocked while the journal was active, so its
			// already persisted outbox can go straight to the planner.
			refreshOutbox = false
		}
	}
	if refreshOutbox {
		// Bootstrap existing schema-4 publishers from their actual confirmed Git snapshot.
		err = store.Write(ctx, db, func(c *sql.Conn) error {
			var hasBaseline bool
			if e := c.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sync_baselines)").Scan(&hasBaseline); e != nil {
				return e
			}
			if !hasBaseline {
				files, e := backend.Snapshot(ctx, confirmed)
				if e != nil {
					return e
				}
				if _, _, e = validateSnapshot(files, conf.WorkspaceID, epoch); e != nil {
					return e
				}
				if e = saveBaseline(ctx, c, files, confirmed, false); e != nil {
					return e
				}
			}
			return queueChanges(ctx, c)
		})
		if err != nil {
			return result, err
		}
	}
	ops := []operation{}
	rows, err := db.QueryContext(ctx, "SELECT id,base,proposed,operation_id FROM sync_outbox ORDER BY id")
	if err != nil {
		return result, err
	}
	for rows.Next() {
		var o operation
		if err = rows.Scan(&o.id, &o.base, &o.proposed, &o.op); err != nil {
			rows.Close()
			return result, err
		}
		ops = append(ops, o)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	local, _, err := exportSnapshot(ctx, db, conf)
	if err != nil {
		return result, err
	}
	merged, selected, conflicts, blocked, err := planOperations(remote, local, ops)
	if err != nil {
		return result, err
	}
	_, mergedRecords, err := validateSnapshot(merged, conf.WorkspaceID, workspace.Epoch)
	if err != nil {
		return result, err
	}
	// Missing records require a tombstone protocol, and identities keep their kind.
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		base, e := baselineRecords(ctx, c)
		if e != nil {
			return e
		}
		for path, b := range base {
			if !strings.HasPrefix(path, "records/") {
				continue
			}
			old, e := decodeRecord(b)
			if e != nil {
				return e
			}
			current, ok := records[old.ID]
			if !ok || current.Kind != old.Kind || current.Scope != old.Scope {
				return Fail("invalid-catalog", "published records cannot disappear or change kind or scope")
			}
			if old.Kind == artifactKind && mustJSON(old.Artifact) != mustJSON(current.Artifact) {
				return Fail("invalid-catalog", "published artifact identity cannot change")
			}
		}
		for id, r := range records {
			var kind, storage string
			var projectID sql.NullString
			e := c.QueryRowContext(ctx, `SELECT kind,project_id,json_extract(metadata,'$.policy.storage') FROM records WHERE id=?`, id).Scan(&kind, &projectID, &storage)
			if e == sql.ErrNoRows {
				continue
			}
			if e != nil {
				return e
			}
			scopeMismatch := projectID.Valid
			if r.Scope.Kind == "project" {
				scopeMismatch = projectID.String != r.Scope.ID
			}
			if storage != "shared" || r.Kind != kind || scopeMismatch {
				return Fail("record-collision", "remote record collides with local work of a different scope, kind or policy")
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	// Preserve all pending overlays while accepting validated unrelated remote changes.
	for _, o := range ops {
		delete(records, o.id)
	}
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		if err := persistConflicts(ctx, c, ops, conflicts, blocked, remote, local, head); err != nil {
			return err
		}
		if err := installSnapshot(ctx, c, remote, records); err != nil {
			return err
		}
		if epochChanged {
			if _, err := c.ExecContext(ctx, "UPDATE sync_state SET epoch=? WHERE singleton=1", workspace.Epoch); err != nil {
				return err
			}
		}
		// Rebuild only operations that passed comparison in the current epoch.
		for _, o := range selected {
			if _, err := c.ExecContext(ctx, "UPDATE sync_outbox SET epoch=? WHERE id=?", workspace.Epoch, o.id); err != nil {
				return err
			}
		}
		if err := saveSyncHistory(ctx, c, history); err != nil {
			return err
		}
		return saveBaseline(ctx, c, remote, head, false)
	})
	if err != nil {
		return result, err
	}
	if len(selected) == 0 && !retired {
		// Held operations stay queued, as a later status read reports.
		result.Head = head
		result.Pending = len(ops)
		result.State = "synced"
		if result.Pending > 0 {
			result.State = "pending"
		}
		if len(conflicts) > 0 {
			result.State = "conflict"
			_, err = db.ExecContext(ctx, "UPDATE sync_state SET outcome='conflict'")
		}
		return result, err
	}
	candidate, err := backend.Stage(ctx, merged, head)
	if err != nil {
		return result, err
	}
	candidateHistory, err := backend.History(ctx, candidate)
	if err != nil {
		return result, err
	}
	attempt := pendingPush{ExpectedHead: head, Candidate: candidate, Epoch: workspace.Epoch}
	for _, o := range selected {
		attempt.OperationIDs = append(attempt.OperationIDs, o.op)
	}
	encoded, _ := json.Marshal(attempt)
	if _, err = db.ExecContext(ctx, "UPDATE sync_state SET pending=?", string(encoded)); err != nil {
		return result, err
	}
	if err = backend.Publish(ctx, conf, attempt); err != nil {
		return result, err
	}
	// Install only acknowledged records, keeping conflicting local working versions.
	for _, o := range ops {
		if !selectedOperation(selected, o.id) {
			delete(mergedRecords, o.id)
		}
	}
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		if err := installSnapshot(ctx, c, merged, mergedRecords); err != nil {
			return err
		}
		if err := saveSyncHistory(ctx, c, candidateHistory); err != nil {
			return err
		}
		if err := saveBaseline(ctx, c, merged, candidate, false); err != nil {
			return err
		}
		for _, o := range selected {
			if _, err := c.ExecContext(ctx, "DELETE FROM sync_outbox WHERE id=? AND operation_id=?", o.id, o.op); err != nil {
				return err
			}
		}
		if len(conflicts) > 0 {
			_, err := c.ExecContext(ctx, "UPDATE sync_state SET outcome='conflict'")
			return err
		}
		return nil
	})
	result.Pending = len(ops) - len(selected)
	result.Head = candidate
	result.History = syncHistory(candidateHistory)
	result.State = "synced"
	if result.Pending > 0 {
		result.State = "pending"
	}
	if len(conflicts) > 0 {
		result.State = "conflict"
	}
	return result, err
}
func (a App) Subscribe(ctx context.Context, selector string, subscribed bool) (map[string]any, error) {
	release, err := a.syncOwner(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	var p Project
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		var e error
		p, e = selectProject(ctx, c, selector)
		if e != nil {
			return e
		}
		if _, e = c.ExecContext(ctx, "INSERT INTO project_subscriptions VALUES(?,?) ON CONFLICT(project_id) DO UPDATE SET subscribed=excluded.subscribed", p.ID, subscribed); e != nil {
			return e
		}
		return reindex(ctx, c)
	})
	if err == nil {
		// Only subscribed Projects' rules have shims; a refresh failure
		// leaves the subscription alone, and shim status shows it.
		_ = a.RefreshShims(ctx)
	}
	return map[string]any{"project": p, "subscribed": subscribed}, err
}

// Existing publishers already retain the confirmed snapshot in managed Git.
func (a App) prepareBaseline(ctx context.Context, db *sql.DB) error {
	var head, pending, epoch string
	err := db.QueryRowContext(ctx, "SELECT confirmed_head,pending,epoch FROM sync_state").Scan(&head, &pending, &epoch)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if head == "" || pending != "" {
		return nil
	}
	var count int
	if err = db.QueryRowContext(ctx, "SELECT count(*) FROM sync_baselines").Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	conf, err := loadSync(ctx, db)
	if err != nil {
		return err
	}
	dir, err := a.managedGit(ctx)
	if err != nil {
		return err
	}
	files, err := readSnapshot(ctx, dir, head)
	if err != nil {
		return err
	}
	if _, _, err = validateSnapshot(files, conf.WorkspaceID, epoch); err != nil {
		return err
	}
	return store.Write(ctx, db, func(c *sql.Conn) error {
		for path, b := range files {
			if _, err := c.ExecContext(ctx, "INSERT INTO sync_baselines VALUES(?,COALESCE(?,X''))", path, b); err != nil {
				return err
			}
		}
		return nil
	})
}
