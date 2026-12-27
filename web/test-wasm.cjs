// Verify that browser inputs produce the same event groups and verdict as the native binary.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {execFileSync} = require('node:child_process');
globalThis.crypto ??= require('node:crypto').webcrypto;
require('../docs/wasm_exec.js');
async function check() {
  const go = new Go();
  const {instance} = await WebAssembly.instantiate(fs.readFileSync('docs/analyzer.wasm'), go.importObject);
  go.run(instance);
  const samples = ['before.csv', 'after.csv'].map(name =>
    new Uint8Array(execFileSync('unzip', ['-p', 'docs/sample.zip', name], {maxBuffer: 4000000})));
  const reads = [];
  function source(data, name) {
    return {size: data.length, name, read(offset, count) {
      assert.ok(count > 0 && count <= 512 * 1024);
      reads.push([name, offset]);
      return data.subarray(offset, offset + count);
    }};
  }
  const sources = names => samples.map((data,i) => source(data, names[i]));
  const analyze = (limit, names) => JSON.parse(globalThis.compareCaptures(...sources(names), limit).report);
  assert.deepEqual(analyze(null, ['before.csv','after.csv']), require('../docs/example.json'));
  assert.equal(reads.filter(([,offset]) => offset === 0).length, 4);
  assert.ok(reads.some(([,offset]) => offset > 0));
  const gated = analyze(1, ['old.csv','new.csv']);
  assert.equal(gated.status, 'fail');
  assert.equal(gated.before.name, 'old.csv');
  assert.equal(gated.after.name, 'new.csv');
  assert.ok(globalThis.compareCaptures(source(samples[0],"a"), source(new Uint8Array(),"b"), null).error);
  const broken = {name: 'broken', size: 42, read() { return null; }};
  assert.ok(globalThis.compareCaptures(broken, broken, null).error);
  console.log('WebAssembly matches native output. File labels, gating and invalid input passed.');
}
check().catch(e => { console.error(e); process.exitCode = 1; });
