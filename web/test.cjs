const assert=require('assert'),fs=require('fs'),html=fs.readFileSync('internal/report.html','utf8'),script=html.split('<script>')[1].split('</script>')[0],data=require('../docs/example.json');
const n=()=>({clientWidth:375,clientHeight:220,rows:[],cells:[],classList:{toggle(){}},dataset:{},replaceChildren(){this.rows=[]},append(){},querySelector(){return n()},setAttribute(){},getContext(){return new Proxy({},{get(){return ()=>{}}})},insertRow(){const tr=n();this.rows.push(tr);return tr},insertCell(){const td=n();this.cells.push(td);return td}});
const t=Object.fromEntries([...html.matchAll(/id="(.*?)"/g)].map(m=>[m[1],n()]));t.report.textContent=JSON.stringify(data);
const win={addEventListener(){}};
new Function('window','document','devicePixelRatio',script)(win,{getElementById:id=>t[id],createElement:n},1);
assert.equal(t.change.textContent,'+2 µA');assert.equal(t.timing.textContent,'Mean width 1 ms · Period 500 ms');assert.equal(t.events.rows.length,2);assert.equal(t.error.hidden,true);
t.events.rows[1].onclick();assert.equal(t.family.textContent,'P02');t.mean.onclick();t.overview.onkeydown({key:'End',preventDefault(){}});assert.equal(t.time.textContent,'9.99 s');
assert(win.loadComparison({...data,status:'review',warnings:['a'],groups:null}));assert(!t.empty.hidden&&t.raw.hidden&&!t.notice.hidden&&!t.reset.hidden);t.reset.onclick();assert(t.reset.hidden&&t.notice.hidden);assert(!win.loadComparison({schema:3}));assert.equal(t.error.hidden,false);console.log('Report schema, demo, keyboard, event drilldown, empty, review, reset, invalid passed')

assert(win.loadComparison(data));
assert.equal(t.marker.hidden,false);
assert.equal(t.markerColumn.textContent,'D0');
assert.equal(t.markerDelta.textContent,'+1 µC / operation');
const values=tr=>tr.cells.map(c=>c.textContent);
assert.deepEqual(values(t.operations.rows[0]),['Mean charge','0.003 µC','1.003 µC']);
assert.deepEqual(values(t.operations.rows[1]),['Mean duration','1 ms','1 ms']);
assert.deepEqual(values(t.operations.rows[2]),['Complete','20','20']);
assert.deepEqual(values(t.levels.rows[2]),['After · active','20.06 µC','20 ms','1,003 µA']);
const missing={...data.marker.before,complete_count:0,mean_duration_s:null,mean_charge_uc:null,active_duration_s:0,active_charge_uc:0,active_mean_ua:null};
assert(win.loadComparison({...data,marker:{...data.marker,before:missing,delta_mean_charge_uc:null}}));
assert.equal(t.operations.rows[0].cells[1].textContent,'—');
assert.equal(t.levels.rows[0].cells[3].textContent,'—');
assert(!win.loadComparison({...data,marker:{...data.marker,before:missing}}));
assert(win.loadComparison({...data,marker:undefined}));
assert(t.marker.hidden);
t.reset.onclick();
assert(!t.marker.hidden);
console.log('Marker means, totals, missing data, validation and reset passed.');
