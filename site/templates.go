package main

import (
	"html/template"
)

// Every page gets .Lang, .Base (its language's home), .Root (the site's
// home), .Path (the page, from .Base), .Other (the page in the other
// language) and .Repo.
var funcs = template.FuncMap{"t": func(lang, s string) (template.HTML, error) {
	v, err := tr(lang, s)
	return template.HTML(v), err
}}

const headHTML = `{{define "head"}}<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Mono:wght@400;500&family=IBM+Plex+Sans:ital,wght@0,400;0,500;0,600;1,400&display=swap">
<link rel="icon" type="image/svg+xml" href="{{.Root}}favicon.svg">
<link rel="stylesheet" href="{{.Root}}style.css">
{{if .Path}}<link rel="alternate" hreflang="en" href="{{.Site}}{{.Path}}">
<link rel="alternate" hreflang="vi" href="{{.Site}}vi/{{.Path}}">{{end}}
{{end}}`

const headerHTML = `{{define "header"}}<header class="top">
  <a class="mark" href="{{.Base}}index.html"><span class="mark-dot"></span>tla-go</a>
  <nav aria-label="{{t .Lang "Site"}}">
    <a href="{{.Base}}docs/quickstart.html">{{t .Lang "Docs"}}</a>
    <a href="{{.Base}}playground.html">{{t .Lang "Playground"}}</a>
    <a href="{{.Root}}llms.txt">llms.txt</a>
    <a href="{{.Repo}}">GitHub</a>
    {{if eq .Lang "vi"}}<a class="language" href="{{.Other}}" lang="en" hreflang="en" aria-label="English" data-short="EN"><span>English</span></a>{{else}}<a class="language" href="{{.Other}}" lang="vi" hreflang="vi" aria-label="Tiếng Việt" data-short="VI"><span>Tiếng Việt</span></a>{{end}}
  </nav>
</header>{{end}}`

const footerHTML = `{{define "footer"}}<footer class="foot">
  <p>{{t .Lang "tla-go is the Go counterpart of <a href=\"https://github.com/theexperiencecompany/tla-py\">tla-py</a> and <a href=\"https://github.com/aidenybai/tla-ts\">tla-ts</a>, and cross-checks its verdicts with <a href=\"https://github.com/tlaplus/tlaplus\">TLC</a>."}}</p>
  <p><a href="{{.Repo}}">{{t .Lang "Source on GitHub"}}</a></p>
</footer>
<script src="{{.Root}}site.js" defer></script>{{end}}`

