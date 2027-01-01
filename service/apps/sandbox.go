package apps

// An app runs with the capabilities it was given, not with your account.
//
// A saved app used to be served as a full page on this origin with the
// viewer's session attached, and its SDK said so out loud:
//
//	// Raw fetch helpers (for any Mu endpoint, same origin)
//	get:function(p){return get(p)},
//	post:function(p,b){return post(p,b)},
//
// Apps are public, searchable and forkable, and opening one is a click. So
// opening somebody's app ran their JavaScript as you: mu.post('/account/
// transfer', …) moved your credits, mu.get('/mail') read your mail. CSRF was no
// obstacle — the token is in a cookie JavaScript can read, which is how the
// product's own pages get it — and neither was the /sdk/ proxy, because
// nothing had to go through it.
//
// The ad-hoc code path (apps_run) never had this problem. It has always been
// served under `Content-Security-Policy: sandbox allow-scripts` with no
// allow-same-origin, so the code runs in an opaque origin with no cookies. This
// gives saved apps the same treatment, and puts back the capabilities they
// legitimately need through a bridge:
//
//	iframe (opaque origin, no cookies)  ──postMessage──▶  parent (this origin)
//	     app code + window.mu shim                        performs the call
//
// The parent is ours, the app cannot reach into it, and the only things it will
// do are the operations the SDK documents. An app asking for anything else —
// /wallet/transfer, /account, an endpoint invented tomorrow — is refused,
// because the bridge dispatches from a fixed table rather than a path.
//
// Not WASM. WASM bounds CPU and memory for code you execute yourself; the
// problem here is ambient authority — cookies and an origin — which is a
// browser-boundary question, and the browser already has the boundary.

import (
	"encoding/json"
	"fmt"
	"html"
	"mu/internal/app"
	"strings"
)

// bridgeOp is one thing an app may ask the parent to do on its behalf.
//
// Method and Path are fixed here rather than supplied by the app, which is the
// whole point: the app names an operation, not a URL.
type bridgeOp struct {
	Method string // GET or POST
	Path   string // fixed path, or a prefix when Suffix is true
	Suffix bool   // path is completed by an app-supplied, sanitised segment
	Query  bool   // app-supplied query parameters are appended
}

// bridgeOps is the whole surface an app can reach. It is the SDK's own
// documented API and nothing besides.
//
// Adding a row grants every app on the instance that capability, for every
// viewer who opens one. Weigh it as that, not as a convenience.
var bridgeOps = map[string]bridgeOp{
	// Reading what this instance knows. All public pages in JSON.
	"weather":       {Method: "GET", Path: "/weather", Query: true},
	"news":          {Method: "GET", Path: "/news", Query: true},
	"markets":       {Method: "GET", Path: "/markets", Query: true},
	"video":         {Method: "GET", Path: "/video", Query: true},
	"social":        {Method: "GET", Path: "/social", Query: true},
	"search":        {Method: "GET", Path: "/web", Query: true},
	"blog.list":     {Method: "GET", Path: "/blog", Query: true},
	"blog.read":     {Method: "GET", Path: "/blog/post", Query: true},
	"apps.list":     {Method: "GET", Path: "/apps", Query: true},
	"apps.read":     {Method: "GET", Path: "/apps/", Suffix: true},
	"places.search": {Method: "POST", Path: "/places/search"},
	"places.nearby": {Method: "POST", Path: "/places/nearby"},

	// Writing, and spending. Each of these already charges or rate-limits the
	// viewer through the central write gate; the app cannot reach anything the
	// person could not do themselves on the page.
	"blog.create":  {Method: "POST", Path: "/blog"},
	"chat":         {Method: "POST", Path: "/chat"},
	"agent":        {Method: "POST", Path: "/agent/run"},
	"catalogue":    {Method: "GET", Path: "/agent/run/catalogue"},
	"specialist":   {Method: "POST", Path: "/agent/run/catalogue"},
	"agent.stream": {Method: "POST", Path: "/agent"},

	// Who is looking. The session endpoint returns the account, not a
	// credential — an app knowing whose data it is showing is the point.
	"user": {Method: "GET", Path: "/session"},
}

// sdkProxyOps are the operations already proxied server-side under
// /apps/<slug>/sdk/<op>, where the caller is bound from the session and the
// app is named in the path. They were never the hole; they pass through.
var sdkProxyOps = map[string]bool{
	"learn": true, "ai": true, "store": true, "db": true, "fetch": true,
	"service": true, "services": true,
}

// bridgeTable is the op table as JSON for the parent-side script.
func bridgeTable() string {
	type op struct {
		Method string `json:"m"`
		Path   string `json:"p"`
		Suffix bool   `json:"s,omitempty"`
		Query  bool   `json:"q,omitempty"`
	}
	out := map[string]op{}
	for name, o := range bridgeOps {
		out[name] = op{o.Method, o.Path, o.Suffix, o.Query}
	}
	b, _ := json.Marshal(out)
	proxy := make([]string, 0, len(sdkProxyOps))
	for name := range sdkProxyOps {
		proxy = append(proxy, name)
	}
	p, _ := json.Marshal(proxy)
	return "var OPS=" + string(b) + ";var PROXY=" + string(p) + ";"
}

// sandboxCSP is the header that makes the app's own document an opaque origin.
//
// The iframe carries sandbox="allow-scripts" too, but an app URL can be opened
// directly, and then the attribute does not apply — the header re-applies it on
// the response itself. Both, for the same reason apps_run has both.
const sandboxCSP = "sandbox allow-scripts allow-forms allow-popups allow-modals; " +
	"default-src 'unsafe-inline' 'self' data: blob: https:; " +
	"script-src 'unsafe-inline' 'self'; style-src 'unsafe-inline' 'self'; " +
	"img-src 'self' data: blob: https:; connect-src 'none'"

