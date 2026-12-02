const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');const source='//'+fs.readFileSync(__dirname+'/html/mu.js','utf8').split('// Account-separated local launch history.')[1];
function run(path,options={}){const store=options.store||new Map(),list={children:[],replaceChildren(){this.children=[]},append(x){this.children.push(x)}},clear={},empty={},events={};const context={dataset:{recentOwner:options.owner||'a'}},services={textContent:JSON.stringify([{url:'/video',title:'Video',icon:'/video.svg'}])};const marked=options.app?{dataset:{recentKind:'app',recentTitle:'Maths',recentUrl:'/apps/maths',recentIcon:'/apps/maths/icon.svg'}}:null;const form=options.thread?{dataset:{thread:options.thread,agentName:'Micro'}}:null;const elements={'[data-home-app-tiles]':options.tiles?{content:{querySelectorAll:()=>options.tiles}}:null,'[data-recent-owner]':context,'[data-recent-services]':services,'[data-recent-kind]':marked,'[data-home-recent]':list,'[data-home-no-recent]':empty,'[data-recent-clear]':clear,'#command-form':form};clear.addEventListener=(k,f)=>clear[k]=f;const c={URL,location:new URL('https://micro.test'+path),document:{title:'A thread | Mu',querySelector:s=>elements[s]||null,querySelectorAll:()=>[],createElement:()=>({children:[],append(...x){this.children.push(...x)}}),addEventListener:(k,f)=>events[k]=f},window:{addEventListener(){}},localStorage:{getItem:k=>store.get(k)||null,setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)}};vm.runInNewContext(source,c);return{store,list,clear,events}}
test('records apps, services, agents and opaque thread destinations',()=>{const store=new Map();run('/apps/maths',{store,app:true});run('/video?query=private-text',{store});run('/agent/micro',{store,thread:'thread-123'});const rows=JSON.parse(store.get('mu-recent:a'));assert.deepEqual(rows.map(x=>x.kind),['thread','agent','service','app']);assert(rows.some(x=>x.url==='/agent/micro?session=thread-123'));assert(!JSON.stringify(rows).includes('private-text'))});
test('history stays account scoped and can be cleared',()=>{const store=new Map();run('/video',{store});const other=run('/home',{store,owner:'b'});assert.equal(other.list.children.length,0);const own=run('/home',{store});assert.equal(own.list.children.length,1);own.clear.click();assert.equal(own.list.children.length,0);assert(!store.has('mu-recent:a'))});
test('deduplicates and rejects unsafe stored destinations',()=>{const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'bad',url:'https://evil.test/apps/x'},{kind:'service',title:'logout',url:'/logout'},{kind:'thread',title:'bad',url:'/inbox?id=hello&token=secret'}])]]);run('/video',{store});run('/video',{store});const rows=JSON.parse(store.get('mu-recent:a'));assert.equal(rows.filter(x=>x.url==='/video').length,1);assert(!JSON.stringify(rows).includes('secret'));assert(!JSON.stringify(rows).includes('evil.test'));assert(!JSON.stringify(rows).includes('logout'))});
test('new Home conversations enter history without navigating away',()=>{const s=run('/home');s.events['mu:recent-thread']({detail:{title:'Plan a visit',url:'/agent/micro?session=new-thread'}});assert.equal(JSON.parse(s.store.get('mu-recent:a'))[0].title,'Plan a visit')});

test('scoped Inbox threads use canonical links and deduplicate across mailboxes',()=>{
 const store=new Map();
 run('/inbox/research?id=thread-123&filter=unread&q=private-text',{store});
 let rows=JSON.parse(store.get('mu-recent:a'));
 assert.equal(rows.length,1);
 assert.equal(rows[0].kind,'thread');
 assert.equal(rows[0].url,'/inbox?id=thread-123');
 assert(!JSON.stringify(rows).includes('private-text'));
 run('/inbox/other?id=thread-123',{store});
 run('/inbox?id=thread-123',{store});
 assert.equal(JSON.parse(store.get('mu-recent:a')).length,1);
 const home=run('/home',{store});
 assert.equal(home.list.children[0].href,'/inbox?id=thread-123');
});
test('stored scoped Inbox links are normalized without accepting unrelated paths',()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([
  {kind:'thread',title:'Research',url:'/inbox/research?id=opaque-id&token=secret'},
  {kind:'thread',title:'Invalid',url:'/inbox-other/research?id=opaque-id'},
  {kind:'thread',title:'No thread',url:'/inbox/research'}
 ])]]);
 const home=run('/home',{store});
 assert.equal(home.list.children.length,1);
 assert.equal(home.list.children[0].href,'/inbox?id=opaque-id');
});

test('old history resolves resource icons instead of generic saved icons',()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([
 {kind:'app',title:'Maths',url:'/apps/maths',icon:'/icon-192.png'},
 {kind:'service',title:'Video',url:'/video',icon:'/icon-192.png'},
 {kind:'agent',title:'Micro',url:'/agent/micro',icon:'/icon-192.png'},
 {kind:'thread',title:'Mail',url:'/inbox?id=mail-1',icon:'/icon-192.png'}])]]);
 const home=run('/home',{store});
 assert.deepEqual(home.list.children.map(a=>a.children[0].src),['/apps/maths/icon.svg','/video.svg','/agent.svg','/email.svg']);
});

test('Recent reuses current Apps tiles after icon and name changes',()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Old maths',url:'/apps/maths',icon:'/icon-192.png'}])]]);
 function tile(version){return {getAttribute:()=>'/apps/maths',cloneNode:()=>({children:[{src:'/apps/maths/icon.svg?v='+version},{textContent:'Little Maths'}],removeAttribute(){},append(x){this.children.push(x)}})}}
 for(const version of ['1','2']){
  const home=run('/home',{store,tiles:[tile(version)]});
  assert.equal(home.list.children[0].children[0].src,'/apps/maths/icon.svg?v='+version);
  assert.equal(home.list.children[0].children[1].textContent,'Little Maths');
  assert.equal(home.list.children[0].children[2].textContent,'App');
 }
});
