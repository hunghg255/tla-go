// Command site builds tla-go's website from docs/: a landing page whose
// counterexample is a real check of examples/lostupdate, and one page per
// document. Each page is also served as Markdown next to its HTML, and
// docs/llms.txt at the root, for agents.
//
//	cd site && go run . -root .. -out ../_site
package main

import (
	"bytes"
	"flag"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/scanner"
	"go/token"
	"html"
	"html/template"
	"log"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	tlago "github.com/hunghg255/tla-go"
	"github.com/yuin/goldmark"
	gast "github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer"
	ghtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

const repoURL = "https://github.com/hunghg255/tla-go"

// The documents, in reading order, grouped as the sidebar shows them.
var groups = []struct {
	Name  string
	Pages []string
}{
	{"Start", []string{"quickstart", "models", "properties", "concurrency", "channels", "time"}},
	{"Reference", []string{"go-support", "cli", "api", "how-it-works"}},
	{"In practice", []string{"finding-bugs", "real-code", "coding-agents", "parity"}},
}

type page struct {
	Slug, Title string
	Body        template.HTML
	TOC         []heading
}

type heading struct{ ID, Text string }

type navGroup struct {
	Name  string
	Pages []*page
}

func main() {
	root := flag.String("root", "..", "the repository")
	out := flag.String("out", "../_site", "where to write the site")
	flag.Parse()
	if err := build(*root, *out); err != nil {
		log.Fatal(err)
	}
}

func build(root, out string) error {
	if err := os.RemoveAll(out); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(out, "docs"), 0o755); err != nil {
		return err
	}
	var nav []navGroup
	var all []*page
	for _, g := range groups {
		ng := navGroup{Name: g.Name}
		for _, slug := range g.Pages {
			src, err := os.ReadFile(filepath.Join(root, "docs", slug+".md"))
			if err != nil {
				return err
			}
			p, err := renderDoc(slug, src)
			if err != nil {
				return fmt.Errorf("docs/%s.md: %v", slug, err)
			}
			if err := os.WriteFile(filepath.Join(out, "docs", slug+".md"), src, 0o644); err != nil {
				return err
			}
			ng.Pages = append(ng.Pages, p)
			all = append(all, p)
		}
		nav = append(nav, ng)
	}
	for i, p := range all {
		var prev, next *page
		if i > 0 {
			prev = all[i-1]
		}
		if i+1 < len(all) {
			next = all[i+1]
		}
		var b bytes.Buffer
		err := docTmpl.Execute(&b, map[string]any{"Page": p, "Nav": nav, "Prev": prev, "Next": next, "Repo": repoURL})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(out, "docs", p.Slug+".html"), b.Bytes(), 0o644); err != nil {
			return err
		}
	}
	hero, err := heroTrace(root)
	if err != nil {
		return err
	}
	var b bytes.Buffer
	if err := homeTmpl.Execute(&b, map[string]any{"Hero": hero, "Nav": nav, "Repo": repoURL}); err != nil {
		return err
	}
	files := map[string][]byte{
		"index.html":  bytes.Clone(b.Bytes()),
		"style.css":   []byte(styleCSS),
		"site.js":     []byte(siteJS),
		"favicon.svg": []byte(faviconSVG),
		".nojekyll":   nil,
	}
	b.Reset()
	if err := notFoundTmpl.Execute(&b, map[string]any{"Repo": repoURL}); err != nil {
		return err
	}
	files["404.html"] = b.Bytes()
	llms, err := os.ReadFile(filepath.Join(root, "docs", "llms.txt"))
	if err != nil {
		return err
	}
	files["llms.txt"] = llms
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(out, name), data, 0o644); err != nil {
			return err
		}
	}
	return buildPlayground(root, out)
}

