package tests

import (
	"testing"
)

func TestResourcesAreAddressedByName(t *testing.T) {
	h := gitHarness(t)
	bind(t, h, "--slug=checkout")

	created := h.Run(t, "resource", "add", "primary-db", "--purpose", "Integration service", "--json").Success(t)
	resourceID := resourceString(t, created, "id")
	if string(created.Data["created"]) != "true" {
		t.Fatal(created)
	}
	// Adding the same name again updates the Resource in place.
	updated := h.Run(t, "resource", "add", "primary-db", "--purpose", "Primary database", "--endpoint", "postgres://app@db.internal/app", "--json").Success(t)
	if resourceString(t, updated, "id") != resourceID || string(updated.Data["created"]) != "false" {
		t.Fatal(updated)
	}
	detail := h.Run(t, "resource", "inspect", "primary-db", "--json").Success(t)
	if obj(t, detail, "resource")["id"] != resourceID || obj(t, detail, "resource")["purpose"] != "Primary database" {
		t.Fatal(detail)
	}
	overridden := h.Run(t, "resource", "override", "primary-db", "postgres://app@127.0.0.1:15432/app", "--json").Success(t)
	if obj(t, overridden, "resource")["id"] != resourceID || obj(t, overridden, "endpoint")["source"] != "override" {
		t.Fatal(overridden)
	}
	failure(t, h.Run(t, "resource", "inspect", "absent-db", "--json"), "resource-not-found")
	failure(t, h.Run(t, "resource", "override", "primary-db", "--json"), "usage")
	failure(t, h.Run(t, "resource", "add", "bad", "--attr", "novalue", "--json"), "usage")
}

func TestContextPutAndGetByName(t *testing.T) {
	h := gitHarness(t)
	bind(t, h, "--slug=demo")
	put := h.Run(t, "context", "put", "release-notes", "--title", "Release notes", "--body", "Ship on Fridays.", "--json").Success(t)
	doc := obj(t, put, "document")
	if doc["name"] != "release-notes" || doc["policy"].(map[string]any)["storage"] != "shared" || string(put.Data["created"]) != "true" {
		t.Fatal(put)
	}
	got := h.Run(t, "context", "get", "release-notes", "--json").Success(t)
	if body := obj(t, got, "document")["body"]; body != "Ship on Fridays." {
		t.Fatal(got)
	}
	failure(t, h.Run(t, "context", "get", "absent", "--json"), "document-not-found")
	// A second put replaces the body and keeps the title.
	h.Run(t, "context", "put", "release-notes", "--body", "Ship on Thursdays.", "--json").Success(t)
	if doc := obj(t, h.Run(t, "context", "get", "release-notes", "--json").Success(t), "document"); doc["title"] != "Release notes" || doc["body"] != "Ship on Thursdays." {
		t.Fatal(doc)
	}
	failure(t, h.Run(t, "context", "put", "release-notes", "--if-revision", "stale", "--body", "x", "--json"), "revision-conflict")
	failure(t, h.Run(t, "context", "put", "no-body", "--json"), "usage")
	failure(t, h.Run(t, "context", "put", "two-bodies", "--body", "a", "--file", "-", "--json"), "usage")
	failure(t, h.Run(t, "context", "put", "Bad Name", "--body", "a", "--json"), "invalid-document")

	// Scoped documents: a project document shadows a global one of the same name.
	h.Run(t, "context", "put", "style", "--scope", "global", "--body", "global style", "--json").Success(t)
	if doc := obj(t, h.Run(t, "context", "get", "style", "--json").Success(t), "document"); doc["body"] != "global style" {
		t.Fatal(doc)
	}
	h.Run(t, "context", "put", "style", "--body", "project style", "--json").Success(t)
	if doc := obj(t, h.Run(t, "context", "get", "style", "--json").Success(t), "document"); doc["body"] != "project style" {
		t.Fatal(doc)
	}
	if doc := obj(t, h.Run(t, "context", "get", "style", "--scope", "global", "--json").Success(t), "document"); doc["body"] != "global style" {
		t.Fatal(doc)
	}
	// --scope device keeps a document on this device; --local is no longer a flag.
	failure(t, h.Run(t, "context", "put", "scratch", "--local", "--body", "mine", "--json"), "usage")
	local := obj(t, h.Run(t, "context", "put", "scratch", "--scope", "device", "--body", "mine", "--json").Success(t), "document")
	if local["policy"].(map[string]any)["storage"] != "local-only" || local["scope"].(map[string]any)["kind"] != "device" {
		t.Fatal(local)
	}
	h.Run(t, "context", "delete", "scratch", "--json").Success(t)
	failure(t, h.Run(t, "context", "get", "scratch", "--json"), "document-not-found")
}

func TestUnknownNestedCommandIsUsageError(t *testing.T) {
	h := gitHarness(t)
	for _, args := range [][]string{{"workspace", "typo"}, {"context", "typo"}, {"sync", "typo"}, {"trust", "typo"}, {"task", "list"}, {"run", "x"}, {"onboard", "status"}} {
		r := h.Run(t, append(args, "--json")...)
		failure(t, r, "usage")
		if r.ExitCode != 2 {
			t.Fatal(args, r)
		}
	}
	for _, args := range [][]string{{"workspace"}, {"context"}, {"workspace", "--help"}} {
		if r := h.Run(t, append(args, "--json")...).Success(t); r.Data["help"] == nil {
			t.Fatal(args, r)
		}
	}
}
