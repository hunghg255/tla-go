const $ = (id) => document.getElementById(id);
const source = $("source"), paint = $("paint"), gutter = $("gutter"), statusLine = $("status"), runButton = $("run");
const examples = JSON.parse($("examples").textContent), words = JSON.parse($("words").textContent);
const home = document.currentScript.src; // the site's files are next to this one, the page may be in vi/
// T is the page's text in its language, with {0}, {1} filled in.
const T = (text, ...args) => (words[text] || text).replace(/\{(\d)\}/g, (_, i) => args[i]);
const number = (n) => n.toLocaleString(document.documentElement.lang);
const states = (n) => n === 1 ? T("1 state") : T("{0} states", number(n));
let fileName = "model.go";

function el(tag, attrs, ...children) {
  const e = document.createElement(tag);
  for (const k in attrs) e.setAttribute(k, attrs[k]);
  e.append(...children);
  return e;
}

// ---- the editor: a textarea over the same text, colored ----

const token = /(\/\/tla:[^\n]*)|(\/\/[^\n]*|\/\*[\s\S]*?(?:\*\/|$))|("(?:\\.|[^"\\\n])*"?|`[^`]*`?|'(?:\\.|[^'\\\n])*'?)|\b(break|case|chan|const|continue|default|defer|else|fallthrough|for|func|go|goto|if|import|interface|map|package|range|return|select|struct|switch|type|var)\b|\b(\d[\w.]*)\b/g;
const classes = ["dir", "com", "str", "kw", "num"];
const escapeHTML = (s) => s.replace(/&/g, "&amp;").replace(/</g, "&lt;");

function colors(code) {
  let out = "", last = 0;
  for (const m of code.matchAll(token)) {
    const kind = classes[m.slice(1).findIndex((g) => g !== undefined)];
    out += escapeHTML(code.slice(last, m.index)) + `<span class="${kind}">${escapeHTML(m[0])}</span>`;
    last = m.index + m[0].length;
  }
  return out + escapeHTML(code.slice(last));
}

let marked = new Set();

function draw() {
  paint.innerHTML = colors(source.value) + "\n";
  gutter.replaceChildren(...source.value.split("\n").map((_, i) =>
    el("span", marked.has(i + 1) ? { class: "here" } : {}, String(i + 1) + "\n")));
}

function mark(lines, scroll) {
  marked = new Set(lines);
  draw();
  if (scroll && lines.length) gutter.children[lines[0] - 1]?.scrollIntoView({ block: "nearest" });
}

let leaving = false; // Escape, then Tab, leaves the editor
source.addEventListener("keydown", (e) => {
  if (e.key === "Escape") { leaving = true; return; }
  if (e.key === "Tab" && !e.shiftKey && !leaving) {
    e.preventDefault();
    insert("\t");
  } else if (e.key === "Enter" && !e.ctrlKey && !e.metaKey && !e.isComposing) {
    e.preventDefault();
    const line = source.value.slice(0, source.selectionStart).split("\n").pop();
    insert("\n" + line.match(/^\t*/)[0] + (/[{(]\s*$/.test(line) ? "\t" : ""));
  }
  if (e.key !== "Shift") leaving = false;
});

function insert(text) {
  // execCommand keeps the browser's undo history
  if (!document.execCommand("insertText", false, text)) {
    source.setRangeText(text, source.selectionStart, source.selectionEnd, "end");
    source.dispatchEvent(new Event("input"));
  }
}

source.addEventListener("input", () => {
  marked = new Set();
  if (location.hash) history.replaceState(null, "", location.pathname);
  draw();
});

function load(code, name) {
  source.value = code;
  fileName = name;
  mark([]);
  clear();
}

// ---- the checker ----

let worker, ready = false, running = 0, count = 0, timer = 0, wanted = false;

function boot() {
  ready = false;
  worker = new Worker(new URL("worker.js", home));
  worker.onmessage = (e) => {
    if (e.data.failed) {
      say(T("The checker did not load: {0}", e.data.failed), "bad");
      runButton.disabled = true;
    } else if (e.data.ready) {
      ready = true;
      if (wanted) { wanted = false; check(); } else if (!running) say(T("Ready. Check the model with Ctrl Enter."));
    } else if (e.data.id === running) {
      finish();
      show(e.data.result);
    }
  };
  worker.onerror = (e) => { finish(); say(T("The checker stopped: {0}.", e.message || T("it could not be loaded")), "bad"); };
}

function say(text, kind) {
  statusLine.textContent = text;
  statusLine.className = kind || "";
}

function finish() {
  running = 0;
  clearInterval(timer);
  runButton.replaceChildren(T("Check") + " ", el("kbd", {}, "Ctrl Enter"));
  runButton.classList.add("primary");
}

function check() {
  if (!ready) { wanted = true; say(T("Loading the checker…")); return; }
  if (running) return;
  running = ++count;
  clear();
  const began = Date.now();
  say(T("Checking…"));
  timer = setInterval(() => say(T("Checking… {0} s", Math.round((Date.now() - began) / 1000))), 1000);
  runButton.textContent = T("Stop");
  runButton.classList.remove("primary");
  worker.postMessage({ id: running, request: {
    Name: fileName, Source: source.value,
    MaxStates: Math.max(1, +$("max-states").value || 50000), MaxTasks: Math.max(1, +$("max-tasks").value || 2),
    CheckDeadlock: $("deadlock").checked, Crashes: $("crashes").checked,
  } });
}

function stop() {
  worker.terminate();
  finish();
  say(T("Stopped."));
  boot();
}

runButton.addEventListener("click", () => running ? stop() : check());
document.addEventListener("keydown", (e) => {
  if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); check(); }
});

