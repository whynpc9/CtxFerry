package app

import "testing"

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

func TestServiceURIs(t *testing.T) {
	cases := []struct {
		raw    string
		shared bool
		want   Endpoint
		code   string
	}{
		{raw: "mysql://root@127.0.0.1:3306/sakila", shared: true, want: Endpoint{Scheme: "mysql", User: "root", Host: "127.0.0.1", Port: "3306", Path: "sakila", URL: "mysql://root@127.0.0.1:3306/sakila"}},
		{raw: "postgres://app@DB.Example.com/app?sslmode=require", shared: true, want: Endpoint{Scheme: "postgres", User: "app", Host: "db.example.com", Port: "5432", Path: "app", URL: "postgres://app@db.example.com/app?sslmode=require"}},
		{raw: "dm://SYSDBA@10.0.0.5:5236", shared: true, want: Endpoint{Scheme: "dm", User: "SYSDBA", Host: "10.0.0.5", Port: "5236", URL: "dm://SYSDBA@10.0.0.5:5236"}},
		{raw: "mysql://db.example.com/app?password=correct;horse", shared: true, code: "invalid-endpoint"},
		{raw: "mysql://db.example.com/app?a=1;b=2", shared: true, code: "invalid-endpoint"},
		{raw: "mongodb://app@127.0.0.1:27017/db?authSource=admin&authMechanism=SCRAM-SHA-256", shared: true, want: Endpoint{Scheme: "mongodb", User: "app", Host: "127.0.0.1", Port: "27017", Path: "db", URL: "mongodb://app@127.0.0.1:27017/db?authSource=admin&authMechanism=SCRAM-SHA-256"}},
		{raw: "postgres://app@db.internal/app?sslpassword=x", shared: true, code: "invalid-endpoint"},
		{raw: "https://api.example.com/hook?access_token=x", shared: true, code: "invalid-endpoint"},
		{raw: "https://bucket.example.com/o?X-Amz-Signature=x", shared: true, code: "invalid-endpoint"},
		{raw: "db.internal:5432", shared: true, want: Endpoint{Scheme: "tcp", Host: "db.internal", Port: "5432", URL: "tcp://db.internal:5432"}},
		{raw: "localhost:5432", shared: true, want: Endpoint{Scheme: "tcp", Host: "localhost", Port: "5432", URL: "tcp://localhost:5432"}},
		{raw: "sqlite://fixtures/app.db", shared: true, want: Endpoint{Scheme: "sqlite", Path: "fixtures/app.db", URL: "sqlite://fixtures/app.db"}},
		{raw: "sqlite:///srv/app.db", shared: false, want: Endpoint{Scheme: "sqlite", Path: "/srv/app.db", URL: "sqlite:///srv/app.db"}},
		{raw: "sqlite:///srv/app.db", shared: true, code: "invalid-endpoint"},
		{raw: "mysql://root:pw@127.0.0.1:3306", code: "invalid-endpoint"},
		{raw: "https://api.example.com/v1?api_key=x", code: "invalid-endpoint"},
		{raw: "https://api.example.com/v1#frag", code: "invalid-endpoint"},
		{raw: "mysql://root@0.0.0.0:3306", code: "invalid-endpoint"},
		{raw: "tcp://db.internal", code: "invalid-endpoint"},
		{raw: "mysql://root@db\n.internal", code: "invalid-endpoint"},
	}
	for _, c := range cases {
		got, err := parseEndpoint(c.raw, c.shared)
		if c.code != "" {
			if Classify(err).Code != c.code {
				t.Errorf("%q: %+v %v", c.raw, got, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%q:\n got %+v %v\nwant %+v", c.raw, got, err, c.want)
		}
	}
	if u, err := withPath("dm://SYSDBA@10.0.0.5:5236", "/DMR_BIZ"); err != nil || u != "dm://SYSDBA@10.0.0.5:5236/DMR_BIZ" {
		t.Fatalf("child path: %q %v", u, err)
	}
	if _, err := withPath("tcp://db.internal:1", "/x"); Classify(err).Code != "invalid-endpoint" {
		t.Fatalf("child path under tcp: %v", err)
	}
	e, _ := parseEndpoint("mysql://root@127.0.0.1:3306/sakila", false)
	for field, want := range map[string]string{"scheme": "mysql", "user": "root", "host": "127.0.0.1", "port": "3306", "path": "sakila",
		"endpoint": "127.0.0.1:3306", "url": "mysql://root@127.0.0.1:3306/sakila"} {
		if got, err := endpointField("db", e, nil, field, ""); err != nil || got != want {
			t.Errorf("{{res.db.%s}} = %q %v, want %q", field, got, err, want)
		}
	}
}

// A child's bare host:port is a tcp endpoint, not a path under its parent.
func TestChildPathLeavesHostPortToTheURIParser(t *testing.T) {
	for raw, wantPathOnly := range map[string]bool{"127.0.0.1:3306": false, "db.internal:5432": false, "[::1]:5432": false, "DMR_BIZ": true, "/DMR_BIZ": true, "schema/v1": true} {
		if _, pathOnly, _ := childPath(raw); pathOnly != wantPathOnly {
			t.Errorf("%q: path-only %v", raw, pathOnly)
		}
	}
}
