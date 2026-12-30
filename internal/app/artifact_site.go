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

const pageStyle = `:root{--bg:#f8f9fb;--surface:#ffffff;--sunken:#f2f4f7;--fg:#15181d;--muted:#4a5563;--subtle:#64707f;--line:#e2e5e9;--line-strong:#c9ced6;--code:#f3f5f8;--accent:#0b6b83;--accent-soft:#e3f1f4;--indigo:#4353b8;--indigo-soft:#eceefb;--amber:#94480a;--amber-soft:#fdf1e1;--ok:#136b41;--ok-soft:#e6f4ec;--bad:#b42318;--bad-soft:#fdecea;--radius:8px;--ctrl:6px}
@media (prefers-color-scheme:dark){:root{--bg:#111317;--surface:#181b20;--sunken:#1e2229;--fg:#eceef2;--muted:#9aa3b2;--subtle:#7c8594;--line:#2b303a;--line-strong:#3d4452;--code:#1c2028;--accent:#58b4cc;--accent-soft:#14323b;--indigo:#93a4ff;--indigo-soft:#1f2442;--amber:#f0a860;--amber-soft:#382614;--ok:#56c289;--ok-soft:#143123;--bad:#f2746b;--bad-soft:#3b1a18}}
*{box-sizing:border-box}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.6 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,"Noto Sans","PingFang SC","Microsoft YaHei",sans-serif;-webkit-font-smoothing:antialiased}
a{color:var(--accent);text-decoration:none}a:hover{text-decoration:underline}
code,pre,.mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace}
.topbar{position:sticky;top:0;z-index:20;background:color-mix(in srgb,var(--surface) 92%,transparent);backdrop-filter:blur(8px);border-bottom:1px solid var(--line)}
.topbar-in{max-width:1080px;margin:0 auto;padding:10px 20px;display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap}
.crumbs{display:flex;align-items:center;gap:6px;min-width:0;flex-wrap:wrap;font-size:13px;color:var(--muted)}
.crumbs a{color:var(--muted);font-weight:500}.crumbs a:hover{color:var(--accent)}
.crumbs .sep{opacity:.5}
.crumbs .cur{color:var(--fg);font-weight:600;word-break:break-word}
.crumbs .id{font-size:12px;color:var(--subtle)}
.top-acts{display:flex;align-items:center;gap:8px;flex-wrap:wrap}
.btn{display:inline-flex;align-items:center;gap:5px;padding:5px 10px;border:1px solid var(--line);border-radius:var(--ctrl);background:var(--surface);color:var(--fg);font:500 12.5px/1.2 inherit;cursor:pointer;text-decoration:none}
.btn:hover{background:var(--sunken);border-color:var(--line-strong);text-decoration:none}
.btn.active,.btn[aria-pressed="true"]{background:var(--accent-soft);border-color:var(--accent);color:var(--accent)}
.btn.primary{background:var(--accent);border-color:var(--accent);color:#fff}.btn.primary:hover{opacity:.92}
.pill{display:inline-flex;align-items:center;gap:4px;font-size:11.5px;font-weight:600;border-radius:999px;padding:2px 8px;border:1px solid transparent;white-space:nowrap}
.pill-report{background:var(--accent-soft);color:var(--accent)}
.pill-result{background:var(--indigo-soft);color:var(--indigo)}
.pill-trace{background:var(--sunken);color:var(--muted);border-color:var(--line)}
.pill-fixture{background:var(--amber-soft);color:var(--amber)}
.pill-ok{background:var(--ok-soft);color:var(--ok)}
.pill-bad{background:var(--bad-soft);color:var(--bad)}
.pill-muted{background:var(--sunken);color:var(--muted);border-color:var(--line)}
.kind{display:inline-flex;align-items:center;font-size:11.5px;font-weight:600;border-radius:999px;padding:2px 8px;background:var(--sunken);color:var(--muted);border:1px solid var(--line)}
.kind[data-kind="report"]{background:var(--accent-soft);color:var(--accent);border-color:transparent}
.kind[data-kind="result"]{background:var(--indigo-soft);color:var(--indigo);border-color:transparent}
.kind[data-kind="fixture"]{background:var(--amber-soft);color:var(--amber);border-color:transparent}
.meta{color:var(--muted);font-size:13px}
main{max-width:1080px;margin:0 auto;padding:24px 20px 64px}
.doc-shell{display:grid;grid-template-columns:minmax(0,1fr);gap:24px;align-items:start}
@media (min-width:980px){.doc-shell.has-toc{grid-template-columns:minmax(0,820px) 220px}}
.doc-card{background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);padding:28px 32px;min-width:0}
@media (max-width:640px){.doc-card{padding:18px 16px}}
.doc-meta{display:flex;flex-wrap:wrap;align-items:center;gap:8px 12px;margin:0 0 18px;padding-bottom:14px;border-bottom:1px solid var(--line);font-size:13px;color:var(--muted)}
.run-strip{display:flex;flex-wrap:wrap;align-items:center;gap:6px 10px;padding:10px 12px;margin:0 0 18px;background:var(--sunken);border:1px solid var(--line);border-radius:var(--ctrl);font-size:12.5px;color:var(--muted)}
.run-strip code{background:var(--surface);border:1px solid var(--line);padding:1px 6px;border-radius:4px;color:var(--fg);font-size:12px}
.toc{position:sticky;top:64px;background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);padding:12px 14px;font-size:12.5px;max-height:calc(100vh - 88px);overflow:auto}
.toc-title{font-size:11px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;color:var(--subtle);margin:0 0 8px}
.toc ul{list-style:none;margin:0;padding:0;display:flex;flex-direction:column;gap:4px}
.toc li.d3{padding-left:12px}
.toc a{color:var(--muted);display:block;padding:2px 0;line-height:1.35}.toc a:hover{color:var(--accent);text-decoration:none}
details.file-menu{position:relative}
details.file-menu summary{list-style:none}details.file-menu summary::-webkit-details-marker{display:none}
.file-pop{position:absolute;right:0;top:calc(100% + 6px);min-width:240px;max-width:340px;max-height:320px;overflow:auto;background:var(--surface);border:1px solid var(--line-strong);border-radius:var(--radius);box-shadow:0 10px 28px rgba(0,0,0,.14);padding:6px;z-index:30}
.file-pop a{display:flex;justify-content:space-between;gap:10px;padding:6px 8px;border-radius:5px;font-size:12.5px;color:var(--fg);text-decoration:none}
.file-pop a:hover{background:var(--sunken)}.file-pop a.cur{background:var(--accent-soft);color:var(--accent);font-weight:600}
.file-pop .sz{color:var(--subtle);font-size:11.5px;white-space:nowrap}
.doc-body h1,.doc-body h2,.doc-body h3{line-height:1.25;scroll-margin-top:72px}
.doc-body h1{font-size:1.75em;margin-top:0}.doc-body h2{font-size:1.32em;margin-top:1.6em;padding-bottom:.25em;border-bottom:1px solid var(--line)}
.doc-body pre,.doc-body code{font-size:13px;line-height:1.5;background:var(--code);border-radius:6px}
.doc-body code{padding:.12em .35em}
.doc-body pre{position:relative;padding:12px 14px;overflow:auto;border:1px solid var(--line)}
.doc-body pre code{padding:0;background:none;border:none}
.code-copy{position:absolute;top:8px;right:8px;padding:3px 8px;font:500 11.5px/1.2 inherit;border:1px solid var(--line);border-radius:5px;background:var(--surface);color:var(--muted);cursor:pointer;opacity:.85}
.code-copy:hover{opacity:1;color:var(--fg);border-color:var(--line-strong)}
.doc-body table,.idx-table{border-collapse:collapse;width:100%}
.doc-body table{display:block;overflow:auto}
th,td{border-bottom:1px solid var(--line);padding:10px 12px;text-align:left;vertical-align:top}
.doc-body th,.doc-body td{border:1px solid var(--line);padding:6px 10px}
.idx-table th{font-size:11px;font-weight:700;letter-spacing:.05em;text-transform:uppercase;color:var(--subtle);background:var(--sunken)}
.idx-table tbody tr:hover{background:var(--sunken)}
blockquote{margin:1em 0;padding:.2em 1em;border-left:3px solid var(--accent);color:var(--muted);background:var(--sunken);border-radius:0 6px 6px 0}
img{max-width:100%;height:auto;border-radius:4px}
.page-head{display:flex;align-items:flex-end;justify-content:space-between;gap:12px;flex-wrap:wrap;margin:0 0 16px}
.page-head h1{margin:0;font-size:26px;letter-spacing:-.02em;line-height:1.2}
.count-pill{font-size:12.5px;color:var(--muted);background:var(--surface);border:1px solid var(--line);border-radius:999px;padding:2px 10px}
.toolbar{display:flex;flex-wrap:wrap;align-items:center;gap:8px;padding:12px;margin:0 0 16px;background:var(--surface);border:1px solid var(--line);border-radius:var(--radius)}
.search{flex:1 1 220px;min-width:160px;padding:7px 11px;border:1px solid var(--line);border-radius:var(--ctrl);background:var(--bg);color:var(--fg);font:13.5px/1.3 inherit}
.search:focus{outline:2px solid color-mix(in srgb,var(--accent) 45%,transparent);border-color:var(--accent)}
.seg{display:inline-flex;border:1px solid var(--line);border-radius:var(--ctrl);overflow:hidden;background:var(--bg)}
.seg button{border:0;border-right:1px solid var(--line);background:transparent;color:var(--muted);padding:6px 10px;font:500 12.5px/1.2 inherit;cursor:pointer}
.seg button:last-child{border-right:0}
.seg button.active{background:var(--surface);color:var(--fg);font-weight:600}
select.ctrl{padding:6px 10px;border:1px solid var(--line);border-radius:var(--ctrl);background:var(--surface);color:var(--fg);font:12.5px/1.2 inherit}
.panel{background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);overflow:hidden}
.cards{display:grid;grid-template-columns:repeat(auto-fill,minmax(270px,1fr));gap:12px}
.pcard{display:flex;flex-direction:column;gap:8px;padding:16px;background:var(--surface);border:1px solid var(--line);border-radius:var(--radius);text-decoration:none;color:var(--fg);transition:border-color .15s,box-shadow .15s}
.pcard:hover{border-color:var(--accent);box-shadow:0 4px 14px rgba(0,0,0,.06);text-decoration:none}
.pcard-top{display:flex;align-items:center;justify-content:space-between;gap:8px}
.pcard-title{font-weight:650;font-size:15px;color:var(--fg);word-break:break-word}
.pcard-sum{font-size:13px;color:var(--muted);line-height:1.45;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.pcard-foot{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-top:auto;padding-top:8px;border-top:1px solid var(--line);font-size:12px;color:var(--subtle)}
.item-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(280px,1fr));gap:12px}
.hidden{display:none!important}
.empty{padding:36px 20px;text-align:center;color:var(--muted);background:var(--surface);border:1px solid var(--line);border-radius:var(--radius)}
.ver-tag{font-size:11.5px;color:var(--subtle);margin-left:4px}
.latest-link{font-size:11.5px;margin-left:6px;padding:1px 6px;border-radius:4px;background:var(--sunken);color:var(--muted)}
.latest-link:hover{color:var(--accent)}
`

