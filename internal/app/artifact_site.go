package app

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/whynpc9/CtxFerry/internal/objectstore"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

type objectInfo = objectstore.Object

// markdownPage is the HTML page rendered from a Markdown file.
func markdownPage(p string) string {
	ext := path.Ext(p)
	return strings.TrimSuffix(p, ext) + ".html"
}

func isMarkdown(p string) bool {
	ext := strings.ToLower(path.Ext(p))
	return ext == ".md" || ext == ".markdown"
}

// mdLinks points relative links between Markdown files at their pages.
type mdLinks struct{}

func (mdLinks) Transform(doc *ast.Document, _ text.Reader, _ parser.Context) {
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		link, ok := n.(*ast.Link)
		if !entering || !ok {
			return ast.WalkContinue, nil
		}
		dest := string(link.Destination)
		u, err := url.Parse(dest)
		if err != nil || u.Scheme != "" || u.Host != "" || strings.HasPrefix(dest, "/") || !isMarkdown(u.Path) {
			return ast.WalkContinue, nil
		}
		u.Path = markdownPage(u.Path)
		link.Destination = []byte(u.String())
		return ast.WalkContinue, nil
	})
}

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM, extension.Footnote),
	goldmark.WithParserOptions(parser.WithAutoHeadingID(), parser.WithASTTransformers(util.Prioritized(mdLinks{}, 100))),
	goldmark.WithRendererOptions(html.WithUnsafe()),
)

const pageStyle = `:root{--bg:#fdfdfc;--fg:#1d1d1f;--muted:#6b6b70;--line:#e4e4e7;--code:#f4f4f5;--link:#2563eb}
@media (prefers-color-scheme:dark){:root{--bg:#141416;--fg:#ececef;--muted:#9a9aa2;--line:#2c2c31;--code:#1f1f23;--link:#7aa7ff}}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--fg);font:16px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Noto Sans","PingFang SC","Microsoft YaHei",sans-serif}
main{max-width:860px;margin:0 auto;padding:32px 16px 64px}a{color:var(--link)}h1,h2,h3{line-height:1.25}
pre,code{font:13.5px/1.5 ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;background:var(--code);border-radius:6px}
code{padding:.1em .3em}pre{padding:12px 14px;overflow:auto}pre code{padding:0;background:none}
table{border-collapse:collapse;width:100%;display:block;overflow:auto}th,td{border:1px solid var(--line);padding:6px 10px;text-align:left;vertical-align:top}
blockquote{margin:0;padding:0 1em;border-left:3px solid var(--line);color:var(--muted)}img{max-width:100%}
.meta{color:var(--muted);font-size:14px}.kind{font-size:12px;border:1px solid var(--line);border-radius:999px;padding:1px 8px;color:var(--muted)}`

