package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// artifactConfirmBytes is the bundle size above which add needs --yes.
const artifactConfirmBytes = 1 << 30

// ArtifactAddInput is ctxferry artifact add.
type ArtifactAddInput struct {
	Paths   []string
	Kind    string
	Name    string
	Summary string
	RunID   string
	// PendingRun accepts a RunID that exec has announced but not yet recorded.
	PendingRun bool
	Local      bool
	NoWait     bool
	// Encrypt is nil for the store's default.
	Encrypt *bool
	Yes     bool
	// IncludeHidden keeps dotfiles found inside the given directories.
	IncludeHidden bool
	// AcceptFiles names bundle paths the person checked: their
	// credential-like content does not stop the capture.
	AcceptFiles []string
	// KeepFlagged stores a bundle with credential-like content on this device
	// only, instead of refusing it, so exec never loses a run's evidence.
	KeepFlagged bool
}

// ArtifactAddResult is the registered artifact and, when the upload did not
// finish, why.
type ArtifactAddResult struct {
	Artifact Artifact `json:"artifact"`
	Warning  string   `json:"warning,omitempty"`
	// Omitted are the hidden files and directories left out, at most 20 of
	// OmittedCount.
	Omitted      []string `json:"omitted,omitempty"`
	OmittedCount int      `json:"omittedCount,omitempty"`
	// Findings are files with credential-like content that did not stop the
	// capture.
	Findings []ArtifactFinding `json:"findings,omitempty"`
}

type bundleFile struct {
	rel, abs string
}

// collectBundle maps each input to bundle paths. A single directory is the
// bundle root; otherwise files keep their base name and directories their
// directory name. Hidden entries inside a directory are left out and returned
// as omitted unless hidden is set; a path given by name is always taken.
func collectBundle(cwd string, inputs []string, hidden bool) (out []bundleFile, omitted []string, err error) {
	if len(inputs) == 0 {
		return nil, nil, Fail("usage", "artifact add requires at least one file or directory")
	}
	for _, input := range inputs {
		p := input
		if !filepath.IsAbs(p) {
			p = filepath.Join(cwd, p)
		}
		info, err := os.Lstat(p)
		if err != nil {
			return nil, nil, Fail("invalid-path", "cannot read "+input)
		}
		switch {
		case info.Mode().IsRegular():
			out = append(out, bundleFile{filepath.Base(p), p})
		case info.IsDir():
			prefix := filepath.Base(filepath.Clean(p))
			if len(inputs) == 1 {
				prefix = ""
			}
			err := filepath.WalkDir(p, func(file string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				if d.IsDir() && d.Name() == ".git" {
					return filepath.SkipDir
				}
				if !hidden && file != p && strings.HasPrefix(d.Name(), ".") {
					rel, err := filepath.Rel(p, file)
					if err != nil {
						return err
					}
					rel = path.Join(prefix, filepath.ToSlash(rel))
					if d.IsDir() {
						omitted = append(omitted, rel+"/")
						return filepath.SkipDir
					}
					omitted = append(omitted, rel)
					return nil
				}
				if d.IsDir() {
					return nil
				}
				if !d.Type().IsRegular() {
					return Fail("invalid-path", "artifact bundles hold regular files only; remove or replace "+file)
				}
				rel, err := filepath.Rel(p, file)
				if err != nil {
					return err
				}
				out = append(out, bundleFile{path.Join(prefix, filepath.ToSlash(rel)), file})
				return nil
			})
			if err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, Fail("invalid-path", "artifact bundles hold regular files only: "+input)
		}
	}
	seen := map[string]bool{}
	for _, f := range out {
		key := strings.ToLower(f.rel)
		if !portablePath(f.rel) || seen[key] {
			return nil, nil, Fail("invalid-path", "two inputs would share the bundle path "+f.rel)
		}
		seen[key] = true
	}
	if len(out) == 0 && len(omitted) > 0 {
		return nil, nil, Fail("invalid-path", "the inputs hold only hidden files ("+someOf(omitted)+"); pass --include-hidden to store them")
	}
	if len(out) == 0 {
		return nil, nil, Fail("invalid-path", "the inputs hold no files")
	}
	if len(out) > 100000 {
		return nil, nil, Fail("size-limit", "an artifact bundle holds at most 100000 files")
	}
	slices.SortFunc(out, func(a, b bundleFile) int { return strings.Compare(a.rel, b.rel) })
	return out, omitted, nil
}

func isPage(p string) bool {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown", ".html", ".htm":
		return true
	}
	return false
}

