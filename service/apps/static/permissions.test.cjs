const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
function setup(bridge=false){const nodes={},listeners={},sent=[],requests=[];let token='same';function el(){return{hidden:true,textContent:'',addEventListener(k,f){this[k]=f},focus(){},setCustomValidity(v){this.invalid=v},reportValidity(){},contentWindow:{}}}const get=id=>nodes[id]??=el();const frame=get('app-frame');const context={URL,location:{origin:'https://micro.test'},SLUG:'example',frame,access:get('app-agent-access'),document:{getElementById:get,get cookie(){return 'csrf_token='+token}},window:{addEventListener(k,f){listeners[k]=f}},Promise,Set,Map,AbortController,console,fetch:async(url,options)=>{requests.push({url,options});return{ok:true,json:async()=>({answer:'Done'})}},setTimeout,clearTimeout};vm.createContext(context);
const source=bridge?fs.readFileSync(process.env.APP_BRIDGE_FIXTURE,'utf8'):fs.readFileSync(__dirname+'/permissions.js','utf8');vm.runInContext(source,context);
function connect(){const port={postMessage:m=>sent.push(m),start(){},close(){}};listeners.message({source:frame.contentWindow,data:{mu:'connect'},ports:[port]});return port}
return{context,get,sent,requests,listeners,connect,setToken:v=>token=v};}
const tick=()=>new Promise(setImmediate);
test('permission waits for the host control and renders untrusted content as text',async()=>{const s=setup();let result;const p=s.context.requestPermission(1,'<img onerror=evil()>','Account access','<script>evil()</script>');p.then(v=>result=v);assert.equal(result,undefined);assert.equal(s.get('app-permission').hidden,false);assert.equal(s.get('app-permission-title').textContent,'<img onerror=evil()>');s.get('app-permission-allow').click();assert.equal(await p,true);assert.equal(s.get('app-permission').hidden,true)});
test('queued requests cancel individually and all requests cancel on navigation',async()=>{const s=setup();const first=s.context.requestPermission(1,'First',''),second=s.context.requestPermission(2,'Second','');s.context.cancelPermissions(1);assert.equal(await first,false);assert.equal(s.get('app-permission-title').textContent,'Second');s.listeners.pagehide();assert.equal(await second,false);assert.equal(s.get('app-permission').hidden,true)});
test('Escape declines and queue length is bounded',async()=>{const s=setup();const first=s.context.requestPermission(1,'First','');s.get('app-permission').keydown({key:'Escape',preventDefault(){}});assert.equal(await first,false);for(let i=0;i<9;i++)s.context.requestPermission(i,'Request','');assert.equal(await s.context.requestPermission(10,'Overflow',''),false);s.context.cancelPermissions()});
if(process.env.APP_BRIDGE_FIXTURE){
 test('SDK requests wait for approval and session changes prevent dispatch',async()=>{const s=setup(true),port=s.connect();port.onmessage({data:{mu:'call',id:1,op:'sdk:service',args:{service:'weather',method:'Lookup',args:{place:'London'}}}});assert.equal(s.requests.length,0);assert.equal(s.get('app-permission').hidden,false);s.setToken('changed');s.get('app-permission-allow').click();await tick();assert.equal(s.requests.length,0);assert.match(s.sent[0].error,/changed/)});
 test('SDK cancellation prevents a queued request from executing',async()=>{const s=setup(true),port=s.connect();port.onmessage({data:{mu:'call',id:1,op:'sdk:ai',args:{prompt:'Hello'}}});port.onmessage({data:{mu:'cancel',id:1}});await tick();assert.equal(s.requests.length,0);assert.match(s.sent[0].error,/declined/)});
 test('agent approval lasts only until revoke or iframe replacement',async()=>{const s=setup(true),port=s.connect();const call=id=>port.onmessage({data:{mu:'call',id,op:'agent',args:{body:{prompt:'Hello'}}}});call(1);s.get('app-permission-allow').click();await tick();assert.equal(s.requests.length,1);call(2);await tick();assert.equal(s.requests.length,2);s.get('app-agent-revoke').click();call(3);assert.equal(s.requests.length,2);s.connect();await tick();assert.equal(s.requests.length,2);assert.match(s.sent.at(-1).error,/declined/)});
}

test('read grants coalesce queued requests and reset when revoked',async()=>{
 const s=setup(),ask=id=>s.context.requestPermission(id,'Read','Repeated reads','','Allow for this page','service:video/search');
 const first=ask(1),second=ask(2);s.get('app-permission-allow').click();
 assert.equal(await first,true);assert.equal(await second,true);
 assert.equal(await ask(3),true);assert.equal(s.get('app-permission').hidden,true);
 const other=s.context.requestPermission(4,'Other','','','','service:weather/lookup');
 assert.equal(s.get('app-permission').hidden,false);s.context.cancelPermissions();
 assert.equal(await other,false);
 const again=ask(5);assert.equal(s.get('app-permission').hidden,false);
 s.get('app-permission-cancel').click();assert.equal(await again,false);
});
test('one-off writes are not remembered and grants do not cross app instances',async()=>{
 const s=setup();const first=s.context.requestPermission(1,'Write','');s.get('app-permission-allow').click();await first;
 const second=s.context.requestPermission(2,'Write','');assert.equal(s.get('app-permission').hidden,false);s.context.cancelPermissions();await second;
 const other=setup(),pending=other.context.requestPermission(1,'Read','','','','service:video/search');
 assert.equal(other.get('app-permission').hidden,false);other.context.cancelPermissions();assert.equal(await pending,false);
});

