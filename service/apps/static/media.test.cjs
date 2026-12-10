const test=require('node:test'),assert=require('node:assert/strict'),fs=require('node:fs'),vm=require('node:vm');
const source=fs.readFileSync(__dirname+'/media.js','utf8');
function setup(allow=true){const replies=[],reads=[],elements=[],listeners={};let token='same';function el(){return{children:[],attributes:{},contentWindow:{},append(...v){this.children.push(...v)},setAttribute(k,v){this.attributes[k]=v},addEventListener(k,f){this[k]=f},showModal(){},focus(){},remove(){},removeAttribute(k){delete this[k]}}}const c={URLSearchParams,location:{origin:'https://micro.test'},accessGeneration:0,requestPermission:()=>Promise.resolve(allow),pageCSRF:'same',csrf:()=>token,SLUG:'test',MEDIA_OWNER:'account:a',frame:el(),reply:(t,id,v,e)=>replies.push({v,e}),window:{confirm:()=>allow,addEventListener:(k,fn)=>listeners[k]=fn,removeEventListener:k=>delete listeners[k]},document:{createElement:()=>{const e=el();elements.push(e);return e},body:el()},localStorage:{getItem:k=>{reads.push(k);return JSON.stringify(k.includes('searches')?['hello']:[{id:'abcdefghijk',title:'Video'}])}}};vm.createContext(c);vm.runInContext(source,c);return{c,replies,reads,elements,listeners,setToken:t=>token=t}}
test('only fixed video ids can open the trusted player',()=>{const s=setup();s.c.mediaRequest('media.play',{id:'https://evil.test'},null,1);assert.match(s.replies[0].e,/Invalid/);assert.equal(s.elements.length,0);s.c.mediaRequest('media.play',{id:'abcdefghijk',audio:true},null,2);const frame=s.elements.find(e=>e.src);assert.match(frame.src,/^\/video\?id=abcdefghijk&autoplay=1&queue=1&audio=1$/);s.c.mediaDialog.close();assert.equal(frame.src,undefined)});
test('history requires consent and stays bound to the account',async()=>{const denied=setup(false);denied.c.mediaRequest('media.recent',{},null,1);await Promise.resolve();assert.equal(denied.reads.length,0);const yes=setup();yes.c.mediaRequest('media.recent',{},null,1);await Promise.resolve();assert.deepEqual(yes.reads,['mu-video-recent:account:a','mu_recent_video_searches']);assert.equal(yes.replies[0].v.videos[0].id,'abcdefghijk')});
test('a changed session cannot reuse media history access',()=>{const s=setup();s.setToken('new');s.c.mediaRequest('media.recent',{},null,1);assert.equal(s.reads.length,0);assert.match(s.replies[0].e,/sign-in changed/)});
test('playlist navigation is limited to validated video ids',()=>{const s=setup();s.c.mediaRequest('media.play',{id:'abcdefghijk',queue:['abcdefghijk','https://evil.test','zzzzzzzzzzz']},null,1);const frame=s.elements.find(e=>e.src),next=s.elements.find(e=>e.textContent==='Next'),previous=s.elements.find(e=>e.textContent==='Previous');assert.equal(previous.disabled,true);next.onclick();assert.match(frame.src,/^\/video\?id=zzzzzzzzzzz&autoplay=1&queue=2/);assert.equal(next.disabled,true);previous.onclick();assert.match(frame.src,/^\/video\?id=abcdefghijk&autoplay=1&queue=3/)});

test('history approval cannot cross a changed session',async()=>{const s=setup();let approve;s.c.requestPermission=()=>new Promise(r=>approve=r);s.c.mediaRequest('media.recent',{},null,1);s.setToken('changed');approve(true);await Promise.resolve();assert.equal(s.reads.length,0);assert.match(s.replies[0].e,/changed/)});
test('watch and listen update plain-text titles with queue navigation',()=>{for(const audio of [false,true]){const s=setup();s.c.mediaRequest('media.play',{id:'abcdefghijk',audio,title:'First',queue:[{id:'abcdefghijk',title:`It's "first" & safe`},{id:'zzzzzzzzzzz',title:'<img src=x onerror=alert(1)>'},{id:'https://evil.test',title:'Bad'}]},null,1);const heading=s.elements.find(e=>e.className==='app-media-title'),frame=s.elements.find(e=>e.src);assert.equal(heading.textContent,`It's "first" & safe`);s.elements.find(e=>e.textContent==='Next').onclick();assert.equal(heading.textContent,'<img src=x onerror=alert(1)>');assert.equal(heading.innerHTML,undefined);assert.equal(frame.title,heading.textContent);assert.match(frame.src,/^\/video\?id=zzzzzzzzzzz&autoplay=1&queue=2/);assert.equal(frame.src.includes('audio=1'),audio);s.elements.find(e=>e.textContent==='Previous').onclick();assert.equal(heading.textContent,`It's "first" & safe`)}});

test('only the active player can advance the playlist when playback ends',()=>{
  const s=setup();
  s.c.mediaRequest('media.play',{id:'abcdefghijk',audio:true,queue:['abcdefghijk','zzzzzzzzzzz']},null,1);
  const frame=s.elements.find(e=>e.src);
  const event={origin:s.c.location.origin,source:frame.contentWindow,data:{type:'mu-video-queue',action:'ended',id:'abcdefghijk',sequence:'1'}};
  s.listeners.message({...event,source:{}});
  s.listeners.message({...event,origin:'https://other.test'});
  assert.match(frame.src,/id=abcdefghijk/);
  s.listeners.message(event);
  assert.match(frame.src,/id=zzzzzzzzzzz&autoplay=1.*audio=1/);
  const last=frame.src;
  s.listeners.message(event);
  s.listeners.message({...event,data:{...event.data,id:'zzzzzzzzzzz',sequence:'2'}});
  assert.equal(frame.src,last);
  s.c.mediaDialog.close();
  assert.equal(s.listeners.message,undefined);
});