var homeTmpl = template.Must(template.New("home").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="{{.Lang}}">
<head>
{{template "head" .}}
<title>{{t $.Lang "tla-go: model-check your Go code"}}</title>
<meta name="description" content="{{t $.Lang "tla-go model-checks plain Go: every call, every argument, every interleaving. When a rule breaks it prints the shortest trace and replays it on the compiled code."}}">
</head>
<body class="home">
{{template "header" .}}
<main>
<section class="hero">
  <div class="pitch">
    <h1>{{t $.Lang "Find the interleaving that breaks your Go code."}}</h1>
    <p class="lede">{{t $.Lang "tla-go runs a plain Go file under a model checker. It calls every exported function with every argument, in every order, pauses calls where another may run, and checks your rules in every state. When a rule breaks, you get the shortest trace, and that trace runs again on the compiled code."}}</p>
    <div class="code lang-bash install"><button class="copy" type="button" aria-label="{{t $.Lang "Copy the command"}}">{{t $.Lang "Copy"}}</button><pre><code>go install github.com/hunghg255/tla-go/cmd/tla-go@latest</code></pre></div>
    <p class="links"><a class="button" href="playground.html">{{t $.Lang "Try it in the playground"}}</a> <a href="docs/quickstart.html">{{t $.Lang "Read the quickstart"}}</a></p>
  </div>
  <figure class="demo" aria-label="{{t $.Lang "A check that finds a lost update"}}">
    <div class="pane source">
      <div class="pane-title">{{.Hero.File}}</div>
      <pre><code>{{.Hero.Source}}</code></pre>
    </div>
    <div class="pane trace">
      <div class="pane-title">$ tla-go {{.Hero.File}}</div>
      <ol class="states">
      {{range .Hero.States}}<li class="state{{if .Broken}} broken{{end}}" style="--d: {{.Delay}}ms">
        <div class="state-head"><span class="n">State {{.N}}</span> <span class="label">{{.Label}}</span></div>
        <dl>{{range .Vars}}<div{{if .Changed}} class="changed"{{end}}><dt>{{.Name}}</dt><dd>{{.Value}}</dd></div>{{end}}</dl>
        {{range .Tasks}}<p class="task">{{.}}</p>{{end}}
      </li>
      {{end}}</ol>
      <p class="verdict">Invariant {{.Hero.Rule}} is violated: {{t $.Lang "two increments, but count is 1."}}</p>
      <p class="replay">Replay it: tla-go {{.Hero.File}} --replay '{{.Hero.Schedule}}'</p>
    </div>
  </figure>
</section>

<section class="steps">
  <h2>{{t $.Lang "How a check runs"}}</h2>
  <ol>
    <li><h3>{{t $.Lang "You write a model in Go"}}</h3><p>{{t $.Lang "Package variables are the state, exported functions are the actions, and an exported <code>func() bool</code> is a rule. <code>tla.Yield()</code> marks where another call may run in between."}}</p></li>
    <li><h3>{{t $.Lang "tla-go explores every state"}}</h3><p>{{t $.Lang "The search is breadth-first, so the trace it prints is the shortest one. Properties about the future are checked with fairness. With <code>--engine tlc</code>, TLC checks the same model and must agree."}}</p></li>
    <li><h3>{{t $.Lang "The trace runs on the compiled code"}}</h3><p>{{t $.Lang "tla-go builds your model with the Go compiler, replays the trace, and compares every state. After a fix, <code>--replay</code> runs the same schedule again."}}</p></li>
  </ol>
</section>

<section class="facts">
  <h2>{{t $.Lang "Go, as the compiler runs it"}}</h2>
  <dl>
    <div><dt>{{t $.Lang "Exact semantics"}}</dt><dd>{{t $.Lang "Integers wrap, maps and slices alias, closures capture by reference, and <code>slices.SortFunc</code> runs Go's own sort. Go it cannot run stops the check and names the line."}}</dd></div>
    <div><dt>{{t $.Lang "Concurrency"}}</dt><dd>{{t $.Lang "Calls pause at <code>tla.Yield</code> and block on locks, channels and wait groups, with up to <code>--max-tasks</code> in flight."}}</dd></div>
    <div><dt>{{t $.Lang "Logical time"}}</dt><dd>{{t $.Lang "<code>time.Now</code>, <code>time.Sleep</code> and deadlines run on a clock the checker moves between any two steps."}}</dd></div>
    <div><dt>{{t $.Lang "Crashes are bugs"}}</dt><dd>{{t $.Lang "An index out of range or a nil map write fails the check. <code>--crashes</code> also reports the panics your own code raises."}}</dd></div>
  </dl>
  <p class="aside">{{t $.Lang "Checked on published code: <code>path.Clean</code>, <code>x/mod/semver</code>, and <code>sony/gobreaker</code> copied verbatim. <a href=\"docs/real-code.html\">See the models and the bugs planted in them</a>."}}</p>
</section>

<section class="index">
  <h2>{{t $.Lang "Documentation"}}</h2>
  <div class="groups">
  {{range .Nav}}<div><h3>{{t $.Lang .Name}}</h3><ul>{{range .Pages}}<li><a href="docs/{{.Slug}}.html">{{.Title}}</a></li>{{end}}</ul></div>
  {{end}}</div>
</section>
</main>
{{template "footer" .}}
</body>
</html>`))

var docTmpl = template.Must(template.New("doc").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="{{.Lang}}">
<head>
{{template "head" .}}
<title>{{.Page.Title}} · tla-go</title>
<link rel="alternate" type="text/markdown" href="{{.Page.Slug}}.md">
</head>
<body class="doc">
{{template "header" .}}
<div class="doc-layout">
  <nav class="sidebar" aria-label="{{t $.Lang "Documentation"}}">
    <details open>
      <summary>{{t $.Lang "Documentation"}}</summary>
      {{range .Nav}}<h2>{{t $.Lang .Name}}</h2>
      <ul>{{range .Pages}}<li><a href="{{.Slug}}.html"{{if eq .Slug $.Page.Slug}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}</ul>
      {{end}}
    </details>
  </nav>
  <main class="article">
    <h1>{{.Page.Title}}</h1>
    {{.Page.Body}}
    <nav class="pager" aria-label="{{t $.Lang "Pages"}}">
      {{with .Prev}}<a class="prev" href="{{.Slug}}.html"><span>{{t $.Lang "Previous"}}</span>{{.Title}}</a>{{end}}
      {{with .Next}}<a class="next" href="{{.Slug}}.html"><span>{{t $.Lang "Next"}}</span>{{.Title}}</a>{{end}}
    </nav>
    <p class="source-links"><a href="{{.Page.Slug}}.md">{{t $.Lang "This page as Markdown"}}</a> <a href="{{.Repo}}/edit/main/{{.Source}}/{{.Page.Slug}}.md">{{t $.Lang "Edit it on GitHub"}}</a></p>
  </main>
  {{if .Page.TOC}}<aside class="toc" aria-label="{{t $.Lang "On this page"}}">
    <h2>{{t $.Lang "On this page"}}</h2>
    <ul>{{range .Page.TOC}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ul>
  </aside>{{end}}
</div>
{{template "footer" .}}
</body>
</html>`))

