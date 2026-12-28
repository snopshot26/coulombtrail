// A new worker per comparison makes cancelling independent of the Go scheduler.
self.onmessage = async ({ data: { before, after, budget, marker, budgetUC, amplitude, checks, keysight } }) => {
  try {
    importScripts("./wasm_exec.js");
    const go = new Go();
    const response = await fetch("./analyzer.wasm");
    if (!response.ok) throw new Error("Cannot load the analysis engine. Check the connection and retry.");
    const { instance } = await WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
    go.run(instance).catch(error => postMessage({ error: error.message }));
    const reader = new FileReaderSync();
    // syscall/js may hold each returned view until the synchronous Go
    // invocation ends. Expose one fixed buffer across every full chunk.
    const scratch = new Uint8Array(512 * 1024);
    const total = 2 * (before.size + after.size);
    let processed = 0, lastPercent = -1, readError;
    function source(file) {
      return {
        name: file.name,
        size: file.size,
        read(offset, count) {
          try {
            const bytes = new Uint8Array(reader.readAsArrayBuffer(file.slice(offset, offset + count)));
            if (bytes.length !== count) throw new Error("Short read. Select the recording again.");
            scratch.set(bytes);
            const progress = Math.floor(100 * processed / total);
            if (progress !== lastPercent) postMessage({progress});
            lastPercent = progress;
            processed += bytes.length;
            return count === scratch.length ? scratch : scratch.subarray(0, count);
          } catch (error) {
            readError = error.message || "Unable to read the recording. Select it again.";
            return null;
          }
        }
      };
    }
    const result = self.compareCaptures(source(before), source(after), budget, marker, budgetUC, amplitude, checks, keysight);
    postMessage(readError ? {error: readError} : result);
  } catch (error) {
    postMessage({ error: error.message });
  }
};