// appShimJS is window.mu inside the sandbox: the same API, implemented by
// asking the parent instead of by fetching.
//
// connect-src 'none' above means the app cannot make network requests of its
// own even if it tries, so this is the only way out — and it goes through the
// op table.
const appShimJS = `<script>
(function(){
  var seq=0, waiting={};
  var channel=new MessageChannel(), connection=channel.port1;
  connection.onmessage=function(e){
    var m=e.data;
    if(!m||!waiting[m.id]) return;
    var w=waiting[m.id];
    if(m.mu==='event'){
      if(w.onEvent){try{w.onEvent(m.event)}catch(err){
        delete waiting[m.id]; clearTimeout(w.timer);
        connection.postMessage({mu:'cancel',id:m.id}); w.reject(err);
      }}
      return;
    }
    if(m.mu!=='reply') return;
    delete waiting[m.id]; clearTimeout(w.timer);
    if(m.error){ w.reject(new Error(m.error)); } else { w.resolve(m.result); }
  };
  connection.start();
  parent.postMessage({mu:'connect'},'*',[channel.port2]);
  function ask(op, args, onEvent){
    return new Promise(function(resolve,reject){
      var id=++seq; waiting[id]={resolve:resolve,reject:reject,onEvent:onEvent};
      connection.postMessage({mu:'call', id:id, op:op, args:args||{}});
      waiting[id].timer=setTimeout(function(){ if(waiting[id]){
        delete waiting[id]; connection.postMessage({mu:'cancel',id:id});
        reject(new Error('Connection timed out. The request may still be running; check your conversation before trying again.'));
      } }, (op==='agent.stream'||op==='specialist'||op==='showcase.submit')?360000:60000);
    });
  }
  function proxy(op,body){ return ask('sdk:'+op, body); }

  function catalogue(kind){
    return {
      list:async function(){var data=await ask('catalogue',{});return (data.entries||[]).filter(function(e){return e.kind===kind})},
      available:async function(slug){return (await this.list()).some(function(e){return e.slug===slug})},
      run:async function(slug,input){
        var result=await ask('specialist',{kind:kind,slug:slug,input:typeof input==='string'?input:JSON.stringify(input)});
        if(result.error||!result.result)throw Error(result.error||'Specialist unavailable');
        return result.result;
      }
    }
  }
  window.mu={
    locate:function(){return ask('location.once',{})},
    mapTile:function(z,x,y,style){return ask('maps.tile',{z:z,x:x,y:y,style:style||'world'})},
    agents:catalogue('agent'),workflows:catalogue('workflow'),
    pay:{open:function(key,request){return ask('pay.open',{key:key,request:request||''})}},
    service:function(n,m,a){return proxy('service',{service:n,method:m,args:a||{}})},
    submitShowcase:function(){return ask('showcase.submit',{})},
    services:function(){return proxy('services',{})},

    weather:function(o){return ask('weather',{query:{lat:o.lat,lon:o.lon,pollen:o.pollen?'1':''}})},
    news:function(){return ask('news',{})},
    markets:function(o){return ask('markets',{query:{category:(o&&o.category)||''}})},
    video:function(){return ask('video',{})},
    social:function(){return ask('social',{})},
    search:function(q){return ask('search',{query:{q:q}})},
    chat:function(p){return ask('chat',{body:{prompt:p}})},
    blog:{
      list:function(){return ask('blog.list',{})},
      read:function(id){return ask('blog.read',{query:{id:id}})},
      create:function(o){return ask('blog.create',{body:o})},
    },
    places:{
      search:function(o){return ask('places.search',{body:o})},
      nearby:function(o){return ask('places.nearby',{body:o})},
    },
    openJob:function(url){return ask('jobs.open',{url:url})},
    saveFile:function(name,blob){return ask('files.save',{name:name,blob:blob})},
    apps:{
      resolve:function(slug,params){return ask('apps.resolve',{slug:slug,params:params})},
      open:function(slug,params){return ask('apps.open',{slug:slug,params:params})},
      params:Object.fromEntries(Array.from(new URLSearchParams(location.search)).filter(function(p){return p[0].startsWith('mu.')}).map(function(p){return [p[0].slice(3),p[1]]})),
      list:function(){return ask('apps.list',{})},
      read:function(s){return ask('apps.read',{suffix:s})},
    },
    learn:function(question,age){return proxy('learn',{question:question,age:age||6})},
    ai:function(p,o){return proxy('ai',{prompt:p,options:o||{}}).then(function(j){return j.result||j})},
    agent:function(p){return ask('agent',{body:{prompt:p}}).then(function(j){return j.answer||j})},
    user:function(){return ask('user',{})},
    media:{play:function(id,options){return ask('media.play',{id:id,audio:!!(options&&options.audio),queue:options&&options.queue,title:options&&options.title})},recent:function(){return ask('media.recent',{})}},

    store:{
      set:function(k,v){return proxy('store',{op:'set',key:k,value:v})},
      get:function(k){return proxy('store',{op:'get',key:k}).then(function(j){return j.result})},
      del:function(k){return proxy('store',{op:'del',key:k})},
      keys:function(){return proxy('store',{op:'keys'}).then(function(j){return j.result})},
    },
    db:{
      create:function(c,d,o){return proxy('db',{op:'create',collection:c,data:d,public:!!(o&&o.public)}).then(function(j){return j.record})},
      get:function(c,id){return proxy('db',{op:'get',collection:c,id:id}).then(function(j){return j.record})},
      list:function(c,o){o=o||{};return proxy('db',{op:'list',collection:c,scope:o.scope||'mine',where:o.where||null,sort:o.sort||'',order:o.order||'desc',limit:o.limit||0}).then(function(j){return j.records||[]})},
      update:function(c,id,d,o){return proxy('db',{op:'update',collection:c,id:id,data:d,public:!!(o&&o.public)}).then(function(j){return j.record})},
      del:function(c,id){return proxy('db',{op:'delete',collection:c,id:id})},
    },
    web:{
      wikipedia:function(q){return ask('wikipedia.search',{query:q})},
      fetch:function(u,o){o=o||{};return proxy('fetch',{url:u,method:o.method||'GET',headers:o.headers||null,body:o.body||''})},
    },

    // mu.get and mu.post used to take any path on this origin, with the
    // viewer's cookies. They take an operation now. The old form is refused
    // loudly rather than silently doing nothing, because an app written
    // against it deserves to say why it stopped working.
    get:function(p){return Promise.reject(new Error(
      'mu.get(path) is gone: an app runs sandboxed and cannot call arbitrary endpoints. '+
      'Use the named API — mu.news(), mu.blog.list(), mu.db, mu.service(name, method, args).'))},
    post:function(p,b){return Promise.reject(new Error(
      'mu.post(path, body) is gone: an app runs sandboxed and cannot call arbitrary endpoints. '+
      'Use the named API — mu.blog.create(), mu.chat(), mu.db, mu.service(name, method, args).'))},

    errors:[],
    eval:function(code){
      try{var r=eval(code);return{ok:true,result:String(r)}}
      catch(e){return{ok:false,error:e.message}}
    },
  };
  // Opt-in streaming returns the final answer and conversation identifiers.
  // onEvent receives progress and text deltas; response is authoritative.
  mu.agent.stream=function(prompt,options){
    options=options||{};
    return ask('agent.stream',{body:{prompt:prompt,context_id:options.context_id||''}},options.onEvent);
  };
  // ── The web platform, over the same bridge ──────────────────────
  //
  // An app runs in an opaque origin, so localStorage throws and fetch is dead
  // — connect-src 'none'. Everything an app can do therefore had to be spelled
  // mu.something, and that is a real cost rather than a matter of taste: a
  // model has seen localStorage.setItem a billion times and mu.store.set never.
  // Every generated app paid for the difference, and the fix is not a longer
  // prompt.
  //
  // So the two names that matter are put back, implemented over the bridge that
  // was already there. An app written the ordinary way now works, and mu.*
  // stays as the shorthand for the things the web has no name for.

  // localStorage, answering synchronously because that is its contract.
  //
  // The values are already in the page: handleApp inlines this app's saved
  // store into the document before this script runs, so a read is a lookup in
  // a map rather than a round trip. Writes go both ways — into the map now, so
  // the next read is right, and to the server after, so a reload keeps it.
  (function(){
    var mem={}, seed=window.__muStore||{};
    try{ delete window.__muStore; }catch(e){ window.__muStore=undefined; }
    for(var k in seed){
      mem[k] = typeof seed[k]==='string' ? seed[k] : JSON.stringify(seed[k]);
    }
    function quiet(){}
    var saved={
      getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(mem,k)?mem[k]:null},
      setItem:function(k,v){k=String(k);mem[k]=String(v);mu.store.set(k,mem[k]).catch(quiet)},
      removeItem:function(k){k=String(k);delete mem[k];mu.store.del(k).catch(quiet)},
      clear:function(){for(var k in mem){mu.store.del(k).catch(quiet)}mem={}},
      key:function(i){var ks=Object.keys(mem);return i<ks.length?ks[i]:null},
    };
    Object.defineProperty(saved,'length',{get:function(){return Object.keys(mem).length}});

    // sessionStorage keeps nothing. It is the same shape and the same tab-only
    // promise it makes everywhere else, so it stays in memory rather than
    // quietly becoming permanent.
    var temp={}, session={
      getItem:function(k){k=String(k);return Object.prototype.hasOwnProperty.call(temp,k)?temp[k]:null},
      setItem:function(k,v){temp[String(k)]=String(v)},
      removeItem:function(k){delete temp[String(k)]},
      clear:function(){temp={}},
      key:function(i){var ks=Object.keys(temp);return i<ks.length?ks[i]:null},
    };
    Object.defineProperty(session,'length',{get:function(){return Object.keys(temp).length}});

    try{ Object.defineProperty(window,'localStorage',{value:saved,configurable:true}); }catch(e){}
    try{ Object.defineProperty(window,'sessionStorage',{value:session,configurable:true}); }catch(e){}
  })();

  // fetch, for this instance's API and nothing else.
  //
  // /api/v1/<service>/<method> is the door already built for callers who are
  // not trusted — it turns a path into a tool name and hands it to the same
  // ExecuteTool /mcp uses, with that door's auth and price gate. So this is not
  // the hole mu.get(path) was: it is not "any path on this origin with the
  // viewer's cookies", it is the one door designed to be pointed at.
  //
  // Anything else is refused in words rather than by hanging, because an app
  // that tried to reach an external API should be told why it cannot.
  (function(){
    var API=/^\/api\/v1\/([a-z0-9_-]+)\/([a-zA-Z0-9_]+)\/?$/;
    function answer(d){
      var body=JSON.stringify(d);
      return {ok:true,status:200,statusText:'OK',url:'',redirected:false,type:'basic',
        headers:{get:function(n){return String(n).toLowerCase()==='content-type'?'application/json':null}},
        json:function(){return Promise.resolve(d)},
        text:function(){return Promise.resolve(body)},
        clone:function(){return answer(d)}};
    }
    window.fetch=function(input,init){
      var url = typeof input==='string' ? input : (input && input.url) || '';
      var cut = String(url).split('#')[0].split('?');
      var m = API.exec(cut[0]);
      if(!m){
        return Promise.reject(new TypeError(
          'An app can only fetch this instance: /api/v1/<service>/<method>. '+
          'Anything else is blocked by the sandbox. mu.services() lists what is here.'));
      }
      var args={};
      if(cut[1]){
        cut[1].split('&').forEach(function(pair){
          if(!pair) return;
          var kv=pair.split('=');
          args[decodeURIComponent(kv[0])]=decodeURIComponent((kv[1]||'').replace(/\+/g,' '));
        });
      }
      init=init||{};
      if(init.body){ try{ var b=JSON.parse(init.body); for(var k in b){ args[k]=b[k]; } }catch(e){} }
      return mu.service(m[1],m[2],args).then(answer);
    };
  })();

  window.addEventListener('error',function(e){
    var name=e.error && e.error.name;
    var kind=['SyntaxError','ReferenceError','TypeError','RangeError'].includes(name)?name:'Error';
    connection.postMessage({mu:'diagnostic',kind:kind,line:e.lineno||0,column:e.colno||0});
  });
  window.addEventListener('unhandledrejection',function(){
    connection.postMessage({mu:'diagnostic',kind:'UnhandledRejection',line:0,column:0});
  });
  window.onerror=function(msg,src,line){mu.errors.push({type:'error',message:msg,source:src,line:line});};
  window.onunhandledrejection=function(e){mu.errors.push({type:'promise',message:String(e.reason)});};
})();
</script>`

