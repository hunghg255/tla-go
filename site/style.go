package main

const styleCSS = `:root {
  --paper: #f4f7f9;
  --surface: #ffffff;
  --ink: #15232d;
  --muted: #4d5f6b;
  --rule: #d3dde4;
  --state: #0a6a93;
  --state-soft: #e2f0f6;
  --bad: #b8322a;
  --bad-soft: #fbeceb;
  --ok: #2d7a4e;
  --code-bg: #eaf0f4;
  --sans: "IBM Plex Sans", system-ui, sans-serif;
  --mono: "IBM Plex Mono", ui-monospace, monospace;
  color-scheme: light dark;
}
@media (prefers-color-scheme: dark) {
  :root {
    --paper: #0f1a22;
    --surface: #15232d;
    --ink: #dce6ec;
    --muted: #9bb0bd;
    --rule: #2a3c48;
    --state: #5bc0e3;
    --state-soft: #173444;
    --bad: #f0857c;
    --bad-soft: #3a1f1f;
    --ok: #74c895;
    --code-bg: #192a35;
  }
}

* { box-sizing: border-box; }
html { -webkit-text-size-adjust: 100%; }
body {
  margin: 0;
  background: var(--paper);
  color: var(--ink);
  font: 400 1.0625rem/1.6 var(--sans);
}
a { color: var(--state); text-underline-offset: 0.18em; text-decoration-thickness: 1px; }
a:hover { text-decoration-thickness: 2px; }
:focus-visible { outline: 2px solid var(--state); outline-offset: 2px; border-radius: 2px; }
code, pre { font-family: var(--mono); font-size: 0.88em; tab-size: 4; }
:not(pre) > code { background: var(--code-bg); padding: 0.08em 0.32em; border-radius: 3px; white-space: nowrap; }

/* ---- header and footer ---- */
.top {
  display: flex; align-items: center; justify-content: space-between; gap: 1rem;
  padding: 1rem clamp(1rem, 4vw, 3rem);
  border-bottom: 1px solid var(--rule);
}
.mark { display: inline-flex; align-items: center; gap: 0.5rem; color: var(--ink); text-decoration: none; font-weight: 600; font-size: 1.15rem; letter-spacing: -0.01em; }
.mark-dot { width: 0.7rem; height: 0.7rem; border-radius: 50%; background: var(--state); box-shadow: 0.55rem 0.55rem 0 -0.12rem var(--bad); margin-right: 0.45rem; }
.top nav { display: flex; gap: 1.4rem; }
.top nav a { color: var(--ink); text-decoration: none; }
.top nav a:hover { color: var(--state); }
.foot { padding: 2.5rem clamp(1rem, 4vw, 3rem) 3rem; border-top: 1px solid var(--rule); color: var(--muted); font-size: 0.95rem; }
.foot p { max-width: 70ch; margin: 0 0 0.4rem; }

/* ---- landing ---- */
.home main > section { padding: clamp(2.5rem, 5vw, 4rem) clamp(1rem, 4vw, 3rem); max-width: 84rem; margin: 0 auto; }
.hero { display: grid; grid-template-columns: minmax(0, 0.85fr) minmax(0, 1.15fr); gap: clamp(2rem, 4vw, 4rem); align-items: start; }
.hero h1 { font-size: clamp(2.3rem, 4.6vw, 3.7rem); line-height: 1.06; letter-spacing: -0.025em; font-weight: 600; margin: 0.4rem 0 1.4rem; max-width: 14ch; }
.lede { font-size: 1.15rem; color: var(--muted); max-width: 58ch; margin: 0 0 1.8rem; }
.links { display: flex; flex-wrap: wrap; align-items: center; gap: 1.2rem; margin-top: 1.6rem; }
.button { display: inline-block; background: var(--state); color: var(--paper); padding: 0.6rem 1.05rem; border-radius: 6px; text-decoration: none; font-weight: 500; }
.button:hover { filter: brightness(1.08); }

.demo { margin: 0; display: grid; grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.1fr); border: 1px solid var(--rule); border-radius: 10px; background: var(--surface); overflow: hidden; }
.pane { min-width: 0; }
.pane + .pane { border-left: 1px solid var(--rule); }
.pane-title { font-family: var(--mono); font-size: 0.8rem; color: var(--muted); padding: 0.6rem 1rem; border-bottom: 1px solid var(--rule); }
.source pre { margin: 0; padding: 1rem; overflow-x: auto; font-size: 0.8rem; line-height: 1.55; }
.trace { padding-bottom: 1rem; font-family: var(--mono); font-size: 0.8rem; }

/* The trace is the one moving thing: its states arrive in order. */
.states { list-style: none; margin: 0; padding: 1rem 1rem 0 2.2rem; position: relative; }
.states::before { content: ""; position: absolute; left: 1.15rem; top: 1.6rem; bottom: 1rem; width: 2px; background: var(--rule); }
.state { position: relative; padding: 0 0 0.9rem; animation: arrive 0.45s ease-out both; animation-delay: var(--d); }
.state::before { content: ""; position: absolute; left: -1.38rem; top: 0.38rem; width: 0.62rem; height: 0.62rem; border-radius: 50%; background: var(--surface); border: 2px solid var(--state); }
.state.broken::before { background: var(--bad); border-color: var(--bad); }
.state-head .n { color: var(--state); font-weight: 500; }
.state.broken .state-head .n { color: var(--bad); }
.state-head .label { color: var(--ink); }
.state dl { display: flex; flex-wrap: wrap; gap: 0.15rem 1.1rem; margin: 0.25rem 0 0; }
.state dl div { display: flex; gap: 0.35rem; }
.state dt { color: var(--muted); }
.state dt::after { content: " ="; }
.state dd { margin: 0; }
.state .changed dd { color: var(--state); font-weight: 500; text-decoration: underline 2px; text-underline-offset: 0.25em; }
.state.broken .changed dd { color: var(--bad); }
.task { margin: 0.2rem 0 0; color: var(--muted); }
.verdict { margin: 0.3rem 1rem 0; padding: 0.55rem 0.75rem; border-radius: 6px; background: var(--bad-soft); color: var(--bad); font-weight: 500; animation: arrive 0.45s ease-out both; animation-delay: 2.4s; }
.replay { margin: 0.7rem 1rem 0; color: var(--muted); overflow-wrap: anywhere; animation: arrive 0.45s ease-out both; animation-delay: 2.7s; }
@keyframes arrive { from { opacity: 0; transform: translateY(0.35rem); } to { opacity: 1; transform: none; } }
@media (prefers-reduced-motion: reduce) {
  .state, .verdict, .replay { animation: none; }
}

.home h2 { font-size: clamp(1.6rem, 2.6vw, 2.1rem); letter-spacing: -0.015em; font-weight: 600; margin: 0 0 1.6rem; }
.steps ol { list-style: none; counter-reset: step; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 2.5rem; }
.steps li { counter-increment: step; border-top: 2px solid var(--ink); padding-top: 1rem; }
.steps li::before { content: counter(step); display: block; font-family: var(--mono); color: var(--state); font-size: 1.4rem; margin-bottom: 0.4rem; }
.steps h3 { font-size: 1.15rem; margin: 0 0 0.5rem; font-weight: 600; }
.steps p { margin: 0; color: var(--muted); max-width: 46ch; }

.facts { border-top: 1px solid var(--rule); }
.facts dl { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 1.8rem 3rem; margin: 0; }
.facts dt { font-weight: 600; margin-bottom: 0.25rem; }
.facts dd { margin: 0; color: var(--muted); max-width: 56ch; }
.aside { margin: 2.2rem 0 0; padding-left: 1rem; border-left: 3px solid var(--state); max-width: 70ch; }

.index { border-top: 1px solid var(--rule); }
.groups { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 2rem; }
.groups h3 { font-size: 1rem; color: var(--muted); font-weight: 500; margin: 0 0 0.6rem; }
.groups ul, .sidebar ul, .toc ul { list-style: none; margin: 0; padding: 0; }
.groups li { margin: 0.3rem 0; }
.missing { padding: 5rem clamp(1rem, 4vw, 3rem); max-width: 50rem; }

/* ---- documents ---- */
.doc-layout { display: grid; grid-template-columns: 15rem minmax(0, 1fr) 13rem; gap: clamp(1.5rem, 3vw, 3.5rem); max-width: 90rem; margin: 0 auto; padding: 0 clamp(1rem, 3vw, 2.5rem); }
.sidebar, .toc { position: sticky; top: 0; align-self: start; max-height: 100vh; overflow-y: auto; padding: 2rem 0; font-size: 0.95rem; }
.sidebar summary { display: none; }
.sidebar h2, .toc h2 { font-size: 0.9rem; font-weight: 500; color: var(--muted); margin: 1.4rem 0 0.4rem; }
.sidebar h2:first-of-type { margin-top: 0; }
.sidebar a { display: block; padding: 0.22rem 0.6rem; margin-left: -0.6rem; border-radius: 5px; color: var(--ink); text-decoration: none; }
.sidebar a:hover { background: var(--code-bg); }
.sidebar a[aria-current="page"] { background: var(--state-soft); color: var(--state); font-weight: 500; }
.toc a { display: block; padding: 0.18rem 0; color: var(--muted); text-decoration: none; }
.toc a:hover { color: var(--state); }

.article { padding: 2.5rem 0 3rem; min-width: 0; max-width: 46rem; }
.article h1 { font-size: clamp(2rem, 3.4vw, 2.6rem); line-height: 1.12; letter-spacing: -0.02em; font-weight: 600; margin: 0 0 1.2rem; }
.article h2 { font-size: 1.55rem; letter-spacing: -0.01em; font-weight: 600; margin: 2.6rem 0 0.8rem; padding-top: 0.4rem; scroll-margin-top: 1rem; }
.article h3 { font-size: 1.2rem; font-weight: 600; margin: 2rem 0 0.6rem; scroll-margin-top: 1rem; }
.article p, .article li { max-width: 70ch; }
.article li + li { margin-top: 0.3rem; }
.article table { border-collapse: collapse; width: 100%; margin: 1.4rem 0; font-size: 0.93rem; display: block; overflow-x: auto; }
.article th, .article td { text-align: left; vertical-align: top; padding: 0.5rem 0.8rem 0.5rem 0; border-bottom: 1px solid var(--rule); }
.article th { font-weight: 600; border-bottom: 2px solid var(--ink); }
.article blockquote { margin: 1.2rem 0; padding-left: 1rem; border-left: 3px solid var(--rule); color: var(--muted); }

.code { position: relative; margin: 1.2rem 0; }
.code pre { margin: 0; padding: 0.9rem 1.1rem; background: var(--code-bg); border-radius: 8px; overflow-x: auto; line-height: 1.55; font-size: 0.84rem; }
.lang-text pre { background: var(--surface); border: 1px solid var(--rule); }
.install pre { padding-right: 5rem; font-size: 0.9rem; }
.copy { position: absolute; top: 0.5rem; right: 0.5rem; font: 500 0.78rem var(--sans); color: var(--muted); background: var(--surface); border: 1px solid var(--rule); border-radius: 5px; padding: 0.25rem 0.6rem; cursor: pointer; }
a.copy { text-decoration: none; }
.lang-go:has(a.copy) pre { padding-top: 2.8rem; }
.copy:hover { color: var(--state); border-color: var(--state); }
.kw { color: var(--state); font-weight: 500; }
.str { color: var(--ok); }
.num { color: var(--bad); }
.com { color: var(--muted); font-style: italic; }
.dir { color: var(--state); font-style: italic; }
.bad { color: var(--bad); font-weight: 500; }
.st { color: var(--state); font-weight: 500; }
.ok { color: var(--ok); font-weight: 500; }
.cmd { color: var(--muted); }

.pager { display: grid; grid-template-columns: 1fr 1fr; gap: 1rem; margin-top: 3.5rem; }
.pager a { display: block; padding: 0.8rem 1rem; border: 1px solid var(--rule); border-radius: 8px; text-decoration: none; color: var(--ink); font-weight: 500; }
.pager a:hover { border-color: var(--state); }
.pager span { display: block; font-size: 0.82rem; color: var(--muted); font-weight: 400; }
.pager .next { grid-column: 2; text-align: right; }
.source-links { display: flex; gap: 1.4rem; margin-top: 1.6rem; font-size: 0.92rem; }

/* ---- small screens ---- */
@media (max-width: 72rem) {
  .doc-layout { grid-template-columns: 13.5rem minmax(0, 1fr); }
  .toc { display: none; }
}
@media (max-width: 64rem) {
  .hero, .demo { grid-template-columns: minmax(0, 1fr); }
  .pane + .pane { border-left: 0; border-top: 1px solid var(--rule); }
  .hero h1 { max-width: 18ch; }
}
@media (max-width: 48rem) {
  .doc-layout { grid-template-columns: minmax(0, 1fr); }
  .sidebar { position: static; max-height: none; padding: 1rem 0 0; }
  .sidebar summary { display: block; cursor: pointer; font-weight: 500; padding: 0.5rem 0; }
  .article { padding-top: 1.2rem; }
  .steps ol, .facts dl, .groups { grid-template-columns: minmax(0, 1fr); gap: 1.6rem; }
  .top nav { gap: 1rem; }
  .top nav a[href$="llms.txt"], .language span { display: none; }
  .language::after { content: attr(data-short); }
  .mark { white-space: nowrap; }
  .mark-dot { flex: none; }
}
`
