package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/app"
)

// execArtifact is one stored artifact in the exec result event.
type execArtifact struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	State string `json:"state"`
	URL   string `json:"url,omitempty"`
}

var fixtureAlias = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// execCapture records an exec run and the artifacts it produces (ADR 0005).
type execCapture struct {
	record  bool
	label   string
	collect []string
	id      string
	inputs  []string
	output  *os.File
	mu      sync.Mutex
	start   time.Time
	source  *app.RunSource

	artifacts []execArtifact
	warnings  []string
}

func (c *execCapture) runID() string {
	if c == nil || !c.record {
		return ""
	}
	return c.id
}

// prepare materializes fixtures and announces the run to the child.
func (c *execCapture) prepare(ctx context.Context, a app.App, plan *app.ExecPlan, fixtures []string, captureOutput bool) (func(), error) {
	var temps []string
	cleanup := func() {
		for _, dir := range temps {
			os.RemoveAll(dir)
		}
		if c.output != nil {
			name := c.output.Name()
			c.output.Close()
			os.Remove(name)
		}
	}
	seen := map[string]bool{}
	for _, raw := range fixtures {
		alias, ref, ok := strings.Cut(raw, "=")
		if !ok || !fixtureAlias.MatchString(alias) || ref == "" || seen[alias] {
			return cleanup, app.Fail("usage", "--artifact takes <k>=<ref> with a distinct lowercase key")
		}
		seen[alias] = true
		dir, err := os.MkdirTemp("", "ctxferry-artifact-*")
		if err != nil {
			return cleanup, err
		}
		temps = append(temps, dir)
		dest := filepath.Join(dir, alias)
		artifact, err := a.ExecArtifact(ctx, plan.Project.ID, ref, dest)
		if err != nil {
			return cleanup, err
		}
		c.inputs = append(c.inputs, artifact.ID)
		plan.Extra = append(plan.Extra, "CTXFERRY_ARTIFACT_"+strings.ToUpper(alias)+"="+dest)
	}
	if !c.record {
		return cleanup, nil
	}
	c.id = uuid.NewString()
	// Provenance describes the source the run started from, before the
	// child can commit, switch branches or edit tracked files.
	c.source = app.SnapshotRunSource(ctx, plan.Checkout.Root)
	plan.Extra = append(plan.Extra, "CTXFERRY_RUN_ID="+c.id, "CTXFERRY_DATA_DIR="+a.DataDir)
	if captureOutput {
		f, err := os.CreateTemp("", "ctxferry-output-*.log")
		if err != nil {
			return cleanup, err
		}
		c.output = f
	}
	return cleanup, nil
}

func (c *execCapture) started() {
	if c != nil {
		c.start = time.Now()
	}
}

// tee also writes the forwarded (already redacted) output to the log.
func (c *execCapture) tee(w io.Writer) io.Writer {
	if c == nil || c.output == nil {
		return w
	}
	return io.MultiWriter(w, lockedWriter{&c.mu, c.output})
}

type lockedWriter struct {
	mu *sync.Mutex
	w  io.Writer
}

func (l lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}

// finish records the run and stores its artifacts. Failures become
// warnings: the child's exit code stays the result.
func (c *execCapture) finish(ctx context.Context, a app.App, plan app.ExecPlan, code int) {
	if c == nil || !c.record {
		return
	}
	finished := time.Now()
	if c.start.IsZero() {
		c.start = finished
	}
	variant := ""
	if plan.Variant != nil {
		variant = plan.Variant.Name
	}
	exit := code
	run, err := a.RecordRun(ctx, app.RunInput{ID: c.id, ProjectID: plan.Project.ID, Label: c.label, Command: plan.Command(), ExitCode: &exit,
		Variant: variant, Uses: plan.Uses, Inputs: c.inputs, StartedAt: c.start, FinishedAt: finished, Dir: plan.Checkout.Root, Source: c.source})
	if err != nil {
		c.warnings = append(c.warnings, "the run was not recorded: "+app.Classify(err).Message)
		return
	}
	name := c.label
	if name == "" {
		name = filepath.Base(run.Command[0])
	}
	output := ""
	if c.output != nil {
		c.mu.Lock()
		err := c.output.Sync()
		c.mu.Unlock()
		if err == nil {
			output = c.output.Name()
		}
	}
	artifacts, warnings, err := a.CaptureRun(ctx, app.RunCapture{Run: run, Root: plan.Checkout.Root, Name: app.ArtifactNameFor(name), Output: output, Collect: c.collect})
	c.warnings = append(c.warnings, warnings...)
	if err != nil {
		c.warnings = append(c.warnings, "artifacts were not captured: "+app.Classify(err).Message)
	}
	for _, artifact := range artifacts {
		c.artifacts = append(c.artifacts, execArtifact{ID: artifact.ID, Kind: artifact.Kind, Name: artifact.Name, State: artifact.State, URL: artifact.URL})
	}
}

// report summarizes the capture on stderr in text mode.
func (c *execCapture) report(w io.Writer) {
	if c == nil || !c.record {
		return
	}
	fmt.Fprintf(w, "ctxferry: run %s recorded\n", c.id)
	for _, artifact := range c.artifacts {
		where := artifact.URL
		if where == "" {
			where = artifact.State
		}
		fmt.Fprintf(w, "ctxferry: %s %s: %s\n", artifact.Kind, oneLine(artifact.Name), where)
	}
	for _, warning := range c.warnings {
		fmt.Fprintf(w, "ctxferry: warning: %s\n", oneLine(warning))
	}
}