const mermaidScript = `<script type="module">
const blocks=[...document.querySelectorAll('code.language-mermaid')];
if(blocks.length){const {default:mermaid}=await import('https://cdn.jsdelivr.net/npm/mermaid@11.4.1/dist/mermaid.esm.min.mjs');
for(const c of blocks){const d=document.createElement('pre');d.className='mermaid';d.textContent=c.textContent;c.parentElement.replaceWith(d);}
mermaid.initialize({startOnLoad:false,theme:matchMedia('(prefers-color-scheme: dark)').matches?'dark':'default'});await mermaid.run();}
</script>`

const enhanceScript = `<script>
(()=>{
const rel=(iso)=>{
  const t=Date.parse(iso);if(!Number.isFinite(t))return '';
  const s=Math.round((Date.now()-t)/1000);
  if(s<60&&s>-60)return 'just now';
  const a=Math.abs(s);
  if(a<3600)return Math.round(a/60)+'m ago';
  if(a<86400)return Math.round(a/3600)+'h ago';
  if(a<86400*14)return Math.round(a/86400)+'d ago';
  return '';
};
for(const el of document.querySelectorAll('time[data-rel]')){
  const r=rel(el.getAttribute('datetime')||'');
  if(r)el.textContent=r;
}
const copyText=async(text)=>{
  if(navigator.clipboard&&typeof navigator.clipboard.writeText==='function'){
    try{await navigator.clipboard.writeText(text);return true;}catch(_){}
  }
  try{
    const ta=document.createElement('textarea');
    ta.value=text;ta.setAttribute('readonly','');
    ta.style.cssText='position:fixed;left:-9999px;top:0;opacity:0';
    document.body.appendChild(ta);ta.select();
    const ok=document.execCommand&&document.execCommand('copy');
    ta.remove();
    return Boolean(ok);
  }catch(_){return false;}
};
const flashCopy=async(btn,text,idle)=>{
  const ok=await copyText(text);
  btn.textContent=ok?'Copied':'Copy failed';
  btn.setAttribute('data-copy-state',ok?'ok':'err');
  setTimeout(()=>{btn.textContent=idle;btn.removeAttribute('data-copy-state');},1600);
};
for(const btn of document.querySelectorAll('[data-copy]')){
  const idle=btn.textContent||'Copy';
  btn.addEventListener('click',()=>{flashCopy(btn,btn.getAttribute('data-copy')||'',idle);});
}
const body=document.querySelector('.doc-body');
if(body){
  for(const pre of body.querySelectorAll('pre')){
    const code=pre.querySelector('code');
    if(!code||code.classList.contains('language-mermaid'))continue;
    const b=document.createElement('button');b.type='button';b.className='code-copy';b.textContent='Copy';
    b.addEventListener('click',()=>{flashCopy(b,code.textContent||'','Copy');});
    pre.appendChild(b);
  }
  const hs=[...body.querySelectorAll('h2[id],h3[id]')];
  const shell=document.querySelector('.doc-shell');
  if(hs.length>=3&&shell){
    const nav=document.createElement('nav');nav.className='toc';nav.setAttribute('aria-label','On this page');
    const title=document.createElement('div');title.className='toc-title';title.textContent='On this page';
    const ul=document.createElement('ul');
    for(const h of hs){
      const li=document.createElement('li');if(h.tagName==='H3')li.className='d3';
      const a=document.createElement('a');a.href='#'+h.id;a.textContent=h.textContent||'';
      li.appendChild(a);ul.appendChild(li);
    }
    nav.append(title,ul);shell.classList.add('has-toc');shell.appendChild(nav);
  }
}
const pSearch=document.getElementById('project-search');
if(pSearch){
  const cards=[...document.querySelectorAll('[data-project-card]')];
  const count=document.getElementById('project-count');
  const empty=document.getElementById('project-empty');
  const apply=()=>{
    const q=pSearch.value.trim().toLowerCase();let n=0;
    for(const c of cards){
      const show=!q||(c.getAttribute('data-slug')||'').toLowerCase().includes(q);
      c.classList.toggle('hidden',!show);if(show)n++;
    }
    if(count)count.textContent=q?(n+' of '+cards.length):String(cards.length);
    if(empty)empty.classList.toggle('hidden',n>0);
  };
  pSearch.addEventListener('input',apply);
}
const fSearch=document.getElementById('file-search');
if(fSearch){
  const rows=[...document.querySelectorAll('[data-file-row]')];
  const empty=document.getElementById('file-empty');
  fSearch.addEventListener('input',()=>{
    const q=fSearch.value.trim().toLowerCase();let n=0;
    for(const r of rows){
      const show=!q||(r.getAttribute('data-path')||'').toLowerCase().includes(q);
      r.classList.toggle('hidden',!show);if(show)n++;
    }
    if(empty)empty.classList.toggle('hidden',n>0);
  });
}
const root=document.getElementById('idx-root');
if(root){
  const qEl=document.getElementById('idx-search');
  const sortEl=document.getElementById('idx-sort');
  const latestBtn=document.getElementById('idx-latest');
  const viewBtns=[...document.querySelectorAll('[data-view-btn]')];
  const kindBtns=[...document.querySelectorAll('[data-kind-btn]')];
  const tableWrap=document.getElementById('idx-table-wrap');
  const gridWrap=document.getElementById('idx-grid-wrap');
  const tbody=document.getElementById('idx-tbody');
  const countEl=document.getElementById('idx-count');
  const emptyEl=document.getElementById('idx-empty');
  const rows=[...tbody.querySelectorAll('tr[data-item]')];
  const cards=[...gridWrap.querySelectorAll('[data-item]')];
  let kind='all',latestOnly=false,view=window.innerWidth<720?'grid':'list';
  const syncView=()=>{
    tableWrap.classList.toggle('hidden',view!=='list');
    gridWrap.classList.toggle('hidden',view!=='grid');
    for(const b of viewBtns)b.classList.toggle('active',b.getAttribute('data-view-btn')===view);
  };
  const apply=()=>{
    const q=(qEl?.value||'').trim().toLowerCase();
    const mode=sortEl?.value||'newest';
    const cmp=(a,b)=>{
      if(mode==='name')return (a.dataset.name||'').localeCompare(b.dataset.name||'');
      return (b.dataset.created||'').localeCompare(a.dataset.created||'');
    };
    const match=(el)=>{
      if(kind!=='all'&&el.dataset.kind!==kind)return false;
      if(latestOnly&&el.dataset.latest!=='true')return false;
      if(q){
        const hay=(el.dataset.name+' '+el.dataset.summary+' '+el.dataset.device+' '+el.dataset.id).toLowerCase();
        if(!hay.includes(q))return false;
      }
      return true;
    };
    rows.sort(cmp);cards.sort(cmp);
    let shown=0;
    for(const r of rows){const ok=match(r);r.classList.toggle('hidden',!ok);tbody.appendChild(r);if(ok)shown++;}
    for(const c of cards){const ok=match(c);c.classList.toggle('hidden',!ok);gridWrap.appendChild(c);}
    if(countEl)countEl.textContent=(shown===rows.length)?String(rows.length):(shown+' of '+rows.length);
    if(emptyEl)emptyEl.classList.toggle('hidden',shown>0);
  };
  qEl?.addEventListener('input',apply);
  sortEl?.addEventListener('change',apply);
  latestBtn?.addEventListener('click',()=>{
    latestOnly=!latestOnly;
    latestBtn.setAttribute('aria-pressed',String(latestOnly));
    apply();
  });
  for(const b of kindBtns){
    b.addEventListener('click',()=>{
      kind=b.getAttribute('data-kind-btn')||'all';
      for(const x of kindBtns)x.classList.toggle('active',x===b);
      apply();
    });
  }
  for(const b of viewBtns){
    b.addEventListener('click',()=>{view=b.getAttribute('data-view-btn')||'list';syncView();});
  }
  syncView();apply();
}
})();
</script>`

