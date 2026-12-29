package infisical_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/whynpc9/CtxFerry/internal/app"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/provider/infisical"
)

func TestExecRetriesWithoutStatusProbeOrLocatorLeak(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	adapter, session, namedEntry, reply := infisical.ExecFixture("http://" + server.Listener.Addr().String())
	var lookups, probes atomic.Int32
	server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/users/me" {
			probes.Add(1)
			fmt.Fprint(w, `{"user":{"id":"test"}}`)
			return
		}
		if lookups.Add(1) == 1 {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		reply(w, r)
	})
	server.Start()
	defer server.Close()
	a := app.App{DataDir: t.TempDir(), Providers: provider.Services{
		Adapters:        map[string]provider.Adapter{infisical.Name: adapter},
		InjectedSession: func(provider.SessionKey) []byte { return bytes.Clone(session) },
	}}
	ctx, dir := t.Context(), t.TempDir()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := a.Init(ctx)
	check(err)
	_, err = a.BindProject(ctx, dir, "fixture")
	check(err)
	_, err = a.AddProvider(ctx, "team", app.NamedProvider{Provider: infisical.Name, Method: "personal", ProjectID: namedEntry.ProjectID, Environment: namedEntry.Environment})
	check(err)
	_, err = a.BindSecret(ctx, "", dir, app.SecretBindInput{Alias: "api", From: "infisical://team/ctxferry#TEST_KEY"})
	check(err)
	_, err = a.ChangeEnv(ctx, "", dir, app.EnvChange{Set: map[string]string{"TOKEN": "{{secret.api}}"}})
	check(err)
	_, err = a.EnableTrust(ctx, "", dir, "", "")
	check(err)
	exe, err := os.Executable()
	check(err)
	plan, err := a.PrepareExec(ctx, app.ExecRequest{CWD: dir, Program: exe, Argv: []string{"-test.run=^$"}})
	check(err)
	_, err = a.Execute(ctx, plan, nil, nil, io.Discard, io.Discard, func() {})
	check(err)
	if lookups.Load() != 2 || probes.Load() != 0 {
		t.Fatalf("lookups=%d probes=%d", lookups.Load(), probes.Load())
	}
	server.Close()
	_, err = a.Execute(ctx, plan, nil, nil, io.Discard, io.Discard, func() { t.Error("unexpected launch") })
	if err == nil {
		t.Fatal("expected connection failure")
	}
	failure := app.Classify(err)
	raw, _ := json.Marshal(failure)
	if failure.Code != "secret-unavailable" || !strings.Contains(string(raw), `"attempts":3`) || !strings.Contains(string(raw), `"retryable":true`) || !strings.Contains(failure.Message, "connect-refused") {
		t.Fatalf("failure: %s", raw)
	}
	for _, part := range []string{server.URL, namedEntry.ProjectID, namedEntry.Environment, namedEntry.Key, "secretPath", "?", "/api/"} {
		if strings.Contains(string(raw)+err.Error(), part) {
			t.Errorf("leaked %s", part)
		}
	}
}