// bundleEntry picks the page a report opens on.
func bundleEntry(files []bundleFile) string {
	if len(files) == 1 {
		if isPage(files[0].rel) {
			return files[0].rel
		}
		return ""
	}
	for _, name := range []string{"index.html", "index.htm", "index.md", "README.md", "readme.md"} {
		for _, f := range files {
			if f.rel == name {
				return name
			}
		}
	}
	for _, f := range files {
		if isPage(f.rel) && !strings.Contains(f.rel, "/") {
			return f.rel
		}
	}
	return ""
}

func mediaType(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".log", ".txt", ".trx", ".out":
		if strings.HasSuffix(strings.ToLower(p), ".trx") {
			return "application/xml"
		}
		return "text/plain; charset=utf-8"
	case ".jsonl", ".ndjson":
		return "application/x-ndjson"
	}
	if t := mime.TypeByExtension(path.Ext(p)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// artifactProject resolves the Project of an artifact command.
func (a App) artifactProject(ctx context.Context, selector, cwd string) (*sql.DB, Resolution, error) {
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, Resolution{}, err
	}
	resolution, err := resolveProjectLocation(ctx, db, selector, cwd, false)
	if err == nil {
		err = requireSubscription(ctx, db, resolution.Project.ID)
	}
	if err != nil {
		db.Close()
		return nil, Resolution{}, err
	}
	return db, resolution, nil
}

// AddArtifact captures files as one immutable bundle in the local cache and,
// unless asked otherwise, uploads it at once.
func (a App) AddArtifact(ctx context.Context, selector, cwd string, in ArtifactAddInput) (ArtifactAddResult, error) {
	files, omitted, err := collectBundle(cwd, in.Paths, in.IncludeHidden)
	if err != nil {
		return ArtifactAddResult{}, err
	}
	db, resolution, err := a.artifactProject(ctx, selector, cwd)
	if err != nil {
		return ArtifactAddResult{}, err
	}
	defer db.Close()
	name := in.Name
	if name == "" {
		name = artifactNameFor(in.Paths[0])
	}
	out, err := a.addBundle(ctx, db, resolution.Project.ID, files, name, in)
	out.Omitted, out.OmittedCount = omitted[:min(len(omitted), 20)], len(omitted)
	return out, err
}

