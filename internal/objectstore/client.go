// Package objectstore is a minimal S3-compatible client for Cloudflare R2.
// It signs requests with AWS Signature Version 4 and uses path-style URLs,
// which R2 serves at https://<account>.r2.cloudflarestorage.com/<bucket>/<key>.
package objectstore

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound reports a missing object.
var ErrNotFound = errors.New("object not found")

// UnsignedPayload is the payload hash for a streamed body whose digest is
// not known in advance. R2 accepts it over HTTPS.
const UnsignedPayload = "UNSIGNED-PAYLOAD"

// EmptyPayload is the SHA-256 of an empty body.
const EmptyPayload = "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855"

type Credentials struct {
	AccessKeyID     string
	SecretAccessKey string
}

// Error is a response the store refused, with its S3 error code.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Code == "" {
		return fmt.Sprintf("object store returned HTTP %d", e.Status)
	}
	return fmt.Sprintf("object store returned %s (HTTP %d)", e.Code, e.Status)
}

type Client struct {
	Endpoint    *url.URL
	Region      string
	Credentials Credentials
	HTTP        *http.Client
	Now         func() time.Time
}

// R2Endpoint is the S3 API endpoint of a Cloudflare account.
func R2Endpoint(account string) string {
	return "https://" + account + ".r2.cloudflarestorage.com"
}

// ValidEndpoint accepts HTTPS, or plain HTTP on a loopback address (a local
// emulator).
func ValidEndpoint(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return nil, errors.New("endpoint must be an https:// origin")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if ip := net.ParseIP(u.Hostname()); ip == nil || !ip.IsLoopback() {
			return nil, errors.New("plain http is allowed only on a loopback address")
		}
	default:
		return nil, errors.New("endpoint must be an https:// origin")
	}
	u.Path = ""
	return u, nil
}

func New(endpoint string, creds Credentials) (*Client, error) {
	u, err := ValidEndpoint(endpoint)
	if err != nil {
		return nil, err
	}
	return &Client{Endpoint: u, Region: "auto", Credentials: creds, HTTP: &http.Client{Timeout: 10 * time.Minute}, Now: time.Now}, nil
}

// escapePath encodes an object key as S3 expects in a canonical URI: every
// byte except unreserved characters and '/' is percent-encoded.
func escapePath(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.' || c == '~' || c == '/' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func escapeQuery(s string) string { return strings.ReplaceAll(escapePath(s), "/", "%2F") }

func canonicalQuery(q url.Values) string {
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		values := append([]string(nil), q[k]...)
		sort.Strings(values)
		for _, v := range values {
			parts = append(parts, escapeQuery(k)+"="+escapeQuery(v))
		}
	}
	return strings.Join(parts, "&")
}

func hmacSHA256(key []byte, data string) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(data))
	return h.Sum(nil)
}

// Sign adds SigV4 headers to req. The request URL must already hold the
// escaped path (RawPath) and query; payloadHash is the hex SHA-256 of the
// body, EmptyPayload or UnsignedPayload.
func Sign(req *http.Request, payloadHash string, creds Credentials, region string, t time.Time) {
	t = t.UTC()
	stamp := t.Format("20060102T150405Z")
	day := t.Format("20060102")
	req.Header.Set("x-amz-date", stamp)
	req.Header.Set("x-amz-content-sha256", payloadHash)
	host := req.URL.Host
	headers := map[string]string{"host": host}
	for name, values := range req.Header {
		lower := strings.ToLower(name)
		if lower == "authorization" || lower == "user-agent" || lower == "content-length" {
			continue
		}
		trimmed := make([]string, len(values))
		for i, v := range values {
			trimmed[i] = strings.Join(strings.Fields(v), " ")
		}
		headers[lower] = strings.Join(trimmed, ",")
	}
	names := make([]string, 0, len(headers))
	for name := range headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var canonicalHeaders strings.Builder
	for _, name := range names {
		canonicalHeaders.WriteString(name + ":" + headers[name] + "\n")
	}
	signed := strings.Join(names, ";")
	path := req.URL.EscapedPath()
	if path == "" {
		path = "/"
	}
	canonical := strings.Join([]string{req.Method, path, canonicalQuery(req.URL.Query()), canonicalHeaders.String(), signed, payloadHash}, "\n")
	digest := sha256.Sum256([]byte(canonical))
	scope := day + "/" + region + "/s3/aws4_request"
	toSign := "AWS4-HMAC-SHA256\n" + stamp + "\n" + scope + "\n" + hex.EncodeToString(digest[:])
	key := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), day)
	key = hmacSHA256(key, region)
	key = hmacSHA256(key, "s3")
	key = hmacSHA256(key, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(key, toSign))
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential="+creds.AccessKeyID+"/"+scope+", SignedHeaders="+signed+", Signature="+signature)
}