// ---- the result ----

const panels = ["trace", "graph", "tla", "output"];

function clear() { view = null; for (const p of panels) $(p).replaceChildren(); }

function hint(text) { return el("p", { class: "hint" }, text); }

function show(r) {
  if (r.error) {
    say(T("The model does not load."), "bad");
    $("trace").append(el("pre", {}, r.error));
    const line = r.error.match(/\.go:(\d+)/);
    if (line) mark([+line[1]], true);
    for (const p of panels.slice(1)) $(p).append(hint(T("Fix the model first.")));
    return;
  }
  if (r.status === "passed") say(T("No error in {0}.", states(r.distinct)), "ok");
  else if (r.status === "failed") say(r.title, "bad");
  else if (r.status === "unsupported") say(T("tla-go can't run this model: {0}", r.title), "warn");
  else say(r.title, "warn");
  if (r.status === "unsupported") {
    const line = r.title.match(/\.go:(\d+)/);
    if (line) mark([+line[1]], true);
  }
  trace(r);
  graph(r);
  if (r.tla) $("tla").append(el("pre", {}, r.tla));
  else $("tla").append(hint(T("This model has no TLA+ translation: {0}. The check above does not need one.", r.tlaError || T("unknown"))));
  $("output").append(el("pre", {}, r.output));
}

let steps = [];

function select(i, r) {
  steps.forEach((b, k) => b.setAttribute("aria-pressed", String(k === i)));
  const s = r.steps[i];
  mark([...new Set([...(s.lines || []), ...(s.line ? [s.line] : [])])], true);
  document.querySelectorAll("#graph .node").forEach((n) => n.classList.toggle("on", +n.dataset.i === s.node && s.node >= 0));
}

