package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/google/uuid"
)

// ADR 0005: artifact bytes live in the Workspace's object store (Cloudflare
// R2); Git carries only these small, immutable records.
const (
	artifactKind      = "artifact"
	runKind           = "run"
	artifactStoreKind = "artifact-store"
)

// Artifact kinds select hosting and retention defaults.
const (
	ArtifactReport  = "report"
	ArtifactResult  = "result"
	ArtifactTrace   = "trace"
	ArtifactFixture = "fixture"
)

var artifactKinds = []string{ArtifactReport, ArtifactResult, ArtifactTrace, ArtifactFixture}

// artifactName names a series of artifact versions within a Project.
var artifactName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// RunSpec is the published provenance of one execution.
type RunSpec struct {
	Label      string   `json:"label,omitempty"`
	Summary    string   `json:"summary,omitempty"`
	Command    []string `json:"command"`
	ExitCode   *int     `json:"exitCode,omitempty"`
	Variant    string   `json:"variant,omitempty"`
	Uses       []string `json:"uses,omitempty"`
	Inputs     []string `json:"inputs,omitempty"`
	Revision   string   `json:"revision,omitempty"`
	Branch     string   `json:"branch,omitempty"`
	Dirty      bool     `json:"dirty,omitempty"`
	StartedAt  string   `json:"startedAt"`
	FinishedAt string   `json:"finishedAt"`
	DeviceID   string   `json:"deviceId"`
	OS         string   `json:"os"`
	Arch       string   `json:"arch"`
}

// ArtifactTreeRef identifies a bundle's tree manifest. SHA256 is the hash of
// the plaintext manifest; Object is its key in the blob bucket, set once the
// bundle is stored.
type ArtifactTreeRef struct {
	SHA256 string `json:"sha256"`
	Object string `json:"object,omitempty"`
	Files  int    `json:"files"`
	Bytes  int64  `json:"bytes"`
}

// ArtifactSpec is the published description of one immutable bundle.
type ArtifactSpec struct {
	Kind      string          `json:"kind"`
	Name      string          `json:"name"`
	Summary   string          `json:"summary,omitempty"`
	RunID     string          `json:"runId,omitempty"`
	Entry     string          `json:"entry,omitempty"`
	Tree      ArtifactTreeRef `json:"tree"`
	Encrypted bool            `json:"encrypted,omitempty"`
	// Site is the path of the bundle's page below the site URL.
	Site      string `json:"site,omitempty"`
	CreatedAt string `json:"createdAt"`
	DeviceID  string `json:"deviceId"`
}

// artifactTree is the manifest stored as a blob: every file of a bundle.
type artifactTree struct {
	Format int            `json:"format"`
	Files  []artifactFile `json:"files"`
}

type artifactFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
	Type   string `json:"type"`
	// Object is the encrypted blob's key; plaintext blobs are addressed by SHA256.
	Object string `json:"object,omitempty"`
}

func plainBlobKey(hash string) string { return "blobs/sha256/" + hash[:2] + "/" + hash }

var blobKeyPattern = regexp.MustCompile(`^blobs/(sha256|age)/([0-9a-f]{2})/([0-9a-f]{64})$`)

func validBlobKey(key string) bool {
	m := blobKeyPattern.FindStringSubmatch(key)
	return m != nil && strings.HasPrefix(m[3], m[2])
}

func validRunSpec(r RunSpec) bool {
	if len(r.Command) == 0 || len(r.Command) > 4096 || r.Command[0] == "" || !validUUID(r.DeviceID) || !fieldText(r.OS) || !fieldText(r.Arch) ||
		!validTimestamp(r.StartedAt) || !validTimestamp(r.FinishedAt) || !plainText(r.Label, 200) || !plainText(r.Summary, 4096) ||
		r.Variant != "" && !fieldText(r.Variant) || r.Branch != "" && !fieldText(r.Branch) || r.Revision != "" && !commitHash.MatchString(r.Revision) {
		return false
	}
	for _, arg := range r.Command {
		if !plainText(arg, 4096) {
			return false
		}
	}
	for _, use := range r.Uses {
		if !fieldText(use) {
			return false
		}
	}
	for _, id := range r.Inputs {
		if !validUUID(id) {
			return false
		}
	}
	return true
}