func (c *Client) objectURL(bucket, key string, query url.Values) *url.URL {
	u := *c.Endpoint
	u.Path = "/" + bucket + "/" + key
	u.RawPath = "/" + bucket + "/" + escapePath(key)
	if query != nil {
		u.RawQuery = canonicalQuery(query)
	}
	return &u
}

func (c *Client) do(ctx context.Context, method string, u *url.URL, body io.Reader, size int64, payloadHash string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.URL = u
	for k, v := range header {
		req.Header[k] = v
	}
	if body != nil {
		req.ContentLength = size
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	Sign(req, payloadHash, c.Credentials, c.Region, now())
	client := c.HTTP
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		return nil, ErrNotFound
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		defer resp.Body.Close()
		var e struct {
			Code    string `xml:"Code"`
			Message string `xml:"Message"`
		}
		_ = xml.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&e)
		return nil, &Error{Status: resp.StatusCode, Code: e.Code, Message: e.Message}
	}
	return resp, nil
}

// Put uploads size bytes from body. sha256Hex signs the payload; pass
// UnsignedPayload when it is not known.
func (c *Client) Put(ctx context.Context, bucket, key string, body io.Reader, size int64, sha256Hex, contentType string) error {
	header := http.Header{}
	if contentType != "" {
		header.Set("Content-Type", contentType)
	}
	resp, err := c.do(ctx, http.MethodPut, c.objectURL(bucket, key, nil), body, size, sha256Hex, header)
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

// Get streams an object and reports its size.
func (c *Client) Get(ctx context.Context, bucket, key string) (io.ReadCloser, int64, error) {
	resp, err := c.do(ctx, http.MethodGet, c.objectURL(bucket, key, nil), nil, 0, EmptyPayload, nil)
	if err != nil {
		return nil, 0, err
	}
	return resp.Body, resp.ContentLength, nil
}

// Head reports an object's size, or ErrNotFound.
func (c *Client) Head(ctx context.Context, bucket, key string) (int64, error) {
	resp, err := c.do(ctx, http.MethodHead, c.objectURL(bucket, key, nil), nil, 0, EmptyPayload, nil)
	if err != nil {
		return 0, err
	}
	resp.Body.Close()
	return resp.ContentLength, nil
}

// Delete removes an object. Deleting a missing object succeeds.
func (c *Client) Delete(ctx context.Context, bucket, key string) error {
	resp, err := c.do(ctx, http.MethodDelete, c.objectURL(bucket, key, nil), nil, 0, EmptyPayload, nil)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	io.Copy(io.Discard, resp.Body)
	return resp.Body.Close()
}

type Object struct {
	Key          string
	Size         int64
	LastModified time.Time
}

// List calls fn for every object under prefix, in key order.
func (c *Client) List(ctx context.Context, bucket, prefix string, fn func(Object) error) error {
	token := ""
	for {
		q := url.Values{"list-type": {"2"}, "prefix": {prefix}}
		if token != "" {
			q.Set("continuation-token", token)
		}
		u := *c.Endpoint
		u.Path, u.RawPath = "/"+bucket, "/"+escapePath(bucket)
		u.RawQuery = canonicalQuery(q)
		resp, err := c.do(ctx, http.MethodGet, &u, nil, 0, EmptyPayload, nil)
		if errors.Is(err, ErrNotFound) {
			return &Error{Status: http.StatusNotFound, Code: "NoSuchBucket"}
		}
		if err != nil {
			return err
		}
		var page struct {
			Contents []struct {
				Key          string `xml:"Key"`
				Size         string `xml:"Size"`
				LastModified string `xml:"LastModified"`
			} `xml:"Contents"`
			IsTruncated           bool   `xml:"IsTruncated"`
			NextContinuationToken string `xml:"NextContinuationToken"`
		}
		err = xml.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&page)
		resp.Body.Close()
		if err != nil {
			return err
		}
		for _, o := range page.Contents {
			size, _ := strconv.ParseInt(o.Size, 10, 64)
			modified, _ := time.Parse(time.RFC3339Nano, o.LastModified)
			if err := fn(Object{Key: o.Key, Size: size, LastModified: modified}); err != nil {
				return err
			}
		}
		if !page.IsTruncated || page.NextContinuationToken == "" {
			return nil
		}
		token = page.NextContinuationToken
	}
}
