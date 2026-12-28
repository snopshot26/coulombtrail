// Verify that browser inputs produce the same event groups and verdict as the native binary.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const {execFileSync,spawnSync} = require('node:child_process');
const os = require('node:os'), path = require('node:path');
globalThis.crypto ??= require('node:crypto').webcrypto;
require('../docs/wasm_exec.js');
const waveform = current => new TextEncoder().encode(
  '14585A Exported Waveform\r\nSampling Period:2.048E-05\r\nDate:Mon Jun 23 11:33:55 2025\r\n' +
  'Time,File1 Instrument A Channel 2 Current Avg\r\n' +
  `0,1E-6\r\n2.048E-05,${current}E-6\r\n4.096E-05,0\r\n`);
// Exercise the generated picker and worker scripts together. Only the browser
// file, network and UI primitives are stubbed. The worker starts the real Go runtime.
async function checkPicker(samples) {
  const files = samples.map((bytes, i) => ({
    name: i ? 'after.csv' : 'before.csv', size: bytes.length,
    slice: (start, end) => bytes.slice(start, end)
  }));
  const note = {};
  const form = {
    querySelector: selector => selector === 'output' ? note : {},
    elements: {keysight:{checked:false},markers:{},expected:{value:''},lower:{value:''},upper:{value:''},amplitude:{checked:false}, before:{files:[files[0]]}, after:{files:[files[1]]}, budget:{value:''}, budgetUC:{value:''}, marker:{value:' D0 '}}
  };
  const handlers = {}, cancel = {};
  const dialog = {addEventListener(key,fn){handlers[key]=fn}, close(){}};
  const document = {getElementById: id => ({'ct-form':form, 'ct-dialog':dialog, 'ct-stop':cancel})[id] || {}};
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
  form.elements.budgetUC = {value:'0',valueAsNumber:0};
  form.elements.budget = {value:'3',valueAsNumber:3};
  form.onsubmit({preventDefault(){}});
  await job;
  assert.equal(result.status,'fail');
  assert.equal(result.marker.budget_uc,0);
  assert.equal(result.budget_ua,3);
  // Older workers can report success without applying requested options.
  const valid = result;
  form.elements.amplitude.checked = true;
  form.onsubmit({preventDefault(){}});
  await job;
  assert.equal(result.group_by_amplitude,true);
  assert.ok(result.groups.some(g => g.after_amplitude_ua > 0));
  assert.deepEqual(result.marker,valid.marker);
  form.elements.amplitude.checked = false;
  const number = n => ({value:String(n),valueAsNumber:n});
  form.elements.expected = number(20);
  form.elements.lower = number(900);
  form.elements.upper = number(1100);
  form.onsubmit({preventDefault(){}});
  await job;
  assert.equal(result.status,'fail');
  assert.equal(result.marker.expect_operations,20);
  assert.equal(result.marker.min_operation_us,900);
  assert.equal(result.marker.max_operation_us,1100);
  form.elements.lower = number(1100);
  form.onsubmit({preventDefault(){}});
  await job;
  assert.equal(result.status,'review');
  assert.equal(result.marker.after.too_short_count,20);
  form.elements.upper = number(900);
  form.onsubmit({preventDefault(){}});
  assert.match(note.textContent,/durations/);
  const fields = form.elements;
  const confirmUnits = checked => {
    fields.keysight.checked = checked;
    form.oninput({target:fields.keysight});
    assert.equal(fields.markers.hidden, checked);
    assert.equal(fields.markers.disabled, checked);
  };
  for (const [side,current] of [['before',3],['after',5]]) {
    const bytes = waveform(current);
    fields[side].files = [{name:side+'.csv', size:bytes.length, slice:(a,b)=>bytes.slice(a,b)}];
    form.oninput({target:{type:'file'}});
  }
  confirmUnits(true);
  // Existing D0 options include invalid duration limits. None apply here.
  form.onsubmit({preventDefault(){}});
  await job;
  assert.equal(result.keysight,true);
  assert.equal(result.marker,undefined);
  assert.equal(result.budget_ua,3);
  assert.equal(result.before.interval_us,20.48);
  assert.ok(Math.abs(result.delta_ua - 1) < 1e-12);
  const confirmed = result;
  form.oninput({target:{type:'file'}});
  assert.equal(fields.keysight.checked,false);
  assert.equal(fields.markers.disabled,false);
  assert.equal(fields.marker.value,' D0 ');
  form.elements.upper = form.elements.lower = {value:''};
  let reply;
  class CachedWorker {
    terminate() {}
    postMessage() { this.onmessage({data:{report:JSON.stringify(reply)}}); }
  }
  start(document, {loadComparison(report){result = report;}}, CachedWorker);
  reply = valid;
  result = undefined;
  form.onsubmit({preventDefault(){}});
  assert.equal(result,undefined);
  assert.match(note.textContent,/Reload/);
  form.elements.expected = {value:''};
  for (reply of [
    {...valid, marker:{...valid.marker,min_operation_us:12}},
    {...valid, marker:{...valid.marker,current_change:undefined}},
    {...valid, operation_preview:undefined},
    {...valid, group_by_amplitude:true},
    {...valid, status:'pass', marker:undefined},
    {...valid, marker:{...valid.marker,column:'D1'}},
    {...valid, budget_ua:null},
    {...valid, budget_ua:4},
    {...valid, marker:{...valid.marker,budget_uc:undefined}},
    {...valid, marker:{...valid.marker,budget_uc:null}},
    {...valid, marker:{...valid.marker,budget_uc:1}},
  ]) {
    result = undefined;
    form.onsubmit({preventDefault(){}});
    assert.equal(result,undefined);
    assert.match(note.textContent,/Reload/);
  }
  let focused=false;
  form.elements.marker = {value:'  ',focus(){focused=true;}};
  form.onsubmit({preventDefault(){}});
  assert.ok(focused);
  form.elements.budgetUC = {value:''};
  reply = valid;
  form.onsubmit({preventDefault(){}});
  assert.equal(result,undefined);
  assert.match(note.textContent,/Reload/);
  reply = {...valid, status:'pass'};
  delete reply.marker;
  form.onsubmit({preventDefault(){}});
  assert.deepEqual(result,reply);
  for (const checked of [true,false]) {
    confirmUnits(checked);
    result = undefined;
    reply = {...confirmed, keysight:checked ? undefined : true};
    form.onsubmit({preventDefault(){}});
    assert.equal(result,undefined);
    assert.match(note.textContent,/Reload/);
  }
  // Cancel synchronously, then simulate a queued reply and a delayed close.
  let pending;
  class PendingWorker {
    postMessage(){ pending=this; }
    terminate(){ this.stopped=true; }
  }
  start(document, {loadComparison(report){result = report;}}, PendingWorker);
  fields.keysight.checked=true;
  fields.after.files=[];
  form.oninput({target:{type:'file'}});
  assert.equal(fields.keysight.checked,false);
  fields.after.files=[files[1]];
  form.oninput({target:{type:'file'}});
  confirmUnits(true);
  result = undefined;
  form.onsubmit({preventDefault(){}});
  const first = pending;
  cancel.onclick();
  assert(first.stopped);
  first.onmessage({data:{report:JSON.stringify(confirmed)}});
  assert.equal(result,undefined);
  dialog.open=true;
  form.onsubmit({preventDefault(){}});
  handlers.close();
  assert(!pending.stopped);
  handlers.cancel();
  assert(pending.stopped);
  form.onsubmit({preventDefault(){}});
  pending.onmessage({data:{report:JSON.stringify(confirmed)}});
  assert.deepEqual(result,confirmed);
}

