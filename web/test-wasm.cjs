// Verify that browser inputs produce the same event groups and verdict as the native binary.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {execFileSync} = require('node:child_process');
globalThis.crypto ??= require('node:crypto').webcrypto;
require('../docs/wasm_exec.js');
// Exercise the generated picker and worker scripts together. Only the browser
// file, network and UI primitives are stubbed. The worker starts the real Go runtime.
async function checkPicker(samples) {
  const files = samples.map((bytes, i) => ({
    name: i ? 'after.csv' : 'before.csv', size: bytes.length,
    slice: (start, end) => bytes.slice(start, end)
  }));
  const form = {
    querySelector: () => ({}),
    elements: {before:{files:[files[0]]}, after:{files:[files[1]]}, budget:{value:''}, marker:{value:' D0 '}}
  };
  const dialog = {addEventListener(){}, close(){}};
  const document = {getElementById: id => ({'ct-form':form, 'ct-dialog':dialog})[id] || {}};
  let job, result;
  class Worker {
    terminate() {}
    postMessage(data) {
      const script = fs.readFileSync('docs/worker.js', 'utf8');
      const fetch = async () => ({ok:true, arrayBuffer:async () => fs.readFileSync('docs/analyzer.wasm')});
      class FileReaderSync { readAsArrayBuffer(chunk) { return chunk.buffer; } }
      const start = new Function('self','importScripts','fetch','FileReaderSync','postMessage',script);
      start(globalThis, () => {}, fetch, FileReaderSync, reply => this.onmessage({data:reply}));
      job = globalThis.onmessage({data});
    }
  }
  const picker = fs.readFileSync('docs/index.html','utf8').split('<script>')[1].split('</script>')[0];
  const start = new Function('document','window','Worker',picker);
  start(document, {loadComparison(report){result = report;}}, Worker);
  form.onsubmit({preventDefault(){}});
  await job;
  assert.deepEqual(result, require('../docs/example.json'));
}

async function check() {
  const samples = ['before.csv', 'after.csv'].map(name =>
    new Uint8Array(execFileSync('unzip', ['-p', 'docs/sample.zip', name], {maxBuffer: 4000000})));
  await checkPicker(samples);
  const reads = [];
  function source(data, name) {
    return {size: data.length, name, read(offset, count) {
      assert.ok(count > 0 && count <= 512 * 1024);
      reads.push([name, offset]);
      return data.subarray(offset, offset + count);
    }};
  }
  const sources = names => samples.map((data,i) => source(data, names[i]));
  const analyze = (limit, names, marker) => JSON.parse(globalThis.compareCaptures(...sources(names), limit, marker).report);
  assert.deepEqual(analyze(null, ['before.csv','after.csv'], 'D0'), require('../docs/example.json'));
  assert.equal(reads.filter(([,offset]) => offset === 0).length, 4);
  assert.ok(reads.some(([,offset]) => offset > 0));
  const gated = analyze(1, ['old.csv','new.csv']);
  assert.equal(gated.status, 'fail');
  assert.ok(!('marker' in gated));
  assert.match(globalThis.compareCaptures(...sources(['a','b']),null,'D8').error, /missing marker/);
  const invalid = Buffer.from('Time(s),Current(uA),D0\n0,1,0\n1,1,2\n');
  assert.match(globalThis.compareCaptures(source(invalid,'a'),source(invalid,'b'),null,'D0').error,/line 3.*expected 0 or 1/);
  assert.equal(gated.before.name, 'old.csv');
  assert.equal(gated.after.name, 'new.csv');
  assert.ok(globalThis.compareCaptures(source(samples[0],"a"), source(new Uint8Array(),"b"), null).error);
  const broken = {name: 'broken', size: 42, read() { return null; }};
  assert.ok(globalThis.compareCaptures(broken, broken, null).error);
  console.log('File picker, worker and WebAssembly match native output. File labels, gating and invalid input passed.');
}
check().catch(e => { console.error(e); process.exitCode = 1; });
