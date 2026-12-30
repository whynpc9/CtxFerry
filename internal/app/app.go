// Package app is the shared application core used by every user interface.
package app

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

type Error struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Origin  string `json:"origin,omitempty"`
	Details any    `json:"details,omitempty"`
}

func (e *Error) Error() string        { return e.Message }
func Fail(code, message string) error { return &Error{Code: code, Message: message} }
func Classify(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	switch {
	case errors.Is(err, store.ErrNotInitialized):
		return &Error{Code: "not-initialized", Message: err.Error()}
	case errors.Is(err, store.ErrUnsupportedSchema):
		return &Error{Code: "unsupported-schema", Message: err.Error()}
	case errors.Is(err, store.ErrMigrationRequired):
		return &Error{Code: "migration-required", Message: "the local catalog needs an upgrade this command cannot make: a read-only command does not upgrade it (run ctxferry context show once), and an upgrade stops on data this version cannot convert (see ctxferry doctor)"}
	}
	var sqliteErr interface{ Code() int }
	if errors.As(err, &sqliteErr) && (sqliteErr.Code()&255 == 5 || sqliteErr.Code()&255 == 6) {
		return &Error{Code: "store-busy", Message: "local store is busy; retry the command"}
	}
	return &Error{Code: "store-error", Message: err.Error()}
}

type Workspace struct {
	ID        string `json:"id"`
	CreatedAt string `json:"createdAt"`
}

// Device is this device's identity. Tags are explicit capability tags; the
// implicit OS and architecture tags are added by DeviceTags.
type Device struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	OS        string   `json:"os"`
	Arch      string   `json:"arch"`
	Tags      []string `json:"tags"`
	CreatedAt string   `json:"createdAt"`
}

// Project is one repository, or one subdirectory of a monorepo, together with
// its portable identity (remotes and subdir), its cross-project topology and
// the env templates exec delivers (ADR 0003). Variants overlay env for
// branches or explicit selection; most Projects have none.
type Project struct {
	ID       string             `json:"id"`
	Slug     string             `json:"slug"`
	Summary  string             `json:"summary"`
	Remotes  []string           `json:"remotes"`
	Subdir   string             `json:"subdir"`
	Tags     []string           `json:"tags"`
	Links    []ProjectLink      `json:"links"`
	Env      map[string]string  `json:"env,omitempty"`
	Variants map[string]Variant `json:"variants,omitempty"`
	// AutoExec lists the auto-exec rules (ADR 0004): invocations a shim runs
	// with the Project's env, each a program name and leading arguments.
	AutoExec  []string `json:"autoExec,omitempty"`
	CreatedAt string   `json:"createdAt"`
}

// projectPayload is the published form of a Project. It always carries env,
// so a record published before ADR 0003 (without env) is recognizable.
type projectPayload struct {
	ID       string             `json:"id"`
	Slug     string             `json:"slug"`
	Summary  string             `json:"summary"`
	Remotes  []string           `json:"remotes"`
	Subdir   string             `json:"subdir"`
	Tags     []string           `json:"tags"`
	Links    []ProjectLink      `json:"links"`
	Env      map[string]string  `json:"env"`
	Variants map[string]Variant `json:"variants,omitempty"`
	// AutoExec lists the auto-exec rules (ADR 0004): invocations a shim runs
	// with the Project's env, each a program name and leading arguments.
	AutoExec  []string `json:"autoExec,omitempty"`
	CreatedAt string   `json:"createdAt"`
}

func (p Project) payload() projectPayload {
	p.normalize()
	return projectPayload(p)
}

// Variant is a named env overlay of a Project. Its env replaces base env
// entries of the same name and inherits the rest. Branch patterns select it
// automatically on matching Git branches.
type Variant struct {
	BranchPatterns []string          `json:"branchPatterns,omitempty"`
	Env            map[string]string `json:"env"`
}

// ProjectLink is a soft reference to another Project. It never blocks sync:
// the target may be unknown or unsubscribed on a device.
type ProjectLink struct {
	TargetProjectID string `json:"targetProjectId"`
	TargetSlug      string `json:"targetSlug"`
	Purpose         string `json:"purpose"`
}

// Binding is a local Checkout: a directory on this device bound to a Project.
type Binding struct {
	ID        string `json:"id"`
	ProjectID string `json:"projectId"`
	DeviceID  string `json:"deviceId"`
	Path      string `json:"path"`
	CreatedAt string `json:"createdAt"`
	// CommonDir is the Git common directory shared by every worktree of the
	// local clone, empty for a directory outside Git.
	CommonDir string `json:"gitCommonDir,omitempty"`
}
type InitResult struct {
	Workspace Workspace `json:"workspace"`
	Device    Device    `json:"device"`
	Created   bool      `json:"created"`
}
type BindResult struct {
	Project Project `json:"project"`
	Binding Binding `json:"binding"`
	Created bool    `json:"created"`
}
type ListResult struct {
	Projects []Project `json:"projects"`
}
type InspectResult struct {
	Project    Project      `json:"project"`
	Checkouts  []Binding    `json:"checkouts"`
	Topology   []LinkStatus `json:"topology"`
	Resolution *Resolution  `json:"resolution"`
}
type App struct {
	// OnSharedChange runs after a shared mutation commits and releases the
	// catalog locks. Front ends may schedule a background sync here.
	OnSharedChange func()
	DataDir        string
	Providers      provider.Services
	// ShimTarget is the ctxferry executable shims link to. Empty means this
	// process's executable, which is right only for the CLI: the desktop
	// sets it so that a rule saved there never points shims at the desktop.
	ShimTarget string
	// Surface names where approval decisions come from, for the trust log.
	Surface string
	// ApprovalWait is how long Execute waits for a person while trust watch
	// runs. Zero fails at once. OnApprovalWait runs when a wait begins.
	ApprovalWait   time.Duration
	OnApprovalWait func(time.Duration)
	// backend replaces the Git sync remote in tests. Nil uses managed Git.
	backend syncBackend
}

