const assert=require('assert'),fs=require('fs'),html=fs.readFileSync('internal/report.html','utf8'),script=html.split('<script>')[1].split('</script>')[0],data=require('../docs/example.json');
const n=()=>({clientWidth:375,clientHeight:220,rows:[],cells:[],classList:{toggle(){}},dataset:{},replaceChildren(){this.rows=[]},append(){},querySelector(){return n()},setAttribute(){},getContext(){return new Proxy({},{get(){return ()=>{}}})},insertRow(){const tr=n();this.rows.push(tr);return tr},insertCell(){const td=n();this.cells.push(td);return td}});
const t=Object.fromEntries([...html.matchAll(/id="(.*?)"/g)].map(m=>[m[1],n()]));t.report.textContent=JSON.stringify(data);
const win={addEventListener(){}};
new Function('window','document','devicePixelRatio',script)(win,{getElementById:id=>t[id],createElement:n},1);
assert.equal(t.change.textContent,'+2 µA');assert.equal(t.timing.textContent,'Mean width 1 ms · Period 500 ms');assert.equal(t.events.rows.length,2);assert.equal(t.error.hidden,true);
t.events.rows[1].onclick();assert.equal(t.family.textContent,'P02');t.mean.onclick();t.overview.onkeydown({key:'End',preventDefault(){}});assert.equal(t.time.textContent,'9.99 s');
assert(win.loadComparison({...data,status:'review',warnings:['a'],groups:null}));assert(!t.empty.hidden&&t.raw.hidden&&!t.notice.hidden&&!t.reset.hidden);t.reset.onclick();assert(t.reset.hidden&&t.notice.hidden);assert(!win.loadComparison({schema:3}));assert.equal(t.error.hidden,false);console.log('Report schema, demo, keyboard, event drilldown, empty, review, reset, invalid passed')