// faviconSVG is two states and the step between them, the second one red.
const faviconSVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><path d="M11 11 21 21" stroke="#15232d" stroke-width="2.5"/><circle cx="9" cy="9" r="6" fill="#0a6a93"/><circle cx="23" cy="23" r="6" fill="#b8322a"/></svg>
`

// ---- Markdown ----

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithParserOptions(parser.WithAutoHeadingID(), parser.WithASTTransformers(util.Prioritized(links{}, 100))),
	goldmark.WithRendererOptions(ghtml.WithUnsafe(), renderer.WithNodeRenderers(util.Prioritized(codeRenderer{}, 100))),
)

func renderDoc(slug string, src []byte) (*page, error) {
	doc := md.Parser().Parse(text.NewReader(src))
	p := &page{Slug: slug}
	var title gast.Node
	err := gast.Walk(doc, func(n gast.Node, entering bool) (gast.WalkStatus, error) {
		h, ok := n.(*gast.Heading)
		if !ok || !entering {
			return gast.WalkContinue, nil
		}
		t := plainText(h, src)
		switch h.Level {
		case 1:
			if p.Title == "" {
				p.Title = t
				title = h
				return gast.WalkSkipChildren, nil
			}
		case 2:
			id, _ := h.AttributeString("id")
			p.TOC = append(p.TOC, heading{ID: string(id.([]byte)), Text: t})
		}
		return gast.WalkContinue, nil
	})
	if err != nil {
		return nil, err
	}
	if title != nil {
		// the template prints the title; removed after the walk, which
		// would stop at a node taken out under it
		title.Parent().RemoveChild(title.Parent(), title)
	}
	var b bytes.Buffer
	if err := md.Renderer().Render(&b, src, doc); err != nil {
		return nil, err
	}
	p.Body = template.HTML(b.String())
	return p, nil
}

func plainText(n gast.Node, src []byte) string {
	var b strings.Builder
	gast.Walk(n, func(c gast.Node, entering bool) (gast.WalkStatus, error) {
		if t, ok := c.(*gast.Text); ok && entering {
			b.Write(t.Segment.Value(src))
		}
		if s, ok := c.(*gast.String); ok && entering {
			b.Write(s.Value)
		}
		return gast.WalkContinue, nil
	})
	return b.String()
}

// links points the documents' links at the site: other documents become
// their pages, and the repository's files their pages on GitHub.
type links struct{}

func (links) Transform(doc *gast.Document, _ text.Reader, _ parser.Context) {
	gast.Walk(doc, func(n gast.Node, entering bool) (gast.WalkStatus, error) {
		if l, ok := n.(*gast.Link); ok && entering {
			l.Destination = []byte(siteLink(string(l.Destination)))
		}
		return gast.WalkContinue, nil
	})
}

func siteLink(dest string) string {
	if strings.Contains(dest, "://") || strings.HasPrefix(dest, "#") || strings.HasPrefix(dest, "mailto:") {
		return dest
	}
	target, frag, _ := strings.Cut(dest, "#")
	if frag != "" {
		frag = "#" + frag
	}
	if !strings.Contains(target, "/") && strings.HasSuffix(target, ".md") {
		return strings.TrimSuffix(target, ".md") + ".html" + frag
	}
	if target == "llms.txt" {
		return "../llms.txt"
	}
	// a file of the repository, relative to docs/
	p := path.Clean(path.Join("docs", target))
	kind := "blob"
	if path.Ext(p) == "" {
		kind = "tree"
	}
	return repoURL + "/" + kind + "/main/" + p + frag
}

// codeRenderer writes fenced code: Go highlighted with go/scanner, and
// tla-go's output with its verdict lines marked.
type codeRenderer struct{}

func (codeRenderer) RegisterFuncs(r renderer.NodeRendererFuncRegisterer) {
	r.Register(gast.KindFencedCodeBlock, func(w util.BufWriter, src []byte, n gast.Node, entering bool) (gast.WalkStatus, error) {
		if !entering {
			return gast.WalkContinue, nil
		}
		cb := n.(*gast.FencedCodeBlock)
		var code bytes.Buffer
		for i := 0; i < cb.Lines().Len(); i++ {
			seg := cb.Lines().At(i)
			code.Write(seg.Value(src))
		}
		lang := string(cb.Language(src))
		w.WriteString(codeBlock(lang, code.String()))
		return gast.WalkSkipChildren, nil
	})
}

func codeBlock(lang, code string) string {
	var body string
	switch lang {
	case "go":
		body = highlightGo(code)
	case "text":
		body = highlightOutput(code)
	case "bash", "sh":
		body = highlightShell(code)
	default:
		body = html.EscapeString(code)
	}
	copyBtn := ""
	if lang == "bash" || lang == "sh" {
		copyBtn = `<button class="copy" type="button" aria-label="Copy the command">Copy</button>`
	}
	if lang == "go" && isModel(code) {
		copyBtn = fmt.Sprintf(`<a class="copy" href="../playground.html#code=%s">Open in the playground</a>`, shareCode(code))
	}
	return fmt.Sprintf(`<div class="code lang-%s">%s<pre><code>%s</code></pre></div>`, html.EscapeString(lang), copyBtn, body)
}

func highlightGo(code string) string {
	fset := token.NewFileSet()
	f := fset.AddFile("", -1, len(code))
	var s scanner.Scanner
	s.Init(f, []byte(code), nil, scanner.ScanComments)
	var b strings.Builder
	last := 0
	for {
		pos, tok, lit := s.Scan()
		if tok == token.EOF {
			break
		}
		off := f.Offset(pos)
		if off < last {
			continue // an inserted semicolon
		}
		end := off + len(lit)
		if lit == "" {
			end = off + len(tok.String())
		}
		if tok == token.SEMICOLON && lit == "\n" {
			continue
		}
		if end > len(code) {
			end = len(code)
		}
		b.WriteString(html.EscapeString(code[last:off]))
		class := ""
		switch {
		case tok == token.COMMENT && strings.HasPrefix(lit, "//tla:"):
			class = "dir"
		case tok == token.COMMENT:
			class = "com"
		case tok.IsKeyword():
			class = "kw"
		case tok == token.STRING || tok == token.CHAR:
			class = "str"
		case tok == token.INT || tok == token.FLOAT:
			class = "num"
		}
		if class == "" {
			b.WriteString(html.EscapeString(code[off:end]))
		} else {
			fmt.Fprintf(&b, `<span class="%s">%s</span>`, class, html.EscapeString(code[off:end]))
		}
		last = end
	}
	b.WriteString(html.EscapeString(code[last:]))
	return b.String()
}

var stateLine = regexp.MustCompile(`^State \d+:`)

func highlightOutput(code string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(code, "\n") {
		esc := html.EscapeString(line)
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Error:"):
			fmt.Fprintf(&b, `<span class="bad">%s</span>`, esc)
		case stateLine.MatchString(trimmed):
			fmt.Fprintf(&b, `<span class="st">%s</span>`, esc)
		case strings.Contains(trimmed, "No error has been found") || strings.HasPrefix(trimmed, "Replayed on the compiled") || strings.Contains(trimmed, "agrees"):
			fmt.Fprintf(&b, `<span class="ok">%s</span>`, esc)
		case strings.HasPrefix(trimmed, "$ "):
			fmt.Fprintf(&b, `<span class="cmd">%s</span>`, esc)
		default:
			b.WriteString(esc)
		}
	}
	return b.String()
}

func highlightShell(code string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(code, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "#") {
			fmt.Fprintf(&b, `<span class="com">%s</span>`, html.EscapeString(line))
			continue
		}
		b.WriteString(html.EscapeString(line))
	}
	return b.String()
}

// ---- the landing page's counterexample ----

type heroData struct {
	Source   template.HTML
	File     string
	Rule     string
	States   []heroState
	Schedule string
	Distinct int
}

type heroState struct {
	N      int
	Label  string
	Vars   []heroVar
	Tasks  []string
	Delay  int // ms, for the reveal
	Broken bool
}

type heroVar struct {
	Name, Value string
	Changed     bool
}

// heroTrace checks examples/lostupdate and returns its counterexample, so
// the landing page shows what tla-go prints today.
func heroTrace(root string) (*heroData, error) {
	file := filepath.Join(root, "examples", "lostupdate", "lostupdate.go")
	src, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	res, err := tlago.Check([]string{file}, tlago.Options{})
	if err != nil {
		return nil, err
	}
	if res.Status != tlago.InvariantViolated {
		return nil, fmt.Errorf("lostupdate: want an invariant violation, got %s", res.Status)
	}
	order, err := varOrder(file)
	if err != nil {
		return nil, err
	}
	h := &heroData{Source: template.HTML(highlightGo(string(src))), File: "lostupdate.go", Rule: res.Rule,
		Schedule: res.Schedule, Distinct: res.Distinct}
	var prev map[string]string
	for i, st := range res.Trace {
		hs := heroState{N: i + 1, Label: st.Label, Tasks: st.Tasks, Delay: 250 + 420*i, Broken: i == len(res.Trace)-1}
		for _, name := range order {
			v := st.State[name]
			hs.Vars = append(hs.Vars, heroVar{Name: name, Value: v, Changed: prev != nil && prev[name] != v})
		}
		prev = st.State
		h.States = append(h.States, hs)
	}
	return h, nil
}

// varOrder lists a model's package variables as declared, the order the
// trace prints them in.
func varOrder(file string) ([]string, error) {
	f, err := goparser.ParseFile(token.NewFileSet(), file, nil, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || gd.Tok != token.VAR {
			continue
		}
		for _, s := range gd.Specs {
			for _, n := range s.(*ast.ValueSpec).Names {
				out = append(out, n.Name)
			}
		}
	}
	return out, nil
}
