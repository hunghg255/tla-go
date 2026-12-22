package main

import (
	"errors"
	"html/template"
)

var funcs = template.FuncMap{"dict": func(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, errors.New("dict needs pairs")
	}
	m := map[string]any{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i].(string)] = kv[i+1]
	}
	return m, nil
}}

const headHTML = `{{define "head"}}<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=IBM+Plex+Mono:wght@400;500&family=IBM+Plex+Sans:ital,wght@0,400;0,500;0,600;1,400&display=swap">
<link rel="icon" type="image/svg+xml" href="{{.}}favicon.svg">
<link rel="stylesheet" href="{{.}}style.css">
{{end}}`

const headerHTML = `{{define "header"}}<header class="top">
  <a class="mark" href="{{.Base}}index.html"><span class="mark-dot"></span>tla-go</a>
  <nav aria-label="Site">
    <a href="{{.Base}}docs/quickstart.html">Docs</a>
    <a href="{{.Base}}playground.html">Playground</a>
    <a href="{{.Base}}llms.txt">llms.txt</a>
    <a href="{{.Repo}}">GitHub</a>
  </nav>
</header>{{end}}`

const footerHTML = `{{define "footer"}}<footer class="foot">
  <p>tla-go is the Go counterpart of <a href="https://github.com/theexperiencecompany/tla-py">tla-py</a> and <a href="https://github.com/aidenybai/tla-ts">tla-ts</a>, and cross-checks its verdicts with <a href="https://github.com/tlaplus/tlaplus">TLC</a>.</p>
  <p><a href="{{.Repo}}">Source on GitHub</a></p>
</footer>
<script src="{{.Base}}site.js" defer></script>{{end}}`