// Guests have no account store. Keep values local to the sandbox document,
// including in raw Kids embeds that have no parent SDK bridge.
const guestStoreJS = `<script>
(function(){
  const values=new Map();
  mu.store={
    temporary:true,
    async get(k){return values.get(String(k))},
    async set(k,v){values.set(String(k),structuredClone(v))},
    async del(k){values.delete(String(k))},
    async keys(){return Array.from(values.keys())}
  };
})();
</script>`

// appSeedJS carries this app's saved values into the document.
//
// localStorage is synchronous and the bridge is not, and no amount of cleverness
// bridges that gap after the page has started: an app that reads a key in its
// first line cannot be made to wait for a postMessage. So the values are already
// there when the script runs, put in by the server that knows both the app and
// who is looking at it.
//
// Nothing at all for a signed-out reader or an app with nothing saved, and
// nothing past seedLimit either — a store that large is one an app should be
// reading through mu.db, and a megabyte of JSON in front of the document is a
// page that takes a second to parse.
func appSeedJS(slug, accountID string) string {
	if slug == "" || accountID == "" {
		return ""
	}
	store := loadStore(fmt.Sprintf("apps/%s/%s.json", slug, accountID))
	if len(store) == 0 {
		return ""
	}
	b, err := json.Marshal(store)
	if err != nil || len(b) > seedLimit {
		return ""
	}
	return `<script>window.__muStore=` + string(b) + `;</script>`
}

