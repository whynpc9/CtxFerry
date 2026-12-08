package objectstore_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/whynpc9/CtxFerry/internal/objectstore/objecttest"
)

// The "GET Object" example of the Amazon S3 Signature Version 4 documentation.
func TestSignMatchesTheAWSExample(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "https://examplebucket.s3.amazonaws.com/test.txt", nil)
	req.Header.Set("Range", "bytes=0-9")
	creds := objectstore.Credentials{AccessKeyID: "AKIAIOSFODNN7EXAMPLE", SecretAccessKey: "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"}
	objectstore.Sign(req, objectstore.EmptyPayload, creds, "us-east-1", time.Date(2013, 5, 24, 0, 0, 0, 0, time.UTC))
	want := "AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, " +
		"SignedHeaders=host;range;x-amz-content-sha256;x-amz-date, Signature=f0e8bdb87c964420e857bd35b5d6ed310bd44f0170aba48dd91039c6036bdb41"
	if got := req.Header.Get("Authorization"); got != want {
		t.Fatalf("authorization:\n got %s\nwant %s", got, want)
	}
}

func TestValidEndpoint(t *testing.T) {
	for raw, ok := range map[string]bool{
		"https://acct.r2.cloudflarestorage.com": true,
		"http://127.0.0.1:9000":                 true,
		"http://example.com":                    false,
		"https://user@acct.example":             false,
		"https://acct.example/bucket":           false,
		"ftp://acct.example":                    false,
	} {
		if _, err := objectstore.ValidEndpoint(raw); (err == nil) != ok {
			t.Errorf("%s: %v", raw, err)
		}
	}
}

func TestClientAgainstFakeServer(t *testing.T) {
	s := objecttest.New("blobs")
	defer s.Close()
	ctx := context.Background()
	c, err := objectstore.New(s.API.URL, s.Credentials)
	if err != nil {
		t.Fatal(err)
	}
	data := []byte("hello report")
	sum := sha256.Sum256(data)
	key := "dir/with space/ünïcode+plus.md"
	if err := c.Put(ctx, "blobs", key, bytes.NewReader(data), int64(len(data)), hex.EncodeToString(sum[:]), "text/markdown"); err != nil {
		t.Fatal(err)
	}
	if size, err := c.Head(ctx, "blobs", key); err != nil || size != int64(len(data)) {
		t.Fatalf("head: %d %v", size, err)
	}
	body, _, err := c.Get(ctx, "blobs", key)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if !bytes.Equal(got, data) {
		t.Fatalf("get %q", got)
	}
	var listed []string
	if err := c.List(ctx, "blobs", "dir/", func(o objectstore.Object) error { listed = append(listed, o.Key); return nil }); err != nil || len(listed) != 1 || listed[0] != key {
		t.Fatalf("list %v %v", listed, err)
	}
	if err := c.Delete(ctx, "blobs", key); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Head(ctx, "blobs", key); !errors.Is(err, objectstore.ErrNotFound) {
		t.Fatalf("deleted object: %v", err)
	}
	bad, _ := objectstore.New(s.API.URL, objectstore.Credentials{AccessKeyID: "test-access-key", SecretAccessKey: "wrong"})
	var refused *objectstore.Error
	if _, err := bad.Head(ctx, "blobs", "x"); err == nil || errors.As(err, &refused) && refused.Status != http.StatusForbidden {
		t.Fatalf("wrong secret: %v", err)
	}
	if err := c.Put(ctx, "blobs", "tampered", strings.NewReader("other"), 5, hex.EncodeToString(sum[:]), ""); err == nil {
		t.Fatal("a payload that does not match its signed hash was accepted")
	}
}