function trace(r) {
  const box = $("trace");
  steps = [];
  if (!r.steps?.length) {
    if (r.status === "passed") box.append(hint(T("Every rule holds in all {0}, at most {1} steps from the start.", states(r.distinct), r.depth - 1)));
    for (const n of r.notes || []) box.append(hint(n));
    return;
  }
  const list = el("ol", { class: "states" });
  r.steps.forEach((s, i) => {
    const vars = el("dl", {}, ...(s.vars || []).map((v) =>
      el("div", v.changed ? { class: "changed" } : {}, el("dt", {}, v.name), el("dd", {}, v.value))));
    const button = el("button", { type: "button", "aria-pressed": "false" },
      el("span", { class: "n" }, T("State {0}", i + 1)), " ", i ? s.label : T("The start"));
    button.addEventListener("click", () => select(i, r));
    steps.push(button);
    const last = i === r.steps.length - 1 && !r.end;
    list.append(el("li", { class: last ? "state broken" : "state" }, button, vars,
      ...(s.calls || []).map((c) => el("p", { class: "task" }, c))));
  });
  box.append(list);
  if (r.end) box.append(el("p", { class: "end" }, T(r.end, ...(r.endArgs || []))));
  if (r.schedule) {
    const command = `tla-go ${fileName} --replay '${r.schedule.replace(/'/g, `'\\''`)}'`;
    const copy = el("button", { type: "button" }, T("Copy"));
    copy.addEventListener("click", () => navigator.clipboard.writeText(command).then(() => {
      copy.textContent = T("Copied");
      setTimeout(() => { copy.textContent = T("Copy"); }, 1600);
    }));
    box.append(el("div", { class: "replay" }, el("p", {}, T("The browser has no Go compiler. To run this trace on the compiled code:")),
      el("div", { class: "command" }, el("code", {}, command), copy)));
  }
  for (const n of r.notes || []) box.append(hint(n));
}

// ---- the state graph: one row for each distance from the start ----

const NS = "http://www.w3.org/2000/svg";
function svg(tag, attrs, ...children) {
  const e = document.createElementNS(NS, tag);
  for (const k in attrs) e.setAttribute(k, attrs[k]);
  e.append(...children);
  return e;
}

function graph(r) {
  const box = $("graph");
  if (!r.nodes) {
    box.append(hint(r.distinct ? T("{0} are too many to draw; the limit is 80.", states(r.distinct)) : T("There is no state to draw.")));
    return;
  }
  const W = 210, LINE = 16, GAP_X = 34, GAP_Y = 64, cut = (s, n) => s.length > n ? s.slice(0, n - 1) + "…" : s;
  const nodes = r.nodes.map((n) => {
    const all = n.text.trimEnd().split("\n").map((l) => l.trim());
    const lines = all.slice(0, 7).map((l) => cut(l, 27));
    if (all.length > 7) lines[6] = T("and {0} more", all.length - 6);
    return { ...n, lines, h: lines.length * LINE + 14, from: [] };
  });
  const edges = (r.edges || []).filter((e) => e.from !== e.to);
  for (const e of edges) if (nodes[e.from].depth < nodes[e.to].depth) nodes[e.to].from.push(nodes[e.from]);
  const rows = [];
  for (const n of nodes) (rows[n.depth - 1] ||= []).push(n);
  const wide = Math.max(...rows.map((row) => row.length)) * (W + GAP_X) - GAP_X;
  let y = 16;
  for (const row of rows) {
    const middle = (n) => n.from.length ? n.from.reduce((a, p) => a + p.x, 0) / n.from.length : 0;
    row.sort((a, b) => middle(a) - middle(b));
    let x = 16 + (wide - row.length * (W + GAP_X) + GAP_X) / 2;
    for (const n of row) { n.x = x; n.y = y; x += W + GAP_X; }
    y += Math.max(...row.map((n) => n.h)) + GAP_Y;
  }
  const width = wide + 130, height = y - GAP_Y + 34; // room for the lines that go back, on the right
  const picture = svg("svg", { width, height, viewBox: `0 0 ${width} ${height}`, role: "img",
    "aria-label": T("{0} states and {1} steps between them", nodes.length, edges.length) });
  picture.append(svg("defs", {}, ...["", "-bad"].map((k) =>
    svg("marker", { id: "tip" + k, viewBox: "0 0 8 8", refX: 7, refY: 4, markerWidth: 7, markerHeight: 7, orient: "auto" },
      svg("path", { d: "M0 0 8 4 0 8z", class: "tip" + k })))));
  const path = (r.steps || []).map((s) => s.node);
  const onPath = new Set(path.slice(1).map((n, i) => path[i] + ">" + n));
  if (r.loop) onPath.add(path.at(-1) + ">" + path[r.loop - 1]);
  const drawn = new Map(); // several calls between the same two states share a line
  for (const e of edges) {
    const key = e.from + ">" + e.to;
    if (!drawn.has(key)) drawn.set(key, { ...e, labels: [] });
    drawn.get(key).labels.push(e.label);
  }
  for (const [key, e] of drawn) {
    const a = nodes[e.from], b = nodes[e.to];
    let d, lx, ly, anchor = "middle";
    if (b.depth > a.depth) {
      const x1 = a.x + W / 2, x2 = b.x + W / 2, y1 = a.y + a.h, y2 = b.y, m = (y2 - y1) / 2;
      d = `M${x1} ${y1}C${x1} ${y1 + m} ${x2} ${y2 - m} ${x2} ${y2}`;
      lx = (x1 + 3 * x2) / 4; ly = y2 - m / 2 + 6;
    } else if (b.depth === a.depth) {
      const right = b.x > a.x, x1 = a.x + W / 2, x2 = b.x + W / 2 + (right ? -8 : 8), low = Math.max(a.y + a.h, b.y + b.h) + 34;
      d = `M${x1} ${a.y + a.h}C${x1} ${low} ${x2} ${low} ${x2} ${b.y + b.h}`;
      lx = (x1 + x2) / 2; ly = low;
    } else { // back towards the start, on the right
      const x1 = a.x + W, x2 = b.x + W, y1 = a.y + a.h / 2, y2 = b.y + b.h / 2, x = Math.max(x1, x2) + 48;
      d = `M${x1} ${y1}C${x} ${y1} ${x} ${y2} ${x2} ${y2}`;
      lx = x - 8; ly = (y1 + y2) / 2 + 9; anchor = "start";
    }
    const bad = onPath.has(key), what = e.labels.length > 1 ? T("{0} and {1} more", e.labels[0], e.labels.length - 1) : e.labels[0];
    const g = svg("g", { class: bad ? "edge bad" : "edge" }, svg("path", { d, "marker-end": `url(#tip${bad ? "-bad" : ""})` }),
      svg("title", {}, e.labels.join("\n")));
    if (drawn.size <= 24 || bad) g.append(svg("text", { x: lx, y: ly - 5, "text-anchor": anchor }, cut(what.replace(/ \[task (\d+)\]/, " #$1"), anchor === "start" ? 13 : 30)));
    bad ? picture.append(g) : picture.insertBefore(g, picture.querySelector(".edge.bad"));
  }
  nodes.forEach((n, i) => {
    const broken = r.status === "failed" && !r.end && path.at(-1) === i;
    const g = svg("g", { class: "node" + (path.includes(i) ? " path" : "") + (broken ? " broken" : ""), "data-i": i, transform: `translate(${n.x} ${n.y})` },
      svg("title", {}, n.text), svg("rect", { width: W, height: n.h, rx: 6 }));
    n.lines.forEach((l, k) => g.append(svg("text", { x: 10, y: 19 + k * LINE, class: l.startsWith("(") ? "call" : "" }, l)));
    picture.append(g);
  });
  const step = (by) => () => zoom(view.scale * by, box.clientWidth / 2, box.clientHeight / 2);
  const button = (label, text, act) => {
    const b = el("button", { type: "button", "aria-label": label, title: label }, text);
    b.addEventListener("click", act);
    return b;
  };
  view = { picture, width, height, scale: 1, start: nodes[0] };
  box.append(el("div", { class: "zoom" }, button(T("Zoom out"), "−", step(1 / 1.3)), button(T("Zoom in"), "+", step(1.3)),
    button(T("Fit"), T("Fit"), () => zoom(box.clientWidth / width, 0, 0))), picture);
  center();
}