// seedLimit bounds what is inlined. The store allows a hundred keys of 64KB,
// which is six megabytes nobody wants in front of a page.
const seedLimit = 256 << 10

// appBridgeJS runs on the parent page — our origin, our code — and is the only
// thing that touches the session on an app's behalf.
func appBridgeJS(slug string, owner ...string) string {
	mediaOwner := "guest"
	if len(owner) > 0 && owner[0] != "" {
		mediaOwner = "account:" + owner[0]
	}
	return `<script>
(function(){
  ` + bridgeTable() + `
  var APP_PERMISSIONS=` + appPermissions() + `;
  var REPEATABLE_READS=` + repeatableServiceReads() + `;
  var PUBLIC_READS=` + publicServiceReads() + `;
  var SLUG=` + jsString(slug) + `;
  var MEDIA_OWNER=` + jsString(mediaOwner) + `;
  var frame=document.getElementById('app-frame');
  var j='application/json';
  var agentAllowed=false, savingFile=false;
  var agentRequests=new Set();
  var accessGeneration=0;
  var pageCSRF=csrf();
  var access=document.getElementById('app-agent-access');
  var revoke=document.getElementById('app-agent-revoke');
  function revokeAgent(){
    agentAllowed=false;
    tilePermission=null;
    cancelPermissions();
    accessGeneration++;jobLinks.clear();
    agentRequests.forEach(function(c){c.abort()});agentRequests.clear();
    if(access) access.hidden=true;
    cancelStreams();
  }
  if(revoke) revoke.addEventListener('click',revokeAgent);

  ` + appPermissionsJS + `
  ` + appAgentStreamJS + `

  function csrf(){
    // Privacy settings may deny cookie reads. Still launch the sandbox, but
    // never interpret an unreadable session as an unchanged empty token.
    try{var m=document.cookie.match(/(?:^|; )csrf_token=([^;]+)/);return m?decodeURIComponent(m[1]):'';}
    catch(e){return null;}
  }

  function reply(win,id,result,error){
    win.postMessage({mu:'reply',id:id,result:result,error:error}, '*');
  }

  function segment(s){ return String(s||'').replace(/[^a-zA-Z0-9_-]/g,''); }

  function query(q){
    if(!q) return '';
    var parts=[];
    for(var k in q){ if(q[k]!=='' && q[k]!=null){ parts.push(encodeURIComponent(k)+'='+encodeURIComponent(q[k])); } }
    return parts.length?('?'+parts.join('&')):'';
  }

  ` + appMediaBridgeJS + `
  ` + appWikipediaJS + `
  var wikipediaBusy=false;

  var reports=0;
  function diagnostic(m){
    var version=document.querySelector('meta[name="mu-diagnostic-version"]');
    if(!version||reports>=5||!pageCSRF||csrf()!==pageCSRF) return;
    if(!['Error','SyntaxError','ReferenceError','TypeError','RangeError','UnhandledRejection'].includes(m.kind))return;
    if(!Number.isInteger(m.line)||!Number.isInteger(m.column))return;
    reports++;
    fetch('/apps/'+encodeURIComponent(SLUG)+'/diagnostics',{method:'POST',
      headers:{'Content-Type':j,'X-CSRF-Token':pageCSRF},
      body:JSON.stringify({version:Number(version.content),kind:m.kind,line:m.line,column:m.column})
    }).catch(function(){});
  }
  var tilePermission,tilesInFlight=0;
  async function loadMapTile(m,target,args,port,generation,token){
    var z=args.z,x=args.x,y=args.y,style=args.style;
    if(!Number.isInteger(z)||z<1||z>19||!Number.isInteger(x)||!Number.isInteger(y)||
       x<0||y<0||x>=Math.pow(2,z)||y>=Math.pow(2,z)||(style!=='world'&&style!=='road')){
      reply(target,m.id,null,'Invalid map tile');return;
    }
    function current(){return connection===port&&accessGeneration===generation&&csrf()===token&&token===pageCSRF}
    if(!current()||MEDIA_OWNER==='guest'){reply(target,m.id,null,'Sign in to load new map tiles');return;}
    if(tilesInFlight>=96){reply(target,m.id,null,'Too many map requests');return;}
    tilesInFlight++;
    try{
      if(!tilePermission){
        tilePermission=requestPermission(m.id,'Allow '+SLUG+' to load map tiles?',
          'Use your map tile allowance while this app is open. You can revoke access above.',
          'Map images only','Allow for this page','maps.tile');
      }
      var pendingTileGrant=tilePermission;
      var allowed=await pendingTileGrant;
      if(tilePermission===pendingTileGrant)tilePermission=null;
      if(!allowed||!current())throw Error('Map access declined');
      var response=await fetch('/maps/tiles/'+style+'/'+z+'/'+x+'/'+y+'.png',{credentials:'same-origin',redirect:'error'});
      if(!response.ok||response.headers.get('Content-Type')!=='image/png')throw Error('Tile unavailable ('+response.status+')');
      var image=await response.blob();
      if(!current()||image.size>2097152)throw Error('Map tile unavailable');
      reply(target,m.id,image,null);
    }catch(err){reply(target,m.id,null,String(err))}
    finally{tilesInFlight--}
  }
  var connection,jobLinks=new Set();
  window.addEventListener('message', function(e){
    // A WindowProxy survives navigation. A MessagePort belongs to one
    // document, so its replacement must connect and revoke before any call.
    if(!frame||e.source!==frame.contentWindow) return;
    if(!e.data||e.data.mu!=='connect'||!e.ports||e.ports.length!==1) return;
    revokeAgent();
    if(mediaDialog)mediaDialog.close();
    if(connection) connection.close();
    var port=e.ports[0];connection=port;
    var target={postMessage:function(message){port.postMessage(message)}};
    port.onmessage=function(event){
      if(connection!==port) return;
      if(event.data&&event.data.mu==='diagnostic'){diagnostic(event.data);return;}
      handle(event.data,target);
    };
    port.start();
  });

  // Connect the host before an inline app script can send its one-shot MessagePort.
  if(frame&&frame.dataset&&frame.dataset.src){
    var source=new URL(frame.dataset.src,location.href);
    new URLSearchParams(location.search).forEach(function(value,key){
      if(/^mu[.][a-z][a-z0-9_]{0,31}$/.test(key)&&value.length<=256)source.searchParams.set(key,value);
    });
    frame.src=source.href;
  }

  async function handle(m,target){
    if(!m||(m.mu!=='call'&&m.mu!=='cancel')) return;
    if(m.mu==='cancel'){cancelPermissions(m.id);cancelStream(m.id);return;}
    var requestConnection=connection,requestCSRF=csrf(),requestGeneration=accessGeneration;

    var op=String(m.op||''), args=m.args||{};
    if(op==='files.save'){
      try{
        var formats={pdf:'application/pdf',txt:'text/plain',json:'application/json',csv:'text/csv',png:'image/png',jpg:'image/jpeg',webp:'image/webp',wav:'audio/wav',ics:'text/calendar',vtt:'text/vtt',srt:'text/plain',md:'text/plain'};
        var name=args.name, file=args.blob;
        var ext=typeof name==='string'&&name.match(/^[a-zA-Z0-9][a-zA-Z0-9_ -]{0,76}[.]([a-z0-9]{2,4})$/);
        if(!ext||!Object.hasOwn(formats,ext[1])||!(file instanceof Blob)||file.size>32*1024*1024)
          throw Error('Choose a supported file up to 32 MiB.');
        if(!navigator.userActivation?.isActive||savingFile)throw Error('Press Save to download one file at a time.');
        savingFile=true;
        try{
          var allow=await requestPermission(m.id,'Save '+name+'?',SLUG+' wants to download a file to this device.',file.size+' bytes','Save file');
          if(!allow||connection!==requestConnection||accessGeneration!==requestGeneration){reply(target,m.id,false,null);return;}
          var localFile=URL.createObjectURL(new Blob([file],{type:formats[ext[1]]}));
          var download=document.createElement('a');
          download.download=name;download.href=localFile;
          download.click();
          setTimeout(function(){URL.revokeObjectURL(localFile)},60000);
          reply(target,m.id,true,null);
        }finally{savingFile=false}
      }catch(err){reply(target,m.id,null,err.message)}
      return;
    }
    if(op==='apps.resolve'||op==='apps.open'){
      try{
        var opening=op==='apps.open';
        if(opening&&(!navigator.userActivation||!navigator.userActivation.isActive))
          throw Error('Open an app from a click or key press.');
        if(typeof args.slug!=='string'||!(/^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$/).test(args.slug)){
          reply(target,m.id,null,null);return;
        }
        var response=await fetch('/apps/-/resolve?slug='+encodeURIComponent(args.slug),{credentials:'omit',redirect:'error'});
        if(!response.ok)throw Error('App lookup failed.');
        var link=await response.json();
        if(!link){reply(target,m.id,null,null);return}
        if(!/^\/apps\/[a-z0-9-]+$/.test(link.url))throw Error('Invalid app link.');
        var params=new URLSearchParams();
        Object.entries(args.params||{}).forEach(function(pair){
          if(!/^[a-z][a-z0-9_]{0,31}$/.test(pair[0])||typeof pair[1]!=='string'||pair[1].length>256)
            throw Error('Invalid app parameters.');
          params.set('mu.'+pair[0],pair[1]);
        });
        if(params.toString().length>1024)throw Error('App link is too long.');
        if(params.size)link.url+='?'+params.toString();
        if(opening){
          if(connection!==requestConnection||!navigator.userActivation.isActive)throw Error('Click again to open the app.');
          location.assign(link.url);
        }
        reply(target,m.id,link,null);
      }catch(err){reply(target,m.id,null,err.message)}
      return;
    }
    if(pageCSRF===null||requestCSRF===null){
      revokeAgent();reply(target,m.id,null,'Cookies are unavailable. Allow cookies to use connected services.');return;
    }
    if(mediaRequest(op,args,target,m.id))return;
    if(op==='wikipedia.search'){
      if(wikipediaBusy){reply(target,m.id,null,'A Wikipedia search is already running.');return;}
      wikipediaBusy=true;
      wikipediaSearch(args.query).then(function(pages){reply(target,m.id,pages,null)},function(err){reply(target,m.id,null,err.message||'Wikipedia search failed.')}).finally(function(){wikipediaBusy=false});
      return;
    }
    // Only the trusted parent can grant account access. Agent access lasts
    // for this open page, never localStorage or a grant shared with other apps.
    // Read grants are scoped to a service method; writes still require approval.
    var agentOp=op==='agent'||op==='agent.stream';
    if(csrf()!==pageCSRF){revokeAgent();reply(target,m.id,null,'Your sign-in changed. Reload this app before continuing.');return;}
    // Keep job sites outside the opaque app frame. Only offer links returned
    // to this document by Web.Jobs, with a fresh host confirmation per visit.
    if(op==='jobs.open'){
      try{
        if(!navigator.userActivation?.isActive||!jobLinks.has(args.url))
          throw Error('Refresh the roles and select a listed job.');
        var jobURL=new URL(args.url);
        if(jobURL.protocol!=='https:'||jobURL.username||jobURL.password||jobURL.origin===location.origin)
          throw Error('Invalid job link.');
        var approved=await requestPermission(m.id,'Open job listing?', 'Continue to '+jobURL.host+' in a new tab?',jobURL.href,'Open listing');
        if(!approved||connection!==requestConnection||accessGeneration!==requestGeneration||csrf()!==requestCSRF||!navigator.userActivation.isActive){
          reply(target,m.id,false,null);return;
        }
        var jobLink=document.createElement('a');
        jobLink.href=jobURL.href;jobLink.target='_blank';jobLink.rel='noopener noreferrer';
        jobLink.click();
        reply(target,m.id,true,null);
      }catch(err){reply(target,m.id,null,err.message)}
      return;
    }
    if(op==='location.once'){
      function sameViewer(){return connection===requestConnection&&csrf()===requestCSRF&&accessGeneration===requestGeneration}
      if(!navigator.geolocation){reply(target,m.id,null,'Location unavailable');return;}
      var shared=await requestPermission(m.id,'Share your location with '+SLUG+'?',
        'This app will receive your current latitude and longitude once.','Current location','Share once');
      if(!shared||!sameViewer()){reply(target,m.id,null,'Location declined');return;}
      try{
        navigator.geolocation.getCurrentPosition(function(p){
          if(!sameViewer()){reply(target,m.id,null,'Permission changed');return;}
          reply(target,m.id,{lat:p.coords.latitude,lon:p.coords.longitude},null);
        },function(e){
          reply(target,m.id,null,e.code===1?'Location denied':e.code===3?'Location timed out':'Location unavailable');
        },{timeout:10000});
      }catch(err){reply(target,m.id,null,'Location unavailable');}
      return;
    }
    if(op==='maps.tile'){
      await loadMapTile(m,target,args,requestConnection,requestGeneration,requestCSRF);
      return;
    }
    // Only forward the exact fields used to determine consent. Do not
    // pass through duplicate case variants accepted by the JSON decoder.
    if(op==='sdk:service'){
      args={service:String(args.service||'').trim(),method:String(args.method||'').trim(),args:args.args||{}};
    }
    var publicRead=op==='sdk:service'&&PUBLIC_READS[String(args.service||'').toLowerCase()+'/'+String(args.method||'').toLowerCase()]===true;
    if(op==='sdk:learn'&&!await requestPermission(m.id,'Ask Micro together?','Ask a grown-up first. This question uses account credits and goes to the learning model, without private account data or tools.',String(args.question||'').slice(0,1000),'Send question')){reply(target,m.id,null,'Ask a grown-up before using online questions.');return;}
    if(op==='pay.open'){
      // Never accept price, payee or approval from the app, even with a page grant.
      function currentPayment(){return connection===requestConnection&&csrf()===requestCSRF&&accessGeneration===requestGeneration}
      async function openItem(quote){
        if(!currentPayment())throw new Error('Session changed. Reload this app.');
        var response=await fetch('/apps/'+encodeURIComponent(SLUG)+'/sdk/item',{
          method:'POST',headers:{'Content-Type':j,'Accept':j,'X-CSRF-Token':requestCSRF},
          body:JSON.stringify({key:args.key,request:args.request,quote:quote})});
        var value=await response.json();
        if(!response.ok)throw new Error(value.error||'Could not open item');
        if(!currentPayment())throw new Error('Session changed. Reload this app.');
        return value;
      }
      try{
        var item=await openItem('');
        if(item.quote){
          var terms=item.repeat?'This pays for one request. New requests cost extra.':'Pay once for this item. Reopening it is free.';
          if(!await requestPermission(m.id,'Pay '+item.price+' credits to '+SLUG+'?',item.title+' — '+terms,'Item key: '+args.key,'Pay '+item.price+' credits')){
            throw new Error('Payment cancelled');
          }
          item=await openItem(item.quote);
        }
        reply(target,m.id,item,null);
      }catch(err){reply(target,m.id,null,err.message)}
      return;
    }
    var serviceKey=String(args.service||'').toLowerCase()+'/'+String(args.method||'').toLowerCase();
    var readScope=op==='sdk:service'&&REPEATABLE_READS[serviceKey]===true?'service:'+serviceKey:'';
    var personal=op==='user'||(OPS[op]&&OPS[op].m==='POST')||(op==='sdk:service'&&!publicRead)||op==='sdk:ai'||op==='sdk:fetch';
    if(op==='specialist'){
      try{
        var catalog=await (await fetch('/agent/run/catalogue',{credentials:'omit',headers:{Accept:j}})).json();
        var chosen=catalog.entries.find(function(e){return e.slug===args.slug&&e.kind===args.kind});
        if(!chosen||typeof args.input!=='string'||!args.input.trim()||new TextEncoder().encode(args.input).length>12000)throw Error('Unavailable specialist or invalid input');
        var credits=chosen.calls*catalog.credits_per_call;
        args={body:{kind:chosen.kind,slug:chosen.slug,input:args.input,calls:chosen.calls,credits:credits}};
        if(!await requestPermission(m.id,'Run '+chosen.name+' for '+SLUG+'?',chosen.calls+' agent call(s), '+credits+' account credits in total. Completed steps may be charged even if a later step fails. Input goes to the model and the result goes to the app.',args.body.input,'Run once'))throw Error('Request declined');
      }catch(err){reply(target,m.id,null,err.message);return}
    }else if(op==='showcase.submit'){
      // Only the host can collect and approve this public entry. Discard
      // all iframe arguments, including service names and prefilled URLs.
      function currentEntry(){return connection===requestConnection&&csrf()===requestCSRF&&accessGeneration===requestGeneration}
      var result=await requestPermission(m.id,'Submit to Showcase','Your link will be public this week. Submit up to three apps a day. The limit resets at midnight UTC.','','Submit app','',async function(entry){
        if(!currentEntry())throw new Error('Sign-in changed. Reload Showcase.');
        var response=await fetch('/apps/'+encodeURIComponent(SLUG)+'/sdk/service',{
          method:'POST',headers:{'Content-Type':j,'Accept':j,'X-CSRF-Token':requestCSRF},
          body:JSON.stringify({service:'apps',method:'Submit',args:{slug:entry},anonymous:false})});
        var value=await response.json();
        if(!response.ok){
          var reason=value.error&&value.error.message||value.error||'Could not submit this app.';
          // RPC errors can arrive as a JSON string inside the error field.
          try{var rpc=JSON.parse(reason);reason=rpc.detail||rpc.message||reason;}catch{}
          throw new Error(reason);
        }
        return value;
      });
      if(!currentEntry()){reply(target,m.id,null,'Permission changed');return;}
      reply(target,m.id,result||null,result?null:'Submission cancelled');
      return;
    }else if(personal&&!(agentOp&&agentAllowed)){
      var detail=JSON.stringify(args);
      if(detail.length>16000){reply(target,m.id,null,'Request too large to review');return;}
      var title=agentOp?'Allow '+SLUG+' to use Micro?':'Allow '+SLUG+' to use '+(op==='sdk:service'?String(args.service||'')+'.'+String(args.method||''):op)+'?';
      var description=agentOp
        ? 'For this page, the app can ask Micro to use your private data, take actions and spend credits. Requests may go to your AI provider. You can revoke access above.'
        : readScope ? 'Allow repeated reads from this service method while this app is open. Results are shared with the app and requests may spend credits. Revoke access above at any time.'
        : 'The result will be shared with this app. This request may access account data, take actions or spend credits.';
      if(op==='sdk:service'&&APP_PERMISSIONS[serviceKey]){
        description=APP_PERMISSIONS[serviceKey]+' The result is shared with this app.';
      }
      if(!await requestPermission(m.id,title,description,detail,(agentOp||readScope)?'Allow for this page':'Allow request',readScope)){reply(target,m.id,null,'Request declined');return;}
      if(connection!==requestConnection||csrf()!==requestCSRF||accessGeneration!==requestGeneration){reply(target,m.id,null,'Your sign-in or app changed. Reload before continuing.');return;}
      if(agentOp){agentAllowed=true;if(access) access.hidden=false;}
    }
    // Permission waits are asynchronous: never execute against a replaced app/session.
    if(connection!==requestConnection||csrf()!==requestCSRF||accessGeneration!==requestGeneration){reply(target,m.id,null,'Your sign-in or app changed. Reload before continuing.');return;}

    // The server-side proxy: caller bound from the session, app named in the
    // path. These were never the problem.
    if(op.indexOf('sdk:')===0){
      var sub=op.slice(4);
      if(PROXY.indexOf(sub)<0){ reply(target,m.id,null,'unknown operation'); return; }
      fetch('/apps/'+encodeURIComponent(SLUG)+'/sdk/'+sub,{
        method:'POST',headers:{'Content-Type':j,'Accept':j,'X-CSRF-Token':csrf()},
        body:JSON.stringify(Object.assign({},args,op==='sdk:service'?{anonymous:publicRead}:{}))})
        .then(function(r){return r.json().then(function(d){if(!r.ok) throw new Error(d.error&&d.error.message||d.error||'Request failed');return d})})
        .then(function(d){
          if(connection!==requestConnection||csrf()!==requestCSRF||accessGeneration!==requestGeneration){reply(target,m.id,null,'Permission changed');return;}
          if(op==='sdk:service'&&serviceKey==='web/jobs'&&Array.isArray(d?.items)){
            for(var row of d.items){
              if(typeof row?.url!=='string')continue;
              jobLinks.add(row.url);
              if(jobLinks.size>200)jobLinks.delete(jobLinks.values().next().value);
            }
          }
          reply(target,m.id,d,null);
        })
        .catch(function(err){reply(target,m.id,null,String(err))});
      return;
    }

    var spec=OPS[op];
    if(!spec){ reply(target,m.id,null,'this app asked for something it is not allowed to do: '+op); return; }

    var path=spec.p;
    if(spec.s){ path=path+segment(args.suffix); }
    if(spec.q){ path=path+query(args.query); }

    var init={headers:{'Accept':j}};
    if(spec.m==='GET'&&op!=='user') init.credentials='omit';
    if(spec.m==='POST'){
      init.method='POST';
      init.headers['Content-Type']=j;
      init.headers['X-CSRF-Token']=agentOp?pageCSRF:csrf();
      init.body=JSON.stringify(args.body||{});
    }
    if(op==='agent.stream'){
      streamAgent(target,m.id,path,args.body||{},init);
      return;
    }
    var generation=accessGeneration, controller;
    if(agentOp||op==='specialist'){controller=new AbortController();agentRequests.add(controller);init.signal=controller.signal;}
    function current(){return !agentOp||generation===accessGeneration;}
    fetch(path,init)
      .then(function(r){return r.json().catch(function(){return {}})})
      .then(function(d){if(current()) reply(target,m.id,d,null)})
      .catch(function(err){if(current()) reply(target,m.id,null,String(err))})
      .finally(function(){if(controller) agentRequests.delete(controller)});
  }
})();
</script>`
}

