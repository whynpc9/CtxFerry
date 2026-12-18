package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func artifactSize(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

func artifactWhere(a app.Artifact) string {
	if a.URL != "" {
		return a.URL
	}
	switch a.State {
	case "local":
		return "on this device only"
	case "queued":
		return "queued for upload"
	}
	return ""
}

func renderArtifactLine(p *textPage, a app.Artifact) {
	p.line("%s  %s (%s, %d files, %s)  %s", a.ID[:8], oneLine(a.Name), a.Kind, a.Tree.Files, artifactSize(a.Tree.Bytes), a.State)
}

func renderArtifactDetail(p *textPage, a app.Artifact) {
	p.line("%s %s (%s)", a.Kind, oneLine(a.Name), a.ID)
	p.field("Summary", oneLine(a.Summary))
	p.field("State", a.State)
	p.field("URL", a.URL)
	p.field("Error", oneLine(a.Error))
	p.line("Files: %d, %s", a.Tree.Files, artifactSize(a.Tree.Bytes))
	if a.Encrypted {
		p.line("Encrypted: yes")
	}
	device := a.Device
	if device == "" {
		device = a.DeviceID
	}
	p.line("Created: %s on %s", a.CreatedAt, oneLine(device))
	if r := a.Run; r != nil {
		words := make([]string, len(r.Command))
		for i, w := range r.Command {
			words[i] = shellWord(w)
		}
		exit := "unknown"
		if r.ExitCode != nil {
			exit = fmt.Sprint(*r.ExitCode)
		}
		p.line("Run: %s (exit %s) %s", r.ID, exit, oneLine(strings.Join(words, " ")))
	}
}

func renderArtifactResult(w io.Writer, v any) (bool, error) {
	var p textPage
	switch r := v.(type) {
	case app.ArtifactAddResult:
		renderArtifactDetail(&p, r.Artifact)
		p.field("Warning", oneLine(r.Warning))
		if r.OmittedCount > 0 {
			p.line("Left out %d hidden (--include-hidden stores them): %s", r.OmittedCount, oneLine(strings.Join(r.Omitted, ", ")))
		}
		for _, f := range r.Findings {
			detail := f.Type
			if len(f.Fields) > 0 {
				detail += " " + strings.Join(f.Fields, ", ")
			}
			p.line("Check for secrets: %s (%s)", oneLine(f.Path), oneLine(detail))
		}
	case app.ArtifactList:
		if len(r.Artifacts) == 0 {
			p.line("No artifacts.")
		}
		for _, a := range r.Artifacts {
			renderArtifactLine(&p, a)
			if where := artifactWhere(a); where != "" && where != a.State {
				p.line("          %s", where)
			}
		}
	case app.ArtifactDetail:
		renderArtifactDetail(&p, r.Artifact)
		var rows [][]string
		for _, f := range r.Files {
			rows = append(rows, []string{oneLine(f.Path), artifactSize(f.Size), f.SHA256[:12]})
		}
		p.table("Files", rows)
		p.field("Files unavailable", oneLine(r.FilesUnavailable))
	case app.ArtifactPullResult:
		p.line("Wrote %s (%d files, %s) to %s", oneLine(r.Artifact.Name), r.Files, artifactSize(r.Bytes), oneLine(r.Path))
	case app.ArtifactOpenResult:
		if r.URL != "" {
			p.line("%s", r.URL)
		} else {
			p.line("%s", oneLine(r.Path))
		}
	case app.ArtifactPushResult:
		for _, a := range r.Stored {
			p.line("stored %s %s", oneLine(a.Name), artifactWhere(a))
		}
		for _, f := range r.Failed {
			p.line("failed %s: %s (%s)", oneLine(f.Name), oneLine(f.Error.Message), f.Error.Code)
		}
		for _, warning := range r.Warnings {
			p.line("warning: %s", oneLine(warning))
		}
		if len(r.Stored)+len(r.Failed) == 0 {
			p.line("Nothing to upload.")
		}
	case app.ArtifactDeleteResult:
		p.line("Deleted %s (%s)", oneLine(r.Artifact.Name), r.Artifact.ID)
		p.field("Warning", oneLine(r.Warning))
	case app.ArtifactPrunePreview:
		verb := "Would delete"
		if r.State == "deleted" {
			verb = "Deleted"
		}
		p.line("%s %d %s artifacts older than %s (%s)", verb, len(r.Artifacts), r.Kind, r.OlderThan, artifactSize(r.Bytes))
		for _, a := range r.Artifacts {
			renderArtifactLine(&p, a)
		}
		if r.State == "preview" && len(r.Artifacts) > 0 {
			p.line("Confirm with: ctxferry artifact prune --kind %s --older-than %s --preview %s", r.Kind, r.OlderThan, r.Preview)
		}
		for _, warning := range r.Warnings {
			p.line("warning: %s", oneLine(warning))
		}
	case app.ArtifactGCResult:
		verb := "Deleted"
		if r.DryRun {
			verb = "Would delete"
		}
		p.line("%s %d blobs (%s) and %d site pages; kept %d recent unreferenced blobs", verb, r.Blobs, artifactSize(r.Bytes), r.SitePages, r.Kept)
	case app.ArtifactStoreView:
		if !r.Configured {
			p.line("No artifact store is configured. Set one with ctxferry artifact store set.")
			break
		}
		s := r.Store
		p.line("Endpoint: %s", r.Endpoint)
		p.line("Bucket: %s", s.Bucket)
		if s.Site != nil {
			p.line("Site: %s (bucket %s)", s.Site.URL, s.Site.Bucket)
		}
		if s.Encryption != nil {
			p.line("Encryption: %s (default %v)", s.Encryption.Recipient, s.Encryption.Default)
		}
	case app.ArtifactStoreCheck:
		p.line("Blob bucket %s: %s", r.Bucket, r.Blobs)
		if r.SiteURL != "" {
			p.line("Site %s: %s", r.SiteURL, r.Site)
		}
		p.field("Encryption", r.Encryption)
		for _, problem := range r.Problems {
			p.line("problem: %s", oneLine(problem))
		}
		p.line("Ready: %v", r.Ready)
	case app.RunList:
		if len(r.Runs) == 0 {
			p.line("No runs.")
		}
		for _, run := range r.Runs {
			exit := "?"
			if run.ExitCode != nil {
				exit = fmt.Sprint(*run.ExitCode)
			}
			p.line("%s  exit %s  %s  %s", run.ID[:8], exit, run.FinishedAt, oneLine(strings.Join(run.Command, " ")))
		}
	case app.RunDetail, app.Run:
		return true, renderJSON(w, r)
	default:
		return false, nil
	}
	return true, p.flush(w)
}
