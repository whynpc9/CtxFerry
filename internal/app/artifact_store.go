package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"filippo.io/age"
	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/whynpc9/CtxFerry/internal/provider"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// SecretSource is a provider reference to one value, never the value.
type SecretSource struct {
	Provider provider.Profile `json:"provider"`
	Locator  provider.Locator `json:"locator"`
}

type ArtifactSite struct {
	Bucket string `json:"bucket"`
	URL    string `json:"url"`
}

type ArtifactEncryption struct {
	Recipient string       `json:"recipient"`
	Identity  SecretSource `json:"identity"`
	Default   bool         `json:"default,omitempty"`
}

// ArtifactStoreSpec is the Workspace's Cloudflare R2 configuration.
type ArtifactStoreSpec struct {
	AccountID       string              `json:"accountId"`
	Endpoint        string              `json:"endpoint,omitempty"`
	Bucket          string              `json:"bucket"`
	AccessKeyID     SecretSource        `json:"accessKeyId"`
	SecretAccessKey SecretSource        `json:"secretAccessKey"`
	Site            *ArtifactSite       `json:"site,omitempty"`
	Encryption      *ArtifactEncryption `json:"encryption,omitempty"`
}

var (
	r2Account = regexp.MustCompile(`^[0-9a-f]{32}$`)
	r2Bucket  = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,61}[a-z0-9]$`)
)

func (s ArtifactStoreSpec) endpoint() string {
	if s.Endpoint != "" {
		return s.Endpoint
	}
	return objectstore.R2Endpoint(s.AccountID)
}

func validSecretSource(s SecretSource) bool {
	return validProviderProfile(s.Provider) && validLocator(s.Locator)
}

// validSiteURL accepts an https:// URL (or loopback http) ending in '/'.
func validSiteURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery != "" || u.Fragment != "" || !strings.HasSuffix(u.Path, "/") {
		return false
	}
	origin := *u
	origin.Path = ""
	_, err = objectstore.ValidEndpoint(origin.String())
	return err == nil
}

func validateArtifactStore(s ArtifactStoreSpec) error {
	invalid := func(message string) error { return Fail("invalid-artifact-store", message) }
	switch {
	case s.AccountID == "" && s.Endpoint == "":
		return invalid("give the Cloudflare account ID with --account")
	case s.AccountID != "" && !r2Account.MatchString(s.AccountID):
		return invalid("a Cloudflare account ID is 32 lowercase hexadecimal characters")
	case !r2Bucket.MatchString(s.Bucket):
		return invalid("an R2 bucket name has 3-63 lowercase letters, digits and hyphens")
	case !validSecretSource(s.AccessKeyID) || !validSecretSource(s.SecretAccessKey):
		return invalid("the R2 access key ID and secret access key need provider references")
	}
	if s.Endpoint != "" {
		if _, err := objectstore.ValidEndpoint(s.Endpoint); err != nil {
			return invalid("endpoint: " + err.Error())
		}
	}
	if s.Site != nil && (!r2Bucket.MatchString(s.Site.Bucket) || s.Site.Bucket == s.Bucket || !validSiteURL(s.Site.URL)) {
		return invalid("the site needs its own R2 bucket and an https:// URL ending in /")
	}
	if e := s.Encryption; e != nil {
		if _, err := age.ParseX25519Recipient(e.Recipient); err != nil || !validSecretSource(e.Identity) {
			return invalid("encryption needs an age1… recipient and a provider reference to its AGE-SECRET-KEY-1… identity")
		}
	}
	return nil
}

// ArtifactStoreInput is ctxferry artifact store set. The -From fields are
// secret sources such as bitwarden://<provider>/<item-id>.
type ArtifactStoreInput struct {
	Account, Endpoint, Bucket      string
	AccessKeyIDFrom, SecretKeyFrom string
	SiteBucket, SiteURL            string
	EncryptionRecipient            string
	EncryptionIdentityFrom         string
	EncryptByDefault               bool
}

type ArtifactStoreView struct {
	ID         string             `json:"id"`
	Configured bool               `json:"configured"`
	Store      *ArtifactStoreSpec `json:"store,omitempty"`
	Endpoint   string             `json:"endpoint,omitempty"`
	Changed    bool               `json:"changed,omitempty"`
}

func readArtifactStore(ctx context.Context, q queryer) (ArtifactStoreSpec, publishedEnvelope, bool, error) {
	var raw []byte
	err := q.QueryRowContext(ctx, "SELECT metadata FROM records WHERE kind=? AND coalesce(json_extract(metadata,'$.deleted'),0)=0", artifactStoreKind).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return ArtifactStoreSpec{}, publishedEnvelope{}, false, nil
	}
	if err != nil {
		return ArtifactStoreSpec{}, publishedEnvelope{}, false, err
	}
	r, err := decodeRecord(raw)
	if err != nil {
		return ArtifactStoreSpec{}, publishedEnvelope{}, false, err
	}
	return r.ArtifactStore, r.publishedEnvelope, true, nil
}

// SetArtifactStore replaces the Workspace's store configuration.
func (a App) SetArtifactStore(ctx context.Context, in ArtifactStoreInput) (ArtifactStoreView, error) {
	var out ArtifactStoreView
	db, err := a.openStore(ctx)
	if err != nil {
		return out, err
	}
	defer db.Close()
	providers, err := namedProviders(ctx, db)
	if err != nil {
		return out, err
	}
	source := func(raw, flag string) (SecretSource, error) {
		if raw == "" {
			return SecretSource{}, Fail("usage", "artifact store set requires "+flag)
		}
		p, l, err := parseSecretSource(raw, providers)
		return SecretSource{p, l}, err
	}
	spec := ArtifactStoreSpec{AccountID: strings.ToLower(in.Account), Endpoint: strings.TrimRight(in.Endpoint, "/"), Bucket: in.Bucket}
	if spec.AccessKeyID, err = source(in.AccessKeyIDFrom, "--access-key-id-from"); err != nil {
		return out, err
	}
	if spec.SecretAccessKey, err = source(in.SecretKeyFrom, "--secret-access-key-from"); err != nil {
		return out, err
	}
	if (in.SiteBucket == "") != (in.SiteURL == "") {
		return out, Fail("usage", "give both --site-bucket and --site-url, or neither")
	}
	if in.SiteBucket != "" {
		site := in.SiteURL
		if !strings.HasSuffix(site, "/") {
			site += "/"
		}
		spec.Site = &ArtifactSite{Bucket: in.SiteBucket, URL: site}
	}
	if (in.EncryptionRecipient == "") != (in.EncryptionIdentityFrom == "") {
		return out, Fail("usage", "give both --encryption-recipient and --encryption-identity-from, or neither")
	}
	if in.EncryptByDefault && in.EncryptionRecipient == "" {
		return out, Fail("usage", "--encrypt-by-default needs an encryption recipient")
	}
	if in.EncryptionRecipient != "" {
		identity, err := source(in.EncryptionIdentityFrom, "--encryption-identity-from")
		if err != nil {
			return out, err
		}
		spec.Encryption = &ArtifactEncryption{Recipient: in.EncryptionRecipient, Identity: identity, Default: in.EncryptByDefault}
	}
	if err := validateArtifactStore(spec); err != nil {
		return out, err
	}
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		current, env, found, err := readArtifactStore(ctx, c)
		if err != nil {
			return false, err
		}
		if found {
			if err := requireNoConflict(ctx, c, env.ID); err != nil {
				return false, err
			}
			if same, _ := json.Marshal(current); string(same) == mustJSON(spec) {
				out = ArtifactStoreView{ID: env.ID, Configured: true, Store: &spec, Endpoint: spec.endpoint()}
				return false, nil
			}
		}
		var workspace string
		if err := c.QueryRowContext(ctx, "SELECT id FROM workspace").Scan(&workspace); err != nil {
			return false, err
		}
		if !found {
			env = publishedEnvelope{ID: artifactStoreID(workspace), Kind: artifactStoreKind, Scope: Scope{"workspace", workspace}, Policy: Policy{"shared", "reference"}}
		}
		env.Payload, env.Deleted = spec, false
		if err := newRevision(ctx, c, &env); err != nil {
			return false, err
		}
		if err := saveEnvelope(ctx, c, env); err != nil {
			return false, err
		}
		out = ArtifactStoreView{ID: env.ID, Configured: true, Store: &spec, Endpoint: spec.endpoint(), Changed: true}
		return true, nil
	})
	return out, err
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (a App) ShowArtifactStore(ctx context.Context) (ArtifactStoreView, error) {
	db, err := store.OpenReadOnly(ctx, a.DataDir)
	if err != nil {
		return ArtifactStoreView{}, err
	}
	defer db.Close()
	spec, env, found, err := readArtifactStore(ctx, db)
	if err != nil || !found {
		return ArtifactStoreView{}, err
	}
	return ArtifactStoreView{ID: env.ID, Configured: true, Store: &spec, Endpoint: spec.endpoint()}, nil
}

// resolveSecretSource reads one value through this device's provider login.
func (a App) resolveSecretSource(ctx context.Context, q queryer, s SecretSource) ([]byte, error) {
	var workspace, device string
	if err := q.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&workspace, &device); err != nil {
		return nil, err
	}
	adapter, _, err := a.providerAdapter(s.Provider)
	if err != nil {
		return nil, Fail("secret-unavailable", Classify(err).Message)
	}
	session, err := a.deviceSession(ctx, adapter, provider.SessionKey{WorkspaceID: workspace, DeviceID: device, Profile: s.Provider}, false)
	if err != nil {
		return nil, err
	}
	defer clear(session)
	value, err := adapter.Resolve(ctx, s.Provider, session, s.Locator)
	if err != nil {
		clear(value)
		if errors.Is(err, provider.ErrAuthenticationRequired) {
			return nil, Fail("authentication-required", "provider session is no longer usable; sign in with ctxferry provider login "+s.Provider.Name)
		}
		return nil, Fail("secret-unavailable", "provider could not retrieve the referenced entry")
	}
	return bytes.TrimSpace(value), nil
}

// artifactStore is an open connection to the Workspace's object store.
type artifactStore struct {
	spec   ArtifactStoreSpec
	client *objectstore.Client
	app    App
	db     queryer
	// identity is read from the provider on first decryption.
	identity age.Identity
}

func (a App) openArtifactStore(ctx context.Context, q queryer) (*artifactStore, error) {
	spec, _, found, err := readArtifactStore(ctx, q)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, Fail("artifact-store-missing", "no artifact store is configured; set one with ctxferry artifact store set")
	}
	if err := validateArtifactStore(spec); err != nil {
		return nil, err
	}
	id, err := a.resolveSecretSource(ctx, q, spec.AccessKeyID)
	if err != nil {
		return nil, err
	}
	key, err := a.resolveSecretSource(ctx, q, spec.SecretAccessKey)
	if err != nil {
		return nil, err
	}
	client, err := objectstore.New(spec.endpoint(), objectstore.Credentials{AccessKeyID: string(id), SecretAccessKey: string(key)})
	if err != nil {
		return nil, Fail("invalid-artifact-store", err.Error())
	}
	return &artifactStore{spec: spec, client: client, app: a, db: q}, nil
}

func (s *artifactStore) recipient() (age.Recipient, error) {
	if s.spec.Encryption == nil {
		return nil, Fail("encryption-unavailable", "the artifact store has no encryption recipient; add one with ctxferry artifact store set --encryption-recipient")
	}
	return age.ParseX25519Recipient(s.spec.Encryption.Recipient)
}

func (s *artifactStore) decryptionIdentity(ctx context.Context) (age.Identity, error) {
	if s.identity != nil {
		return s.identity, nil
	}
	if s.spec.Encryption == nil {
		return nil, Fail("encryption-unavailable", "this artifact is encrypted, but the artifact store has no encryption identity")
	}
	value, err := s.app.resolveSecretSource(ctx, s.db, s.spec.Encryption.Identity)
	if err != nil {
		return nil, err
	}
	defer clear(value)
	identity, err := age.ParseX25519Identity(string(value))
	if err != nil {
		return nil, Fail("encryption-unavailable", "the encryption identity entry is not an AGE-SECRET-KEY-1… key")
	}
	if identity.Recipient().String() != s.spec.Encryption.Recipient {
		return nil, Fail("encryption-unavailable", "the encryption identity does not match the store's recipient")
	}
	s.identity = identity
	return identity, nil
}

func storeFailure(err error, action string) error {
	if _, ok := err.(*Error); ok {
		return err
	}
	var refused *objectstore.Error
	if errors.As(err, &refused) && (refused.Status == http.StatusForbidden || refused.Status == http.StatusUnauthorized) {
		return &Error{Code: "artifact-store-denied", Message: "the object store refused to " + action + " (" + refused.Error() + "); check the R2 API token's permissions"}
	}
	return &Error{Code: "artifact-store-unreachable", Message: "could not " + action + ": " + err.Error()}
}

// ArtifactStoreCheck reports what this device can do with the store.
type ArtifactStoreCheck struct {
	Endpoint string `json:"endpoint"`
	Bucket   string `json:"bucket"`
	// Blobs is ok when this device's token can write, read and delete.
	Blobs string `json:"blobs"`
	// Site is protected (anonymous requests are refused, so reports can be
	// published), public, unverified or failed.
	Site       string   `json:"site,omitempty"`
	SiteURL    string   `json:"siteUrl,omitempty"`
	Encryption string   `json:"encryption,omitempty"`
	Problems   []string `json:"problems"`
	Ready      bool     `json:"ready"`
}

const siteCanary = ".ctxferry-canary"

// CheckArtifactStore probes the store with this device's credentials and
// confirms that the site refuses anonymous requests.
func (a App) CheckArtifactStore(ctx context.Context) (ArtifactStoreCheck, error) {
	out := ArtifactStoreCheck{Problems: []string{}}
	db, err := a.openStore(ctx)
	if err != nil {
		return out, err
	}
	defer db.Close()
	s, err := a.openArtifactStore(ctx, db)
	if err != nil {
		return out, err
	}
	out.Endpoint, out.Bucket = s.spec.endpoint(), s.spec.Bucket
	device, err := readDevice(ctx, db)
	if err != nil {
		return out, err
	}
	probe := ".ctxferry-probe/" + device.ID
	if err := s.probe(ctx, s.spec.Bucket, probe); err != nil {
		out.Blobs = "failed"
		out.Problems = append(out.Problems, "blob bucket: "+Classify(storeFailure(err, "write, read and delete a probe")).Message)
	} else {
		out.Blobs = "ok"
	}
	if s.spec.Site != nil {
		out.SiteURL = s.spec.Site.URL
		state, problem := s.checkSite(ctx)
		out.Site = state
		if problem != "" {
			out.Problems = append(out.Problems, problem)
		}
		if err := recordSiteCheck(ctx, a, db, s.spec.Site.URL, state); err != nil {
			return out, err
		}
	}
	if s.spec.Encryption != nil {
		if _, err := s.decryptionIdentity(ctx); err != nil {
			out.Encryption = Classify(err).Code
			out.Problems = append(out.Problems, Classify(err).Message)
		} else {
			out.Encryption = "ready"
		}
	}
	out.Ready = len(out.Problems) == 0
	return out, nil
}

func (s *artifactStore) probe(ctx context.Context, bucket, key string) error {
	data := []byte("ctxferry probe " + now())
	if err := s.client.Put(ctx, bucket, key, bytes.NewReader(data), int64(len(data)), digest(data), "text/plain"); err != nil {
		return err
	}
	body, _, err := s.client.Get(ctx, bucket, key)
	if err != nil {
		return err
	}
	got, err := io.ReadAll(io.LimitReader(body, 1024))
	body.Close()
	if err != nil {
		return err
	}
	if !bytes.Equal(got, data) {
		return Fail("artifact-store-unreachable", "the store returned different bytes for the probe")
	}
	return s.client.Delete(ctx, bucket, key)
}

// checkSite uploads a canary and requests it without credentials. Only a
// refusal or a redirect to another host (a login page) counts as protected.
func (s *artifactStore) checkSite(ctx context.Context) (string, string) {
	site := s.spec.Site
	token := make([]byte, 16)
	rand.Read(token)
	canary := []byte("ctxferry canary " + hex.EncodeToString(token))
	if err := s.client.Put(ctx, site.Bucket, siteCanary, bytes.NewReader(canary), int64(len(canary)), digest(canary), "text/plain"); err != nil {
		return "failed", "site bucket: " + Classify(storeFailure(err, "write the site canary")).Message
	}
	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, site.URL+siteCanary, nil)
	if err != nil {
		return "failed", err.Error()
	}
	resp, err := client.Do(req)
	if err != nil {
		return "unverified", "the site URL could not be reached: " + err.Error()
	}
	defer resp.Body.Close()
	siteURL, _ := url.Parse(site.URL)
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return "public", "the site served a file to an anonymous request; protect " + siteURL.Host + " with a Cloudflare Access application before publishing reports"
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return "protected", ""
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		location, err := resp.Location()
		if err == nil && location.Host != "" && location.Host != siteURL.Host {
			return "protected", ""
		}
	}
	return "unverified", "the site answered an anonymous request with HTTP " + resp.Status + ", which is neither a refusal nor a login redirect"
}

func recordSiteCheck(ctx context.Context, a App, db *sql.DB, siteURL, state string) error {
	return store.Write(ctx, db, func(c *sql.Conn) error {
		_, err := c.ExecContext(ctx, `INSERT INTO artifact_site_checks(url,state,checked_at) VALUES(?,?,?)
			ON CONFLICT(url) DO UPDATE SET state=excluded.state, checked_at=excluded.checked_at`, siteURL, state, now())
		return err
	})
}

// siteRecheck is how long a passed site check is trusted before publishing
// checks again, so Access removed later stops publication within a day.
const siteRecheck = 24 * time.Hour

// siteProtected runs the site check before publishing, at most once a day
// per site URL on this device while it passes.
func (s *artifactStore) siteProtected(ctx context.Context, db *sql.DB) (bool, string, error) {
	if s.spec.Site == nil {
		return false, "", nil
	}
	var state, checked string
	err := db.QueryRowContext(ctx, "SELECT state,checked_at FROM artifact_site_checks WHERE url=?", s.spec.Site.URL).Scan(&state, &checked)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, "", err
	}
	if at, err := time.Parse(time.RFC3339Nano, checked); state == "protected" && err == nil && time.Since(at) < siteRecheck {
		return true, "", nil
	}
	state, problem := s.checkSite(ctx)
	if err := recordSiteCheck(ctx, s.app, db, s.spec.Site.URL, state); err != nil {
		return false, "", err
	}
	return state == "protected", problem, nil
}