const mermaidScript = `<script type="module">
const blocks=[...document.querySelectorAll('code.language-mermaid')];
if(blocks.length){const {default:mermaid}=await import('https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.esm.min.mjs');
for(const c of blocks){const d=document.createElement('pre');d.className='mermaid';d.textContent=c.textContent;c.parentElement.replaceWith(d);}
mermaid.initialize({startOnLoad:false,theme:matchMedia('(prefers-color-scheme: dark)').matches?'dark':'default'});await mermaid.run();}
</script>`

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><style>{{.Style}}</style></head>
<body><main>{{.Body}}</main>{{.Script}}</body></html>
`))

func renderPage(title string, body template.HTML, script template.HTML) []byte {
	var b bytes.Buffer
	_ = pageTemplate.Execute(&b, map[string]any{"Title": title, "Style": template.CSS(pageStyle), "Body": body, "Script": script})
	return b.Bytes()
}

// renderMarkdown renders a Markdown file as a standalone page.
func renderMarkdown(src []byte, fallbackTitle string) []byte {
	reader := text.NewReader(src)
	doc := markdown.Parser().Parse(reader)
	title := fallbackTitle
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if h, ok := n.(*ast.Heading); ok && entering && h.Level == 1 {
			var t bytes.Buffer
			for i := 0; i < h.Lines().Len(); i++ {
				line := h.Lines().At(i)
				t.Write(line.Value(src))
			}
			if s := strings.TrimSpace(t.String()); s != "" {
				title = s
			}
			return ast.WalkStop, nil
		}
		return ast.WalkContinue, nil
	})
	var body bytes.Buffer
	_ = markdown.Renderer().Render(&body, src, doc)
	var script template.HTML
	if bytes.Contains(body.Bytes(), []byte(`class="language-mermaid"`)) {
		script = template.HTML(mermaidScript)
	}
	return renderPage(title, template.HTML(body.String()), script)
}

// sitePut uploads one site file.
func (s *artifactStore) sitePut(ctx context.Context, key string, body io.ReadSeeker, size int64, sha, contentType string) error {
	if err := s.client.Put(ctx, s.spec.Site.Bucket, key, body, size, sha, contentType); err != nil {
		return storeFailure(err, "publish a site page")
	}
	return nil
}

func (s *artifactStore) sitePutData(ctx context.Context, key string, data []byte, contentType string) error {
	return s.sitePut(ctx, key, bytes.NewReader(data), int64(len(data)), digest(data), contentType)
}

const htmlType = "text/html; charset=utf-8"

// publishSite writes a report or result under r/<id>/ and returns the path
// of the page to open.
func (a App) publishSite(ctx context.Context, db *sql.DB, s *artifactStore, id string, spec ArtifactSpec, tree artifactTree) (string, error) {
	prefix := "r/" + id + "/"
	present := map[string]bool{}
	for _, f := range tree.Files {
		present[strings.ToLower(f.Path)] = true
	}
	for _, f := range tree.Files {
		file, err := a.openCached(f.SHA256, f.Size)
		if err != nil {
			return "", Fail("artifact-unavailable", "the artifact's files are missing from this device's cache")
		}
		contentType := f.Type
		if strings.HasPrefix(contentType, "text/html") {
			contentType = htmlType
		}
		err = s.sitePut(ctx, prefix+f.Path, file, f.Size, f.SHA256, contentType)
		file.Close()
		if err != nil {
			return "", err
		}
		if spec.Kind != ArtifactReport || !isMarkdown(f.Path) || present[strings.ToLower(markdownPage(f.Path))] {
			continue
		}
		src, err := a.cachedBytes(f.SHA256, f.Size)
		if err != nil {
			return "", err
		}
		if err := s.sitePutData(ctx, prefix+markdownPage(f.Path), renderMarkdown(src, spec.Name), htmlType); err != nil {
			return "", err
		}
	}
	if page := localPage(spec); page != "" {
		return prefix + page, nil
	}
	index := "index.html"
	if present[index] {
		index = "_ctxferry-index.html"
	}
	runs, err := projectRunsByID(ctx, db, spec.RunID)
	if err != nil {
		return "", err
	}
	if err := s.sitePutData(ctx, prefix+index, bundleListing(spec, tree, runs), htmlType); err != nil {
		return "", err
	}
	return prefix + index, nil
}

func projectRunsByID(ctx context.Context, db *sql.DB, id string) (*Run, error) {
	if id == "" {
		return nil, nil
	}
	var project sql.NullString
	if err := db.QueryRowContext(ctx, "SELECT project_id FROM records WHERE id=? AND kind=?", id, runKind).Scan(&project); err == sql.ErrNoRows {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	runs, err := projectRuns(ctx, db, project.String)
	if err != nil {
		return nil, err
	}
	if run, ok := runs[id]; ok {
		return &run, nil
	}
	return nil, nil
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

var listingTemplate = template.Must(template.New("listing").Parse(`<h1>{{.Name}}</h1>
<p class="meta"><span class="kind">{{.Kind}}</span> {{.Created}}{{if .Summary}} · {{.Summary}}{{end}}</p>
{{with .Run}}<p class="meta">Run{{if .Label}} “{{.Label}}”{{end}}: <code>{{.Command}}</code>{{if .Exit}} · exit {{.Exit}}{{end}}{{if .Revision}} · {{.Revision}}{{if .Dirty}} (dirty){{end}}{{end}}{{if .Device}} · {{.Device}}{{end}}</p>{{end}}
<table><thead><tr><th>File</th><th>Size</th></tr></thead><tbody>
{{range .Files}}<tr><td><a href="{{.Href}}">{{.Path}}</a></td><td>{{.Size}}</td></tr>{{end}}
</tbody></table>`))

func bundleListing(spec ArtifactSpec, tree artifactTree, run *Run) []byte {
	type row struct{ Path, Href, Size string }
	data := map[string]any{"Name": spec.Name, "Kind": spec.Kind, "Summary": spec.Summary, "Created": shortTime(spec.CreatedAt)}
	var files []row
	for _, f := range tree.Files {
		files = append(files, row{f.Path, (&url.URL{Path: f.Path}).String(), humanBytes(f.Size)})
	}
	data["Files"] = files
	if run != nil {
		r := map[string]any{"Label": run.Label, "Command": strings.Join(run.Command, " "), "Revision": shortRevision(run.Revision), "Dirty": run.Dirty, "Device": run.Device}
		if run.ExitCode != nil {
			r["Exit"] = fmt.Sprint(*run.ExitCode)
		}
		data["Run"] = r
	}
	var b bytes.Buffer
	_ = listingTemplate.Execute(&b, data)
	return renderPage(spec.Name, template.HTML(b.String()), "")
}

func shortRevision(r string) string {
	if len(r) > 12 {
		return r[:12]
	}
	return r
}

func shortTime(stamp string) string {
	t, err := time.Parse(time.RFC3339Nano, stamp)
	if err != nil {
		return stamp
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

var indexTemplate = template.Must(template.New("index").Parse(`<h1>{{.Title}}</h1>
{{if .Back}}<p class="meta"><a href="{{.Back}}">All Projects</a></p>{{end}}
{{if .Projects}}<table><thead><tr><th>Project</th><th>Published</th><th>Latest</th></tr></thead><tbody>
{{range .Projects}}<tr><td><a href="{{.Href}}">{{.Slug}}</a></td><td>{{.Count}}</td><td>{{.Latest}}</td></tr>{{end}}
</tbody></table>{{end}}
{{if .Items}}<table><thead><tr><th>Name</th><th>Kind</th><th>Created</th><th>Device</th><th>Summary</th></tr></thead><tbody>
{{range .Items}}<tr><td><a href="{{.Href}}">{{.Name}}</a>{{if .Versions}} <a class="meta" href="{{.Latest}}">latest</a>{{end}}</td><td><span class="kind">{{.Kind}}</span></td><td>{{.Created}}</td><td>{{.Device}}</td><td>{{.Summary}}</td></tr>{{end}}
</tbody></table>{{end}}
{{if .Empty}}<p class="meta">Nothing is published yet.</p>{{end}}`))

// refreshSiteListings rewrites the Workspace index, every Project index,
// and the alias page of each name that points at its newest version.
func (a App) refreshSiteListings(ctx context.Context, db *sql.DB, s *artifactStore) error {
	projects, err := listProjects(ctx, db, true)
	if err != nil {
		return err
	}
	type projectEntry struct {
		Slug, Href, Latest string
		Count              int
	}
	var entries []projectEntry
	for _, p := range projects.Projects {
		rows, err := projectArtifacts(ctx, db, p.ID, false)
		if err != nil {
			return err
		}
		var published []artifactRow
		for _, row := range rows {
			if row.spec.Site != "" && row.state == "stored" {
				published = append(published, row)
			}
		}
		prefix := "p/" + p.Slug + "/"
		newest := map[string]artifactRow{}
		versions := map[string]int{}
		type item struct {
			Name, Href, Latest, Kind, Created, Device, Summary string
			Versions                                           bool
		}
		var items []item
		for _, row := range published {
			versions[row.spec.Name]++
			if _, ok := newest[row.spec.Name]; !ok {
				newest[row.spec.Name] = row
			}
		}
		for _, row := range published {
			items = append(items, item{Name: row.spec.Name, Href: "../../" + row.spec.Site, Latest: (&url.URL{Path: "latest/" + row.spec.Name + ".html"}).String(),
				Kind: row.spec.Kind, Created: shortTime(row.spec.CreatedAt), Device: row.device, Summary: row.spec.Summary, Versions: versions[row.spec.Name] > 1})
		}
		var page bytes.Buffer
		_ = indexTemplate.Execute(&page, map[string]any{"Title": p.Slug, "Back": "../../index.html", "Items": items, "Empty": len(items) == 0})
		if len(published) > 0 {
			if err := s.sitePutData(ctx, prefix+"index.html", renderPage(p.Slug, template.HTML(page.String()), ""), htmlType); err != nil {
				return err
			}
		} else if err := s.client.Delete(ctx, s.spec.Site.Bucket, prefix+"index.html"); err != nil {
			return storeFailure(err, "refresh the site listings")
		}
		// Aliases live under latest/ so a name such as index never replaces
		// the listing.
		aliases := map[string]bool{}
		for name, row := range newest {
			target := "../../../" + row.spec.Site
			redirect := fmt.Sprintf(`<meta http-equiv="refresh" content="0; url=%s"><p><a href="%s">%s</a></p>`,
				template.HTMLEscapeString(target), template.HTMLEscapeString(target), template.HTMLEscapeString(name))
			if err := s.sitePutData(ctx, prefix+"latest/"+name+".html", renderPage(name, template.HTML(redirect), ""), htmlType); err != nil {
				return err
			}
			aliases[prefix+"latest/"+name+".html"] = true
		}
		// Remove aliases of names with no published version left.
		err = s.client.List(ctx, s.spec.Site.Bucket, prefix, func(o objectInfo) error {
			rest := strings.TrimPrefix(o.Key, prefix)
			alias := !strings.Contains(strings.TrimPrefix(rest, "latest/"), "/")
			if rest != "index.html" && !aliases[o.Key] && alias {
				return s.client.Delete(ctx, s.spec.Site.Bucket, o.Key)
			}
			return nil
		})
		if err != nil {
			return storeFailure(err, "refresh the site listings")
		}
		if len(published) > 0 {
			entries = append(entries, projectEntry{Slug: p.Slug, Href: prefix + "index.html", Latest: shortTime(published[0].spec.CreatedAt), Count: len(published)})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Slug < entries[j].Slug })
	var page bytes.Buffer
	_ = indexTemplate.Execute(&page, map[string]any{"Title": "CtxFerry reports", "Projects": entries, "Empty": len(entries) == 0})
	return s.sitePutData(ctx, "index.html", renderPage("CtxFerry reports", template.HTML(page.String()), ""), htmlType)
}

// renderLocalPages writes the pages of a report next to its local copy.
func renderLocalPages(dir string, tree artifactTree, spec ArtifactSpec) error {
	if spec.Kind != ArtifactReport {
		return nil
	}
	present := map[string]bool{}
	for _, f := range tree.Files {
		present[strings.ToLower(f.Path)] = true
	}
	for _, f := range tree.Files {
		if !isMarkdown(f.Path) || present[strings.ToLower(markdownPage(f.Path))] {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(f.Path)))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(markdownPage(f.Path))), renderMarkdown(src, spec.Name), 0600); err != nil {
			return err
		}
	}
	return nil
}

// removeSite deletes an artifact's published pages.
func (s *artifactStore) removeSite(ctx context.Context, id string) error {
	prefix := "r/" + id + "/"
	err := s.client.List(ctx, s.spec.Site.Bucket, prefix, func(o objectInfo) error {
		return s.client.Delete(ctx, s.spec.Site.Bucket, o.Key)
	})
	if err != nil {
		return storeFailure(err, "remove the artifact's site pages")
	}
	return nil
}