var homeTmpl = template.Must(template.New("home").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="en">
<head>
{{template "head" ""}}
<title>tla-go: model-check your Go code</title>
<meta name="description" content="tla-go model-checks plain Go: every call, every argument, every interleaving. When a rule breaks it prints the shortest trace and replays it on the compiled code.">
</head>
<body class="home">
{{template "header" (dict "Base" "" "Repo" .Repo)}}
<main>
<section class="hero">
  <div class="pitch">
    <h1>Find the interleaving that breaks your Go code.</h1>
    <p class="lede">tla-go runs a plain Go file under a model checker. It calls every exported function with every argument, in every order, pauses calls where another may run, and checks your rules in every state. When a rule breaks, you get the shortest trace, and that trace runs again on the compiled code.</p>
    <div class="code lang-bash install"><button class="copy" type="button" aria-label="Copy the command">Copy</button><pre><code>go install github.com/hunghg255/tla-go/cmd/tla-go@latest</code></pre></div>
    <p class="links"><a class="button" href="playground.html">Try it in the playground</a> <a href="docs/quickstart.html">Read the quickstart</a></p>
  </div>
  <figure class="demo" aria-label="A check of {{.Hero.File}} that finds a lost update">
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
      <p class="verdict">Invariant {{.Hero.Rule}} is violated: two increments, but count is 1.</p>
      <p class="replay">Replay it: tla-go {{.Hero.File}} --replay '{{.Hero.Schedule}}'</p>
    </div>
  </figure>
</section>

<section class="steps">
  <h2>How a check runs</h2>
  <ol>
    <li><h3>You write a model in Go</h3><p>Package variables are the state, exported functions are the actions, and an exported <code>func() bool</code> is a rule. <code>tla.Yield()</code> marks where another call may run in between.</p></li>
    <li><h3>tla-go explores every state</h3><p>The search is breadth-first, so the trace it prints is the shortest one. Properties about the future are checked with fairness. With <code>--engine tlc</code>, TLC checks the same model and must agree.</p></li>
    <li><h3>The trace runs on the compiled code</h3><p>tla-go builds your model with the Go compiler, replays the trace, and compares every state. After a fix, <code>--replay</code> runs the same schedule again.</p></li>
  </ol>
</section>

<section class="facts">
  <h2>Go, as the compiler runs it</h2>
  <dl>
    <div><dt>Exact semantics</dt><dd>Integers wrap, maps and slices alias, closures capture by reference, and <code>slices.SortFunc</code> runs Go's own sort. Go it cannot run stops the check and names the line.</dd></div>
    <div><dt>Concurrency</dt><dd>Calls pause at <code>tla.Yield</code> and block on a <code>sync.Mutex</code>, with up to <code>--max-tasks</code> in flight.</dd></div>
    <div><dt>Logical time</dt><dd><code>time.Now</code>, <code>time.Sleep</code> and deadlines run on a clock the checker moves between any two steps.</dd></div>
    <div><dt>Crashes are bugs</dt><dd>An index out of range or a nil map write fails the check. <code>--crashes</code> also reports the panics your own code raises.</dd></div>
  </dl>
  <p class="aside">Checked on published code: <code>path.Clean</code>, <code>x/mod/semver</code>, and <code>sony/gobreaker</code> copied verbatim. <a href="docs/real-code.html">See the models and the bugs planted in them</a>.</p>
</section>

<section class="index">
  <h2>Documentation</h2>
  <div class="groups">
  {{range .Nav}}<div><h3>{{.Name}}</h3><ul>{{range .Pages}}<li><a href="docs/{{.Slug}}.html">{{.Title}}</a></li>{{end}}</ul></div>
  {{end}}</div>
</section>
</main>
{{template "footer" (dict "Base" "" "Repo" .Repo)}}
</body>
</html>`))

var docTmpl = template.Must(template.New("doc").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="en">
<head>
{{template "head" "../"}}
<title>{{.Page.Title}} · tla-go</title>
<link rel="alternate" type="text/markdown" href="{{.Page.Slug}}.md">
</head>
<body class="doc">
{{template "header" (dict "Base" "../" "Repo" .Repo)}}
<div class="doc-layout">
  <nav class="sidebar" aria-label="Documentation">
    <details open>
      <summary>Documentation</summary>
      {{range .Nav}}<h2>{{.Name}}</h2>
      <ul>{{range .Pages}}<li><a href="{{.Slug}}.html"{{if eq .Slug $.Page.Slug}} aria-current="page"{{end}}>{{.Title}}</a></li>{{end}}</ul>
      {{end}}
    </details>
  </nav>
  <main class="article">
    <h1>{{.Page.Title}}</h1>
    {{.Page.Body}}
    <nav class="pager" aria-label="Pages">
      {{with .Prev}}<a class="prev" href="{{.Slug}}.html"><span>Previous</span>{{.Title}}</a>{{end}}
      {{with .Next}}<a class="next" href="{{.Slug}}.html"><span>Next</span>{{.Title}}</a>{{end}}
    </nav>
    <p class="source-links"><a href="{{.Page.Slug}}.md">This page as Markdown</a> <a href="{{.Repo}}/edit/main/docs/{{.Page.Slug}}.md">Edit it on GitHub</a></p>
  </main>
  {{if .Page.TOC}}<aside class="toc" aria-label="On this page">
    <h2>On this page</h2>
    <ul>{{range .Page.TOC}}<li><a href="#{{.ID}}">{{.Text}}</a></li>{{end}}</ul>
  </aside>{{end}}
</div>
{{template "footer" (dict "Base" "../" "Repo" .Repo)}}
</body>
</html>`))

