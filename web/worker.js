// A new worker per comparison makes cancelling independent of the Go scheduler.
self.onmessage = async ({ data: { before, after, budget } }) => {
  try {
    importScripts("./wasm_exec.js");
    const go = new Go();
    const response = await fetch("./analyzer.wasm");
    if (!response.ok) throw new Error("Cannot load the analysis engine. Check the connection and retry.");
    const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    go.run(instance).catch(error => postMessage({ error: error.message }));
    const bytes = await Promise.all([before, after].map(async file => new Uint8Array(await file.arrayBuffer())));
    postMessage(self.compareCaptures(...bytes, budget, before.name, after.name));
  } catch (error) {
    postMessage({ error: error.message });
  }
};