func (a App) addBundle(ctx context.Context, db *sql.DB, projectID string, files []bundleFile, name string, in ArtifactAddInput) (ArtifactAddResult, error) {
	var out ArtifactAddResult
	entry := bundleEntry(files)
	kind := in.Kind
	if kind == "" {
		kind = ArtifactResult
		if entry != "" {
			kind = ArtifactReport
		}
	}
	switch {
	case !slices.Contains(artifactKinds, kind):
		return out, Fail("usage", "--kind must be report, result, trace or fixture")
	case !artifactName.MatchString(name):
		return out, Fail("usage", "an artifact name has 1-63 lowercase letters, digits, dots, hyphens or underscores")
	case !plainText(in.Summary, 1024):
		return out, Fail("usage", "the summary is at most 1024 bytes of text")
	case in.RunID != "" && !validUUID(in.RunID):
		return out, Fail("usage", "--run takes a run UUID")
	}
	if kind != ArtifactReport {
		entry = ""
	}
	storeSpec, _, configured, err := readArtifactStore(ctx, db)
	if err != nil {
		return out, err
	}
	encrypt := configured && storeSpec.Encryption != nil && storeSpec.Encryption.Default
	if in.Encrypt != nil {
		encrypt = *in.Encrypt
	}
	if encrypt && (!configured || storeSpec.Encryption == nil) {
		return out, Fail("encryption-unavailable", "the artifact store has no encryption recipient; add one with ctxferry artifact store set --encryption-recipient")
	}
	if in.RunID != "" && !in.PendingRun {
		var exists bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM records WHERE id=? AND kind=? AND project_id=?)", in.RunID, runKind, projectID).Scan(&exists); err != nil {
			return out, err
		}
		if !exists {
			return out, Fail("run-not-found", "run "+in.RunID+" was not found in this Project")
		}
	}
	id := uuid.NewString()
	registered := false
	defer func() {
		// Pins of a capture that never became a record would never be released.
		if !registered {
			cleanup := context.WithoutCancel(ctx)
			_ = store.Write(cleanup, db, func(c *sql.Conn) error {
				_, err := c.ExecContext(cleanup, "DELETE FROM artifact_pins WHERE artifact_id=?", id)
				return err
			})
		}
	}()
	tree := artifactTree{Format: 1, Files: make([]artifactFile, 0, len(files))}
	var total int64
	refused := false
	for _, f := range files {
		file, size, err := openArtifactFile(f.abs)
		if err != nil {
			return out, err
		}
		total += size
		if total > artifactConfirmBytes && !in.Yes {
			file.Close()
			return out, Fail("confirmation-required", "the bundle is larger than 1 GiB; pass --yes to store it")
		}
		scan := &credentialScanner{path: f.rel}
		hash, err := hashArtifact(file, scan, size)
		if err == nil && !slices.Contains(in.AcceptFiles, f.rel) {
			found := scan.findings()
			out.Findings = append(out.Findings, found...)
			refused = refused || !in.KeepFlagged && len(flaggedFiles(found)) > 0
		}
		// A refused bundle leaves no copy of the secret in the cache; the
		// remaining files are only scanned, to report every finding at once.
		if err == nil && !refused {
			if _, err = file.Seek(0, 0); err == nil {
				err = a.cacheReader(ctx, db, file, size, hash, id)
			}
		}
		file.Close()
		if err != nil {
			return out, err
		}
		tree.Files = append(tree.Files, artifactFile{Path: f.rel, Size: size, SHA256: hash, Type: mediaType(f.rel)})
	}
	flagged := flaggedFiles(out.Findings)
	if refused {
		return ArtifactAddResult{}, &Error{Code: "secret-detected", Message: "credential-like content in " + someOf(flagged) +
			"; remove it and store secrets with secret bind, or pass --accept-file <path> for each file a person checked",
			Details: map[string]any{"findings": out.Findings}}
	}
	if len(flagged) > 0 {
		in.Local = true
	}
	manifest, err := json.Marshal(tree)
	if err != nil {
		return out, err
	}
	if int64(len(manifest))+int64(len(tree.Files))*encryptedKeyBytes > artifactTreeLimit {
		return out, Fail("size-limit", "the bundle's file list is too large to store; split it into smaller artifacts")
	}
	treeHash, err := a.cacheData(ctx, db, manifest, id)
	if err != nil {
		return out, err
	}
	state := "queued"
	if in.Local {
		state = "local"
	}
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		device, err := readDevice(ctx, c)
		if err != nil {
			return err
		}
		spec := ArtifactSpec{Kind: kind, Name: name, Summary: in.Summary, RunID: in.RunID, Entry: entry, Encrypted: encrypt,
			Tree: ArtifactTreeRef{SHA256: treeHash, Files: len(tree.Files), Bytes: total}, CreatedAt: now(), DeviceID: device.ID}
		env := publishedEnvelope{ID: id, Kind: artifactKind, Scope: Scope{"project", projectID}, Policy: Policy{"local-only", "full"}, Payload: spec}
		if err := newRevision(ctx, c, &env); err != nil {
			return err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return err
		}
		_, err = c.ExecContext(ctx, "INSERT INTO artifact_uploads(artifact_id,state) VALUES(?,?)", id, state)
		return err
	})
	if err != nil {
		return out, err
	}
	registered = true
	if len(flagged) > 0 {
		out.Warning = "kept on this device, not uploaded: credential-like content in " + someOf(flagged) +
			"; after a person checks it, run ctxferry artifact push " + name + "@" + id[:8]
	}
	if !in.Local && !in.NoWait {
		warning, err := a.pushArtifactWarning(ctx, db, projectID, id)
		if err != nil {
			warning = uploadWarning(err)
		}
		out.Warning = warning
	}
	out.Artifact, err = a.readArtifact(ctx, db, projectID, id)
	return out, err
}

// uploadWarning explains a deferred upload without failing the capture.
func uploadWarning(err error) string {
	e := Classify(err)
	return "the artifact is saved on this device and queued for upload (" + e.Code + "): " + e.Message + "; retry with ctxferry artifact push"
}

func (a App) readArtifact(ctx context.Context, q projectReader, projectID, id string) (Artifact, error) {
	rows, err := projectArtifacts(ctx, q, projectID, true)
	if err != nil {
		return Artifact{}, err
	}
	runs, err := projectRuns(ctx, q, projectID)
	if err != nil {
		return Artifact{}, err
	}
	site := ""
	if spec, _, found, err := readArtifactStore(ctx, q); err != nil {
		return Artifact{}, err
	} else if found && spec.Site != nil {
		site = spec.Site.URL
	}
	for _, row := range rows {
		if row.env.ID == id {
			return row.view(site, runs), nil
		}
	}
	return Artifact{}, errors.New("artifact disappeared")
}