// ---- zooming the graph: two fingers, a trackpad's pinch, or the buttons ----

let view = null;

// zoom scales the graph and keeps what is at (x, y) of the panel there.
function zoom(scale, x, y) {
  const box = $("graph"), old = view.scale;
  view.scale = Math.min(3, Math.max(0.15, scale));
  const bar = box.querySelector(".zoom").offsetHeight; // above the graph, and not scaled
  const by = view.scale / old, left = (box.scrollLeft + x) * by - x, top = (box.scrollTop + y - bar) * by + bar - y;
  view.picture.setAttribute("width", view.width * view.scale);
  view.picture.setAttribute("height", view.height * view.scale);
  box.scrollTo(left, top);
}

// center shows the first state; the panel has no size until its tab is open.
function center() {
  const box = $("graph");
  if (!view?.start || !box.clientWidth) return;
  box.scrollTo((view.start.x + 105) * view.scale - box.clientWidth / 2, 0);
  view.start = null;
}

let pinch = null;

function fingers(e) {
  const [a, b] = e.touches, r = $("graph").getBoundingClientRect();
  return { apart: Math.hypot(a.clientX - b.clientX, a.clientY - b.clientY),
    x: (a.clientX + b.clientX) / 2 - r.left, y: (a.clientY + b.clientY) / 2 - r.top };
}