var playTmpl = template.Must(template.New("playground").Funcs(funcs).Parse(headHTML + headerHTML + `<!doctype html>
<html lang="{{.Lang}}">
<head>
{{template "head" .}}
<title>{{t $.Lang "Playground"}} · tla-go</title>
<meta name="description" content="{{t $.Lang "Write a Go model and check it in the browser: the shortest trace to a bug, the state graph and the TLA+ translation."}}">
<link rel="stylesheet" href="{{.Root}}playground.css">
</head>
<body class="play">
{{template "header" .}}
<main>
  <h1 class="sr">{{t $.Lang "Playground"}}</h1>
  <div class="bar">
    <label>{{t $.Lang "Example"}} <select id="example">{{range .Examples}}<option value="{{.File}}">{{t $.Lang .Title}}</option>{{end}}</select></label>
    <details class="options">
      <summary>{{t $.Lang "Options"}}</summary>
      <div>
        <label>{{t $.Lang "Calls in flight"}} <input id="max-tasks" type="number" min="1" max="6" value="2"></label>
        <label>{{t $.Lang "Most states"}} <input id="max-states" type="number" min="1" max="1000000" value="50000"></label>
        <label><input id="deadlock" type="checkbox"> {{t $.Lang "Report deadlocks"}}</label>
        <label><input id="crashes" type="checkbox"> {{t $.Lang "Report every panic"}}</label>
      </div>
    </details>
    <span class="grow"></span>
    <button id="share" type="button">{{t $.Lang "Copy link"}}</button>
    <button id="run" type="button" class="primary">{{t $.Lang "Check"}} <kbd>Ctrl Enter</kbd></button>
  </div>
  <div class="work">
    <section class="editor" aria-label="{{t $.Lang "Model"}}">
      <div class="lines">
        <pre id="gutter" aria-hidden="true"></pre>
        <div class="layers">
          <pre id="paint" aria-hidden="true"></pre>
          <textarea id="source" aria-label="{{t $.Lang "Go source of the model"}}" spellcheck="false" autocapitalize="off" autocomplete="off" autocorrect="off" wrap="off" aria-describedby="keys"></textarea>
        </div>
      </div>
      <p id="keys" class="sr">{{t $.Lang "Tab indents. Press Escape, then Tab, to leave the editor."}}</p>
    </section>
    <section class="result" aria-label="{{t $.Lang "Result"}}">
      <div class="tabs" role="tablist" aria-label="{{t $.Lang "Result"}}">
        <button role="tab" id="tab-trace" aria-controls="trace" aria-selected="true">{{t $.Lang "Trace"}}</button>
        <button role="tab" id="tab-graph" aria-controls="graph" aria-selected="false" tabindex="-1">{{t $.Lang "States"}}</button>
        <button role="tab" id="tab-tla" aria-controls="tla" aria-selected="false" tabindex="-1">{{t $.Lang "TLA+"}}</button>
        <button role="tab" id="tab-output" aria-controls="output" aria-selected="false" tabindex="-1">{{t $.Lang "Output"}}</button>
      </div>
      <p id="status" role="status">{{t $.Lang "Loading the checker…"}}</p>
      <div role="tabpanel" id="trace" aria-labelledby="tab-trace" tabindex="0"></div>
      <div role="tabpanel" id="graph" aria-labelledby="tab-graph" tabindex="0" hidden></div>
      <div role="tabpanel" id="tla" aria-labelledby="tab-tla" tabindex="0" hidden></div>
      <div role="tabpanel" id="output" aria-labelledby="tab-output" tabindex="0" hidden></div>
    </section>
  </div>
</main>
<script type="application/json" id="words">{{.Words}}</script>
<script type="application/json" id="examples">{{.ExamplesJSON}}</script>
<script src="{{.Root}}playground.js" defer></script>
</body>
</html>`))

var notFoundTmpl = template.Must(template.New("404").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="{{.Lang}}">
<head>
{{template "head" .}}
<title>Page not found · tla-go</title>
</head>
<body class="home">
{{template "header" .}}
<main class="missing">
  <h1>No state matches this address.</h1>
  <p>The page may have moved. Start from the <a href="/tla-go/docs/quickstart.html">quickstart</a> or the <a href="/tla-go/">home page</a>.</p>
  <p lang="vi">Không có trang này. Hãy bắt đầu từ <a href="/tla-go/vi/">trang chủ tiếng Việt</a>.</p>
</main>
{{template "footer" .}}
</body>
</html>`))

const siteJS = `var nav = document.querySelector(".sidebar details");
if (nav && window.matchMedia("(max-width: 48rem)").matches) nav.open = false;
document.querySelectorAll(".code button.copy").forEach(function (button) {
  button.addEventListener("click", function () {
    var code = button.parentElement.querySelector("code").innerText.trim(), label = button.textContent;
    navigator.clipboard.writeText(code).then(function () {
      button.textContent = document.documentElement.lang === "vi" ? "Đã copy" : "Copied";
      setTimeout(function () { button.textContent = label; }, 1600);
    });
  });
});
`