var playTmpl = template.Must(template.New("playground").Funcs(funcs).Parse(headHTML + headerHTML + `<!doctype html>
<html lang="en">
<head>
{{template "head" ""}}
<title>Playground · tla-go</title>
<meta name="description" content="Write a Go model and check it in the browser: the shortest trace to a bug, the state graph and the TLA+ translation.">
<link rel="stylesheet" href="playground.css">
</head>
<body class="play">
{{template "header" (dict "Base" "" "Repo" .Repo)}}
<main>
  <h1 class="sr">Playground</h1>
  <div class="bar">
    <label>Example <select id="example">{{range .Examples}}<option value="{{.File}}">{{.Title}}</option>{{end}}</select></label>
    <details class="options">
      <summary>Options</summary>
      <div>
        <label>Calls in flight <input id="max-tasks" type="number" min="1" max="6" value="2"></label>
        <label>Most states <input id="max-states" type="number" min="1" max="1000000" value="50000"></label>
        <label><input id="deadlock" type="checkbox"> Report deadlocks</label>
        <label><input id="crashes" type="checkbox"> Report every panic</label>
      </div>
    </details>
    <span class="grow"></span>
    <button id="share" type="button">Copy link</button>
    <button id="run" type="button" class="primary">Check <kbd>Ctrl Enter</kbd></button>
  </div>
  <div class="work">
    <section class="editor" aria-label="Model">
      <div class="lines">
        <pre id="gutter" aria-hidden="true"></pre>
        <div class="layers">
          <pre id="paint" aria-hidden="true"></pre>
          <textarea id="source" aria-label="Go source of the model" spellcheck="false" autocapitalize="off" autocomplete="off" autocorrect="off" wrap="off" aria-describedby="keys"></textarea>
        </div>
      </div>
      <p id="keys" class="sr">Tab indents. Press Escape, then Tab, to leave the editor.</p>
    </section>
    <section class="result" aria-label="Result">
      <div class="tabs" role="tablist" aria-label="Result">
        <button role="tab" id="tab-trace" aria-controls="trace" aria-selected="true">Trace</button>
        <button role="tab" id="tab-graph" aria-controls="graph" aria-selected="false" tabindex="-1">States</button>
        <button role="tab" id="tab-tla" aria-controls="tla" aria-selected="false" tabindex="-1">TLA+</button>
        <button role="tab" id="tab-output" aria-controls="output" aria-selected="false" tabindex="-1">Output</button>
      </div>
      <p id="status" role="status">Loading the checker…</p>
      <div role="tabpanel" id="trace" aria-labelledby="tab-trace" tabindex="0"></div>
      <div role="tabpanel" id="graph" aria-labelledby="tab-graph" tabindex="0" hidden></div>
      <div role="tabpanel" id="tla" aria-labelledby="tab-tla" tabindex="0" hidden></div>
      <div role="tabpanel" id="output" aria-labelledby="tab-output" tabindex="0" hidden></div>
    </section>
  </div>
</main>
<script type="application/json" id="examples">{{.ExamplesJSON}}</script>
<script src="playground.js" defer></script>
</body>
</html>`))

var notFoundTmpl = template.Must(template.New("404").Funcs(funcs).Parse(headHTML + headerHTML + footerHTML + `<!doctype html>
<html lang="en">
<head>
{{template "head" "/tla-go/"}}
<title>Page not found · tla-go</title>
</head>
<body class="home">
{{template "header" (dict "Base" "/tla-go/" "Repo" .Repo)}}
<main class="missing">
  <h1>No state matches this address.</h1>
  <p>The page may have moved. Start from the <a href="/tla-go/docs/quickstart.html">quickstart</a> or the <a href="/tla-go/">home page</a>.</p>
</main>
{{template "footer" (dict "Base" "/tla-go/" "Repo" .Repo)}}
</body>
</html>`))

const siteJS = `var nav = document.querySelector(".sidebar details");
if (nav && window.matchMedia("(max-width: 48rem)").matches) nav.open = false;
document.querySelectorAll(".code .copy").forEach(function (button) {
  button.addEventListener("click", function () {
    var code = button.parentElement.querySelector("code").innerText.trim();
    navigator.clipboard.writeText(code).then(function () {
      button.textContent = "Copied";
      setTimeout(function () { button.textContent = "Copy"; }, 1600);
    });
  });
});
`