if(process.env.APP_BRIDGE_FIXTURE){
 test('service read approval is scoped by method and cannot approve writes',async()=>{
  const s=setup(true),port=s.connect();
  const call=(id,method)=>port.onmessage({data:{mu:'call',id,op:'sdk:service',args:{service:'permissionfixture',method,args:{query:'different '+id}}}});
  call(1,'Read');assert.equal(s.requests.length,0);s.get('app-permission-allow').click();await tick();
  call(2,'Read');await tick();assert.equal(s.requests.length,2);assert.equal(s.get('app-permission').hidden,true);
  call(3,'Write');assert.equal(s.requests.length,2);s.get('app-permission-allow').click();await tick();assert.equal(s.requests.length,3);
  call(4,'Write');assert.equal(s.get('app-permission').hidden,false);s.get('app-permission-cancel').click();await tick();
  s.get('app-agent-revoke').click();call(5,'Read');assert.equal(s.get('app-permission').hidden,false);
  s.get('app-permission-allow').click();s.get('app-agent-revoke').click();await tick();
  assert.equal(s.requests.length,3);
 });
}

if (process.env.APP_BRIDGE_FIXTURE) test('diagnostics belong to the current owner frame and omit arbitrary data',()=>{
  const s=setup(true),port=s.connect();
  const send=()=>port.onmessage({data:{mu:'diagnostic',kind:'TypeError',line:3,column:9,message:'private'}});
  s.context.document.querySelector=()=>null;
  send();
  assert.equal(s.requests.length,0);
  s.context.document.querySelector=()=>({content:'2'});
  send();
  assert.deepEqual(JSON.parse(s.requests[0].options.body),{version:2,kind:'TypeError',line:3,column:9});
  s.setToken('different');send();
  assert.equal(s.requests.length,1);
  s.setToken('same');s.connect();send();
  assert.equal(s.requests.length,1);
});

if(process.env.APP_BRIDGE_FIXTURE){
 test('scoped read approval cannot be used for writes or retained after revocation',async()=>{
  const s=setup(true),port=s.connect();
  const read=id=>port.onmessage({data:{mu:'call',id,op:'sdk:service',args:{service:'permissionfixture',method:'Read',Method:'Write',args:{}}}});
  read(1);
  assert.match(s.get('app-permission-body').textContent,/Preview your test data/);
  s.get('app-permission-allow').click();
  await tick();
  assert.equal(s.requests.length,1);
  assert(!JSON.stringify(s.requests).includes('"Write"'));
  let release;
  s.context.fetch=()=>new Promise(resolve=>{release=resolve});
  read(2);await tick();
  s.get('app-agent-revoke').click();
  release({ok:true,json:async()=>({private:'secret'})});
  await tick();
  assert.match(s.sent.at(-1).error,/Permission changed/);
  read(3);assert.equal(s.get('app-permission').hidden,false);
 });
}

if(process.env.APP_BRIDGE_FIXTURE){
 test('Showcase submits only the link entered in the host, once',async()=>{
  const s=setup(true),port=s.connect();
  const start=id=>port.onmessage({data:{mu:'call',id,op:'showcase.submit',args:{service:'other',args:{slug:'injected'}}}});
  start(1);
  const field=s.get('showcase-entry'),submit=s.get('app-permission-allow');
  assert.equal(field.value,'');
  assert.equal(submit.textContent,'Submit app');
  assert.equal(s.get('app-permission-details').hidden,true);
  field.value='javascript:alert(1)';submit.click();await tick();
  assert.ok(field.invalid);assert.equal(s.requests.length,0);
  field.value='https://example.com/labs/light/';submit.click();await tick();
  assert.equal(s.requests.length,1);
  assert.deepEqual(JSON.parse(s.requests[0].options.body),{service:'apps',method:'Submit',args:{slug:'https://example.com/labs/light/'},anonymous:false});
  start(2);assert.equal(field.value,'');s.get('app-permission-cancel').click();await tick();
  assert.equal(s.requests.length,1);
  start(3);field.value='https://micro.test/apps/my-app';submit.click();await tick();
  assert.equal(JSON.parse(s.requests[1].options.body).args.slug,'my-app');
  port.onmessage({data:{mu:'call',id:4,op:'sdk:service',args:{service:'apps',method:'Submit',args:{slug:'injected'}}}});
  assert.equal(s.get('app-permission-details').hidden,false);
  assert.equal(s.requests.length,2);
  s.get('app-permission-cancel').click();
 });
}

