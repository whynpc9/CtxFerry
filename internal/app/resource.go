package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"maps"
	"net"
	"net/netip"
	"net/url"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"github.com/whynpc9/CtxFerry/internal/store"
)

// ResourceSpec is the synced description of one Resource (ADR 0003). Endpoint
// is one credential-free service URI. A child Resource (ParentID set) with no
// endpoint inherits its parent's, and one whose endpoint is only a path
// ("/DMR_BIZ") inherits the parent's scheme, user, host and port with its own
// path. Attributes are inherited shallowly.
type ResourceSpec struct {
	Identity   string            `json:"identity"`
	ParentID   string            `json:"parentId,omitempty"`
	Purpose    string            `json:"purpose"`
	Endpoint   string            `json:"endpoint"`
	Attributes map[string]string `json:"attributes"`
}

type Resource struct {
	ResourceSpec
	ID        string `json:"id"`
	Scope     Scope  `json:"scope"`
	Policy    Policy `json:"policy"`
	Revision  string `json:"revision"`
	UpdatedAt string `json:"updatedAt"`
}

// ResourceSecret summarizes one SecretBinding alias usable on a Resource
// (directly bound or inherited from its parent) without revealing values.
type ResourceSecret struct {
	Alias          string `json:"alias"`
	ConfirmEachRun bool   `json:"confirmEachRun,omitempty"`
}

// ResourceEntry is the bounded index entry context show lists.
type ResourceEntry struct {
	Identity string           `json:"identity"`
	Parent   string           `json:"parent,omitempty"`
	Endpoint string           `json:"endpoint,omitempty"`
	Secrets  []ResourceSecret `json:"secrets,omitempty"`
	Purpose  string           `json:"purpose"`
}

// resourceSecrets returns the sorted SecretBinding aliases usable on r,
// including aliases inherited from r's parent when r has no binding of the
// same alias.
func resourceSecrets(bindings []SecretBinding, r Resource) []ResourceSecret {
	byAlias := map[string]ResourceSecret{}
	if r.ParentID != "" {
		for _, b := range bindings {
			if b.ResourceID == r.ParentID {
				byAlias[b.Alias] = ResourceSecret{Alias: b.Alias, ConfirmEachRun: b.TrustMode == trustConfirmEachRun}
			}
		}
	}
	for _, b := range bindings {
		if b.ResourceID == r.ID {
			byAlias[b.Alias] = ResourceSecret{Alias: b.Alias, ConfirmEachRun: b.TrustMode == trustConfirmEachRun}
		}
	}
	if len(byAlias) == 0 {
		return nil
	}
	out := make([]ResourceSecret, 0, len(byAlias))
	for _, s := range byAlias {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b ResourceSecret) int { return strings.Compare(a.Alias, b.Alias) })
	return out
}

type ResourceList struct {
	Project   Project    `json:"project"`
	Resources []Resource `json:"resources"`
}

// ResourceEndpoint is the effective endpoint of a Resource on this device.
// Status is resolved or missing. Source says where the URI comes from: the
// Resource, its parent, this device's override or the parent's override.
// ResourceEndpoint is a Resource's endpoint on this device. Status is
// resolved, missing, or invalid when a path-only child cannot apply to its
// parent's endpoint here (Problem says why). URI is set only when resolved.
type ResourceEndpoint struct {
	Status  string `json:"status"`
	Source  string `json:"source,omitempty"`
	URI     string `json:"uri,omitempty"`
	Problem string `json:"problem,omitempty"`
}

type ResourceDetail struct {
	Resource    Resource          `json:"resource"`
	Parent      *Resource         `json:"parent,omitempty"`
	Attributes  map[string]string `json:"attributes"`
	Environment Environment       `json:"environment"`
	Endpoint    ResourceEndpoint  `json:"endpoint"`
	// Override is this device's own endpoint override, if any.
	Override string `json:"override,omitempty"`
}

var resourceToken = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// resourceName is a Resource identity or SecretBinding alias. It has no dots,
// so a template placeholder splits unambiguously.
var resourceName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)