var commitHash = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// validArtifactSpec checks a record. A shared record must name its stored tree.
func validArtifactSpec(id string, a ArtifactSpec, shared bool) bool {
	if !slices.Contains(artifactKinds, a.Kind) || !artifactName.MatchString(a.Name) || !plainText(a.Summary, 1024) ||
		a.RunID != "" && !validUUID(a.RunID) || a.Entry != "" && !portablePath(a.Entry) || !validArtifactHash(a.Tree.SHA256) ||
		a.Tree.Files < 1 || a.Tree.Bytes < 0 || !validTimestamp(a.CreatedAt) || !validUUID(a.DeviceID) {
		return false
	}
	if a.Tree.Object != "" && !validBlobKey(a.Tree.Object) || shared && a.Tree.Object == "" {
		return false
	}
	if a.Tree.Object != "" && a.Encrypted != strings.HasPrefix(a.Tree.Object, "blobs/age/") {
		return false
	}
	if a.Site != "" && (a.Encrypted || !strings.HasPrefix(a.Site, "r/"+id+"/") || !portablePath(a.Site)) {
		return false
	}
	return true
}

func validTree(t artifactTree, want ArtifactTreeRef, encrypted bool) bool {
	if t.Format != 1 || len(t.Files) != want.Files {
		return false
	}
	var total int64
	seen := map[string]bool{}
	for _, f := range t.Files {
		if !portablePath(f.Path) || seen[strings.ToLower(f.Path)] || f.Size < 0 || !validArtifactHash(f.SHA256) || !fieldText(f.Type) {
			return false
		}
		if encrypted != (f.Object != "") || f.Object != "" && (!validBlobKey(f.Object) || !strings.HasPrefix(f.Object, "blobs/age/")) {
			return false
		}
		seen[strings.ToLower(f.Path)] = true
		total += f.Size
	}
	return total == want.Bytes
}

// retiredArtifactRecord reports an artifact record published before ADR
// 0005. Its payload carries the file directly instead of a tree.
func retiredArtifactRecord(b []byte) bool {
	var head struct {
		Kind    string                     `json:"kind"`
		Payload map[string]json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(b, &head) != nil || head.Kind != artifactKind {
		return false
	}
	_, tree := head.Payload["tree"]
	return !tree
}

func artifactStoreID(workspace string) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte("ctxferry/artifact-store/"+workspace)).String()
}

// Artifact is one bundle as this device sees it.
type Artifact struct {
	ID string `json:"id"`
	ArtifactSpec
	ProjectID string `json:"projectId"`
	// State is local (kept on this device), queued (waiting to upload),
	// stored (in the object store) or deleted.
	State    string `json:"state"`
	Error    string `json:"error,omitempty"`
	URL      string `json:"url,omitempty"`
	Device   string `json:"device,omitempty"`
	Revision string `json:"revision"`
	Run      *Run   `json:"run,omitempty"`
}

// Run is one recorded execution.
type Run struct {
	ID string `json:"id"`
	RunSpec
	ProjectID string `json:"projectId"`
	Device    string `json:"device,omitempty"`
	// LocalOnly marks a run record kept on this device, as a migrated
	// registration's run is. Uploading one of its artifacts shares it.
	LocalOnly bool `json:"localOnly,omitempty"`
}

type artifactRow struct {
	env    publishedEnvelope
	spec   ArtifactSpec
	state  string
	err    string
	device string
}