function checkReviewPairs(source) {
  const dir=fs.mkdtempSync(path.join(os.tmpdir(),'ct-parity-'));
  try {
    const cli=path.join(dir,process.platform==='win32'?'ct.exe':'ct');
    execFileSync('go',['build','-o',cli,'./cmd/coulombtrail']);
    const names=['before.csv','after.csv'];
    for (const size of [5,240001]) {
      const data=names.map((name,side)=>{
        const rows=['Time(us),Current(uA),D0'];
        for(let i=0;i<size;i++){
          // The after trace loses work and clips both edges.
          const high=side ? i%40===0||i===size-1 : i%20===1;
          rows.push(i+','+(side?2:3)+','+Number(high));
        }
        const bytes=Buffer.from(rows.join('\n')+'\n');
        fs.writeFileSync(path.join(dir,name),bytes);
        return source(bytes,name);
      });
      const native=spawnSync(cli,['compare','-marker','D0','-budget-ua','0','-json','-',...names],{cwd:dir,encoding:'utf8'});
      assert.equal(native.status,3,native.stderr);
      const expected=JSON.parse(native.stdout);
      const actual=JSON.parse(globalThis.compareCaptures(...data,0,'D0').report);
      assert.deepEqual(actual,expected);
      assert(actual.marker.current_change.fewer_operations);
      assert(actual.warning_details.some(d=>d.code==='marker_incomplete'&&d.scope==='after'));
      assert(actual.operation_preview.length<=44);
      assert(actual.operation_preview.at(-1).clipped_end);
      console.log('Native and WASM match including warnings and operation preview:',size,'samples per capture.');
    }
  } finally {
    fs.rmSync(dir,{recursive:true,force:true});
  }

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
  assert.match(globalThis.compareCaptures(...sources(['a','b']),null,'',0).error,/requires -marker/);
  const gated = analyze(1, ['old.csv','new.csv']);
  assert.equal(gated.status, 'fail');
  assert.ok(!('marker' in gated));
  assert.match(globalThis.compareCaptures(...sources(['a','b']),null,'D8').error, /missing marker/);
  const a = source(waveform(3),'a'), b = source(waveform(5),'b');
  assert.match(globalThis.compareCaptures(a,b,null).error,/before: line 1/);
  assert.match(globalThis.compareCaptures(a,b,null,'D0',null,false,{},true).error,/-marker/);
  assert.match(globalThis.compareCaptures(a,source(samples[0],'bad'),null,'',null,false,{},true).error,/after: line 1/);
  const invalid = Buffer.from('Time(s),Current(uA),D0\n0,1,0\n1,1,2\n');
  assert.match(globalThis.compareCaptures(source(invalid,'a'),source(invalid,'b'),null,'D0').error,/line 3.*expected 0 or 1/);
  assert.equal(gated.before.name, 'old.csv');
  assert.equal(gated.after.name, 'new.csv');
  assert.ok(globalThis.compareCaptures(source(samples[0],"a"), source(new Uint8Array(),"b"), null).error);
  checkReviewPairs(source);
  const broken = {name: 'broken', size: 42, read() { return null; }};
  assert.ok(globalThis.compareCaptures(broken, broken, null).error);
  console.log('File picker, worker and WebAssembly match native output. File labels, gating and invalid input passed.');
}
check().catch(e => { console.error(e); process.exitCode = 1; });