func now() string            { return time.Now().UTC().Format(time.RFC3339Nano) }
func newID() (string, error) { u, e := uuid.NewRandom(); return u.String(), e }

func (a App) Init(ctx context.Context) (InitResult, error) {
	var r InitResult
	wid, e := newID()
	if e != nil {
		return r, e
	}
	did, e := newID()
	if e != nil {
		return r, e
	}
	name, e := os.Hostname()
	if e != nil {
		return r, e
	}
	stamp := now()
	db, e := store.Open(ctx, a.DataDir, true)
	if e != nil {
		return r, e
	}
	defer db.Close()
	e = store.Write(ctx, db, func(c *sql.Conn) error {
		err := c.QueryRowContext(ctx, "SELECT id,created_at FROM workspace WHERE singleton=1").Scan(&r.Workspace.ID, &r.Workspace.CreatedAt)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err = c.ExecContext(ctx, "INSERT INTO workspace VALUES(1,?,?)", wid, stamp); err != nil {
				return err
			}
			if _, err = c.ExecContext(ctx, "INSERT INTO device(singleton,id,name,os,arch,created_at) VALUES(1,?,?,?,?,?)", did, name, runtime.GOOS, runtime.GOARCH, stamp); err != nil {
				return err
			}
			r.Workspace = Workspace{wid, stamp}
			r.Created = true
		} else if err != nil {
			return err
		}
		if r.Device, err = readDevice(ctx, c); err != nil || !r.Created {
			return err
		}
		return saveDeviceSummary(ctx, c, r.Device)
	})
	return r, e
}

func (a App) openSubscribedProject(ctx context.Context, selector, cwd string) (*sql.DB, Project, error) {
	result, err := a.InspectProject(ctx, selector, cwd)
	if err != nil {
		return nil, Project{}, err
	}
	db, err := store.Open(ctx, a.DataDir, false)
	if err != nil {
		return nil, Project{}, err
	}
	if err = requireSubscription(ctx, db, result.Project.ID); err != nil {
		db.Close()
		return nil, Project{}, err
	}
	return db, result.Project, nil
}

func canonical(path string) (string, error) {
	abs, e := filepath.Abs(path)
	if e != nil {
		return "", Fail("invalid-path", e.Error())
	}
	abs, e = filepath.EvalSymlinks(abs)
	if e != nil {
		return "", Fail("invalid-path", e.Error())
	}
	info, e := os.Stat(abs)
	if e != nil {
		return "", Fail("invalid-path", e.Error())
	}
	if !info.IsDir() {
		return "", Fail("invalid-path", "path must be a directory")
	}
	// Resolve actual directory-entry casing only on platforms with commonly
	// case-insensitive filesystems. SameFile also protects case-sensitive volumes.
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		parts := []string{}
		current := abs
		for {
			parent := filepath.Dir(current)
			if parent == current {
				break
			}
			name := filepath.Base(current)
			target, err := os.Stat(current)
			if err != nil {
				return "", Fail("invalid-path", err.Error())
			}
			entries, err := os.ReadDir(parent)
			if err != nil {
				return "", Fail("invalid-path", err.Error())
			}
			for _, entry := range entries {
				if strings.EqualFold(entry.Name(), name) {
					candidate, err := os.Stat(filepath.Join(parent, entry.Name()))
					if err == nil && os.SameFile(target, candidate) {
						name = entry.Name()
						break
					}
				}
			}
			parts = append(parts, name)
			current = parent
		}
		for i := len(parts) - 1; i >= 0; i-- {
			current = filepath.Join(current, parts[i])
		}
		abs = current
	}
	return abs, nil
}
func contains(parent, child string) bool {
	rel, e := filepath.Rel(parent, child)
	return e == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

var slugRuns = regexp.MustCompile(`[^a-z0-9]+`)
var validSlug = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (a App) bindingPath(path string) (string, error) {
	path, err := canonical(path)
	if err != nil {
		return "", err
	}
	root, err := filepath.Abs(a.DataDir)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	if contains(path, root) {
		return "", Fail("invalid-path", "application data directory must be outside the bound directory")
	}
	return path, nil
}

func defaultProjectSlug(path string) string {
	slug := strings.Trim(slugRuns.ReplaceAllString(strings.ToLower(filepath.Base(path)), "-"), "-")
	if len(slug) > 63 {
		slug = strings.TrimRight(slug[:63], "-")
	}
	if slug == "" {
		slug = "project"
	}
	return slug
}