var attributeKey = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,62}$`)
var hostLabel = regexp.MustCompile(`^[a-zA-Z0-9_](?:[a-zA-Z0-9_-]{0,61}[a-zA-Z0-9])?$`)
var uriScheme = regexp.MustCompile(`^[a-z][a-z0-9+.-]{0,31}$`)

// pathSchemes name a file or socket instead of a network service.
var pathSchemes = []string{"file", "unix", "sqlite"}

// defaultPorts fill .port for service URIs that leave the port out.
var defaultPorts = map[string]string{
	"http": "80", "https": "443", "mysql": "3306", "mariadb": "3306", "postgres": "5432", "postgresql": "5432",
	"dm": "5236", "redis": "6379", "rediss": "6379", "mongodb": "27017", "sqlserver": "1433", "mssql": "1433",
	"oracle": "1521", "amqp": "5672", "amqps": "5671", "ldap": "389", "ldaps": "636", "nats": "4222",
	"kafka": "9092", "clickhouse": "9000", "ssh": "22", "sftp": "22", "ftp": "21",
}

// Endpoint is a parsed service URI.
type Endpoint struct {
	Scheme string
	User   string
	Host   string
	Port   string
	// Path is the database or path of a service URI without its leading
	// slash, or the file or socket path of a path URI.
	Path string
	URL  string
}

// Address is host:port (host alone without a port), empty for path URIs.
func (e Endpoint) Address() string {
	if e.Host == "" || e.Port == "" {
		return e.Host
	}
	return net.JoinHostPort(e.Host, e.Port)
}

func (e Endpoint) pathScheme() bool { return slices.Contains(pathSchemes, e.Scheme) }

func endpointFail(message string) error { return Fail("invalid-endpoint", message) }

func validPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n != 0 && strconv.FormatUint(n, 10) == port
}

// validHost rejects hosts that cannot identify one machine. Whether the host
// is reachable from a device is the network's concern, not CtxFerry's.
func validHost(host string) error {
	if host == "" {
		return endpointFail("endpoint host is required")
	}
	if addr, err := netip.ParseAddr(strings.TrimSuffix(host, ".")); err == nil {
		if addr = addr.Unmap(); addr.IsUnspecified() || addr.IsMulticast() {
			return endpointFail("endpoint must identify one host")
		}
		return nil
	}
	name := strings.ToLower(strings.TrimSuffix(host, "."))
	if len(name) > 253 {
		return endpointFail("endpoint host is invalid")
	}
	for _, label := range strings.Split(name, ".") {
		if !hostLabel.MatchString(label) {
			return endpointFail("endpoint host is invalid")
		}
	}
	return nil
}

// secretQueryKey names query parameters that carry credentials. It matches
// whole names, ignoring case, "_" and "-", so access_token, sslpassword and
// X-Amz-Signature are refused while authSource and authMechanism are not.
func secretQueryKey(key string) bool {
	key = strings.NewReplacer("_", "", "-", "").Replace(strings.ToLower(key))
	switch key {
	case "pass", "auth", "key", "sig":
		return true
	}
	for _, suffix := range []string{"password", "passwd", "pwd", "secret", "token", "apikey", "credential", "credentials", "signature"} {
		if strings.HasSuffix(key, suffix) {
			return true
		}
	}
	return false
}

// normalizeEndpoint parses a service URI and returns its normalized form. A
// bare host:port is tcp://host:port.
func normalizeEndpoint(raw string, shared bool) (string, error) {
	e, err := parseEndpoint(raw, shared)
	return e.URL, err
}

// parseEndpoint reads a credential-free service URI: tcp://host:port (and its
// alias local-tcp://), scheme://[user@]host[:port][/path][?query] such as
// mysql://root@127.0.0.1:3306/sakila, or a path URI (file://, unix://,
// sqlite://). Passwords, password-like query parameters and fragments are
// refused: secrets come from SecretBindings. A shared file or sqlite path must
// be relative to the checkout; an absolute one belongs in resource override.
func parseEndpoint(raw string, shared bool) (Endpoint, error) {
	if raw == "" || len(raw) > 2048 || !plainText(raw, 2048) || strings.ContainsAny(raw, "\n\t") {
		return Endpoint{}, endpointFail("endpoint must be a single-line URI of at most 2048 bytes")
	}
	scheme, rest, ok := strings.Cut(raw, "://")
	if !ok {
		scheme, rest = "tcp", raw
	}
	scheme = strings.ToLower(scheme)
	if !uriScheme.MatchString(scheme) {
		return Endpoint{}, endpointFail("endpoint scheme must be a lowercase URI scheme such as tcp, postgres or file")
	}
	switch {
	case slices.Contains(pathSchemes, scheme):
		p := rest
		if p == "" || strings.ContainsAny(p, "?#\\") {
			return Endpoint{}, endpointFail(scheme + ":// requires a slash-separated path")
		}
		if strings.HasPrefix(p, "/") {
			// file:///abs/path and unix:///abs/path name device paths.
			if shared && scheme != "unix" {
				return Endpoint{}, endpointFail("shared " + scheme + ":// endpoints must be checkout-relative; set an absolute path with ctxferry resource override")
			}
			p = path.Clean(p)
		} else if p = path.Clean(p); !portablePath(p) || p == "." {
			return Endpoint{}, endpointFail(scheme + ":// path must be relative to the checkout without . or .. segments")
		}
		return Endpoint{Scheme: scheme, Path: p, URL: scheme + "://" + p}, nil
	case scheme == "tcp" || scheme == "local-tcp":
		host, port, err := net.SplitHostPort(rest)
		if err != nil || !validPort(port) {
			return Endpoint{}, endpointFail("use tcp://host:port, such as tcp://db.example.com:5432")
		}
		if err := validHost(host); err != nil {
			return Endpoint{}, err
		}
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		return Endpoint{Scheme: scheme, Host: host, Port: port, URL: scheme + "://" + net.JoinHostPort(host, port)}, nil
	}
	u, err := url.Parse(scheme + "://" + rest)
	if err != nil || u.Opaque != "" || u.Host == "" {
		return Endpoint{}, endpointFail("use a service URI such as " + scheme + "://user@host:port/database")
	}
	if u.Fragment != "" || strings.Contains(raw, "#") {
		return Endpoint{}, endpointFail("service URIs must not contain a fragment")
	}
	e := Endpoint{Scheme: scheme}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			return Endpoint{}, endpointFail("service URIs must not contain a password; bind it with ctxferry secret bind and reference {{secret.<alias>}}")
		}
		if e.User = u.User.Username(); e.User == "" || !fieldText(e.User) {
			return Endpoint{}, endpointFail("service URI user is invalid")
		}
	}
	// url.Query drops malformed pairs, such as a value with a bare ';', which
	// would hide a credential that u.String() keeps.
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return Endpoint{}, endpointFail("service URI query is malformed; percent-encode each parameter")
	}
	for key, values := range query {
		if secretQueryKey(key) || slices.ContainsFunc(values, secretLike) {
			return Endpoint{}, endpointFail("service URIs must not carry credentials in query parameter " + key + "; bind them with ctxferry secret bind")
		}
	}
	host, port := u.Hostname(), u.Port()
	if err := validHost(host); err != nil {
		return Endpoint{}, err
	}
	if port != "" && !validPort(port) {
		return Endpoint{}, endpointFail("endpoint port is invalid")
	}
	u.Host = strings.ToLower(u.Host)
	e.Host, e.Port = strings.ToLower(host), port
	if e.Port == "" {
		e.Port = defaultPorts[scheme]
	}
	e.Path = strings.TrimPrefix(u.Path, "/")
	e.URL = u.String()
	return e, nil
}

// childPath reads the path-only endpoint of a child Resource ("DMR_BIZ" or
// "/DMR_BIZ") and returns its stored form, "/DMR_BIZ". ok is false for a
// full URI.
func childPath(raw string) (string, bool, error) {
	if strings.Contains(raw, "://") {
		return "", false, nil
	}
	// A bare host:port is tcp://host:port, as it is without a parent.
	if !strings.Contains(raw, "/") {
		if _, port, err := net.SplitHostPort(raw); err == nil && validPort(port) {
			return "", false, nil
		}
	}
	p := strings.TrimPrefix(raw, "/")
	if p == "" || len(p) > 1024 || !fieldText(p) || strings.ContainsAny(p, "?#\\ ") || slices.Contains(strings.Split(p, "/"), "..") {
		return "", true, endpointFail("a child Resource's endpoint is a full URI or a path such as /DMR_BIZ")
	}
	return "/" + p, true, nil
}

// withPath replaces the path of a service URI.
func withPath(base, p string) (string, error) {
	e, err := parseEndpoint(base, false)
	if err != nil {
		return "", err
	}
	if e.pathScheme() || e.Scheme == "tcp" || e.Scheme == "local-tcp" {
		return "", endpointFail("a path-only child endpoint needs a parent service URI such as dm://user@host:5236, not " + e.Scheme + "://")
	}
	u, err := url.Parse(e.URL)
	if err != nil {
		return "", endpointFail("parent endpoint is invalid")
	}
	u.Path, u.RawPath = p, ""
	return u.String(), nil
}

// resolvePath anchors a relative path URI at the checkout root and gives an
// absolute one this platform's form. The URL keeps the URI.
func (e Endpoint) resolvePath(root string) Endpoint {
	if !e.pathScheme() || e.Path == "" {
		return e
	}
	if strings.HasPrefix(e.Path, "/") {
		e.Path = nativeAbsolutePath(e.Path)
		return e
	}
	if root == "" {
		return e
	}
	e.Path = filepath.Join(root, filepath.FromSlash(e.Path))
	e.URL = e.Scheme + "://" + filepath.ToSlash(e.Path)
	if !strings.HasPrefix(filepath.ToSlash(e.Path), "/") {
		e.URL = e.Scheme + ":///" + filepath.ToSlash(e.Path)
	}
	return e
}

// windowsPaths reports whether native paths are Windows paths.
var windowsPaths = runtime.GOOS == "windows"

// nativeAbsolutePath turns the path of an absolute file:// or unix:// URI
// into a native path: on Windows /C:/data/db.sqlite is C:\data\db.sqlite.
func nativeAbsolutePath(p string) string {
	if !windowsPaths {
		return p
	}
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' && ('A' <= p[1] && p[1] <= 'Z' || 'a' <= p[1] && p[1] <= 'z') {
		p = p[1:]
	}
	return strings.ReplaceAll(p, "/", `\`)
}

func validAttributes(attrs map[string]string) bool {
	if len(attrs) > 64 {
		return false
	}
	for k, v := range attrs {
		if !attributeKey.MatchString(k) || !plainText(v, 1024) {
			return false
		}
	}
	return true
}

func validateResourceSpec(spec ResourceSpec, shared bool) error {
	if !resourceName.MatchString(spec.Identity) {
		return Fail("invalid-resource", "Resource name must be a lowercase slug of at most 63 characters without dots")
	}
	if spec.ParentID != "" && !validUUID(spec.ParentID) {
		return Fail("invalid-resource", "parent must be a Resource UUID")
	}
	if !plainText(spec.Purpose, 1024) {
		return Fail("invalid-resource", "purpose must be plain text of at most 1024 bytes")
	}
	if spec.Attributes == nil {
		return Fail("invalid-resource", "attributes are required")
	}
	if spec.Endpoint != "" {
		if p, pathOnly, err := childPath(spec.Endpoint); pathOnly {
			if err != nil || spec.ParentID == "" || p != spec.Endpoint {
				return Fail("invalid-resource", "only a child Resource has a path-only endpoint, stored as /<path>")
			}
		} else if normalized, err := normalizeEndpoint(spec.Endpoint, shared); err != nil {
			return err
		} else if normalized != spec.Endpoint {
			return Fail("invalid-resource", "the endpoint must be a normalized URI")
		}
	}
	if !validAttributes(spec.Attributes) {
		return Fail("invalid-resource", "attributes need at most 64 keys of letters, digits, _ and - with plain-text values of at most 1024 bytes")
	}
	if shared {
		for _, v := range spec.Attributes {
			if secretLike(v) {
				return Fail("secret-detected", "an attribute value looks like a secret; store it with secret bind")
			}
		}
	}
	return nil
}

func resourceFromRecord(r remoteRecord) Resource {
	return Resource{ResourceSpec: r.Resource, ID: r.ID, Scope: r.Scope, Policy: r.Policy, Revision: r.Revision, UpdatedAt: r.Provenance.UpdatedAt}
}

func resourceRecord(raw []byte) (remoteRecord, error) {
	r, err := decodeRecord(raw)
	if err != nil {
		return r, err
	}
	if r.Kind != "resource" || r.Scope.Kind != "project" || !validPolicy(r.Policy) || r.Policy.AgentDisclosure != "full" {
		return r, Fail("invalid-resource", "invalid Resource record scope or policy")
	}
	return r, validateResourceSpec(r.Resource, r.Policy.Storage == "shared")
}

// ResourceInput is resource add: an upsert by name within the Project.
type ResourceInput struct {
	Name       string
	Parent     string
	Purpose    string
	Endpoint   string
	Attributes map[string]string
	Local      bool
}

type ResourceReceipt struct {
	Resource Resource `json:"resource"`
	Created  bool     `json:"created"`
}

func (a App) AddResource(ctx context.Context, selector, cwd string, in ResourceInput) (ResourceReceipt, error) {
	var out ResourceReceipt
	storage := "shared"
	if in.Local {
		storage = "local-only"
	}
	spec := ResourceSpec{Identity: in.Name, Purpose: in.Purpose, Attributes: map[string]string{}}
	maps.Copy(spec.Attributes, in.Attributes)
	pathOnly := false
	if in.Endpoint != "" {
		var err error
		if in.Parent != "" {
			spec.Endpoint, pathOnly, err = childPath(in.Endpoint)
			if err != nil {
				return out, err
			}
		}
		if !pathOnly {
			if spec.Endpoint, err = normalizeEndpoint(in.Endpoint, !in.Local); err != nil {
				return out, err
			}
		}
	}
	if in.Parent != "" {
		// Checked against the parent below; a placeholder passes the shape check.
		spec.ParentID = uuid.Nil.String()
	}
	if err := validateResourceSpec(spec, !in.Local); err != nil {
		return out, err
	}
	spec.ParentID = ""
	if !in.Local {
		release, err := a.syncOwner(ctx)
		if err != nil {
			return out, err
		}
		defer release()
	}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	err = a.mutateCatalog(ctx, db, func(c *sql.Conn) (bool, error) {
		resources, err := projectResources(ctx, c, project.ID)
		if err != nil {
			return false, err
		}
		if in.Parent != "" {
			parent, err := findResource(resources, in.Parent)
			if err != nil {
				return false, err
			}
			if parent.ParentID != "" {
				return false, Fail("invalid-resource", "a parent Resource cannot itself have a parent")
			}
			if !in.Local && parent.Policy.Storage != "shared" {
				return false, Fail("invalid-resource", "a synced Resource cannot have a device-local parent")
			}
			if parent.Identity == in.Name {
				return false, Fail("invalid-resource", "a Resource cannot be its own parent")
			}
			if pathOnly {
				// The child joins the parent's endpoint here, which this
				// device's override replaces.
				base := parent.Endpoint
				device, err := readDevice(ctx, c)
				if err != nil {
					return false, err
				}
				if override, err := readOverride(ctx, c, device.ID, parent.ID); err != nil {
					return false, err
				} else if override != "" {
					base = override
				}
				if base != "" {
					if _, err := withPath(base, spec.Endpoint); err != nil {
						return false, err
					}
				}
			}
			spec.ParentID = parent.ID
		}
		env := publishedEnvelope{SchemaVersion: 1, Kind: "resource", Scope: Scope{"project", project.ID}, Policy: Policy{storage, "full"}, Payload: spec}
		wasShared := false
		existing, err := findResource(resources, in.Name)
		switch {
		case err == nil:
			if err := requireNoConflict(ctx, c, existing.ID); err != nil {
				return false, err
			}
			if err := childrenFit(resources, existing.ID, spec.Endpoint); err != nil {
				return false, err
			}
			for _, r := range resources {
				if r.ParentID == existing.ID && spec.ParentID != "" {
					return false, Fail("invalid-resource", "a Resource with children cannot have a parent")
				}
				if r.ParentID == existing.ID && in.Local && r.Policy.Storage == "shared" {
					return false, Fail("invalid-resource", "a Resource with synced children must stay synced")
				}
			}
			if in.Local && existing.Policy.Storage == "shared" {
				// SecretBindings always sync, so their Resource must too.
				bindings, err := projectBindings(ctx, c, project.ID)
				if err != nil {
					return false, err
				}
				if slices.ContainsFunc(bindings, func(b SecretBinding) bool { return b.ResourceID == existing.ID }) {
					return false, Fail("invalid-resource", "a Resource with SecretBindings must stay synced; unbind them first")
				}
			}
			if reflectEqualSpec(existing.ResourceSpec, spec) && existing.Policy.Storage == storage {
				out.Resource = existing
				return false, nil
			}
			env.ID, env.PreviousRevision = existing.ID, existing.Revision
			wasShared = existing.Policy.Storage == "shared"
		case Classify(err).Code == "resource-not-found":
			env.ID = uuid.NewString()
			out.Created = true
		default:
			return false, err
		}
		env.Revision, env.OperationID = uuid.NewString(), uuid.NewString()
		env.Provenance.UpdatedAt = now()
		if err := c.QueryRowContext(ctx, "SELECT workspace.id, device.id FROM workspace CROSS JOIN device").Scan(&env.WorkspaceID, &env.Provenance.DeviceID); err != nil {
			return false, err
		}
		raw, err := json.Marshal(env)
		if err != nil {
			return false, err
		}
		// Each field can pass validation while JSON escaping (< as \u003c)
		// grows the envelope past what a published record may hold.
		if len(raw) > MetadataLimit {
			return false, Fail("size-limit", "the Resource record exceeds 256 KiB once encoded; shorten its attributes or purpose")
		}
		if _, err = c.ExecContext(ctx, "INSERT INTO records VALUES(?,?,'resource',?) ON CONFLICT(id) DO UPDATE SET metadata=excluded.metadata", env.ID, project.ID, string(raw)); err != nil {
			return false, err
		}
		out.Resource = resourceFromRecord(remoteRecord{publishedEnvelope: env, Resource: spec})
		return !in.Local || wasShared, nil
	})
	return out, err
}

// childrenFit checks that every path-only child of parent still resolves
// under the parent's new endpoint, as adding that child under it would.
func childrenFit(resources []Resource, parent, endpoint string) error {
	if endpoint == "" {
		return nil
	}
	for _, r := range resources {
		if r.ParentID != parent || !strings.HasPrefix(r.Endpoint, "/") {
			continue
		}
		if _, err := withPath(endpoint, r.Endpoint); err != nil {
			return &Error{Code: "invalid-endpoint", Message: "child Resource " + r.Identity + " has the path-only endpoint " + r.Endpoint +
				", which needs a service URI parent such as dm://user@host:5236; give it a full endpoint first, or keep a service URI here"}
		}
	}
	return nil
}

func reflectEqualSpec(a, b ResourceSpec) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func sortedSet(values []string) []string {
	out := slices.Clone(values)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

const liveResources = ` FROM records WHERE kind='resource' AND project_id=? AND coalesce(json_extract(metadata,'$.deleted'),0)=0`

// projectResources lists the Project's live Resources ordered by name.
func projectResources(ctx context.Context, db projectReader, projectID string) ([]Resource, error) {
	rows, err := db.QueryContext(ctx, "SELECT metadata"+liveResources+" AND "+live("records.id"), projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Resource{}
	for rows.Next() {
		var raw []byte
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		r, err := resourceRecord(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, resourceFromRecord(r))
	}
	slices.SortFunc(out, func(a, b Resource) int { return strings.Compare(a.Identity+"\x00"+a.ID, b.Identity+"\x00"+b.ID) })
	return out, rows.Err()
}

// findResource resolves a Resource name or UUID among a Project's Resources.
func findResource(resources []Resource, ref string) (Resource, error) {
	for _, r := range resources {
		if r.ID == ref {
			return r, nil
		}
	}
	var found []Resource
	for _, r := range resources {
		if r.Identity == ref {
			found = append(found, r)
		}
	}
	switch len(found) {
	case 0:
		return Resource{}, &Error{Code: "resource-not-found", Message: "Resource " + ref + " was not found in this Project"}
	case 1:
		return found[0], nil
	}
	return Resource{}, Fail("ambiguous-resource", "several Resources are named "+ref+"; use the UUID from resource list")
}

func (a App) ListResources(ctx context.Context, selector, cwd string) (ResourceList, error) {
	out := ResourceList{Resources: []Resource{}}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	out.Project = project
	out.Resources, err = projectResources(ctx, db, project.ID)
	return out, err
}

type resourceReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// readOverride is this device's endpoint override for one Resource, empty
// when it has none.
func readOverride(ctx context.Context, q rowQuerier, device, id string) (string, error) {
	var endpoint string
	err := q.QueryRowContext(ctx, "SELECT endpoint FROM resource_overrides WHERE resource_id=? AND device_id=?", id, device).Scan(&endpoint)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return endpoint, err
}

// resourceView is a Resource resolved for this device: its parent, merged
// attributes and effective endpoint.
type resourceView struct {
	resource   Resource
	parent     *Resource
	attributes map[string]string
	endpoint   ResourceEndpoint
	override   string
}

// viewResource resolves inheritance and the effective endpoint of one
// Resource: this device's override, else the Resource's own URI, else the
// parent's override or URI, with a path-only child endpoint applied to it.
func viewResource(ctx context.Context, q rowQuerier, device string, resources []Resource, r Resource) (resourceView, error) {
	v := resourceView{resource: r, attributes: map[string]string{}}
	if r.ParentID != "" {
		i := slices.IndexFunc(resources, func(p Resource) bool { return p.ID == r.ParentID })
		if i < 0 {
			return v, Fail("binding-missing", "the parent of Resource "+r.Identity+" is unavailable")
		}
		parent := resources[i]
		v.parent = &parent
		maps.Copy(v.attributes, parent.Attributes)
	}
	maps.Copy(v.attributes, r.Attributes)
	var err error
	if v.override, err = readOverride(ctx, q, device, r.ID); err != nil {
		return v, err
	}
	_, pathOnly, _ := childPath(r.Endpoint)
	pathOnly = pathOnly && r.Endpoint != ""
	switch {
	case v.override != "":
		v.endpoint = ResourceEndpoint{Status: "resolved", Source: "override", URI: v.override}
	case r.Endpoint != "" && !pathOnly:
		v.endpoint = ResourceEndpoint{Status: "resolved", Source: "resource", URI: r.Endpoint}
	case v.parent != nil:
		base, source := v.parent.Endpoint, "parent"
		inherited, err := readOverride(ctx, q, device, v.parent.ID)
		if err != nil {
			return v, err
		}
		if inherited != "" {
			base, source = inherited, "parent-override"
		}
		if base == "" {
			v.endpoint = ResourceEndpoint{Status: "missing"}
			break
		}
		if pathOnly {
			// Another device's override can make a synced child unusable
			// here; report it on this Resource rather than failing every
			// view that lists the Project's Resources.
			joined, err := withPath(base, r.Endpoint)
			if err != nil {
				v.endpoint = ResourceEndpoint{Status: "invalid", Source: source, Problem: "the parent endpoint " + base + " cannot take it: " + Classify(err).Message}
				break
			}
			base = joined
		}
		v.endpoint = ResourceEndpoint{Status: "resolved", Source: source, URI: base}
	default:
		v.endpoint = ResourceEndpoint{Status: "missing"}
	}
	return v, nil
}

// endpoint parses the effective URI, anchoring relative paths at root.
func (v resourceView) parsedEndpoint(root string) (Endpoint, error) {
	if v.endpoint.Status == "invalid" {
		return Endpoint{}, v.invalidEndpoint()
	}
	if v.endpoint.Status != "resolved" {
		return Endpoint{}, endpointMissing(v.resource.Identity)
	}
	e, err := parseEndpoint(v.endpoint.URI, false)
	if err != nil {
		return e, err
	}
	return e.resolvePath(root), nil
}

func (v resourceView) invalidEndpoint() error {
	return &Error{Code: "invalid-endpoint", Message: "Resource " + v.resource.Identity + " has no usable endpoint on this device: " + v.endpoint.Problem,
		Details: map[string]any{"resource": v.resource.Identity}}
}

func endpointMissing(name string) error {
	return &Error{Code: "endpoint-missing", Message: "Resource " + name + " has no endpoint; set one with ctxferry resource add " + name +
		" --endpoint <uri> or on this device with ctxferry resource override " + name + " <uri>", Details: map[string]any{"resource": name}}
}

// SetResourceOverride sets or clears this device's endpoint override for a
// Resource, for a local port or path that differs from the shared URI. The
// override is a full URI and never leaves this device.
func (a App) SetResourceOverride(ctx context.Context, selector, cwd, ref, endpoint string, clearOverride bool) (ResourceDetail, error) {
	var out ResourceDetail
	if clearOverride == (endpoint != "") {
		return out, Fail("usage", "give an endpoint URI, or --clear")
	}
	var err error
	if endpoint != "" {
		if endpoint, err = normalizeEndpoint(endpoint, false); err != nil {
			return out, err
		}
	}
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return out, err
	}
	defer db.Close()
	var id string
	err = store.Write(ctx, db, func(c *sql.Conn) error {
		resources, err := projectResources(ctx, c, project.ID)
		if err != nil {
			return err
		}
		r, err := findResource(resources, ref)
		if err != nil {
			return err
		}
		id = r.ID
		if err := childrenFit(resources, r.ID, endpoint); err != nil {
			return err
		}
		if clearOverride {
			_, err := c.ExecContext(ctx, "DELETE FROM resource_overrides WHERE resource_id=? AND device_id=(SELECT id FROM device)", id)
			return err
		}
		_, err = c.ExecContext(ctx, `INSERT INTO resource_overrides(resource_id,device_id,endpoint) SELECT ?,id,? FROM device WHERE true
			ON CONFLICT(resource_id,device_id) DO UPDATE SET endpoint=excluded.endpoint`, id, endpoint)
		return err
	})
	if err != nil {
		return out, err
	}
	return resourceDetail(ctx, db, project.ID, cwd, id)
}

func resourceDetail(ctx context.Context, db resourceReader, projectID, cwd, ref string) (ResourceDetail, error) {
	out := ResourceDetail{Environment: Environment{OS: runtime.GOOS, Arch: runtime.GOARCH, CWD: cwd}}
	device, err := readDevice(ctx, db)
	if err != nil {
		return out, err
	}
	out.Environment.DeviceID, out.Environment.Name, out.Environment.Tags = device.ID, device.Name, currentDeviceTags(device)
	resources, err := projectResources(ctx, db, projectID)
	if err != nil {
		return out, err
	}
	r, err := findResource(resources, ref)
	if err != nil {
		return out, err
	}
	v, err := viewResource(ctx, db, device.ID, resources, r)
	if err != nil {
		return out, err
	}
	out.Resource, out.Parent, out.Attributes, out.Endpoint, out.Override = r, v.parent, v.attributes, v.endpoint, v.override
	return out, nil
}

func (a App) InspectResource(ctx context.Context, selector, cwd, ref string) (ResourceDetail, error) {
	db, project, err := a.openSubscribedProject(ctx, selector, cwd)
	if err != nil {
		return ResourceDetail{}, err
	}
	defer db.Close()
	return resourceDetail(ctx, db, project.ID, cwd, ref)
}