// projectArtifacts reads the Project's artifact records newest first,
// including deleted ones when all is set.
func projectArtifacts(ctx context.Context, q projectReader, projectID string, all bool) ([]artifactRow, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.metadata, coalesce(u.state,''), coalesce(u.error,''), coalesce(d.name,'')
		FROM records r LEFT JOIN artifact_uploads u ON u.artifact_id=r.id
		LEFT JOIN devices d ON d.id=json_extract(r.metadata,'$.payload.deviceId')
		WHERE r.kind=? AND r.project_id=?`, artifactKind, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []artifactRow
	for rows.Next() {
		var raw []byte
		var row artifactRow
		if err := rows.Scan(&raw, &row.state, &row.err, &row.device); err != nil {
			return nil, err
		}
		r, err := decodeRecord(raw)
		if err != nil {
			return nil, err
		}
		if r.Deleted && !all {
			continue
		}
		row.env, row.spec = r.publishedEnvelope, r.Artifact
		switch {
		case r.Deleted:
			row.state = "deleted"
		case row.state == "":
			row.state = "stored"
		}
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].spec.CreatedAt != out[j].spec.CreatedAt {
			return out[i].spec.CreatedAt > out[j].spec.CreatedAt
		}
		return out[i].env.ID > out[j].env.ID
	})
	return out, nil
}

func projectRuns(ctx context.Context, q projectReader, projectID string) (map[string]Run, error) {
	rows, err := q.QueryContext(ctx, `SELECT r.metadata, coalesce(d.name,'') FROM records r
		LEFT JOIN devices d ON d.id=json_extract(r.metadata,'$.payload.deviceId')
		WHERE r.kind=? AND r.project_id=? AND coalesce(json_extract(r.metadata,'$.deleted'),0)=0`, runKind, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Run{}
	for rows.Next() {
		var raw []byte
		var device string
		if err := rows.Scan(&raw, &device); err != nil {
			return nil, err
		}
		r, err := decodeRecord(raw)
		if err != nil {
			return nil, err
		}
		out[r.ID] = Run{ID: r.ID, RunSpec: r.Run, ProjectID: r.Scope.ID, Device: device, LocalOnly: r.Policy.Storage != "shared"}
	}
	return out, rows.Err()
}

func (row artifactRow) view(siteURL string, runs map[string]Run) Artifact {
	out := Artifact{ID: row.env.ID, ArtifactSpec: row.spec, ProjectID: row.env.Scope.ID, State: row.state, Error: row.err, Device: row.device, Revision: row.env.Revision}
	if row.spec.Site != "" && siteURL != "" && row.state == "stored" {
		out.URL = siteURL + row.spec.Site
	}
	if run, ok := runs[row.spec.RunID]; ok {
		out.Run = &run
	}
	return out
}

// resolveArtifactRef finds one live artifact: a UUID, <name>@<id-prefix>,
// or <name> for the newest version of that name.
func resolveArtifactRef(rows []artifactRow, ref string) (artifactRow, error) {
	notFound := &Error{Code: "artifact-not-found", Message: "no artifact " + ref + " in this Project; list them with ctxferry artifact list"}
	if validUUID(ref) {
		for _, r := range rows {
			if r.env.ID == ref {
				return r, nil
			}
		}
		return artifactRow{}, notFound
	}
	name, prefix, versioned := strings.Cut(ref, "@")
	var matches []artifactRow
	for _, r := range rows {
		if r.spec.Name == name && (!versioned || prefix != "" && strings.HasPrefix(r.env.ID, prefix)) {
			matches = append(matches, r)
		}
	}
	switch {
	case len(matches) == 0:
		return artifactRow{}, notFound
	case versioned && len(matches) > 1:
		return artifactRow{}, &Error{Code: "ambiguous-artifact", Message: "several versions of " + name + " start with " + prefix + "; give more of the ID"}
	}
	return matches[0], nil // rows are newest first
}

// artifactNameFor derives a series name from a file or directory name.
func ArtifactNameFor(p string) string { return artifactNameFor(p) }

func artifactNameFor(p string) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(p, "\\", "/")))
	for _, ext := range []string{".md", ".html", ".htm", ".txt", ".log", ".json"} {
		base = strings.TrimSuffix(base, ext)
	}
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-._")
	if len(name) > 63 {
		name = strings.Trim(name[:63], "-._")
	}
	if name == "" {
		name = "artifact"
	}
	return name
}

// saveEnvelope writes a record projection.
func saveEnvelope(ctx context.Context, c *sql.Conn, env publishedEnvelope) error {
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if len(raw) > MetadataLimit {
		return Fail("size-limit", "the "+env.Kind+" record exceeds 256 KiB once encoded")
	}
	_, err = c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata",
		env.ID, scopeProjectID(env.Scope), env.Kind, string(raw))
	return err
}

// newRevision stamps env as this device's next revision of the record.
func newRevision(ctx context.Context, c *sql.Conn, env *publishedEnvelope) error {
	if env.Revision != "" {
		env.PreviousRevision = env.Revision
	}
	env.SchemaVersion = 1
	env.Revision, env.OperationID = uuid.NewString(), uuid.NewString()
	env.Provenance.UpdatedAt = now()
	return c.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&env.WorkspaceID, &env.Provenance.DeviceID)
}
