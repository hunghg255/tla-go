// The checker, off the page's own thread, so that the page stays alive and
// a long check can be stopped.
importScripts("wasm_exec.js");

async function bytes(name) {
  const res = await fetch(name);
  if (!res.ok) throw new Error(name + ": " + res.status);
  return new Uint8Array(await res.arrayBuffer());
}

async function start() {
  let [wasm, std] = await Promise.all([bytes("tla-go.wasm.gz"), bytes("std.zip")]);
  if (wasm[0] === 0x1f && wasm[1] === 0x8b) { // unless the server said it is gzip, and the browser opened it
    const open = new Blob([wasm]).stream().pipeThrough(new DecompressionStream("gzip"));
    wasm = new Uint8Array(await new Response(open).arrayBuffer());
  }
  const go = new Go();
  const { instance } = await WebAssembly.instantiate(wasm, go.importObject);
  go.run(instance);
  const err = tlaGoInit(std);
  if (err) throw new Error(err);
}

const ready = start();
ready.then(() => postMessage({ ready: true }), (err) => postMessage({ failed: String(err.message || err) }));

onmessage = async (e) => {
  await ready;
  postMessage({ id: e.data.id, result: JSON.parse(tlaGoCheck(JSON.stringify(e.data.request))) });
};
