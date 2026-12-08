// Package objecttest is an in-memory S3-compatible server for tests. It
// checks Signature Version 4 on every API request and can also act as the
// browser-facing edge in front of one bucket.
package objecttest

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/whynpc9/CtxFerry/internal/objectstore"
)

type object struct {
	data        []byte
	contentType string
	modified    time.Time
}

// Server holds buckets of objects keyed by bucket then key.
type Server struct {
	API         *httptest.Server
	Edge        *httptest.Server
	Credentials objectstore.Credentials

	mu      sync.Mutex
	buckets map[string]map[string]object
	// EdgeBucket is the bucket the edge serves. EdgeProtected makes it
	// redirect anonymous requests to a login page, as Cloudflare Access does.
	EdgeBucket    string
	EdgeProtected bool
	// Requests counts API requests by method.
	Requests map[string]int
	// FailPut makes uploads fail when set.
	FailPut bool
}

func New(buckets ...string) *Server {
	s := &Server{
		Credentials: objectstore.Credentials{AccessKeyID: "test-access-key", SecretAccessKey: "test-secret-key"},
		buckets:     map[string]map[string]object{},
		Requests:    map[string]int{},
	}
	for _, b := range buckets {
		s.buckets[b] = map[string]object{}
	}
	s.API = httptest.NewServer(http.HandlerFunc(s.serveAPI))
	s.Edge = httptest.NewServer(http.HandlerFunc(s.serveEdge))
	return s
}

func (s *Server) Close() {
	s.API.Close()
	s.Edge.Close()
}

// Object returns a stored object's bytes.
func (s *Server) Object(bucket, key string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.buckets[bucket][key]
	return o.data, ok
}

// Keys lists a bucket's keys in order.
func (s *Server) Keys(bucket string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k := range s.buckets[bucket] {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Age sets an object's modification time back by d.
func (s *Server) Age(bucket, key string, d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if o, ok := s.buckets[bucket][key]; ok {
		o.modified = o.modified.Add(-d)
		s.buckets[bucket][key] = o
	}
}

func (s *Server) fail(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(status)
	fmt.Fprintf(w, "<Error><Code>%s</Code><Message>%s</Message></Error>", code, code)
}

func (s *Server) authorized(r *http.Request, payload []byte) bool {
	auth := r.Header.Get("Authorization")
	hash := r.Header.Get("x-amz-content-sha256")
	if hash == "" || auth == "" {
		return false
	}
	if hash != objectstore.UnsignedPayload {
		sum := sha256.Sum256(payload)
		if hex.EncodeToString(sum[:]) != hash {
			return false
		}
	}
	stamp, err := time.Parse("20060102T150405Z", r.Header.Get("x-amz-date"))
	if err != nil {
		return false
	}
	_, signedPart, ok := strings.Cut(auth, "SignedHeaders=")
	if !ok {
		return false
	}
	signedNames, _, _ := strings.Cut(signedPart, ",")
	check, _ := http.NewRequest(r.Method, "http://"+r.Host+r.URL.RequestURI(), nil)
	check.URL.RawPath = r.URL.EscapedPath()
	for _, name := range strings.Split(signedNames, ";") {
		if name != "host" && name != "x-amz-date" && name != "x-amz-content-sha256" {
			check.Header[http.CanonicalHeaderKey(name)] = r.Header.Values(name)
		}
	}
	objectstore.Sign(check, hash, s.Credentials, "auto", stamp)
	return check.Header.Get("Authorization") == auth
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	if !s.authorized(r, body) {
		s.fail(w, http.StatusForbidden, "SignatureDoesNotMatch")
		return
	}
	path, _ := url.PathUnescape(r.URL.EscapedPath())
	bucket, key, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Requests[r.Method]++
	objects, ok := s.buckets[bucket]
	if !ok {
		s.fail(w, http.StatusNotFound, "NoSuchBucket")
		return
	}
	switch {
	case r.Method == http.MethodGet && key == "" && r.URL.Query().Get("list-type") == "2":
		s.list(w, objects, r.URL.Query().Get("prefix"))
	case r.Method == http.MethodPut && key != "":
		if s.FailPut {
			s.fail(w, http.StatusInternalServerError, "InternalError")
			return
		}
		objects[key] = object{data: body, contentType: r.Header.Get("Content-Type"), modified: time.Now()}
	case (r.Method == http.MethodGet || r.Method == http.MethodHead) && key != "":
		o, ok := objects[key]
		if !ok {
			s.fail(w, http.StatusNotFound, "NoSuchKey")
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(o.data)))
		if r.Method == http.MethodGet {
			w.Write(o.data)
		}
	case r.Method == http.MethodDelete && key != "":
		delete(objects, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		s.fail(w, http.StatusBadRequest, "InvalidRequest")
	}
}

func (s *Server) list(w http.ResponseWriter, objects map[string]object, prefix string) {
	var keys []string
	for k := range objects {
		if strings.HasPrefix(k, prefix) {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	type content struct {
		Key          string `xml:"Key"`
		Size         int    `xml:"Size"`
		LastModified string `xml:"LastModified"`
	}
	out := struct {
		XMLName     xml.Name  `xml:"ListBucketResult"`
		Contents    []content `xml:"Contents"`
		IsTruncated bool      `xml:"IsTruncated"`
	}{}
	for _, k := range keys {
		o := objects[k]
		out.Contents = append(out.Contents, content{k, len(o.data), o.modified.UTC().Format(time.RFC3339Nano)})
	}
	var b bytes.Buffer
	xml.NewEncoder(&b).Encode(out)
	w.Header().Set("Content-Type", "application/xml")
	w.Write(b.Bytes())
}

// serveEdge serves EdgeBucket anonymously, or redirects to a login page
// when EdgeProtected is set.
func (s *Server) serveEdge(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.EdgeProtected {
		http.Redirect(w, r, "https://example.cloudflareaccess.com/cdn-cgi/access/login", http.StatusFound)
		return
	}
	key, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/"))
	o, ok := s.buckets[s.EdgeBucket][key]
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", o.contentType)
	w.Write(o.data)
}