// jsString quotes a Go string for embedding in JavaScript.
func jsString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// Reserve equal space on both sides, even when only one side has actions.
const appBarStyle = `<style>
nav.app-home-bar{--side:7rem;display:grid;grid-template-columns:var(--side) minmax(0,1fr) var(--side);gap:0;padding:0 8px}
.app-home-bar>div{display:flex;align-items:center;gap:4px;min-width:0}
.app-home-bar>div:last-child{justify-content:flex-end}
.app-home-bar .record-title{min-width:0;white-space:nowrap;text-overflow:ellipsis;overflow:hidden}
.app-home-bar div :is(a,button){display:inline-flex;align-items:center;justify-content:center;font-size:14px;font-weight:400;line-height:1.2;min-height:44px;min-width:0;padding:0 5px;margin:0;background:transparent;color:inherit;box-shadow:none;border:0;border-radius:0;text-decoration:none;cursor:pointer}
.app-home-bar div :is(a,button):hover{text-decoration:underline}
nav.app-home-bar:has(#device-install:not([hidden]),install:not([hidden])){--side:10rem}
@media(max-width:480px){
 nav.app-home-bar{--side:94px;padding-inline:4px}
 nav.app-home-bar:has(#device-install:not([hidden]),install:not([hidden])){--side:136px}
 .app-home-bar>div{gap:0}
 .app-home-bar div :is(a,button){font-size:13px;padding-inline:4px}
}
</style>`