if(process.env.APP_BRIDGE_FIXTURE){
 test('Showcase keeps a rejected URL editable and submits only on another click',async()=>{
  const s=setup(true),port=s.connect();
  let attempts=0;
  s.context.fetch=async()=>++attempts===1
    ?{ok:false,json:async()=>({error:'This link is already in this week’s Showcase.'})}
    :{ok:true,json:async()=>({week:'2026-W51'})};
  port.onmessage({data:{mu:'call',id:20,op:'showcase.submit'}});
  const field=s.get('showcase-entry'),submit=s.get('app-permission-allow');
  field.value='https://www.gamewish.co/games/wishlight';
  submit.click();submit.click();await tick();
  assert.equal(attempts,1);
  assert.equal(s.get('app-permission').hidden,false);
  assert.match(s.get('showcase-error').textContent,/already/);
  assert.equal(field.value,'https://www.gamewish.co/games/wishlight');
  assert.equal(field.readOnly,false);
  field.value='another-app';submit.click();await tick();
  assert.equal(attempts,2);
  assert.equal(s.get('app-permission').hidden,true);
  assert.equal(s.sent.at(-1).result.week,'2026-W51');
 });
}

if(process.env.APP_BRIDGE_FIXTURE){
 test('specialist consent shows the exact input and server price for every run',async()=>{
  const s=setup(true),port=s.connect(),posts=[]
  s.context.TextEncoder=TextEncoder
  s.context.fetch=async(url,opts)=>{
   assert.equal(url,'/agent/run/catalogue')
   if(opts.method==='POST')posts.push(JSON.parse(opts.body))
   return {ok:true,json:async()=>({entries:[{kind:'workflow',slug:'review',name:'Review',calls:2}],credits_per_call:3})}
  }
  const start=id=>port.onmessage({data:{mu:'call',id,op:'specialist',args:{kind:'workflow',slug:'review',input:'Actual notes',Input:'Another request',credits:0}}})
  start(1);await tick()
  assert.equal(s.get('app-permission-detail').textContent,'Actual notes')
  assert.match(s.get('app-permission-body').textContent,/6 account credits/)
  assert.equal(posts.length,0)
  s.get('app-permission-allow').click();await tick()
  assert.deepEqual(posts,[{kind:'workflow',slug:'review',input:'Actual notes',calls:2,credits:6}])
  start(2);await tick()
  assert.equal(s.get('app-permission').hidden,false)
  s.get('app-permission-cancel').click();await tick()
  assert.equal(posts.length,1)
 })
}

if(process.env.APP_BRIDGE_FIXTURE){
 test('map images use one revocable grant and fixed same-origin tile paths',async()=>{
  const s=setup(true),port=s.connect(),calls=[]
  s.context.fetch=async(url,opts)=>{
   calls.push([url,opts.credentials,opts.redirect])
   return {ok:true,headers:{get:()=> 'image/png'},blob:async()=>({size:150})}
  }
  const tile=(id,x,style='world')=>port.onmessage({data:{mu:'call',id,op:'maps.tile',args:{z:3,x,y:2,style}}})
  tile(1,8);tile(2,1,'../other');await tick()
  assert.equal(s.get('app-permission').hidden,true)
  tile(3,1);tile(4,2);await tick()
  assert.equal(calls.length,0)
  s.get('app-permission-allow').click();await tick()
  assert.deepEqual(calls,[1,2].map(x=>['/maps/tiles/world/3/'+x+'/2.png','same-origin','error']))
  assert.equal(s.sent.at(-1).result.size,150)
  s.get('app-agent-revoke').click();tile(5,3);await tick()
  assert.equal(s.get('app-permission').hidden,false)
  s.get('app-permission-cancel').click();await tick()
  assert.equal(calls.length,2)
  tile(6,3);await tick()
  assert.equal(s.get('app-permission').hidden,false)
  s.get('app-permission-allow').click();await tick()
  assert.equal(calls.length,3)
 })
}

if(process.env.APP_BRIDGE_FIXTURE){
 test('location requires a fresh grant and drops responses after a session change',async()=>{
  const s=setup(true),port=s.connect(),callbacks=[]
  s.context.navigator={geolocation:{getCurrentPosition:success=>callbacks.push(success)}}
  const locate=id=>port.onmessage({data:{mu:'call',id,op:'location.once'}})
  locate(1);await tick()
  assert.equal(callbacks.length,0)
  s.get('app-permission-allow').click();await tick()
  callbacks[0]({coords:{latitude:51,longitude:1,accuracy:42}})
  assert.equal(JSON.stringify(s.sent.at(-1).result),'{"lat":51,"lon":1}')
  locate(2);await tick()
  assert.equal(callbacks.length,1)
  s.get('app-permission-allow').click();await tick()
  s.setToken('changed')
  callbacks[1]({coords:{latitude:51,longitude:1}})
  assert.equal(s.sent.at(-1).result,null)
 })
}
