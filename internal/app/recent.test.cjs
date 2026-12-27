const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');const source='//'+fs.readFileSync(__dirname+'/html/mu.js','utf8').split('// Account-separated local launch history.')[1];
function run(path,options={}){const store=options.store||new Map(),list={dataset:options.appsOnly?{appsOnly:""}:{},children:[],replaceChildren(){this.children=[]},append(x){this.children.push(x)}},clear={},empty={},events={};const context={dataset:{recentOwner:options.owner||'a'}},services={textContent:JSON.stringify([{url:'/video',title:'Video',icon:'/video.svg'}])};const marked=options.app?{dataset:{recentKind:'app',recentTitle:'Maths',recentUrl:'/apps/maths',recentIcon:'/apps/maths/icon.svg'}}:null;const form=options.thread?{dataset:{thread:options.thread,agentName:'Micro'}}:null;const elements={'[data-home-app-tiles]':options.tiles?{content:{querySelectorAll:()=>options.tiles}}:null,'[data-recent-owner]':context,'[data-recent-services]':services,'[data-recent-kind]':marked,'[data-home-recent]':list,'[data-home-no-recent]':empty,'[data-recent-clear]':clear,'#command-form':form};clear.addEventListener=(k,f)=>clear[k]=f;const c={URL,AbortSignal,fetch:options.fetch||(()=>Promise.resolve({ok:true,status:200})),location:new URL('https://micro.test'+path),document:{title:'A thread | Mu',querySelector:s=>elements[s]||null,querySelectorAll:()=>[],createElement:()=>({children:[],append(...x){this.children.push(...x)}}),addEventListener:(k,f)=>events[k]=f},window:{addEventListener:(k,f)=>events[k]=f},localStorage:{getItem:k=>store.get(k)||null,setItem:(k,v)=>store.set(k,v),removeItem:k=>store.delete(k)}};vm.runInNewContext(source,c);return{store,list,clear,empty,events}}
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

test('old history resolves resource icons instead of generic saved icons',async()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([
 {kind:'app',title:'Maths',url:'/apps/maths',icon:'/icon-192.png'},
 {kind:'service',title:'Video',url:'/video',icon:'/icon-192.png'},
 {kind:'agent',title:'Micro',url:'/agent/micro',icon:'/icon-192.png'},
 {kind:'thread',title:'Mail',url:'/inbox?id=mail-1',icon:'/icon-192.png'}])]]);
 const home=run('/home',{store});
 await new Promise(setImmediate);
 assert.deepEqual(home.list.children.map(a=>a.children[0].src),['/apps/maths/icon.svg','/video.svg','/agent.svg','/email.svg']);
});

test('Recent reuses current Apps tiles after icon and name changes',async()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Old maths',url:'/apps/maths',icon:'/icon-192.png'}])]]);
 function tile(version){return {getAttribute:()=>'/apps/maths',cloneNode:()=>({children:[{src:'/apps/maths/icon.svg?v='+version},{textContent:'Little Maths'}],querySelector(){return this.children[0]},removeAttribute(){},append(x){this.children.push(x)}})}}
 for(const version of ['1','2']){
  const home=run('/home',{store,tiles:[tile(version)]});
  await new Promise(setImmediate);
  assert.equal(home.list.children[0].children[0].src,'/apps/maths/icon.svg?v='+version);
  assert.equal(home.list.children[0].children[1].textContent,'Little Maths');
  assert.equal(home.list.children[0].children[2].textContent,'App');
 }
});