// sandboxPage wraps an app in the frame that isolates it.
func sandboxPage(slug, title, owner, homeControl, head string) string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html class="app-frame-root"><head><meta charset="utf-8">`)
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">`)
	b.WriteString(head)
	b.WriteString(`<title>` + html.EscapeString(title) + `</title>`)
	// The white flash between the two documents.
	//
	// Opening an app is two paints and cannot be one: this page arrives first
	// and the app inside it arrives after, because inlining the app would put
	// untrusted HTML in this origin, which is the whole thing the frame exists
	// to prevent. What can go is the *colour* of that gap — it was a hard #fff,
	// so a reader in dark mode got a full-screen white flash on every app they
	// opened, which reads as the page breaking rather than as it loading.
	//
	// Canvas is the system background and color-scheme is what tells the
	// browser which one to use. Two words, no media query, and it follows the
	// reader rather than a guess made here.
	b.WriteString(`<link rel="stylesheet" href="/mu.css">`)

	b.WriteString(`</head><body class="app-frame-page">`)
	if homeControl != "" {
		b.WriteString(appBarStyle)
	}
	b.WriteString(homeControl)
	b.WriteString(`<div id="app-agent-access" class="access-notice section-actions" hidden><span>App permissions allowed for this page.</span><button id="app-agent-revoke" class="btn btn-quiet" type="button">Revoke access</button></div>`)
	b.WriteString(`<section id="app-permission" class="app-permission" role="region" aria-labelledby="app-permission-title" hidden><h2 id="app-permission-title"></h2><p id="app-permission-body"></p><label hidden id="showcase-field">App link or Micro slug<input id="showcase-entry" placeholder="https://example.com/my-app" maxlength="512" autocomplete="off" autocapitalize="none" spellcheck="false" style="display:block;width:100%;box-sizing:border-box;margin:8px 0"></label><p id="showcase-error" role="alert" hidden></p><details id="app-permission-details"><summary>Request details</summary><pre id="app-permission-detail"></pre></details><div class="form-actions"><button id="app-permission-allow" type="button">Allow request</button><button id="app-permission-cancel" type="button">Cancel</button></div></section>`)
	// The app itself, not /run. That word is retired — see embed.go — and the
	// document is at the app's own address with raw=1.
	b.WriteString(`<iframe id="app-frame" data-src="/apps/` + html.EscapeString(slug) +
		`?raw=1" title="` + html.EscapeString(title) + `" sandbox="allow-scripts allow-forms allow-popups allow-modals" ` +
		`allow="geolocation"></iframe>`)
	b.WriteString(app.RecentContext(owner) + app.RecentItem("app", title, "/apps/"+slug, "/apps/"+slug+"/icon.svg"))
	b.WriteString(`<script defer src="/mu.js?v=` + app.Version + `"></script>`)
	b.WriteString(appBridgeJS(slug, owner))
	b.WriteString(`</body></html>`)
	return b.String()
}
