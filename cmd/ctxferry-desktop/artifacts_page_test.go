package main

import (
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func TestArtifactSiteNoteExplainsMissingPages(t *testing.T) {
	report := func(state string, encrypted bool, url string) app.Artifact {
		a := app.Artifact{State: state, URL: url}
		a.Kind, a.Encrypted = "report", encrypted
		return a
	}
	for _, tc := range []struct {
		item app.Artifact
		want string
	}{
		{report("stored", false, "https://reports.example.com/r/x/index.html"), ""},
		{report("stored", true, ""), "Encrypted"},
		{report("local", false, ""), "this device"},
		{report("queued", false, ""), "Waiting to upload"},
		{report("stored", false, ""), "artifact store check"},
	} {
		got := artifactSiteNote(tc.item)
		if tc.want == "" && got != "" || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Errorf("%+v: %q, want %q", tc.item, got, tc.want)
		}
	}
	trace := app.Artifact{State: "stored"}
	trace.Kind = "trace"
	if note := artifactSiteNote(trace); note != "" {
		t.Errorf("trace note %q", note)
	}
}

func TestRunOutcomeMarksFailures(t *testing.T) {
	failed, passed := 1, 0
	if tone, label := runOutcome(app.Run{RunSpec: app.RunSpec{ExitCode: &failed}}); tone != toneBlocked || label != "Run failed · exit 1" {
		t.Errorf("failed: %v %q", tone, label)
	}
	if tone, _ := runOutcome(app.Run{RunSpec: app.RunSpec{ExitCode: &passed}}); tone != toneOk {
		t.Errorf("passed: %v", tone)
	}
	if got := runDuration(app.Run{RunSpec: app.RunSpec{StartedAt: "2026-12-08T10:00:00Z", FinishedAt: "2026-12-08T10:01:30Z"}}); got != " · took 1m30s" {
		t.Errorf("duration %q", got)
	}
}