for(const status of [404,410])test(`deleted apps (${status}) are pruned and later recent entries fill the list`,async()=>{
 const store=new Map([['mu-recent:a',JSON.stringify([
  ...Array.from({length:4},(_,i)=>({kind:'app',title:'Deleted',url:'/apps/deleted-'+i})),
  {kind:'service',title:'Video',url:'/video'}
 ])]]);
 const requests=[];
 const home=run('/home',{store,fetch:async(url,options)=>{requests.push({url,options});return{ok:false,status}}});
 await new Promise(setImmediate);
 assert.deepEqual(JSON.parse(store.get('mu-recent:a')).map(x=>x.url),['/video']);
 assert.deepEqual(home.list.children.map(x=>x.href),['/video']);
 assert.equal(requests.length,4);
 assert(requests.every(x=>x.options.cache==='no-store'&&x.options.credentials==='same-origin'&&!x.options.method));
});
test('temporary failures retain apps and use a fallback icon',async()=>{
 for(const fetch of [async()=>({ok:false,status:503}),async()=>{throw Error('offline')}]){
  const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Maths',url:'/apps/maths'}])]]);
  const home=run('/home',{store,fetch});
  await new Promise(setImmediate);
  assert.equal(JSON.parse(store.get('mu-recent:a')).length,1);
  assert.equal(home.list.children[0].children[0].src,'/apps.svg');
 }
});
test('validation does not restore history cleared while requests are in flight',async()=>{
 let resolve;
 const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Maths',url:'/apps/maths'}])]]);
 const home=run('/home',{store,fetch:()=>new Promise(r=>resolve=r)});
 home.clear.click();resolve({ok:true,status:200});
 await new Promise(setImmediate);
 assert(!store.has('mu-recent:a'));
 assert.equal(home.list.children.length,0);
});

test('returning to Home through browser history rechecks cached app tiles',async()=>{
 let status=200,calls=0;
 const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Maths',url:'/apps/maths'}])]]);
 const tile={getAttribute:()=>'/apps/maths',cloneNode:()=>({children:[],querySelector(){return this.children[0]},removeAttribute(){},append(x){this.children.push(x)}})};
 const home=run('/home',{store,tiles:[tile],fetch:async()=>{calls++;return{ok:status===200,status}}});
 await new Promise(setImmediate);
 assert.equal(home.list.children.length,1);
 status=404;home.events.pageshow({persisted:true});
 await new Promise(setImmediate);
 assert.equal(calls,2);
 assert.equal(home.list.children.length,0);
 assert.deepEqual(JSON.parse(store.get('mu-recent:a')),[]);
});

for(const withTile of [false,true])test(`cached Recent apps remain visible during slow validation (tile=${withTile})`,async()=>{
 let resolve;
 const store=new Map([['mu-recent:a',JSON.stringify([{kind:'app',title:'Maths',url:'/apps/maths'}])]]);
 const tile={getAttribute:()=>'/apps/maths',cloneNode:()=>({href:'/apps/maths',children:[{src:'/apps/maths/icon.svg?v=1'}],querySelector(){return this.children[0]},removeAttribute(){},append(x){this.children.push(x)}})};
 const home=run('/home',{store,tiles:withTile?[tile]:undefined,fetch:()=>new Promise(r=>resolve=r)});
 const visible=()=>{
  assert.equal(home.list.children.length,1);
  assert.equal(home.list.children[0].href,'/apps/maths');
  assert.equal(home.empty.hidden,true);
  assert.equal(home.clear.hidden,false);
 };
 visible();
 assert.equal(home.list.children[0].children[0].src,withTile?'/apps/maths/icon.svg?v=1':'/apps/maths/icon.svg');
 const img=home.list.children[0].children[0];img.onerror();assert.equal(img.src,'/apps.svg');
 resolve({ok:true,status:200});await new Promise(setImmediate);
 home.events.pageshow({persisted:true});visible();
 resolve({ok:false,status:404});await new Promise(setImmediate);
 assert.equal(home.list.children.length,0);
 assert.equal(home.empty.hidden,false);
 assert.equal(home.clear.hidden,true);
 assert.deepEqual(JSON.parse(store.get('mu-recent:a')),[]);
});

test('Home Apps excludes services from recent apps without deleting them',()=>{
 const store=new Map();
 run('/apps/maths',{store,app:true});
 run('/video',{store});
 const apps=run('/home?view=apps',{store,appsOnly:true});
 assert.deepEqual(apps.list.children.map(a=>a.href),['/apps/maths']);
 assert.equal(run('/home',{store}).list.children.length,2);
});