var pageTemplate = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title><style>{{.Style}}</style></head>
<body>{{.TopBar}}<main>{{.Body}}</main>{{.Script}}</body></html>
`))

func renderPage(title string, topbar, body, script template.HTML) []byte {
	var b bytes.Buffer
	_ = pageTemplate.Execute(&b, map[string]any{
		"Title":  title,
		"Style":  template.CSS(pageStyle),
		"TopBar": topbar,
		"Body":   body,
		"Script": template.HTML(enhanceScript) + script,
	})
	return b.Bytes()
}

type bundleFileLink struct {
	Path    string
	Href    string
	Size    string
	Current bool
}

type artifactPageMeta struct {
	ID          string
	Name        string
	Kind        string
	Summary     string
	CreatedAt   string
	ProjectSlug string
	CurrentPath string
	Local       bool
	Files       []bundleFileLink
	Run         *Run
}

func shortArtifactID(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}

func relPrefix(depth int) string {
	if depth <= 0 {
		return ""
	}
	return strings.Repeat("../", depth)
}

func bundleFilesFor(tree artifactTree, spec ArtifactSpec, currentPath string) []bundleFileLink {
	depth := strings.Count(path.Clean(currentPath), "/")
	if currentPath == "" || path.Clean(currentPath) == "." {
		depth = 0
	}
	prefix := relPrefix(depth)
	present := map[string]bool{}
	for _, f := range tree.Files {
		present[strings.ToLower(f.Path)] = true
	}
	links := make([]bundleFileLink, 0, len(tree.Files))
	for _, f := range tree.Files {
		target := f.Path
		if spec.Kind == ArtifactReport && isMarkdown(f.Path) && !present[strings.ToLower(markdownPage(f.Path))] {
			target = markdownPage(f.Path)
		}
		links = append(links, bundleFileLink{
			Path:    f.Path,
			Href:    prefix + (&url.URL{Path: target}).String(),
			Size:    humanBytes(f.Size),
			Current: f.Path == currentPath,
		})
	}
	return links
}

var topBarTemplate = template.Must(template.New("topbar").Parse(`<header class="topbar"><div class="topbar-in">
<nav class="crumbs" aria-label="Breadcrumb">
{{if .Local}}<span class="pill pill-muted">Local copy</span>{{else}}<a href="{{.HomeHref}}">All Projects</a>{{if .ProjectSlug}}<span class="sep">/</span><a href="{{.ProjectHref}}">{{.ProjectSlug}}</a>{{end}}{{end}}
{{if .Name}}<span class="sep">/</span><span class="cur">{{.Name}}{{if .ShortID}}<span class="id mono">@{{.ShortID}}</span>{{end}}</span>{{end}}
{{if .Kind}}<span class="kind" data-kind="{{.Kind}}">{{.Kind}}</span>{{end}}
</nav>
<div class="top-acts">
{{if .LatestHref}}<a class="btn" href="{{.LatestHref}}">Latest version</a>{{end}}
{{if .Ref}}<button type="button" class="btn" data-copy="{{.Ref}}">Copy ref</button>{{end}}
{{if .ShowFiles}}<details class="file-menu"><summary class="btn">Files ({{len .Files}})</summary><div class="file-pop">
{{range .Files}}<a href="{{.Href}}"{{if .Current}} class="cur"{{end}}><span>{{.Path}}</span><span class="sz">{{.Size}}</span></a>{{end}}
</div></details>{{end}}
</div></div></header>`))

func renderTopBar(meta *artifactPageMeta) template.HTML {
	if meta == nil {
		return ""
	}
	depth := 0
	if meta.CurrentPath != "" && path.Clean(meta.CurrentPath) != "." {
		depth = strings.Count(path.Clean(meta.CurrentPath), "/")
	}
	toRoot := relPrefix(depth + 2)
	data := map[string]any{
		"Local":       meta.Local,
		"HomeHref":    toRoot + "index.html",
		"ProjectSlug": meta.ProjectSlug,
		"Name":        meta.Name,
		"ShortID":     shortArtifactID(meta.ID),
		"Kind":        meta.Kind,
		"Files":       meta.Files,
		"ShowFiles":   len(meta.Files) > 1,
	}
	if meta.ID != "" && meta.Name != "" {
		data["Ref"] = meta.Name + "@" + shortArtifactID(meta.ID)
	}
	if !meta.Local && meta.ProjectSlug != "" {
		data["ProjectHref"] = toRoot + "p/" + meta.ProjectSlug + "/index.html"
		if meta.Name != "" {
			data["LatestHref"] = toRoot + "p/" + meta.ProjectSlug + "/latest/" + (&url.URL{Path: meta.Name + ".html"}).String()
		}
	}
	var b bytes.Buffer
	_ = topBarTemplate.Execute(&b, data)
	return template.HTML(b.String())
}

var runStripTemplate = template.Must(template.New("runstrip").Parse(`<div class="run-strip">
<span>Run{{if .Label}} “{{.Label}}”{{end}}</span>
<code>{{.Command}}</code>
{{if .HasExit}}<span class="pill {{if .ExitOK}}pill-ok{{else}}pill-bad{{end}}">exit {{.Exit}}</span>{{end}}
{{if .Revision}}<span class="mono">{{.Revision}}{{if .Branch}} on {{.Branch}}{{end}}{{if .Dirty}} (dirty){{end}}</span>{{end}}
{{if .Device}}<span>{{.Device}}</span>{{end}}
</div>`))

func renderRunStrip(run *Run) template.HTML {
	if run == nil {
		return ""
	}
	data := map[string]any{
		"Label":    run.Label,
		"Command":  strings.Join(run.Command, " "),
		"Revision": shortRevision(run.Revision),
		"Branch":   run.Branch,
		"Dirty":    run.Dirty,
		"Device":   run.Device,
	}
	if run.ExitCode != nil {
		data["HasExit"] = true
		data["Exit"] = fmt.Sprint(*run.ExitCode)
		data["ExitOK"] = *run.ExitCode == 0
	}
	var b bytes.Buffer
	_ = runStripTemplate.Execute(&b, data)
	return template.HTML(b.String())
}

var docWrapperTemplate = template.Must(template.New("docwrap").Parse(`<div class="doc-shell"><article class="doc-card">
{{if .ShowMeta}}<div class="doc-meta">
{{if .Created}}<time datetime="{{.CreatedISO}}" title="{{.Created}}" data-rel="1">{{.Created}}</time>{{end}}
{{if .Summary}}<span>· {{.Summary}}</span>{{end}}
{{if .CurrentPath}}<span class="mono">· {{.CurrentPath}}</span>{{end}}
</div>{{end}}
{{.RunStrip}}
<div class="doc-body">{{.Body}}</div>
</article></div>`))

// renderMarkdown renders a Markdown file as a standalone page.
func renderMarkdown(src []byte, fallbackTitle string) []byte {
	return renderMarkdownWithMeta(src, fallbackTitle, nil)
}

func renderMarkdownWithMeta(src []byte, fallbackTitle string, meta *artifactPageMeta) []byte {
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
	var rendered bytes.Buffer
	_ = markdown.Renderer().Render(&rendered, src, doc)
	var script template.HTML
	if bytes.Contains(rendered.Bytes(), []byte(`class="language-mermaid"`)) {
		script = template.HTML(mermaidScript)
	}
	var wrap bytes.Buffer
	wrapData := map[string]any{
		"Body": template.HTML(rendered.String()),
	}
	if meta != nil {
		wrapData["ShowMeta"] = meta.CreatedAt != "" || meta.Summary != "" || len(meta.Files) > 1
		wrapData["CreatedISO"] = meta.CreatedAt
		wrapData["Created"] = shortTime(meta.CreatedAt)
		wrapData["Summary"] = meta.Summary
		if len(meta.Files) > 1 {
			wrapData["CurrentPath"] = meta.CurrentPath
		}
		wrapData["RunStrip"] = renderRunStrip(meta.Run)
	}
	_ = docWrapperTemplate.Execute(&wrap, wrapData)
	return renderPage(title, renderTopBar(meta), template.HTML(wrap.String()), script)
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

func projectSlugByID(ctx context.Context, db *sql.DB, projectID string) string {
	if projectID == "" {
		return ""
	}
	var slug string
	if err := db.QueryRowContext(ctx, "SELECT slug FROM projects WHERE id=?", projectID).Scan(&slug); err == nil {
		return slug
	}
	return ""
}

// publishSite writes a report or result under r/<id>/ and returns the path
// of the page to open.
func (a App) publishSite(ctx context.Context, db *sql.DB, s *artifactStore, projectID, id string, spec ArtifactSpec, tree artifactTree) (string, error) {
	prefix := "r/" + id + "/"
	present := map[string]bool{}
	for _, f := range tree.Files {
		present[strings.ToLower(f.Path)] = true
	}
	run, err := projectRunsByID(ctx, db, spec.RunID)
	if err != nil {
		return "", err
	}
	slug := projectSlugByID(ctx, db, projectID)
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
		meta := &artifactPageMeta{
			ID:          id,
			Name:        spec.Name,
			Kind:        spec.Kind,
			Summary:     spec.Summary,
			CreatedAt:   spec.CreatedAt,
			ProjectSlug: slug,
			CurrentPath: f.Path,
			Files:       bundleFilesFor(tree, spec, f.Path),
			Run:         run,
		}
		if err := s.sitePutData(ctx, prefix+markdownPage(f.Path), renderMarkdownWithMeta(src, spec.Name, meta), htmlType); err != nil {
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
	meta := &artifactPageMeta{
		ID:          id,
		Name:        spec.Name,
		Kind:        spec.Kind,
		Summary:     spec.Summary,
		CreatedAt:   spec.CreatedAt,
		ProjectSlug: slug,
		Files:       bundleFilesFor(tree, spec, ""),
		Run:         run,
	}
	if err := s.sitePutData(ctx, prefix+index, bundleListingWithMeta(spec, tree, run, meta), htmlType); err != nil {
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

var listingTemplate = template.Must(template.New("listing").Parse(`<div class="page-head">
<div><h1>{{.Name}}</h1>
<p class="meta"><span class="kind" data-kind="{{.Kind}}">{{.Kind}}</span> <time datetime="{{.CreatedISO}}" title="{{.Created}}" data-rel="1">{{.Created}}</time>{{if .Summary}} · {{.Summary}}{{end}}</p></div>
<span class="count-pill">{{len .Files}} {{if eq (len .Files) 1}}file{{else}}files{{end}} · {{.TotalSize}}</span>
</div>
{{.RunStrip}}
{{if gt (len .Files) 3}}<div class="toolbar"><input id="file-search" class="search" type="search" placeholder="Filter files by path…" aria-label="Filter files"></div>{{end}}
<div class="panel"><table class="idx-table"><thead><tr><th>File</th><th>Type</th><th>Size</th></tr></thead><tbody>
{{range .Files}}<tr data-file-row="1" data-path="{{.Path}}"><td><a class="mono" href="{{.Href}}">{{.Path}}</a></td><td class="meta">{{.Type}}</td><td class="meta">{{.Size}}</td></tr>{{end}}
</tbody></table></div>
<div id="file-empty" class="empty hidden">No files match that filter.</div>`))

func bundleListing(spec ArtifactSpec, tree artifactTree, run *Run) []byte {
	return bundleListingWithMeta(spec, tree, run, nil)
}

func bundleListingWithMeta(spec ArtifactSpec, tree artifactTree, run *Run, meta *artifactPageMeta) []byte {
	type row struct{ Path, Href, Size, Type string }
	data := map[string]any{
		"Name":       spec.Name,
		"Kind":       spec.Kind,
		"Summary":    spec.Summary,
		"Created":    shortTime(spec.CreatedAt),
		"CreatedISO": spec.CreatedAt,
		"TotalSize":  humanBytes(spec.Tree.Bytes),
		"RunStrip":   renderRunStrip(run),
	}
	var files []row
	for _, f := range tree.Files {
		files = append(files, row{f.Path, (&url.URL{Path: f.Path}).String(), humanBytes(f.Size), f.Type})
	}
	data["Files"] = files
	var b bytes.Buffer
	_ = listingTemplate.Execute(&b, data)
	return renderPage(spec.Name, renderTopBar(meta), template.HTML(b.String()), "")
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

var workspaceIndexTemplate = template.Must(template.New("wsindex").Parse(`<div class="page-head">
<div><h1>{{.Title}}</h1><p class="meta">Published reports and results across subscribed Projects.</p></div>
{{if .Projects}}<span id="project-count" class="count-pill">{{len .Projects}}</span>{{end}}
</div>
{{if .Projects}}
<div class="toolbar"><input id="project-search" class="search" type="search" placeholder="Filter projects…" aria-label="Filter projects"></div>
<div class="cards">
{{range .Projects}}<a class="pcard" href="{{.Href}}" data-project-card="1" data-slug="{{.Slug}}">
<div class="pcard-top"><span class="pcard-title">{{.Slug}}</span><span class="pill pill-muted">{{.Count}} published</span></div>
<div class="pcard-foot"><span>Latest update</span><time datetime="{{.LatestISO}}" title="{{.Latest}}" data-rel="1">{{.Latest}}</time></div>
</a>{{end}}
</div>
<div id="project-empty" class="empty hidden">No projects match your search.</div>
{{else}}<div class="empty">Nothing is published yet.</div>{{end}}`))

var projectIndexTemplate = template.Must(template.New("projindex").Parse(`<div id="idx-root">
<div class="page-head">
<div><h1>{{.Title}}</h1>{{if .Items}}<p class="meta">Newest version first · hosted behind Cloudflare Access.</p>{{end}}</div>
{{if .Items}}<span id="idx-count" class="count-pill">{{len .Items}}</span>{{end}}
</div>
{{if .Items}}
<div class="toolbar">
<input id="idx-search" class="search" type="search" placeholder="Search name, summary, device, or ID…" aria-label="Search artifacts">
<div class="seg" role="group" aria-label="Filter by kind">
<button type="button" class="active" data-kind-btn="all">All ({{len .Items}})</button>
{{if .ReportCount}}<button type="button" data-kind-btn="report">Reports ({{.ReportCount}})</button>{{end}}
{{if .ResultCount}}<button type="button" data-kind-btn="result">Results ({{.ResultCount}})</button>{{end}}
</div>
<button type="button" id="idx-latest" class="btn" aria-pressed="false">Latest only</button>
<select id="idx-sort" class="ctrl" aria-label="Sort artifacts"><option value="newest">Newest</option><option value="name">Name</option></select>
<div class="seg" role="group" aria-label="View mode">
<button type="button" class="active" data-view-btn="list">List</button>
<button type="button" data-view-btn="grid">Cards</button>
</div>
</div>
<div id="idx-table-wrap" class="panel"><table class="idx-table"><thead><tr><th>Name</th><th>Kind</th><th>Created</th><th>Device</th><th>Summary</th></tr></thead><tbody id="idx-tbody">
{{range .Items}}<tr data-item="1" data-name="{{.Name}}" data-kind="{{.Kind}}" data-device="{{.Device}}" data-summary="{{.Summary}}" data-created="{{.CreatedISO}}" data-id="{{.ShortID}}" data-latest="{{.IsLatest}}">
<td><a href="{{.Href}}">{{.Name}}</a><span class="ver-tag mono">@{{.ShortID}}</span>{{if .Versions}} <a class="latest-link" href="{{.Latest}}">latest · {{.VersionCount}}</a>{{end}}</td>
<td><span class="kind" data-kind="{{.Kind}}">{{.Kind}}</span></td>
<td class="meta"><time datetime="{{.CreatedISO}}" title="{{.Created}}" data-rel="1">{{.Created}}</time></td>
<td class="meta">{{.Device}}</td>
<td class="meta">{{.Summary}}</td>
</tr>{{end}}
</tbody></table></div>
<div id="idx-grid-wrap" class="item-grid hidden">
{{range .Items}}<a class="pcard" href="{{.Href}}" data-item="1" data-name="{{.Name}}" data-kind="{{.Kind}}" data-device="{{.Device}}" data-summary="{{.Summary}}" data-created="{{.CreatedISO}}" data-id="{{.ShortID}}" data-latest="{{.IsLatest}}">
<div class="pcard-top"><span class="pcard-title">{{.Name}}<span class="ver-tag mono">@{{.ShortID}}</span></span><span class="kind" data-kind="{{.Kind}}">{{.Kind}}</span></div>
{{if .Summary}}<div class="pcard-sum">{{.Summary}}</div>{{end}}
<div class="pcard-foot"><span>{{if .Device}}{{.Device}}{{else}}—{{end}}{{if .Versions}} · {{.VersionCount}} versions{{end}}</span><time datetime="{{.CreatedISO}}" title="{{.Created}}" data-rel="1">{{.Created}}</time></div>
</a>{{end}}
</div>
<div id="idx-empty" class="empty hidden">No published artifacts match the current filters.</div>
{{else}}<div class="empty">Nothing is published yet.</div>{{end}}
</div>`))

// refreshSiteListings rewrites the Workspace index, every Project index,
// and the alias page of each name that points at its newest version.
func (a App) refreshSiteListings(ctx context.Context, db *sql.DB, s *artifactStore) error {
	projects, err := listProjects(ctx, db, true)
	if err != nil {
		return err
	}
	type projectEntry struct {
		Slug, Href, Latest, LatestISO string
		Count                         int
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
			Name, ShortID, Href, Latest, Kind, Created, CreatedISO, Device, Summary string
			Versions                                                                bool
			VersionCount                                                            int
			IsLatest                                                                string
		}
		var items []item
		reportCount, resultCount := 0, 0
		for _, row := range published {
			versions[row.spec.Name]++
			if _, ok := newest[row.spec.Name]; !ok {
				newest[row.spec.Name] = row
			}
		}
		for _, row := range published {
			if row.spec.Kind == ArtifactReport {
				reportCount++
			} else if row.spec.Kind == ArtifactResult {
				resultCount++
			}
			isLatest := "false"
			if newest[row.spec.Name].env.ID == row.env.ID {
				isLatest = "true"
			}
			items = append(items, item{
				Name:         row.spec.Name,
				ShortID:      shortArtifactID(row.env.ID),
				Href:         "../../" + row.spec.Site,
				Latest:       (&url.URL{Path: "latest/" + row.spec.Name + ".html"}).String(),
				Kind:         row.spec.Kind,
				Created:      shortTime(row.spec.CreatedAt),
				CreatedISO:   row.spec.CreatedAt,
				Device:       row.device,
				Summary:      row.spec.Summary,
				Versions:     versions[row.spec.Name] > 1,
				VersionCount: versions[row.spec.Name],
				IsLatest:     isLatest,
			})
		}
		var page bytes.Buffer
		_ = projectIndexTemplate.Execute(&page, map[string]any{
			"Title":       p.Slug,
			"Items":       items,
			"ReportCount": reportCount,
			"ResultCount": resultCount,
		})
		projTopBar := template.HTML(`<header class="topbar"><div class="topbar-in"><nav class="crumbs" aria-label="Breadcrumb"><a href="../../index.html">All Projects</a><span class="sep">/</span><span class="cur">` + template.HTMLEscapeString(p.Slug) + `</span></nav></div></header>`)
		if len(published) > 0 {
			if err := s.sitePutData(ctx, prefix+"index.html", renderPage(p.Slug, projTopBar, template.HTML(page.String()), ""), htmlType); err != nil {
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
			if err := s.sitePutData(ctx, prefix+"latest/"+name+".html", renderPage(name, "", template.HTML(redirect), ""), htmlType); err != nil {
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
			entries = append(entries, projectEntry{
				Slug:      p.Slug,
				Href:      prefix + "index.html",
				Latest:    shortTime(published[0].spec.CreatedAt),
				LatestISO: published[0].spec.CreatedAt,
				Count:     len(published),
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Slug < entries[j].Slug })
	var page bytes.Buffer
	_ = workspaceIndexTemplate.Execute(&page, map[string]any{"Title": "CtxFerry reports", "Projects": entries})
	wsTopBar := template.HTML(`<header class="topbar"><div class="topbar-in"><nav class="crumbs" aria-label="Breadcrumb"><span class="cur">CtxFerry reports</span></nav></div></header>`)
	return s.sitePutData(ctx, "index.html", renderPage("CtxFerry reports", wsTopBar, template.HTML(page.String()), ""), htmlType)
}

// renderLocalPages writes the pages of a report next to its local copy.
func renderLocalPages(dir, id string, tree artifactTree, spec ArtifactSpec, run *Run) error {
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
		meta := &artifactPageMeta{
			ID:          id,
			Name:        spec.Name,
			Kind:        spec.Kind,
			Summary:     spec.Summary,
			CreatedAt:   spec.CreatedAt,
			CurrentPath: f.Path,
			Local:       true,
			Files:       bundleFilesFor(tree, spec, f.Path),
			Run:         run,
		}
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(markdownPage(f.Path))), renderMarkdownWithMeta(src, spec.Name, meta), 0600); err != nil {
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
