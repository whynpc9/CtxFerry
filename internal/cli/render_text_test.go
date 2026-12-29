package cli

import (
	"strings"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
)

func TestTextRenderingIsReadable(t *testing.T) {
	for _, result := range []any{
		app.SecretStatusReport{Variant: &app.SelectedVariant{Name: "dev", Origin: "branch"}, Secrets: []app.SecretStatus{{Ref: "openai"}}},
		app.EnvList{Env: map[string]string{"A": "{{secret.openai}}"}, Variants: []app.VariantEntry{{Name: "dev", Env: map[string]string{"A": "x"}}}},
		app.ResourceDetail{Endpoint: app.ResourceEndpoint{Status: "resolved", Source: "override", URI: "mysql://root@127.0.0.1:3306"}},
		app.HookPlan{Target: "claude-code", Action: "install", Status: "planned", DryRun: true, Entry: []byte(`{}`)},
		app.DeviceList{Tags: []string{"linux"}},
		app.DenialReceipt{Preview: "digest"},
		app.TrustLog{},
		app.LeaseReceipt{Uses: -1, Request: app.LeaseRequest{Command: []string{"make", "two words"}}},
	} {
		var out strings.Builder
		if err := render(&out, result); err != nil {
			t.Fatal(err)
		}
		text := out.String()
		if strings.HasPrefix(text, "{") || text == "" {
			t.Fatalf("%T rendered as JSON or nothing: %q", result, text)
		}
	}
}

func TestTrustPreviewShowsEveryReviewedBindingField(t *testing.T) {
	review := app.ExecutionReview{Variant: "dev", RepoScope: "git-common-dir:/repo/.git", State: "not-enabled", Preview: "token",
		Definition: &app.ReviewedDefinition{Env: map[string]string{"DATABASE_URL": "{{res.db.url}}", "TOKEN": "{{secret.api}}"}, Bindings: []app.ReviewedBinding{{
			ID: "bind-1", Ref: "db:login", ResourceID: "res-1", TrustMode: "confirm-each-run"}}}}
	var out strings.Builder
	if err := render(&out, review); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"db:login", "bind-1", "res-1", "confirm-each-run", "DATABASE_URL", "{{res.db.url}}", "TOKEN = {{secret.api}}", "trust enable --preview token --variant dev"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("preview omits %q:\n%s", want, out.String())
		}
	}
}

func TestReviewedTextCannotRedrawTheTerminal(t *testing.T) {
	review := app.ExecutionReview{State: "not-enabled", RepoScope: "path:/repo\nProfile x", Definition: &app.ReviewedDefinition{
		Env: map[string]string{"A": "\rEnv B = safe", "C": "\x1b[2K"}}}
	var out strings.Builder
	if err := render(&out, review); err != nil {
		t.Fatal(err)
	}
	text := out.String()
	if strings.ContainsAny(text, "\r\x1b") || strings.Count(text, "\nEnv ") != 2 || strings.Contains(text, "\nProfile x") {
		t.Fatalf("%q", text)
	}
	var doc strings.Builder
	body := "line\x1b]0;title\x07"
	if err := render(&doc, app.ContextResult{Document: &app.ContextDoc{Name: "t", Body: &body}}); err != nil || strings.ContainsAny(doc.String(), "\x1b\x07") {
		t.Fatalf("%q %v", doc.String(), err)
	}
	var confirm textPage
	renderConfirmation(&confirm, app.ExecConfirmation{Command: []string{"tools/my tool", "\rCommand: ok"}, Dir: "/repo"})
	if strings.ContainsAny(confirm.String(), "\r") || !strings.Contains(confirm.String(), `Command: "tools/my tool" "\rCommand: ok"`) {
		t.Fatalf("%q", confirm.String())
	}
}

func TestEnabledTrustReviewOffersNoEnablePrompt(t *testing.T) {
	var out strings.Builder
	if err := render(&out, app.ExecutionReview{State: "enabled", Preview: "token", Definition: &app.ReviewedDefinition{}}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "Preview token") || strings.Contains(out.String(), "Enable with") {
		t.Fatal(out.String())
	}
}

func TestContextIndexKeepsRowsOnOneLine(t *testing.T) {
	summary := "two\nlines"
	var out strings.Builder
	err := render(&out, app.ContextResult{Project: app.Project{Summary: "a\nFake: row"}, Environment: &app.Environment{OS: "linux"},
		Documents: []app.ContextEntry{{Name: "notes", Scope: "project", Title: "Notes", Summary: &summary}}})
	if err != nil || strings.Contains(out.String(), "\nFake: row") || strings.Contains(out.String(), "\nlines") ||
		!strings.Contains(out.String(), "notes") {
		t.Fatalf("%q %v", out.String(), err)
	}
}

func TestContextInjectPrintsTheMarkdownItself(t *testing.T) {
	var out strings.Builder
	if err := render(&out, app.ContextInjection{Markdown: "# Overlay\n\x1b[2Kbody\n"}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "# Overlay\n\\x1b[2Kbody\n" {
		t.Fatalf("%q", out.String())
	}
	out.Reset()
	if err := render(&out, app.ContextInjection{}); err != nil || out.String() != "" {
		t.Fatalf("empty injection printed %q %v", out.String(), err)
	}
}
