package app

import (
	"path/filepath"
	"testing"
)

func TestRelativeProbeNeedsACheckoutRoot(t *testing.T) {
	root := t.TempDir()
	for _, testCase := range []struct{ scheme, path string }{
		{"file", "fixtures/db.sqlite"},
		{"unix", "run/app.sock"},
	} {
		endpoint := testCase.scheme + "://" + testCase.path
		detail := ResourceDetail{Route: ResourceRoute{Status: "resolved", Endpoint: endpoint}}
		if _, _, _, err := resourceProbeScope(detail, ""); Classify(err).Code != "checkout-not-found" {
			t.Errorf("%s without a root: %v", endpoint, err)
		}
		want := filepath.Join(root, filepath.FromSlash(testCase.path))
		if scope, _, _, err := resourceProbeScope(detail, root); err != nil || scope.Target != want {
			t.Errorf("%s with a root: got target %q, want %q, error %v", endpoint, scope.Target, want, err)
		}
	}
}

func TestAbsoluteFileEndpointsUseNativePaths(t *testing.T) {
	defer func(old bool) { windowsPaths = old }(windowsPaths)
	cases := []struct {
		raw               string
		windows           bool
		wantPath, wantURL string
	}{
		{"file:///C:/data/db.sqlite", true, `C:\data\db.sqlite`, "file:///C:/data/db.sqlite"},
		{"unix:///run/app.sock", true, `\run\app.sock`, "unix:///run/app.sock"},
		{"file:///C:/data/db.sqlite", false, "/C:/data/db.sqlite", "file:///C:/data/db.sqlite"},
		{"file:///srv/db.sqlite", false, "/srv/db.sqlite", "file:///srv/db.sqlite"},
	}
	for _, c := range cases {
		windowsPaths = c.windows
		e, err := parseEndpoint(c.raw, false)
		if err != nil {
			t.Fatal(c.raw, err)
		}
		if e = e.resolvePath(""); e.Path != c.wantPath || e.URL != c.wantURL {
			t.Errorf("%s (windows %v): path %q url %q", c.raw, c.windows, e.Path, e.URL)
		}
	}
}