$("graph").addEventListener("touchstart", (e) => {
  pinch = view && e.touches.length === 2 ? { ...fingers(e), scale: view.scale } : null;
  if (pinch) e.preventDefault(); // or the browser zooms the page
}, { passive: false });
$("graph").addEventListener("touchmove", (e) => {
  if (!pinch || e.touches.length !== 2) return;
  e.preventDefault();
  const now = fingers(e), box = $("graph");
  box.scrollLeft += pinch.x - now.x; // the graph follows the fingers
  box.scrollTop += pinch.y - now.y;
  zoom(pinch.scale * now.apart / pinch.apart, now.x, now.y);
  pinch.x = now.x;
  pinch.y = now.y;
}, { passive: false });
for (const end of ["touchend", "touchcancel"]) $("graph").addEventListener(end, () => { pinch = null; });
$("graph").addEventListener("wheel", (e) => {
  if (!view || !e.ctrlKey) return; // browsers send a trackpad's pinch as ctrl and wheel
  e.preventDefault();
  const r = $("graph").getBoundingClientRect();
  zoom(view.scale * Math.exp(-e.deltaY / 200), e.clientX - r.left, e.clientY - r.top);
}, { passive: false });

// ---- tabs, examples and links ----

const tabs = [...document.querySelectorAll('[role="tab"]')];
function open(tab) {
  for (const t of tabs) {
    const on = t === tab;
    t.setAttribute("aria-selected", String(on));
    t.tabIndex = on ? 0 : -1;
    $(t.getAttribute("aria-controls")).hidden = !on;
  }
  center();
}
tabs.forEach((t, i) => {
  t.addEventListener("click", () => open(t));
  t.addEventListener("keydown", (e) => {
    const step = { ArrowRight: 1, ArrowLeft: -1 }[e.key];
    if (!step) return;
    const next = tabs[(i + step + tabs.length) % tabs.length];
    open(next);
    next.focus();
  });
});

async function through(stream, data) {
  return new Uint8Array(await new Response(new Blob([data]).stream().pipeThrough(stream)).arrayBuffer());
}

async function shared(text) {
  const raw = Uint8Array.from(atob(text.replace(/-/g, "+").replace(/_/g, "/")), (c) => c.charCodeAt(0));
  return new TextDecoder().decode(await through(new DecompressionStream("deflate-raw"), raw));
}

// address is the part of a link that carries the model.
async function address() {
  const example = examples.find((x) => x.source === source.value);
  if (example) return "#example=" + example.file;
  const data = await through(new CompressionStream("deflate-raw"), new TextEncoder().encode(source.value));
  let text = "";
  for (const b of data) text += String.fromCharCode(b);
  return "#code=" + btoa(text).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
}

// The other language opens with the same model.
document.querySelector(".language").addEventListener("click", async (e) => {
  if (e.ctrlKey || e.metaKey || e.shiftKey) return;
  e.preventDefault();
  const page = e.currentTarget.href;
  location.href = page + await address();
});

$("share").addEventListener("click", async () => {
  history.replaceState(null, "", await address());
  try {
    await navigator.clipboard.writeText(location.href);
    $("share").textContent = T("Link copied");
  } catch {
    $("share").textContent = T("Link in the address bar");
  }
  setTimeout(() => { $("share").textContent = T("Copy link"); }, 1800);
});

function pick(file) {
  const e = examples.find((x) => x.file === file) || examples[0];
  $("example").value = e.file;
  load(e.source, e.file);
}

$("example").addEventListener("change", (e) => {
  if (running) stop();
  pick(e.target.value);
  history.replaceState(null, "", "#example=" + e.target.value);
  check();
});

async function fromAddress() {
  const hash = new URLSearchParams(location.hash.slice(1));
  if (hash.has("code")) {
    try {
      load(await shared(hash.get("code")), "model.go");
      $("example").selectedIndex = -1;
      return;
    } catch {
      pick();
      say(T("The link's model could not be read; this is an example."), "warn");
      return;
    }
  }
  pick(hash.get("example"));
}

addEventListener("hashchange", () => { if (running) stop(); fromAddress().then(check); });
fromAddress().then(check);
boot();
