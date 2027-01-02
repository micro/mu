if (typeof document === 'undefined') {
var APP_PREFIX = 'mu_';
var VERSION = 'v3-compact';
var CACHE_NAME = APP_PREFIX + VERSION;

var STATIC_CACHE = [
  '/mu.png',
  '/home.png',
  '/chat.png',
  '/mail.png',
  '/post.png',
  '/news.png',
  '/video.png',
  '/wallet.png',
  '/agent.svg',
  '/stream.svg',
  '/places.svg',
  '/weather.png',
  '/markets.svg',
  '/account.png',
  '/logout.png',
  '/icon-192.png',
  '/icon-512.png'
];

self.addEventListener('fetch', function (e) {
  const url = new URL(e.request.url);

  if (e.request.method !== 'GET') {
    return;
  }

  if (url.pathname.match(/\.(png|jpg|jpeg|gif|svg|ico)$/)) {
    e.respondWith(
      caches.match(e.request).then(cached => cached || fetch(e.request))
    );
  }
});

self.addEventListener('install', function (e) {
  e.waitUntil(
    caches.open(CACHE_NAME).then(function (cache) {
      return Promise.all(STATIC_CACHE.map(function (url) {
        return cache.add(url).catch(function () {});
      }));
    }).then(function () {
      return self.skipWaiting();
    }).catch(function () {
      return self.skipWaiting();
    })
  );
});

self.addEventListener('activate', function (e) {
  e.waitUntil(
    caches.keys().then(keys => {
      console.log('Clearing all old caches');
      return Promise.all(
        keys.map(key => {
          if (key.startsWith(APP_PREFIX) && key !== CACHE_NAME) {
            console.log('Deleting cache:', key);
            return caches.delete(key);
          }
        })
      );
    }).then(() => self.clients.claim())
  );
});

self.addEventListener('push', function (e) {
  var n = {}, why = '';
  try { n = e.data ? e.data.json() : {}; } catch (err) { why = 'the payload could not be read'; }
  if (!why && !n.title) why = 'the payload had no title';

  var title = (n.title || 'Notification unreadable');
  var body = why ? ('This device woke up but could not read it: ' + why + '.') : (n.body || '');
  var tag = n.tag || 'mu';

  e.waitUntil(
    self.registration.showNotification(title, {
      body: body,
      icon: '/icon-192.png',
      badge: '/icon-192.png',
      tag: tag,
      renotify: true,
      data: {url: n.url || '/inbox'}
    }).then(function () {
      return receipt(tag, !why, why);
    }, function (err) {
      return receipt(tag, false, 'showNotification failed: ' + (err && err.message ? err.message : 'unknown'));
    })
  );
});

function receipt(tag, shown, why) {
  try {
    return fetch('/notify/received', {
      method: 'POST',
      credentials: 'include',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify({tag: tag, shown: !!shown, why: why || ''})
    }).catch(function () {});
  } catch (err) { return Promise.resolve(); }
}

self.addEventListener('notificationclick', function (e) {
  e.notification.close();
  var url = (e.notification.data && e.notification.data.url) || '/inbox';
  e.waitUntil(
    self.clients.matchAll({type: 'window', includeUncontrolled: true}).then(function (all) {
      for (var i = 0; i < all.length; i++) {
        if (all[i].url.indexOf(self.registration.scope) === 0 && 'focus' in all[i]) {
          return all[i].navigate(url).then(function (client) {
            if (client) return client.focus();
            if (self.clients.openWindow) return self.clients.openWindow(url);
          });
        }
      }
      if (self.clients.openWindow) return self.clients.openWindow(url);
    })
  );
});

self.addEventListener('message', function (e) {
  if (!e.data || e.data.mu !== 'version') return;
  var reply = {mu: 'version', version: VERSION};
  if (e.ports && e.ports[0]) { e.ports[0].postMessage(reply); return; }
  if (e.source && e.source.postMessage) e.source.postMessage(reply);
});

} else {
function getCsrfToken() {
  var m = document.cookie.match('(?:^|; )csrf_token=([^;]*)');
  return m ? decodeURIComponent(m[1]) : '';
}

// All browser writes use the current session token, including pages left open
// across a deployment. Refresh before sending; never replay a mutation.
(function() {
  const nativeFetch = window.fetch.bind(window);
  window.fetch = async function(url, opts) {
    const request = new Request(url, opts);
    const write = !['GET','HEAD','OPTIONS'].includes(request.method);
    if (write && new URL(request.url).origin === location.origin && getCsrfToken()) {
      const session = await nativeFetch('/session', {credentials:'same-origin',cache:'no-store'});
      if (!session.ok) throw Error('Please reload the page and sign in again.');
      request.headers.set('X-CSRF-Token', getCsrfToken());
    }
    return nativeFetch(request);
  };
})();

// Refresh plain forms too: a page left open across a restart still has the
// old CSRF token. Keep the form and its content intact if verification fails.
const verifiedForms = new WeakSet();
const verifyingForms = new WeakSet();
document.addEventListener('submit', function(e) {
  const form = e.target;
  if (!form || form.tagName !== 'FORM') return;
  const submitter = e.submitter;
  const method = (submitter?.getAttribute('formmethod') || form.method || 'GET').toUpperCase();
  const action = submitter?.getAttribute('formaction') || form.action;
  if (method !== 'POST' || new URL(action, location.href).origin !== location.origin) return;
  // The capped public demo has its own origin and admission checks.
  if (form.matches('[data-app-chat], .app-directory-form')) return;
  if (form.matches('[data-demo-form]') && new URL(action, location.href).pathname === '/') return;
  // Sign-in and invitation forms must remain usable without a session.
  if (['/setup','/login','/signup','/request-invite','/invite','/forms/submit'].includes(new URL(action, location.href).pathname)) return;
  if (verifiedForms.has(form)) { verifiedForms.delete(form); return; }
  e.preventDefault();
  e.stopImmediatePropagation();
  if (verifyingForms.has(form)) return;
  if (form.dataset.confirm && !window.confirm(form.dataset.confirm)) return;
  verifyingForms.add(form);
  fetch('/session', {credentials:'same-origin', cache:'no-store'})
    .then(async response => {
      if (!response.ok) throw Error('Could not verify your session. Your edits are still here; try saving again.');
      const session = await response.json();
      if (!session.account || session.type === 'guest' || !getCsrfToken()) {
        throw Error('Your session has expired. Sign in again in another tab, then save here. Your edits have been kept.');
      }
      let input = form.querySelector('input[name="_csrf"]');
      if (!input) { input = document.createElement('input'); input.type = 'hidden'; input.name = '_csrf'; form.appendChild(input); }
      input.value = getCsrfToken();
      form.querySelector('[data-session-error]')?.remove();
      verifyingForms.delete(form);
      verifiedForms.add(form);
      form.requestSubmit(submitter || undefined);
      verifiedForms.delete(form);
    }).catch(error => {
      verifyingForms.delete(form);
      let note = form.querySelector('[data-session-error]');
      if (!note) { note = document.createElement('p'); note.dataset.sessionError = ''; note.className = 'note'; note.setAttribute('role', 'alert'); form.appendChild(note); }
      note.textContent = error.message || 'Could not verify your session. Your edits are still here; try again.';
    });
}, true);

function timeAgo(timestamp) {
  const now = Math.floor(Date.now() / 1000);
  const deltaMinutes = (now - timestamp) / 60;

  if (deltaMinutes <= 523440) { // less than 363 days
    return distanceOfTime(deltaMinutes) + ' ago';
  } else {
    const date = new Date(timestamp * 1000);
    return date.toLocaleDateString('en-GB', { day: 'numeric', month: 'short' });
  }
}

function distanceOfTime(minutes) {
  if (minutes < 1) {
    const secs = Math.max(1, Math.floor(minutes * 60));
    return secs === 1 ? '1 sec' : secs + ' secs';
  } else if (minutes < 2) {
    return '1 minute';
  } else if (minutes < 60) {
    return Math.floor(minutes) + ' minutes';
  } else if (minutes < 1440) {
    const hrs = Math.floor(minutes / 60);
    return hrs === 1 ? '1 hour' : hrs + ' hours';
  } else if (minutes < 2880) {
    return '1 day';
  } else if (minutes < 43800) {
    return Math.floor(minutes / 1440) + ' days';
  } else if (minutes < 87600) {
    return '1 month';
  } else {
    return Math.floor(minutes / 43800) + ' months';
  }
}

function updateTimestamps() {
  document.querySelectorAll('[data-timestamp]').forEach(el => {
    const timestamp = parseInt(el.dataset.timestamp);
    if (!isNaN(timestamp) && timestamp > 0) {
      el.textContent = timeAgo(timestamp);
    }
  });
}

if (document.readyState === 'loading') {
  document.addEventListener('DOMContentLoaded', function() {
    updateTimestamps();
    setInterval(updateTimestamps, 60000);
  });
} else {
  updateTimestamps();
  setInterval(updateTimestamps, 60000);
}

// Only Micro's trusted same-origin app shell can declare a size. The
// sandboxed document inside it remains opaque and cannot resize the host.
function fitConversationApp(frame) {
  if (!frame || !frame.matches || !frame.matches('iframe.conversation-app')) return;
  let size = '';
  try {
    const doc = frame.contentDocument;
    if (doc && doc.location.origin === location.origin &&
        doc.location.pathname.startsWith('/apps/') &&
        new URLSearchParams(doc.location.search).get('widget') === '1') {
      size = doc.querySelector('meta[name="mu-widget-size"]')?.content || '';
    }
  } catch (_) {}
  if (size === 'compact' || size === 'large') frame.dataset.size = size;
  else delete frame.dataset.size;
}
document.addEventListener('load', e => fitConversationApp(e.target), true);
document.querySelectorAll('iframe.conversation-app').forEach(fitConversationApp);

window.muConfirm=function(message){return Promise.resolve(window.confirm(message));};
function showToast(message, type = 'info', duration = 4000) {
  const existing = document.getElementById('mu-toast');
  if (existing) existing.remove();

  const toast = document.createElement('div');
  toast.id = 'mu-toast';
  toast.className = 'mu-toast mu-toast-' + type;
  toast.textContent = message;

  const close = document.createElement('span');
  close.textContent = '×';
  close.className = 'mu-toast-close';
  close.onclick = () => toast.remove();
  toast.appendChild(close);

  document.body.appendChild(toast);

  if (duration > 0) {
    setTimeout(() => {
      if (toast.parentNode) {
        toast.classList.add('mu-toast-hide');
        setTimeout(() => toast.remove(), 300);
      }
    }, duration);
  }
}

async function apiCall(url, options = {}) {
  const defaults = {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    credentials: 'same-origin'
  };

  const config = { ...defaults, ...options };
  if (options.body && typeof options.body === 'object') {
    config.body = JSON.stringify(options.body);
  }

  try {
    const response = await fetch(url, config);
    const data = await response.json();

    if (!response.ok) {
      const errorMsg = data.error || data.message || 'Request failed';
      showToast(errorMsg, 'error');
      return { ok: false, error: errorMsg, status: response.status };
    }

    return { ok: true, data, status: response.status };
  } catch (err) {
    const errorMsg = 'Network error - please try again';
    showToast(errorMsg, 'error');
    return { ok: false, error: errorMsg, status: 0 };
  }
}

}

if (typeof document !== "undefined") {

function microphoneIcon(){return '<svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" aria-hidden="true"><rect x="9" y="2" width="6" height="12" rx="3"/><path d="M5 10v2a7 7 0 0 0 14 0v-2M12 19v3M8 22h8"/></svg>';}
(()=>{
 const dialog=document.querySelector('dialog[data-ask-panel]');
 if(!dialog)return;
 const frame=dialog.querySelector('[data-ask-frame]');
 const header=document.querySelector('body>.page>header');
 const nav=document.querySelector('.runtime-navigation');
 const triggers=document.querySelectorAll('[data-ask-open]');
 const phone=matchMedia('(max-width:700px)');
 function fit(){
   if(!dialog.open)return;
   dialog.style.setProperty('--chat-top',(header?.offsetHeight||0)+'px');
   dialog.style.setProperty('--chat-bottom',(phone.matches&&nav?nav.offsetHeight:0)+'px');
 }
 const observer=new ResizeObserver(fit);
 if(header)observer.observe(header);
 if(nav)observer.observe(nav);
 phone.addEventListener('change',fit);
 let opener,stale=false;
 const inline=document.querySelector('[data-home-prompt] #command-form');
 inline?.addEventListener('message-accepted',()=>{stale=true;});
 function notify(){
   frame.contentWindow?.postMessage({type:'mu-root-visibility',visible:dialog.open},location.origin);
 }
 function focusComposer(){
   if(!dialog.open)return;
   const input=frame.contentDocument?.querySelector('#command-input');
   if(!input)return;
   input.focus({preventScroll:true});
 }
 function open(trigger){
   if(dialog.open)return;
   opener=trigger;
   inline?.querySelector('.dictation-button[aria-pressed="true"]')?.click();
   dialog.hidden=false;
   dialog.show();
   fit();
   triggers.forEach(el=>el.setAttribute('aria-expanded','true'));
   if(stale||!frame.hasAttribute('src')){stale=false;dialog.setAttribute('data-loading','');frame.src='/agent?view=root';}
   else {notify();focusComposer();}
 }
 function close(restore=true){
   if(!dialog.open)return;
   triggers.forEach(el=>el.setAttribute('aria-expanded','false'));
   frame.contentDocument?.querySelector('.dictation-button[aria-pressed="true"]')?.click();
   // Capture the visible offset before display:none collapses the frame.
   frame.contentDocument?.dispatchEvent(new Event('mu-before-hide'));
   dialog.close();
   dialog.hidden=true;
   notify();
   if(restore)opener?.focus({preventScroll:true});
 }
 frame.addEventListener('load',()=>{
   if(!frame.hasAttribute('src'))return;
   notify();
   requestAnimationFrame(()=>{dialog.removeAttribute('data-loading');focusComposer();});
 });
 triggers.forEach(trigger=>trigger.addEventListener('click',()=>dialog.open?close():open(trigger)));
 dialog.querySelector('[data-ask-close]').addEventListener('click',close);
 dialog.addEventListener('cancel',event=>{event.preventDefault();close();});
 document.addEventListener('keydown',event=>{
   if(dialog.open&&event.key==='Escape'){event.preventDefault();close();}
 });
 document.addEventListener('click',event=>{
   if(dialog.open&&!dialog.contains(event.target)&&!event.target.closest('[data-ask-open]'))close(false);
 });
 window.addEventListener('message',event=>{
   if(event.origin!==location.origin||event.source!==frame.contentWindow)return;
   if(event.data?.type==='mu-root-close')close();
   if(event.data?.type==='mu-answer')document.dispatchEvent(new Event('mu:answer'));
 });
})();

// Drafts stay in this tab, scoped to the account and conversation, until accepted.
(()=>{'use strict';
 const form=document.querySelector('#command-form');
 const input=document.querySelector('#command-input');
 if(!form||!input)return;
 const guestKey='micro-message-draft',ttl=24*60*60*1000;
 const home=!!document.querySelector('[data-home-workspace]'),thread=home?'':form.dataset.thread||'';
 let key='micro-message-draft:'+JSON.stringify([form.dataset.account,thread||form.dataset.agent||'']);
 function read(k){try{const d=JSON.parse(sessionStorage.getItem(k)||'null');if(d&&typeof d.text==='string'&&d.text.length<=8000&&Number.isFinite(d.at)&&Date.now()-d.at>=0&&Date.now()-d.at<ttl)return d.text;sessionStorage.removeItem(k);}catch{}return '';}
 function save(){try{if(input.value)sessionStorage.setItem(key,JSON.stringify({text:input.value,at:Date.now()}));else sessionStorage.removeItem(key);return true;}catch{return false;}}
 const draft=read(key)||((!thread||form.dataset.root==='true')?read(guestKey):'');
 if(draft&&!input.value){input.value=draft;save();document.querySelector('#status').textContent='Your message is ready to send.';try{sessionStorage.removeItem(guestKey);}catch{}}
 input.addEventListener('input',save);
 if(form){
  form.addEventListener('submit',()=>{if(!document.querySelector('#send').disabled)save();});
  form.addEventListener('thread-leaving',save);
  form.addEventListener('thread-changed',event=>{key='micro-message-draft:'+JSON.stringify([form.dataset.account,event.detail.thread||form.dataset.agent||'']);input.value=read(key);});
  form.addEventListener('message-accepted',()=>{try{sessionStorage.removeItem(key);}catch{}key='micro-message-draft:'+JSON.stringify([form.dataset.account,(home?'':form.dataset.thread)||form.dataset.agent||'']);if(input.value)save();});
 }
})();

async function failure(response){try{const j=await response.json();return typeof j.error==='string'?j.error:(j.error?.message||'Request failed.');}catch{return 'Request failed ('+response.status+').';}}

(()=>{
// Track the visible height when mobile keyboards resize only the visual viewport.
if(window.visualViewport){
 const viewport=window.visualViewport;
 const fitWorkspace=()=>{if(viewport.scale===1){document.body.style.setProperty('--workspace-height',viewport.height+'px');document.body.classList.toggle('keyboard-open',innerHeight-viewport.height>120 && /^(INPUT|TEXTAREA)$/.test(document.activeElement?.tagName||''));}};
 viewport.addEventListener('resize',fitWorkspace);
 window.addEventListener('resize',fitWorkspace);
 fitWorkspace();
}
})();

// CSS caps the box at half the visible viewport. Measure again after wrapping
// changes, including when a hidden conversation frame becomes visible.
function fitComposer(input){
 const resize=()=>{
  if(!input.clientWidth)return;
  input.style.height='auto';
  input.style.height=input.scrollHeight+'px';
 };
 input.addEventListener('input',resize);
 window.addEventListener('resize',resize);
 window.visualViewport?.addEventListener('resize',resize);
 input.addEventListener('focus',resize);
 resize();
 return resize;
}

// Command surface
(()=>{'use strict';
const form=document.querySelector('#command-form'),input=document.querySelector('#command-input'),log=document.querySelector('#responses'),send=document.querySelector('#send'),status=document.querySelector('#status');
if(!form)return;
const conversation=form.closest('.conversation');
const inline=!!form.closest('[data-home-prompt]');
const root=form.dataset.root==='true'||inline;
let panelVisible=true;
let resumePanel=null;
if(root&&!inline){
 window.addEventListener('message',e=>{if(e.origin===location.origin&&e.source===window.parent&&e.data?.type==='mu-root-visibility'){panelVisible=e.data.visible===true;if(panelVisible)requestAnimationFrame(restorePosition);if(panelVisible&&resumePanel){resumePanel();resumePanel=null;}}});
 window.addEventListener('keydown',e=>{if(e.key==='Escape'){e.preventDefault();window.parent.postMessage({type:'mu-root-close'},location.origin);}});
 const scrollKey='micro-reading:'+JSON.stringify([form.dataset.account,form.dataset.thread]);
 let top=null,ready=false;
 try{const saved=sessionStorage.getItem(scrollKey);if(saved!==null&&Number.isFinite(+saved))top=+saved;}catch{}
 function savePosition(){
   if(!ready||!panelVisible||!log.clientHeight)return;
   top=log.scrollHeight-log.clientHeight-log.scrollTop<=12?null:log.scrollTop;
   try{if(top===null)sessionStorage.removeItem(scrollKey);else sessionStorage.setItem(scrollKey,String(top));}catch{}
 }
 function restorePosition(){
   if(!panelVisible||!log.clientHeight)return;
   log.scrollTop=top??log.scrollHeight;
   ready=true;
   form.dataset.scrollReady='true';
 }
 document.addEventListener('mu-before-hide',savePosition);
 log.addEventListener('scroll',savePosition);
 window.addEventListener('pagehide',savePosition);
 new ResizeObserver(restorePosition).observe(log);
 requestAnimationFrame(restorePosition);
 // Only send a known workspace area, never a URL, page text or object ID.
 function currentRoom(){
   try{
     const page=window.parent.location;
     const area=page.pathname.split('/')[1]||'home';
     if(area==='home'&&new URLSearchParams(page.search).get('view')==='library')return 'library';
     if(area==='home'&&new URLSearchParams(page.search).get('view')==='feed')return 'feed';
     if(area==='home'&&new URLSearchParams(page.search).get('view')==='apps')return 'apps';
     if(['home','feed','inbox','mail','work','studio','apps','agents','agent','services','account','admin'].includes(area))return area;
     const directory=window.parent.document.querySelector('[data-recent-services]');
     if(directory && JSON.parse(directory.textContent).some(s=>s.url==='/'+area))return area;
   }catch{}
 }
 const area=currentRoom();
 const bar=window.parent.document.querySelector('[data-ask-panel] .ask-panel-header');
 if(area&&bar){
   bar.querySelector('[data-room-toggle]')?.remove();
   const toggle=document.createElement('button');
   toggle.type='button';
   toggle.dataset.roomToggle='';
   const label=area[0].toUpperCase()+area.slice(1);
   function setRoom(enabled){
     toggle.textContent=enabled?label+' ×':'Add '+label;
     toggle.setAttribute('aria-pressed',String(enabled));
     toggle.setAttribute('aria-label','Share current area with Micro, '+label);
     form.currentRoom=()=>enabled?area:undefined;
     form.inboxSelection=()=>{
       if(!enabled||area!=='inbox'||!window.parent.document.querySelector('[data-inbox-watch]'))return;
       return new URLSearchParams(window.parent.location.search).get('id')||undefined;
     };
   }
   toggle.onclick=()=>setRoom(toggle.getAttribute('aria-pressed')!=='true');
   setRoom(true);
   bar.querySelector('[data-ask-close]')?.before(toggle);
 }
}

const sizeInput=fitComposer(input);
if(inline){
 form.currentRoom=()=>form.closest('[data-studio-project]')?'studio':'home';
 const card=form.closest('[data-home-prompt]');
 const update=card.querySelector('[data-ask-update]');
 const exchange=card.querySelector('.home-exchange');
 const content=exchange.firstElementChild;
 const initialPlaceholder=input.placeholder;
 let dismissed=true;exchange.inert=true;
 function resizeExchange(){
   exchange.style.height=(dismissed?0:content.scrollHeight)+'px';
 }
 new ResizeObserver(resizeExchange).observe(content);
 function dismiss(){
   dismissed=true;
   input.placeholder=initialPlaceholder;
   exchange.inert=true;
   resizeExchange();

   card.querySelector('[data-ask-update]')?.focus({preventScroll:true});
 }
 card.querySelector('[data-dismiss-answer]').addEventListener('click',dismiss);
 update?.addEventListener('click',()=>{
   if(!input.value){input.value=update.dataset.askUpdate;input.dispatchEvent(new Event('input',{bubbles:true}));}
   input.focus();
 });
 card.addEventListener('keydown',e=>{if(e.key==='Escape'&&log.childElementCount)dismiss();});
 form.addEventListener('submit',()=>{
   if(!input.value.trim())return;
   if(dismissed&&!busy)log.replaceChildren();
   dismissed=false;exchange.inert=false;input.placeholder='Reply to '+(form.dataset.agentName||'Micro')+'…';
   requestAnimationFrame(resizeExchange);
   if(matchMedia('(max-width:700px)').matches)input.blur();
 });
}

function anchorQuestion(){
 if(inline)return;
 const questions=log.querySelectorAll('.request'),question=questions[questions.length-1];
 if(root){log.scrollTop=log.scrollHeight;return;}
 log.scrollTo({top:question?log.scrollTop+question.getBoundingClientRect().top-log.getBoundingClientRect().top-log.clientTop:0,behavior:'instant'});
}
if(!root&&conversation.classList.contains('is-active'))requestAnimationFrame(anchorQuestion);
const home=document.querySelector('[data-home-workspace]');
let busy=0,thread=form.dataset.thread||'';
let viewVersion=0,navigationVersion=0,navigating=false,submission=null,currentURL=location.pathname+location.search;
const scrollPositions=new Map();
function remember(title){
 if(!thread)return;
 form.dataset.thread=thread;
 const chatURL=(form.dataset.path||'/')+'?session='+encodeURIComponent(thread);
 if(root){
  // The panel has its own document; never change the underlying page URL.
 }else if(home){
  history.replaceState(null,'','/home?ask='+encodeURIComponent(thread));
 }else history.replaceState(null,'',chatURL);
 currentURL=location.pathname+location.search;
 const savedForm=conversation.querySelector('[data-save-conversation]');if(savedForm){savedForm.elements.id.value=thread;savedForm.elements.return.value=currentURL;savedForm.hidden=false;}
 if(!root)document.querySelectorAll('.runtime-navigation a').forEach(a=>{if(a.getAttribute('href')===(document.querySelector('[data-home-workspace]')?'/home':'/agents'))a.setAttribute('aria-current','page');else a.removeAttribute('aria-current');});
 if(!home&&!root){
  let heading=conversation.querySelector('.assistant-thread-title');
  if(!heading){heading=document.createElement('h1');heading.className='assistant-thread-title';log.before(heading);}
  heading.replaceChildren();const titleButton=document.createElement('button');titleButton.type='button';titleButton.dataset.editThread='';titleButton.title='Rename thread';titleButton.textContent=title||'Thread';heading.append(titleButton);
 }
 if(!root){let activity=conversation.querySelector('[data-conversation-activity]');if(!activity){activity=document.createElement('div');activity.setAttribute('aria-live','polite');log.before(activity);}activity.dataset.conversationActivity='/agent?view=activity-status&thread='+encodeURIComponent(thread);}
  document.dispatchEvent(new CustomEvent('mu:recent-thread',{detail:{url:(form.dataset.path||'/agent/micro')+'?session='+encodeURIComponent(thread),title:title||'Thread'}}));
  document.dispatchEvent(new Event('mu:conversation'));

}
conversation.addEventListener('click',event=>{
 const button=event.target.closest('[data-edit-thread]');if(!button||!thread)return;
 const heading=button.parentElement,original=button.textContent,version=viewVersion,target=thread;
 const editor=document.createElement('form');editor.className='thread-title-editor';
 const field=document.createElement('input');field.value=original;field.maxLength=160;field.required=true;field.setAttribute('aria-label','Thread title');
 const save=document.createElement('button');save.type='submit';save.textContent='Save';
 const cancel=document.createElement('button');cancel.type='button';cancel.textContent='Cancel';
 const restore=()=>{if(heading.isConnected)heading.replaceChildren(button);};
 cancel.addEventListener('click',restore);field.addEventListener('keydown',e=>{if(e.key==='Escape'){e.preventDefault();restore();}});
 editor.append(field,save,cancel);heading.replaceChildren(editor);field.focus();field.select();
 editor.addEventListener('submit',async e=>{
  e.preventDefault();const title=field.value.trim();if(!title)return;save.disabled=true;
  try{const response=await fetch('/agent/title',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({action:'rename-thread',thread:target,title,_csrf:decodeURIComponent((document.cookie.match(/(?:^|; )csrf_token=([^;]+)/)||[])[1]||'')})});
   if(!response.ok)throw Error('Could not save the title. Try again.');
   const data=await response.json();if(version===viewVersion){remember(data.title);status.textContent='';}
  }catch(error){if(version===viewVersion)status.textContent=error.message;}
  finally{save.disabled=false;}
 });
});
let receipt=null;
function receiptKey(){return 'micro-message-receipt:'+JSON.stringify([form.dataset.account,form.dataset.agent||'',thread]);}
function savedReceipt(key){try{const r=JSON.parse(sessionStorage.getItem(key)||'null');if(r&&typeof r.id==='string'&&r.id.length>=16&&r.id.length<=128&&typeof r.text==='string'&&r.text.length<=8000&&r.thread===thread&&Number.isFinite(r.at)&&Date.now()-r.at>=0&&Date.now()-r.at<86400000)return r;sessionStorage.removeItem(key);}catch{}return null;}

// A visible reply is read only through the last rendered message.
async function acknowledgeReply(answer,id,reviewed){
 if(!reviewed||document.hidden||!panelVisible||!answer.isConnected||answer.closest('[inert]'))return;
 const box=answer.getBoundingClientRect();
 if(!box.height||box.bottom<=0||box.top>=innerHeight)return;
 const body=new URLSearchParams({action:'mark_read',scope:'selected',id,reviewed});
 try{
   await fetch('/inbox',{method:'POST',body,credentials:'same-origin',redirect:'manual',headers:{'X-CSRF-Token':decodeURIComponent((document.cookie.match(/(?:^|; )csrf_token=([^;]+)/)||[])[1]||'')},signal:AbortSignal.timeout(3000)});
 }catch{} // Leave the reply unread if the acknowledgement cannot be delivered.
}
async function waitForAnswer(answer,messageID,version=viewVersion,targetThread=thread){
 const started=Date.now();let failures=0;
 while(version===viewVersion){
  if(!panelVisible)await new Promise(resolve=>{resumePanel=resolve;});
  if(version!==viewVersion)return;
  let result=null;
  if(panelVisible&&!document.hidden&&navigator.onLine){
   let response;
   try{
    response=await fetch('/agent/pending?thread='+encodeURIComponent(targetThread)+(messageID?'&message='+encodeURIComponent(messageID):''),{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(15000)});
    if(response?.ok&&!response.redirected)result=await response.json();
   }catch(error){result=null;if([400,401,403,404].includes(error.status))throw error;}
   if(version!==viewVersion)return;
   if(response&&response.status===404)throw Error('Conversation not found.');
   if(response&&(response.status===401||response.status===403||response.redirected))throw Error('Sign in again to continue.');
   if(result){
    failures=0;
    if(!result.waiting){if(result.error)throw Error(result.error);answer.innerHTML=result.answer_html||'';
      if(root&&result.reviewed){
        await acknowledgeReply(answer,targetThread,result.reviewed);
        if(inline)document.dispatchEvent(new Event('mu:answer'));
        else window.parent.postMessage({type:'mu-answer'},location.origin);
      }
      return;}
    const steps=Array.isArray(result.steps)?result.steps:[];
    const active=steps.filter(step=>step.status==='running').map(step=>step.label).filter(Boolean);
    const latest=steps[steps.length-1];
    answer.textContent=active.length?active.join(' · '):latest?.label?latest.label+' — finished. Preparing reply…':result.status||'Working…';
   }else {failures++;answer.textContent='Reconnecting…';}
  }
  // Retry a transient disconnect promptly. Back off on persistent failures.
  const elapsed=Date.now()-started;
  const delay = failures === 0 ? (root&&elapsed<500?350:root&&elapsed<1800?750:muPollDelay(started,3000)) :
    failures === 1 ? 1000 : Math.min(60000 * 2 ** (failures - 2), 300000);
  await muPollWait(delay);
 }
}
async function assistant(command,answer,version){
 const room=form.currentRoom?.(),inboxID=form.inboxSelection?.();
 let project;
 if(room==='studio'){
   try{project=(inline?document:window.parent.document).querySelector('[data-studio-project]')?.dataset.studioProject;}catch{}
 }
 const previous=submission;
 // Serialize acceptance only. Each response is polled by its own receipt.
 const accepted=submission=(async()=>{
 if(previous)await previous;
 if(version!==viewVersion)throw Error('Conversation changed.');


 const key=receiptKey();
 if(!receipt||receipt.text!==command||receipt.thread!==thread)receipt=savedReceipt(key);
 if(!receipt||receipt.text!==command||receipt.thread!==thread)receipt={text:command,thread,id:crypto.randomUUID(),at:Date.now(),room,inboxID,project};
 try{sessionStorage.setItem(key,JSON.stringify(receipt));}catch{}
 const pendingReceipt=receipt;
  const response=await fetch('/agent',{method:'POST',credentials:'same-origin',signal:AbortSignal.timeout(15000),headers:{'Content-Type':'application/json',Accept:'application/vnd.micro.queued+json','X-CSRF-Token':decodeURIComponent((document.cookie.match(/(?:^|; )csrf_token=([^;]+)/)||[])[1]||'')},body:JSON.stringify({prompt:command,context:pendingReceipt.room?{room:pendingReceipt.room,inbox_id:pendingReceipt.inboxID,project:pendingReceipt.project}:undefined,context_id:pendingReceipt.thread,agent:form.dataset.agent||'',message_id:pendingReceipt.id})});
  if(!response.ok)throw Error(await failure(response));
  const result=await response.json();thread=result.thread;remember(result.title);receipt=null;try{sessionStorage.removeItem(key);}catch{}form.dispatchEvent(new Event('message-accepted'));
 return pendingReceipt;
 })();
 let pendingReceipt;
 try{pendingReceipt=await accepted;}finally{if(submission===accepted)submission=null;}
 if(version!==viewVersion)return;
 status.textContent='';
 await waitForAnswer(answer,pendingReceipt.id,version,thread);
}
function byline(name){const row=document.createElement('div');row.className='ib-from metadata-row';const who=document.createElement('span');who.className='ib-who-l';who.textContent=name;const at=document.createElement('time');at.className='ib-at';const now=new Date();at.dateTime=now.toISOString();at.title=now.toLocaleString();at.textContent=now.toLocaleTimeString([],{hour:'2-digit',minute:'2-digit'});row.append(who,at);return row;}
async function run(command){
 if(navigating||!command.trim())return;busy++;status.textContent='';input.value='';
 // Home keeps using the same thread for each turn.
 const version=viewVersion,first=!conversation.classList.contains('is-active');sizeInput();
 if(first){conversation.classList.add('is-active');if(!document.querySelector('[data-home-workspace]')&&document.querySelector('[data-home-overview]')){document.querySelectorAll('[data-home-overview]').forEach(el=>el.remove());document.querySelector('#page-title')?.remove();document.body.classList.replace('document-page','command-page');document.title='Micro';}}
 const question=document.createElement('section');question.className='turn';const q=document.createElement('div');q.className='request';
 const message=document.createElement('div');message.className='message-body';message.textContent=command;q.append(byline('You'),message);question.append(q);
 const turn=document.createElement('section');turn.className='turn';
 const response=document.createElement('div');response.className='answer';response.append(byline(form.dataset.agentName||'Micro'));const answer=document.createElement('div');answer.className='message-body';answer.setAttribute('aria-live','polite');answer.textContent='Working…';response.append(answer);turn.append(response);log.append(question,turn);
 requestAnimationFrame(anchorQuestion);
 try{await assistant(command,answer,version);if(version===viewVersion)status.textContent='';}catch(error){if(version===viewVersion){answer.textContent=error.message;answer.classList.add('error');status.textContent='Message not confirmed.';if(receipt?.text===command&&!input.value)input.value=command;}}finally{if(version===viewVersion){busy--;sizeInput();}}
}
function resumePending(){
if(thread&&form.dataset.pending==='true'){
 const version=viewVersion;
 busy++;status.textContent='';
 const response=document.createElement('div');response.className='answer';response.append(byline(form.dataset.agentName||'Micro'));
 const answer=document.createElement('div');answer.className='message-body';answer.setAttribute('aria-live','polite');answer.textContent='Working…';response.append(answer);
 const turn=document.createElement('section');turn.className='turn';turn.append(response);log.append(turn);
 waitForAnswer(answer,undefined,version,thread).then(()=>{if(version===viewVersion)status.textContent='';}).catch(error=>{if(version===viewVersion){answer.textContent=error.message;answer.classList.add('error');status.textContent='';}}).finally(()=>{if(version===viewVersion){busy--;}});
}
}
resumePending();
// Background outputs append to the originating conversation without replacing
// interactive widgets, selection, or the draft being composed.
let deliveryPolling=false;
async function checkDeliveries(){
 if(deliveryPolling||busy||navigating||!thread||!panelVisible||document.hidden||!navigator.onLine)return;
 const activity=conversation.querySelector('[data-conversation-activity]'),expected=JSON.parse(activity?.dataset.deliveries||'[]');
 const observed=new Set(Array.from(log.querySelectorAll('[data-delivery-id]')).map(n=>n.dataset.deliveryId));
 if(!log.querySelector("[data-build-id]")&&activity?.dataset.workPending!=='true'&&!expected.some(id=>!observed.has(id)))return;
 const version=viewVersion,target=thread;deliveryPolling=true;
 try{
  const response=await fetch((form.dataset.path||'/')+'?session='+encodeURIComponent(target),{credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'},signal:AbortSignal.timeout(15000)});
  if(!response.ok||response.redirected)throw Error('Delivery refresh failed');
  const page=new DOMParser().parseFromString(await response.text(),'text/html');
  if(version!==viewVersion||busy||navigating||page.querySelector('#command-form')?.dataset.account!==form.dataset.account)return;
  const seen=new Set(Array.from(log.querySelectorAll('[data-delivery-id]')).map(n=>n.dataset.deliveryId));
  const position=log.scrollTop;
  for(const node of page.querySelectorAll('#responses > [data-delivery-id]')){
   if(!seen.has(node.dataset.deliveryId))log.append(node);
   const id=node.dataset.deliveryId.replace(/^app-build:/,'');
   for(const pending of log.querySelectorAll('[data-build-id]'))if(pending.dataset.buildId===id)pending.remove();
  }
  log.scrollTop=position;
  return 5000;
 }finally{deliveryPolling=false;}
}
if(!root){
 const updateDeliveries=muPoll(checkDeliveries,5000);
 document.addEventListener('mu:activity',updateDeliveries);
 document.addEventListener('mu:conversation',updateDeliveries);
}
async function navigateThread(url,push=true){
 const navigation=++navigationVersion;
 navigating=true;send.disabled=true;
 try{
  if(submission&&!focusedClient())try{await submission;}catch{}
  if(navigation!==navigationVersion)return;
  const response=await fetch(url.pathname+url.search,{credentials:'same-origin',cache:'no-store',headers:{Accept:'text/html'},signal:AbortSignal.timeout(15000)});
  if(!response.ok||response.redirected)throw Error('Could not open the conversation. Try again.');
  const page=new DOMParser().parseFromString(await response.text(),'text/html');
  if(navigation!==navigationVersion)return;
  const nextForm=page.querySelector('#command-form'),nextLog=page.querySelector('#responses');
  if(!nextForm||!nextLog||nextForm.dataset.account!==form.dataset.account)throw Error('Sign in again to continue.');
  form.dispatchEvent(new Event('thread-leaving'));
  scrollPositions.set(currentURL,log.scrollTop);
  viewVersion++;busy=0;send.disabled=false;receipt=null;
  thread=nextForm.dataset.thread||'';form.dataset.thread=thread;
  if(push)history.pushState(null,'',url.pathname+url.search);else history.replaceState(null,'',url.pathname+url.search);
  currentURL=url.pathname+url.search;
  form.dataset.path=nextForm.dataset.path||'/';form.dataset.pending=nextForm.dataset.pending;form.dataset.agent=nextForm.dataset.agent;form.dataset.agentName=nextForm.dataset.agentName;
  log.replaceChildren(...nextLog.childNodes);
  const toolbar=conversation.querySelector('.assistant-toolbar'),nextToolbar=page.querySelector('.assistant-toolbar');if(toolbar&&nextToolbar)toolbar.replaceWith(nextToolbar);
  conversation.querySelector('.assistant-thread-title')?.remove();
  const heading=page.querySelector('.assistant-thread-title');if(heading)log.before(heading);
  conversation.querySelector('[data-conversation-activity]')?.remove();const activity=page.querySelector('[data-conversation-activity]');if(activity)log.before(activity);
  document.dispatchEvent(new Event('mu:conversation'));
  const welcome=conversation.querySelector('.prompt-welcome');welcome.replaceChildren(...page.querySelector('.prompt-welcome').childNodes);
  conversation.classList.toggle('is-active',!!thread);status.textContent='';
  form.dispatchEvent(new CustomEvent('thread-changed',{detail:{thread}}));sizeInput();
  resumePending();
  requestAnimationFrame(()=>{if(scrollPositions.has(currentURL))log.scrollTop=scrollPositions.get(currentURL);else anchorQuestion();});
 }catch(error){if(navigation===navigationVersion){if(!push)history.replaceState(null,'',currentURL);status.textContent=error.message;}}finally{if(navigation===navigationVersion){navigating=false;send.disabled=false;}}
}
document.querySelector('.assistant-workspace')?.addEventListener('click',event=>{
 const link=event.target.closest('a');
 if(home||!link||event.defaultPrevented||event.button!==0||event.metaKey||event.ctrlKey||event.shiftKey||event.altKey||link.target||link.hasAttribute('download'))return;
 const url=new URL(link.href);
 if(url.origin!==location.origin||url.pathname!==(form.dataset.path||'/')||!(url.searchParams.has('session')||url.searchParams.get('new')==='1'))return;
 event.preventDefault();navigateThread(url);
});
window.addEventListener('popstate',()=>{if(!home&&location.pathname===(form.dataset.path||'/'))navigateThread(new URL(location.href),false);});
form.addEventListener('submit',e=>{e.preventDefault();run(input.value.trim());});
input.addEventListener('keydown',e=>{if(e.key==='Enter'&&!e.repeat&&!e.shiftKey&&!e.altKey&&!e.isComposing&&e.keyCode!==229){e.preventDefault();form.requestSubmit();}});
try{if(!inline&&location.hash){input.value=decodeURIComponent(location.hash.slice(1));history.replaceState(null,'',location.pathname+location.search);}}catch{}
})();


// account/pages.go
	if (document.getElementById('passkey-login') && window.PublicKeyCredential) {
	  PublicKeyCredential.isConditionalMediationAvailable && PublicKeyCredential.isConditionalMediationAvailable().then(function(){});
	  // classList, not style.display: .d-none is display:none !important and an
	  // inline style loses to it, which is why this button was never once seen.
	  document.getElementById('passkey-login').classList.remove('d-none');
	}

	function base64urlToBuffer(b64) {
	  var pad = b64.length % 4;
	  if (pad) b64 += '='.repeat(4 - pad);
	  var str = atob(b64.replace(/-/g, '+').replace(/_/g, '/'));
	  var buf = new Uint8Array(str.length);
	  for (var i = 0; i < str.length; i++) buf[i] = str.charCodeAt(i);
	  return buf.buffer;
	}

	function bufferToBase64url(buf) {
	  var bytes = new Uint8Array(buf);
	  var str = '';
	  for (var i = 0; i < bytes.length; i++) str += String.fromCharCode(bytes[i]);
	  return btoa(str).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
	}

	async function loginWithPasskey() {
	  try {
	    var beginRes = await fetch('/passkey/login/begin', {method: 'POST'});
	    if (!beginRes.ok) { alert('Passkey login not available'); return; }
	    var options = await beginRes.json();

	    options.publicKey.challenge = base64urlToBuffer(options.publicKey.challenge);
	    if (options.publicKey.allowCredentials) {
	      options.publicKey.allowCredentials = options.publicKey.allowCredentials.map(function(c) {
	        return Object.assign({}, c, {id: base64urlToBuffer(c.id)});
	      });
	    }

	    var assertion = await navigator.credentials.get(options);

	    var body = {
	      id: assertion.id,
	      rawId: bufferToBase64url(assertion.rawId),
	      type: assertion.type,
	      response: {
	        authenticatorData: bufferToBase64url(assertion.response.authenticatorData),
	        clientDataJSON: bufferToBase64url(assertion.response.clientDataJSON),
	        signature: bufferToBase64url(assertion.response.signature),
	        userHandle: bufferToBase64url(assertion.response.userHandle)
	      }
	    };
	    if (assertion.authenticatorAttachment) {
	      body.authenticatorAttachment = assertion.authenticatorAttachment;
	    }

	    var finishRes = await fetch('/passkey/login/finish'+window.location.search, {
	      method: 'POST',
	      headers: {'Content-Type': 'application/json'},
	      body: JSON.stringify(body)
	    });
	    var result = await finishRes.json();
	    if (result.success) {
	      window.location.href = result.redirect || '/';
	    } else {
	      document.getElementById('auth-status').textContent='Sign-in failed. Please try another sign-in method.';
	    }
	  } catch (e) {
	    if (e.name !== 'NotAllowedError') document.getElementById('auth-status').textContent='Unable to sign in. Please try again.';
	  }
	}


// account/passkey.go
async function registerPasskey() {
  try {
    const beginRes = await fetch('/passkey/register/begin', {method: 'POST'});
    if (!beginRes.ok) { alert('Failed to start registration'); return; }
    const options = await beginRes.json();

    options.publicKey.challenge = base64urlToBuffer(options.publicKey.challenge);
    options.publicKey.user.id = base64urlToBuffer(options.publicKey.user.id);
    if (options.publicKey.excludeCredentials) {
      options.publicKey.excludeCredentials = options.publicKey.excludeCredentials.map(c => ({
        ...c, id: base64urlToBuffer(c.id)
      }));
    }

    const credential = await navigator.credentials.create(options);

    const attestation = {
      id: credential.id,
      rawId: bufferToBase64url(credential.rawId),
      type: credential.type,
      response: {
        attestationObject: bufferToBase64url(credential.response.attestationObject),
        clientDataJSON: bufferToBase64url(credential.response.clientDataJSON)
      }
    };
    if (credential.response.getTransports) {
      attestation.response.transports = credential.response.getTransports();
    }
    if (credential.authenticatorAttachment) {
      attestation.authenticatorAttachment = credential.authenticatorAttachment;
    }

    const finishRes = await fetch('/passkey/register/finish', {
      method: 'POST',
      headers: {'Content-Type': 'application/json'},
      body: JSON.stringify(attestation)
    });
    const result = await finishRes.json();
    if (result.success) {
      location.reload();
    } else {
      alert('Registration failed');
    }
  } catch (e) {
    if (e.name !== 'NotAllowedError') alert('Error: ' + e.message);
  }
}


// account/place.go
function muUseMyLocation(btn){
  if(!navigator.geolocation){btn.textContent='Not available';return}
  btn.textContent='Locating…';
  navigator.geolocation.getCurrentPosition(function(p){
    document.getElementById('place-lat').value=p.coords.latitude.toFixed(2);
    document.getElementById('place-lon').value=p.coords.longitude.toFixed(2);
    try{document.getElementById('place-zone').value=Intl.DateTimeFormat().resolvedOptions().timeZone||''}catch(e){}
    btn.textContent='Got it — press Save';
  },function(){btn.textContent='Could not locate'},{timeout:8000});
}
// The opposite. Empties every field, including the hidden ones, and posts —
// which is the input SetPlace already treats as "forget where I am".
function muForgetLocation(btn){
  if(!confirm('Forget where you are? Your agents stop knowing — no forecast, no trains, no prayer times.'))return;
  var f=btn.form||btn.closest('form');if(!f)return;
  var name=f.querySelector('[name="place"]');if(name)name.value='';
  ['place-lat','place-lon','place-zone'].forEach(function(id){
    var e=document.getElementById(id);if(e)e.value='';
  });
  f.submit();
}


// account/token.go
async function createToken(e) {
 e.preventDefault();
 const form=e.target, button=form.querySelector('button[type="submit"]');
 if(button.disabled)return;
 button.disabled=true;
 button.textContent='Creating…';
 try {
  const res=await fetch('/account/tokens', {
   method:'POST',headers:{'Content-Type':'application/json'},
   body:JSON.stringify({client:form.client.value,name:form.name.value,expires_in:parseInt(form.expires_in.value),services:form.client.value==='services'?Array.from(form.querySelectorAll('[name="services"]:checked'),el=>el.value):[],permissions:form.client.value==='api'?['read',...Array.from(form.querySelectorAll('[name="capability"]:checked'),el=>el.value),...(form.api_write.checked?['write']:[])]:[]})
  });
  const result=await res.json();
  if(!res.ok || !result.success)throw Error(typeof result.error==='string'?result.error:(result.error?.message||'Failed to create token'));
  const panel=document.getElementById('token-result');
  document.getElementById('new-token').textContent=result.token;
  panel.querySelector('[data-token-copy-status]').textContent='';
  panel.classList.remove('d-none');
  panel.focus({preventScroll:true});
  requestAnimationFrame(()=>panel.scrollIntoView({block:'center',behavior:'instant'}));
 } catch(error) {
  alert(error.message||'Could not create token. Check your connection and try again.');
 } finally {
  button.disabled=false;
  button.textContent='Create token';
 }
}
document.querySelector('[data-copy-token]')?.addEventListener('click',async()=>{
 const token=document.getElementById('new-token'),status=document.querySelector('[data-token-copy-status]');
 try{await navigator.clipboard.writeText(token.textContent);status.textContent=' Copied.';}
 catch{const range=document.createRange();range.selectNodeContents(token);const selection=window.getSelection();selection.removeAllRanges();selection.addRange(range);status.textContent=' Select and copy the token.';}
});


// cardJS
(function(){
  var go = document.getElementById('push-go');
  if (!go) return;
  var state = document.getElementById('push-state');
  function say(t){ if (state) state.textContent = t; }

  if (!('serviceWorker' in navigator) || !('PushManager' in window)) {
    go.disabled = true;
    say('This browser cannot show notifications.');
    return;
  }
  if (Notification.permission === 'denied') {
    go.disabled = true;
    say('Blocked in this browser’s settings.');
    return;
  }

  // base64url to bytes: what the subscription call wants the key as.
  function keyBytes(s){
    var pad = '='.repeat((4 - s.length % 4) % 4);
    var raw = atob((s + pad).replace(/-/g, '+').replace(/_/g, '/'));
    var out = new Uint8Array(raw.length);
    for (var i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
    return out;
  }
  function b64(buf){
    var bytes = new Uint8Array(buf), s = '';
    for (var i = 0; i < bytes.length; i++) s += String.fromCharCode(bytes[i]);
    return btoa(s).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
  }

  // What to call this device, in words somebody recognises.
  //
  // It was navigator.platform, which reports "Linux armv81" for an Android
  // phone and "Linux x86_64" for a laptop — the two devices somebody actually
  // owns, named after an instruction set. A list you cannot read is a list you
  // cannot act on: the whole point of naming devices is deciding which one to
  // turn off.
  //
  // Browser and kind, because that is what tells two rows apart. userAgentData
  // where it exists (Chromium) and the user-agent string where it does not,
  // which is Firefox and Safari — and platform last, so a device this cannot
  // read is still named something rather than nothing.
  function deviceLabel(){
    var d = navigator.userAgentData, os = '', browser = '';
    var ua = navigator.userAgent || '';

    if (/iPhone/i.test(ua)) os = 'iPhone';
    else if (/iPad/i.test(ua)) os = 'iPad';
    else if (/Android/i.test(ua)) os = 'Android';
    else if (/Macintosh|Mac OS X/i.test(ua)) os = 'Mac';
    else if (/Windows/i.test(ua)) os = 'Windows';
    else if (/CrOS/i.test(ua)) os = 'ChromeOS';
    else if (/Linux/i.test(ua)) os = 'Linux';

    // Order matters: Edge and Opera both say "Chrome", and Chrome says
    // "Safari". Most specific first.
    if (/Edg\//.test(ua)) browser = 'Edge';
    else if (/OPR\/|Opera/.test(ua)) browser = 'Opera';
    else if (/Firefox\//.test(ua)) browser = 'Firefox';
    else if (/SamsungBrowser/.test(ua)) browser = 'Samsung Internet';
    else if (/Chrome\//.test(ua)) browser = 'Chrome';
    else if (/Safari\//.test(ua)) browser = 'Safari';

    // An installed app is worth saying: it is a different thing from the same
    // browser with a tab open, and it is the one that receives when nothing is.
    var installed = false;
    try {
      installed = window.matchMedia('(display-mode: standalone)').matches ||
        navigator.standalone === true;
    } catch (e) {}

    if (!os && d && d.platform) os = d.platform;
    if (!os && !browser) return navigator.platform || '';

    var name = browser && os ? browser + ' on ' + os : (browser || os);
    return installed ? name + ' (installed)' : name;
  }

  // Hand one subscription to the server. Idempotent: it is matched on the
  // endpoint, so sending the same one twice updates it rather than doubling it.
  function tell(sub){
    var raw = sub.toJSON();
    return fetch('/notify/subscribe', {
      method: 'POST',
      credentials: 'same-origin',
      headers: {
        'Content-Type': 'application/json',
        'X-CSRF-Token': getCsrfToken()
      },
      body: JSON.stringify({
        endpoint: sub.endpoint,
        keys: {p256dh: raw.keys.p256dh, auth: raw.keys.auth},
        label: deviceLabel()
      })
    }).then(function(res){ return res.json(); });
  }

  // Which copy of the app is actually installed on this device.
  //
  // The record said "sent — the device has not said it arrived" five times
  // running, and that line has two completely different causes: the worker
  // never woke, or the worker woke and is too old to contain the code that
  // reports back. Same symptom, opposite fixes.
  //
  // So ask it. A worker built after this was written answers with its version;
  // an older one has no message handler and never replies, and the silence is
  // the diagnosis. Two seconds, because a sleeping worker has to be started
  // before it can answer and that is not instant on a phone.
  var workerLine = document.getElementById('push-worker');
  var update = document.getElementById('push-update');
  function saidWorker(text, stale){
    if (!workerLine) return;
    workerLine.textContent = text;
    workerLine.hidden = false;
    if (stale && update) update.classList.remove('d-none');
  }
  function askWorker(){
    if (!workerLine) return;
    navigator.serviceWorker.getRegistration().then(function(reg){
      var sw = reg && (reg.active || reg.waiting);
      if (!sw) { saidWorker('This device has no copy of the app installed yet. Reload the page.', true); return; }
      var chan = new MessageChannel();
      var answered = false;
      chan.port1.onmessage = function(e){
        answered = true;
        var v = (e.data && e.data.version) || '?';
        saidWorker('This device runs ' + v + '.', false);
      };
      try { sw.postMessage({mu: 'version'}, [chan.port2]); } catch (err) {}
      setTimeout(function(){
        if (answered) return;
        saidWorker('This device is running an old copy of the app, which cannot ' +
          'report whether a notification arrived. Update it.', true);
      }, 2000);
    }).catch(function(){});
  }
  askWorker();

  // Force the browser to fetch the worker again and take the new one. mu.js
  // calls skipWaiting on install, so a fresh copy activates without waiting for
  // every tab to close — the reload is so this page is controlled by it.
  if (update) update.addEventListener('click', function(){
    update.disabled = true;
    update.textContent = 'Updating…';
    navigator.serviceWorker.getRegistration().then(function(reg){
      if (!reg) return;
      return reg.update();
    }).then(function(){
      location.reload();
    }).catch(function(){
      update.disabled = false;
      update.textContent = 'Update this device';
      say('Could not update this device.');
    });
  });

  var test = document.getElementById('push-test');
  var off = document.getElementById('push-off');

  function on(){
    // Nothing to say. The pair of buttons is the state: "Notifications ·
    // Turn off" already means they are on, and "On for this device." beside
    // it was the same fact a second time — which is what made the row read
    // as two unrelated things rather than one control. push-state stays for
    // what it is actually for, which is the failures below.
    say('');
    go.classList.add('d-none');
    if (test) test.classList.remove('d-none');
    if (off) off.classList.remove('d-none');
  }

  function offNow(){
    go.classList.remove('d-none');
    go.disabled = false;
    if (test) test.classList.add('d-none');
    if (off) off.classList.add('d-none');
    say('Off.');
  }

  // Turning it off, properly: the browser stops holding a subscription and
  // this instance stops holding a row. Doing either alone is what leaves the
  // two disagreeing — a device the server goes on sending to forever, or a
  // browser that silently re-registers on the next page load, which is exactly
  // what the re-post below does.
  // Removing one device by name, from the list.
  //
  // The endpoint is the identity, and it is on the row. Removing the one this
  // browser is holding also has to unsubscribe the browser — otherwise the
  // server forgets it and the browser goes on holding a subscription nothing
  // will ever send to, which is the state that made "turn it off" unreliable
  // before there was a way off at all.
  document.querySelectorAll('.push-dev-off').forEach(function(btn){
    btn.addEventListener('click', function(){
      var row = btn.closest('.push-device');
      if (!row) return;
      var ep = row.getAttribute('data-endpoint');
      row.classList.add('going');
      btn.disabled = true;
      var done = function(){ row.remove(); };
      var drop = function(){
        return fetch('/notify/unsubscribe', {
          method: 'POST',
          headers: {
            'Content-Type': 'application/json',
            'X-CSRF-Token': getCsrfToken()
          },
          body: JSON.stringify({endpoint: ep})
        });
      };
      // If this is the browser's own subscription, let go of it here too.
      navigator.serviceWorker.ready.then(function(reg){
        return reg.pushManager.getSubscription();
      }).then(function(sub){
        if (sub && sub.endpoint === ep) return sub.unsubscribe();
      }).catch(function(){}).then(drop).then(done).catch(function(){
        row.classList.remove('going');
        btn.disabled = false;
        say('That did not work.');
      });
    });
  });

  // And say which row is the browser you are looking at, because "Remove" on
  // the wrong one is the mistake this list makes possible.
  if (navigator.serviceWorker) {
    navigator.serviceWorker.ready.then(function(reg){
      return reg.pushManager.getSubscription();
    }).then(function(sub){
      if (!sub) return;
      var row = document.querySelector('.push-device[data-endpoint="' +
        (window.CSS && CSS.escape ? CSS.escape(sub.endpoint) : sub.endpoint) + '"]');
      if (row) row.classList.add('is-here');
    }).catch(function(){});
  }

  if (off) off.addEventListener('click', function(){
    off.disabled = true;
    off.textContent = 'Turning off…';
    navigator.serviceWorker.ready.then(function(reg){
      return reg.pushManager.getSubscription();
    }).then(function(sub){
      var endpoint = sub ? sub.endpoint : '';
      // Unsubscribe the browser first. If this page then fails to reach the
      // server the worst case is a row nothing can deliver to, which the send
      // path prunes on the first 410 — the other order leaves a browser that
      // re-registers itself.
      var done = sub ? sub.unsubscribe() : Promise.resolve();
      return done.then(function(){
        return fetch('/notify/unsubscribe', {
          method: 'POST',
          credentials: 'same-origin',
          headers: {
            'Content-Type': 'application/json',
            'X-CSRF-Token': getCsrfToken()
          },
          body: JSON.stringify({endpoint: endpoint})
        });
      });
    }).then(function(){
      off.disabled = false;
      off.textContent = 'Turn off';
      offNow();
    }).catch(function(){
      off.disabled = false;
      off.textContent = 'Turn off';
      say('That did not work.');
    });
  });

  // Proof, on demand. Only offered once this device is actually subscribed —
  // before that there is nothing for it to arrive on.
  if (test) test.addEventListener('click', function(){
    test.disabled = true;
    test.textContent = 'Sending…';
    // This browser's own subscription, so the server sends there and nowhere
    // else. Without it the test proved that *a* device works, which is not
    // what the answer said and not what anybody wanted to know.
    navigator.serviceWorker.ready.then(function(reg){
      return reg.pushManager.getSubscription();
    }).catch(function(){ return null; }).then(function(sub){
      return fetch('/notify/test', {
        method: 'POST',
        credentials: 'same-origin',
        headers: {
          'Content-Type': 'application/json',
          'X-CSRF-Token': getCsrfToken()
        },
        body: JSON.stringify({endpoint: sub ? sub.endpoint : ''})
      });
    }).then(function(res){ return res.json(); }).then(function(data){
      test.disabled = false;
      test.textContent = 'Send a test';
      // Both outcomes out loud. Saying nothing on success is indistinguishable
      // from the button being dead, which is what it looked like — and if the
      // notification itself does not arrive, "the push service took it" is the
      // fact that tells you the problem is on the device and not here.
      //
      // Named, because which push service took it is most of the diagnosis:
      // web.push.apple.com is a phone, fcm.googleapis.com is usually not.
      if (!data || !data.ok) { say((data && data.error) || 'That did not work.'); return; }
      if (data.here) {
        say('Sent to this device' + (data.where ? ' via ' + data.where : '') +
            '. If nothing appears, the push service took it and the device did not show it.');
      } else {
        // No endpoint to send: this page could not name its own subscription,
        // so it went to everything registered. Say that rather than claim a
        // device the server never checked.
        say('Sent to all ' + (data.devices || 0) + ' registered device(s) — this browser ' +
            'could not name its own, so turn notifications off and on again here.');
      }
    }).catch(function(){
      test.disabled = false;
      test.textContent = 'Send a test';
      say('Could not reach the server.');
    });
  });

  // What the browser is already holding, told to the server again.
  //
  // This is the half that was missing. It also answers the question the server
  // cannot: "on" for the account is not "on here", and only this browser knows
  // whether this device is one of them.
  if (Notification.permission === 'granted') {
    navigator.serviceWorker.ready.then(function(reg){
      return reg.pushManager.getSubscription();
    }).then(function(sub){
      if (!sub) return;
      return tell(sub).then(function(data){ if (data && data.ok) on(); });
    }).catch(function(){ /* leave the button as it is */ });
  }

  go.addEventListener('click', function(){
    go.disabled = true;
    say('Asking…');
    Notification.requestPermission().then(function(p){
      if (p !== 'granted') { go.disabled = false; say('Not allowed.'); return; }
      return navigator.serviceWorker.ready.then(function(reg){
        return reg.pushManager.subscribe({
          userVisibleOnly: true,
          applicationServerKey: keyBytes(document.getElementById('push-key').value)
        });
      }).then(tell).then(function(data){
        if (data && data.ok) { on(); }
        else { go.disabled = false; say((data && data.error) || 'That did not work.'); }
      });
    }).catch(function(err){
      go.disabled = false;
      say('That did not work: ' + err.message);
    });
  });
})();


// askJS
(function(){
  var ask = document.getElementById('push-ask');
  var go = document.getElementById('push-go');
  if (!ask || !go) return;

  // A control that cannot work is worse than no control. cardJS disables the
  // button and writes the reason into push-state for both of these; on this
  // row there is no room to read a reason, so there is nothing to show.
  if (!('serviceWorker' in navigator) || !('PushManager' in window) ||
      typeof Notification === 'undefined' || Notification.permission === 'denied') {
    return; // stays hidden
  }

  // Reveal once, whichever way round it is. cardJS decides which of the two
  // buttons is showing — it swaps them on load if this device already has a
  // subscription, and again after turning on or off — so all this has to do is
  // stop hiding the pair. Nothing here duplicates that decision.
  ask.hidden = false;
})();


Object.assign(window,{loginWithPasskey,registerPasskey,base64urlToBuffer,bufferToBase64url,muUseMyLocation,muForgetLocation,createToken});
if ('serviceWorker' in navigator && !document.body.dataset.agentApp) {
 navigator.serviceWorker.register('/mu.js', {scope:'/'}).catch(()=>{});
}
}

function muToggleSyslog(id){const row=document.getElementById(id);if(row)row.hidden=!row.hidden;}

// Share public reading links, including controls inserted after page load.
if (typeof document !== 'undefined') document.addEventListener('click', async event => {
  const button = event.target.closest('[data-reading-share]');
  if (!button) return;
  const url = new URL(button.dataset.url, location.href).href;
  if (navigator.share) {
    try {
      await navigator.share({url});
      return;
    } catch (err) {
      if (err?.name === 'AbortError') return;
    }
  }
  try {
    await navigator.clipboard.writeText(url);
  } catch {
    window.prompt('Copy this link', url);
    return;
  }
  button.textContent = 'Copied';
  clearTimeout(button.shareTimer);
  button.shareTimer = setTimeout(() => { button.textContent = 'Share'; }, 2000);
});

// Device controls belong to the app shell, never the sandboxed document.
if (typeof document !== 'undefined') (function () {
  const share = document.getElementById('device-share');
  if (!share) return;
  const url = document.querySelector('link[rel="canonical"]').href;
  share.addEventListener('click', async () => {
    if (navigator.share) {
      try { await navigator.share({title: document.title, url}); return; }
      catch (err) { if (err.name === 'AbortError') return; }
    }
    try {
      await navigator.clipboard.writeText(url);
      share.textContent = 'Copied';
      setTimeout(() => { share.textContent = 'Share'; }, 1800);
    } catch { window.prompt('Copy app link', url); }
  });

  const native = document.querySelector('.app-home-bar install');
  if (!native) return;
  if (window.matchMedia('(display-mode: standalone)').matches || navigator.standalone) {
    native.hidden = true;
    return;
  }
  if ('HTMLInstallElement' in window) return;
  native.hidden = true;
  const button = document.getElementById('device-install');
  window.addEventListener('beforeinstallprompt', event => {
    event.preventDefault();
    button.hidden = false;
    button.onclick = async () => {
      button.hidden = true;
      button.onclick = null;
      try { await event.prompt(); } catch { /* Browser declined the prompt. */ }
    };
  });
  window.addEventListener('appinstalled', () => { button.hidden = true; button.onclick = null; });
})();

// Service forms use the shared browser script.
if(typeof document !== "undefined"){
(function(){
  function csrf() {
    var m = document.cookie.match(/(?:^|; )csrf_token=([^;]+)/);
    return m ? decodeURIComponent(m[1]) : '';
  }
  function values(form) {
    var out = {};
    form.querySelectorAll('[data-type]').forEach(function(el){
      var v = el.value.trim();
      if (v === '') return;
      if (el.dataset.type === 'number') out[el.name] = parseFloat(v);
      else if (el.dataset.type === 'integer') out[el.name] = parseInt(v, 10);
      else if (el.dataset.type === 'boolean') out[el.name] = v === 'true';
      else out[el.name] = v;
    });
    return out;
  }
  document.querySelectorAll('form.try').forEach(function(form){
    form.addEventListener('submit', function(ev){
      ev.preventDefault();
      var out = form.querySelector('.try-out');
      var args = values(form);
      var path = form.dataset.path.replace('/api/v1/', '/services/call/');
      var opts = { credentials: 'same-origin', cache: 'no-store', headers: {} };
      opts.method = 'POST';
      opts.headers['Content-Type'] = 'application/json';
      var t = csrf();
      if (t) opts.headers['X-CSRF-Token'] = t;
      opts.body = JSON.stringify(args);
      out.hidden = false;
      out.textContent = '…';
      fetch(path, opts)
        .then(function(r){ return r.text().then(function(t){ return {status: r.status, text: t}; }); })
        .then(function(res){
          var body = res.text;
          try { body = JSON.stringify(JSON.parse(body), null, 2); } catch (e) {}
          out.textContent = res.status + '\n\n' + body;
        })
        .catch(function(e){ out.textContent = String(e); });
    });
  });
})();

}

if(typeof document!=='undefined'){
 const tokenForm=document.getElementById('create-token-form');
 if(tokenForm){const update=()=>tokenForm.querySelectorAll('[data-token-access]').forEach(section=>{section.hidden=section.dataset.tokenAccess!==tokenForm.client.value;section.disabled=section.hidden;});tokenForm.client.addEventListener('change',update);update();}
}

if (typeof document !== 'undefined') {
 const consent = document.getElementById('oauth-consent');
 if (consent) {
  const mode = consent.elements.access;
  const search = document.getElementById('oauth-service-search');
  const list = consent.querySelector('.oauth-service-list');
  const rows = Array.from(list.children);
  consent.querySelector('.oauth-search').hidden = false;
  function updateConsent() {
   consent.querySelectorAll('[data-oauth-access]').forEach(section => {
    section.hidden = section.dataset.oauthAccess !== mode.value;
    section.disabled = section.hidden;
   });
   const field = mode.value === 'services' ? 'service' : 'capability';
   const selected = mode.value === 'all' ? ['All current services'] : Array.from(consent.querySelectorAll('input[name="' + field + '"]:checked')).map(input => input.value);
   const picker = document.getElementById('oauth-access-picker');
   picker.hidden = mode.value === 'all';
   document.getElementById('oauth-access-summary').textContent = selected.length ? selected.join(', ') + (consent.elements.write.checked ? ' · Read and act' : ' · Read') : 'No access selected';
   consent.querySelector('button[type="submit"]').disabled = selected.length === 0;
   rows.sort((a,b) => Number(b.querySelector('input').checked) - Number(a.querySelector('input').checked) || a.textContent.localeCompare(b.textContent)).forEach(row => list.appendChild(row));
  }
  search.addEventListener('input', () => {
   const query = search.value.trim().toLowerCase();
   rows.forEach(row => { row.hidden = !row.textContent.toLowerCase().includes(query); });
   document.getElementById('oauth-no-results').hidden = rows.some(row => !row.hidden);
  });
  mode.addEventListener('change', () => { document.getElementById('oauth-access-picker').open = mode.value !== 'all'; });
  consent.addEventListener('change', updateConsent);
  updateConsent();
 }
}

if (typeof document !== 'undefined') {
 // Shared live HTML preview. An opaque sandbox isolates authored code from
 // account cookies and the editor; do not add allow-same-origin here.
 document.querySelectorAll('[data-preview-target]').forEach(source => {
  const frame = document.getElementById(source.dataset.previewTarget);
  if (!frame) return;
  let timer;
  const refresh = () => { frame.srcdoc = source.value || '<link rel="stylesheet" href="/mu.css"><p class="text-muted p-4">Your app preview appears here.</p>'; };
  source.addEventListener('input', () => { clearTimeout(timer); timer = setTimeout(refresh,350); });
  refresh();
 });
 // Public web/video queries only. Places uses its account-scoped server store.
 document.querySelectorAll('[data-recent-searches]').forEach(host => {
  const form = document.getElementById(host.dataset.recentSearches);
  if (!form) return;
  const input = form.querySelector('input[name="query"],input[name="q"]');
  if (!input) return;
  const key = host.dataset.storageKey;
  let recent = [];
  try { recent = JSON.parse(localStorage.getItem(key)||'[]'); } catch (_) {}
  recent = (Array.isArray(recent)?recent:[]).map(v=>typeof v==='string'?v:(v&&v.query||'')).filter(v=>typeof v==='string'&&v.trim()).slice(0,10);
  const save = () => { try { localStorage.setItem(key,JSON.stringify(recent)); } catch (_) {} };
  form.addEventListener('submit', () => { const q=input.value.trim(); if(q){ recent=[q,...recent.filter(v=>v.toLowerCase()!==q.toLowerCase())].slice(0,10);save();} });
  const render = () => {
   host.replaceChildren();
   if(!recent.length)return;
   const heading=document.createElement('h3');heading.textContent='Recent searches';
   const row=document.createElement('div');row.className='form-actions';
   [...new Set(recent)].forEach(q=>{
    const group=document.createElement('div');group.className='recent-search-item';
    const button=document.createElement('button');button.type='button';button.className='recent-search-label';button.textContent=q;
    button.addEventListener('click',()=>{input.value=q;form.requestSubmit();});
    const remove=document.createElement('button');remove.type='button';remove.className='recent-search-close';remove.textContent='×';remove.setAttribute('aria-label','Remove search: '+q);
    remove.addEventListener('click',()=>{const index=recent.indexOf(q);recent=recent.filter(v=>v!==q);save();render();const controls=host.querySelectorAll('.recent-search-close');(controls[Math.min(index,controls.length-1)]||input).focus();});
    group.append(button,remove);row.append(group);
   });
   host.append(heading,row);
  };
  render();
 });
 // A live PTY, loaded only on Shell. Commands and output stay in memory.
 const terminalHost=document.getElementById('shell-terminal');
 if(terminalHost){
  const connect=document.getElementById('shell-connect'),disconnect=document.getElementById('shell-disconnect'),status=document.getElementById('shell-status'),controls=document.getElementById('shell-terminal-controls');
  const keys=controls.querySelectorAll('[data-terminal-key]');
  let term,fit,socket,loading;
  const send=message=>{if(socket&&socket.readyState===WebSocket.OPEN)socket.send(JSON.stringify(message));};
  const ready=()=>{
   if(window.Terminal&&window.FitAddon)return Promise.resolve();
   if(!loading)loading=new Promise((resolve,reject)=>{const script=document.createElement('script');script.src='/shell/terminal.js?v=6.0.0';script.onload=resolve;script.onerror=()=>{script.remove();loading=null;reject(new Error('Could not load terminal. Try again.'));};document.head.appendChild(script);});
   return loading;
  };
  const setConnected=active=>{connect.hidden=active;connect.disabled=false;disconnect.hidden=!active;keys.forEach(k=>{k.disabled=!active;k.hidden=!active;});};
  connect.addEventListener('click',async()=>{
   connect.disabled=true;status.textContent='Checking terminal…';
   try{
    const check=await fetch('/shell?terminal=check',{method:'POST',credentials:'same-origin',headers:{'Accept':'application/json','X-CSRF-Token':controls.dataset.csrf},signal:AbortSignal.timeout(15000)});
    const result=await check.json().catch(()=>null);
    if(!check.ok || !result?.ready)throw new Error(result?.error || (check.status===401?'Sign in again to open a terminal.':check.status===403?'Reload Shell and try again; the session check failed.':'Could not check terminal availability. Try again.'));
    status.textContent='Connecting…';terminalHost.hidden=false;
    await ready();
    if(!term){
     term=new Terminal({cursorBlink:true,fontSize:14,fontFamily:'ui-monospace, monospace',scrollback:2000,screenReaderMode:true,theme:{background:'#ffffff',foreground:'#222222',cursor:'#222222',selectionBackground:'#dbe6ef'}});
     fit=new FitAddon.FitAddon();term.loadAddon(fit);term.open(terminalHost);fit.fit();
     term.onData(data=>{for(let i=0;i<data.length;i+=4096)send({type:'input',data:data.slice(i,i+4096)});});term.onResize(({rows,cols})=>send({type:'resize',rows,cols}));
     new ResizeObserver(()=>fit.fit()).observe(terminalHost);
    }else{term.reset();fit.fit();}
    const url=new URL('/shell',location.href);url.protocol=location.protocol==='https:'?'wss:':'ws:';
    const current=new WebSocket(url);socket=current;current.binaryType='arraybuffer';
    let reported=false;
    current.onopen=()=>{send({type:'open',csrf:controls.dataset.csrf,rows:term.rows,cols:term.cols});connect.hidden=true;disconnect.hidden=false;status.textContent='Starting your machine…';term.focus();};
    current.onmessage=event=>{
     if(event.data instanceof ArrayBuffer){term.write(new Uint8Array(event.data));return;}
     try{const m=JSON.parse(event.data);if(m.type==='status'){status.textContent=m.message;reported=m.message!=='Connected';if(!reported)setConnected(true);}}catch(_){}
    };
    current.onclose=()=>{if(socket!==current)return;socket=null;setConnected(false);if(!reported)status.textContent='Disconnected. Open a terminal to reconnect.';};
    current.onerror=()=>{reported=true;status.textContent='Terminal checks passed, but the live connection failed. The reverse proxy may not be forwarding WebSocket connections.';};
   }catch(error){status.textContent=error.message;terminalHost.hidden=true;setConnected(false);}
  });
  disconnect.addEventListener('click',()=>{if(socket)socket.close();});
  keys.forEach(button=>button.addEventListener('click',()=>{send({type:'input',data:{'ctrl-c':'\x03',tab:'\t',escape:'\x1b',up:'\x1b[A',down:'\x1b[B',right:'\x1b[C',left:'\x1b[D'}[button.dataset.terminalKey]});term.focus();}));
  window.addEventListener('pagehide',()=>{if(socket)socket.close();});
 }
 // Collapse citation sections without hiding the article itself.
 document.querySelectorAll('.reader-content').forEach(article=>{
  Array.from(article.querySelectorAll('h2,h3,h4')).filter(h=>/^(references|sources|further reading)\s*:?$/i.test(h.textContent.trim())).forEach(heading=>{
   const details=document.createElement('details');details.className='references';const summary=document.createElement('summary');summary.textContent=heading.textContent;details.appendChild(summary);heading.before(details);
   const rank=Number(heading.tagName.slice(1));let next=heading.nextElementSibling;heading.remove();
   while(next&&!(/^H[1-6]$/.test(next.tagName)&&Number(next.tagName.slice(1))<=rank)){const after=next.nextElementSibling;details.appendChild(next);next=after;}
  });
 });
}

if (typeof document !== "undefined") {

(function(){
  var el=document.getElementById('map'), layer=document.getElementById('map-layer');
  if(!el||!layer) return;
  var SIZE=256, style=el.dataset.style, where=document.getElementById('map-where');
  var z=+el.dataset.zoom, minZ=+el.dataset.min, maxZ=+el.dataset.max;
  var routeShape=[], locationPin=null;
  var shared=new URLSearchParams(location.hash.slice(1));
  function validPoint(a,b){return Number.isFinite(a)&&Number.isFinite(b)&&Math.abs(a)<=85&&Math.abs(b)<=180;}
  if(shared.has('lat')&&shared.has('lon')&&validPoint(+shared.get('lat'),+shared.get('lon'))){
    el.dataset.lat=shared.get('lat');el.dataset.lon=shared.get('lon');
    var sharedZoom=Number(shared.get('z'));if(Number.isFinite(sharedZoom)&&shared.has('z'))z=Math.max(minZ,Math.min(maxZ,Math.round(sharedZoom)));
  }
  if(shared.has('pinlat')&&shared.has('pinlon')&&validPoint(+shared.get('pinlat'),+shared.get('pinlon')))locationPin={lat:+shared.get('pinlat'),lon:+shared.get('pinlon')};
 var overlay=document.createElementNS('http://www.w3.org/2000/svg','svg');overlay.classList.add('map-overlay');el.appendChild(overlay);
 el.addEventListener('map-route',function(e){routeShape=e.detail.filter(function(p){return Number.isFinite(p.Lat)&&Number.isFinite(p.Lon);});if(!routeShape.length){render();return;}var lat=routeShape.reduce(function(a,p){return a+p.Lat;},0)/routeShape.length,lon=routeShape.reduce(function(a,p){return a+p.Lon;},0)/routeShape.length;z=Math.min(maxZ,15);while(z>minZ){var xs=routeShape.map(function(p){return xOf(p.Lon,z)*SIZE;}),ys=routeShape.map(function(p){return yOf(p.Lat,z)*SIZE;});if(Math.max.apply(null,xs)-Math.min.apply(null,xs)<el.clientWidth-40&&Math.max.apply(null,ys)-Math.min.apply(null,ys)<el.clientHeight-40)break;z--;}cx=xOf(lon,z);cy=yOf(lat,z);layer.innerHTML='';live={};render();});
 var live={};

  // Web Mercator, the same formula the service uses server-side. Kept as a
  // float so the centre can sit anywhere in a tile rather than snapping.
  function xOf(lon,z){ return (lon+180)/360*Math.pow(2,z); }
  function yOf(lat,z){ var r=lat*Math.PI/180;
    return (1-Math.log(Math.tan(r)+1/Math.cos(r))/Math.PI)/2*Math.pow(2,z); }
  function lonOf(x,z){ return x/Math.pow(2,z)*360-180; }
  function latOf(y,z){ var n=Math.PI-2*Math.PI*y/Math.pow(2,z);
    return 180/Math.PI*Math.atan(0.5*(Math.exp(n)-Math.exp(-n))); }

  var cx=xOf(+el.dataset.lon,z), cy=yOf(+el.dataset.lat,z);

  function render(){
    var w=el.clientWidth, h=el.clientHeight, n=Math.pow(2,z);
    // The pixel at the top-left of the viewport, in world pixels.
    var left=cx*SIZE-w/2, top=cy*SIZE-h/2;
    var x0=Math.floor(left/SIZE), y0=Math.floor(top/SIZE);
    var x1=Math.floor((left+w)/SIZE), y1=Math.floor((top+h)/SIZE);
    var seen={};
    for(var y=y0;y<=y1;y++){
      for(var x=x0;x<=x1;x++){
        if(y<0||y>=n) continue;
        var wx=((x%n)+n)%n;            // wrap east-west, so a pan does not run out
        var k=z+'/'+wx+'/'+y;
        seen[k]=true;
        var img=live[k];
        if(!img){
          img=new Image();
          img.className='map-tile';
          img.alt='';
          img.dataset.state='loading';
          img.onerror=(function(key,zoom,col,row){return function(){
            if(live[key]!==this) return;
            if(style==='world'&&el.dataset.osFallback==='true'&&!this.dataset.fallback&&zoom>=7&&
               col>=Math.floor(xOf(-9,zoom))&&col<=Math.floor(xOf(2,zoom))&&
               row>=Math.floor(yOf(61,zoom))&&row<=Math.floor(yOf(49,zoom))){
              this.dataset.fallback='true';
              this.src='/maps/tiles/road/'+zoom+'/'+col+'/'+row+'.png';
              return;
            }
            this.dataset.state='missing'; this.classList.add('map-gap'); say();
          };})(k,z,wx,y);
          img.onload=(function(key){return function(){if(live[key]!==this)return;this.dataset.state='loaded';say();};})(k);
          layer.appendChild(img);
          live[k]=img;
          img.src='/maps/tiles/'+style+'/'+z+'/'+wx+'/'+y+'.png';
        }
        img.style.left=(x*SIZE-left)+'px';
        img.style.top=(y*SIZE-top)+'px';
      }
    }
    for(var have in live){
      if(!seen[have]){ layer.removeChild(live[have]); delete live[have]; }
    }
    overlay.replaceChildren();if(routeShape.length){var line=document.createElementNS('http://www.w3.org/2000/svg','polyline');line.setAttribute('points',routeShape.map(function(p){return (xOf(p.Lon,z)*SIZE-left)+','+(yOf(p.Lat,z)*SIZE-top);}).join(' '));line.setAttribute('fill','none');line.setAttribute('stroke','#2563eb');line.setAttribute('stroke-width','4');overlay.appendChild(line);}
 if(locationPin){var dot=document.createElementNS('http://www.w3.org/2000/svg','circle');dot.setAttribute('cx',xOf(locationPin.lon,z)*SIZE-left);dot.setAttribute('cy',yOf(locationPin.lat,z)*SIZE-top);dot.setAttribute('r','7');dot.setAttribute('fill','#2563eb');dot.setAttribute('stroke','white');dot.setAttribute('stroke-width','3');var title=document.createElementNS('http://www.w3.org/2000/svg','title');title.textContent='Selected location';dot.appendChild(title);overlay.appendChild(dot);}
 el.dataset.viewLat=latOf(cy,z);el.dataset.viewLon=((lonOf(cx,z)+180)%360+360)%360-180;el.dataset.viewZoom=z;
 if(locationPin){el.dataset.pinLat=locationPin.lat;el.dataset.pinLon=locationPin.lon;}
    say();
  }

  // What the map is looking at, and — when nothing came back — why that might
  // be. A tile that fails is hidden, which is right for the sea around Britain
  // and wrong when every tile fails: a map where nothing loaded then looks
  // exactly like a map still loading, which is how "tiles do not load" becomes
  // a report with nothing in it. So it says so.
  function say(){
    if(!where) return;
    var at=latOf(cy,z).toFixed(4)+', '+lonOf(cx,z).toFixed(4)+'  ·  zoom '+z;
    var tiles=Object.values(live);
    if(tiles.length>0 && tiles.every(function(tile){return tile.dataset.state==='missing';})){
      where.textContent=at+(style==='world'?' · Map tiles could not be loaded.':' · No tiles loaded. This layer covers Britain and requires an Ordnance Survey key.');
      return;
    }
    where.textContent=at;
  }

  function zoomTo(next){
    next=Math.max(minZ,Math.min(maxZ,next));
    if(next===z) return;
    var lat=latOf(cy,z), lon=lonOf(cx,z);
    z=next; cx=xOf(lon,z); cy=yOf(lat,z);
    // Every tile is the wrong size now, so start again rather than reposition.
    layer.innerHTML=''; live={};
    render();
  }

  // Dragging. Pointer events, so a finger and a mouse are the same code.
  var dragging=false, lastX=0, lastY=0;
  el.addEventListener('pointerdown',function(e){
    dragging=true; lastX=e.clientX; lastY=e.clientY;
    el.setPointerCapture(e.pointerId); el.classList.add('map-dragging');
  });
  el.addEventListener('pointermove',function(e){
    if(!dragging) return;
    cx-=(e.clientX-lastX)/SIZE; cy-=(e.clientY-lastY)/SIZE;
    lastX=e.clientX; lastY=e.clientY;
    render();
  });
  function stop(e){ dragging=false; el.classList.remove('map-dragging');
    if(e&&e.pointerId!==undefined&&el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId); }
  el.addEventListener('pointerup',stop);
  el.addEventListener('pointercancel',stop);

  // Trackpads emit many small events. Accumulate distance and limit zoom steps.
  var wheelDelta=0, wheelAt=0, zoomAt=-Infinity;
  el.addEventListener('wheel',function(e){
    e.preventDefault();
    var now=performance.now(), delta=e.deltaY*(e.deltaMode===1?16:e.deltaMode===2?el.clientHeight:1);
    if(!delta) return;
    if(now-wheelAt>250 || Math.sign(delta)!==Math.sign(wheelDelta)) wheelDelta=0;
    wheelAt=now;
    if(now-zoomAt<250){ wheelDelta=0; return; }
    wheelDelta+=delta;
    if(Math.abs(wheelDelta)<100) return;
    zoomTo(z+(wheelDelta<0?1:-1));
    wheelDelta=0; zoomAt=now;
  },{passive:false});
  el.addEventListener('dblclick',function(){ zoomTo(z+1); });

  var zin=document.getElementById('map-in'), zout=document.getElementById('map-out');
  if(zin) zin.onclick=function(){ zoomTo(z+1); };
  if(zout) zout.onclick=function(){ zoomTo(z-1); };

  var here=document.getElementById('map-here'), notice=document.getElementById('map-location-status');
  if(here) here.onclick=function(){
    var finished=false;
    function finish(message){
      if(finished)return;
      finished=true;
      clearTimeout(timer);
      here.disabled=false;here.textContent='Locate';
      if(notice){notice.textContent=message;notice.hidden=false;}
    }
    if(!navigator.geolocation){finish('Location unavailable. Search by address instead.');return;}
    here.disabled=true;here.textContent='Locating…';
    if(notice)notice.hidden=true;
    var timer=setTimeout(function(){finish('Location timed out. Tap Locate to retry.');},15000);
    try{
      navigator.geolocation.getCurrentPosition(function(p){
        if(finished)return;
        locationPin={lat:p.coords.latitude,lon:p.coords.longitude};
        z=Math.max(z,14);
        cx=xOf(p.coords.longitude,z); cy=yOf(p.coords.latitude,z);
        layer.innerHTML=''; live={}; render();
        finish('Your location is marked on the map.');
      },function(e){
        finish(e.code===1?'Location blocked. Allow location for this site or enter an address.':
          e.code===3?'Location timed out. Tap Locate to retry.':'Location unavailable. Check device settings or enter an address.');
      },{timeout:10000});
    }catch(err){finish('Location unavailable. Check site permissions.');}
  };

  window.addEventListener('resize',render);
  render();
})();

}

if (typeof document !== "undefined") {
(function(){var form=document.getElementById('map-directions'),out=document.getElementById('map-directions-result');if(!form||form.dataset.wired)return;form.dataset.wired='1';var request=0;
document.getElementById('map-start-here').onclick=function(){if(!navigator.geolocation){out.textContent='Location is unavailable. Enter a starting point.';return;}navigator.geolocation.getCurrentPosition(function(p){form.elements.from.value=p.coords.latitude+','+p.coords.longitude;},function(){out.textContent='Could not get your location. Enter a starting point.';},{timeout:10000});};
form.onsubmit=async function(e){e.preventDefault();var id=++request;document.getElementById('map').dispatchEvent(new CustomEvent('map-route',{detail:[]}));out.textContent='Finding directions…';try{var q=new URLSearchParams(new FormData(form)),r=await fetch('/routes',{method:'POST',body:q,headers:{Accept:'application/json'}}),d=await r.json();if(id!==request)return;if(!r.ok)throw new Error(d.error||'Directions are unavailable.');out.replaceChildren();if(d.estimate){out.textContent='Road directions are unavailable on this instance. A straight-line estimate is not navigation.';return;}var summary=document.createElement('p');summary.textContent=d.summary;out.appendChild(summary);var list=document.createElement('ol');(d.steps||[]).forEach(function(s){var item=document.createElement('li');item.textContent=s.Text;list.appendChild(item);});out.appendChild(list);document.getElementById('map').dispatchEvent(new CustomEvent('map-route',{detail:d.shape||[]}));}catch(e){if(id===request)out.textContent=e.message||'Could not load directions.';}};
})();
}

if (typeof document !== "undefined" && document.getElementById("app-editor-state")) {
const initial=JSON.parse(document.getElementById("app-editor-state").textContent);

var codeEl = document.getElementById('code');
var preview = document.getElementById('preview');
var appIcon = initial.icon;
var editSlug = initial.slug;

// Pre-populate fields
codeEl.value = initial.html;
document.getElementById('appName').value = initial.name;
document.getElementById('appSlugInput').value = editSlug;
document.getElementById('appDesc').value = initial.description;
document.getElementById('appTags').value = initial.tags;
document.getElementById('appPublic').checked = initial.public;

const aiEdit = document.querySelector('form.ai-edit');
const instruction = aiEdit.elements.instruction;
const editStatus = aiEdit.querySelector('[data-edit-status]');
const applyEdit = aiEdit.querySelector('button');
const nameField = document.getElementById('appName');
const saveButton = document.querySelector('[data-app-action="saveApp"]');
let savedCode = codeEl.value, savedName = nameField.value;
let previewTimer;
codeEl.addEventListener('input', () => {
  clearTimeout(previewTimer);
  previewTimer = setTimeout(showPreview, 350);
});
showPreview();
aiEdit.addEventListener('submit', async event => {
  event.preventDefault();
  if (applyEdit.disabled) return;
  if (saveButton.disabled || codeEl.value.trim() !== savedCode.trim() || nameField.value.trim() !== savedName.trim()) {
    editStatus.textContent = 'Save your code and name before applying an AI edit.';
    return;
  }
  const controls = [instruction, applyEdit, codeEl, nameField, saveButton, document.querySelector('[data-app-action="deleteApp"]')];
  controls.forEach(el => el.disabled = true);
  const started = Date.now();
  const base = '/apps/' + encodeURIComponent(editSlug);
  let active = true, polling = false;
  editStatus.textContent = 'Applying your change… Keep this tab open.';
  applyEdit.textContent = 'Editing…';
  const clock = setInterval(() => {
    applyEdit.textContent = 'Editing · ' + Math.floor((Date.now()-started)/1000) + 's';
  }, 1000);
  const poll = setInterval(async () => {
    if (polling || document.hidden) return;
    polling = true;
    try {
      const response = await fetch(base+'/edit?progress=1', {cache:'no-store', headers:{Accept:'application/json'}});
      const update = await response.json();
      if (active && update.status) editStatus.textContent = update.status + '. Keep this tab open.';
    } catch (_) { /* Only the original POST determines the outcome. */ }
    finally { polling = false; }
  }, 4000);
  try {
    const response = await fetch(base+'/ai-edit', {
      method:'POST', headers:{Accept:'application/json','Content-Type':'application/json','X-App-Editor':'1'},
      body: JSON.stringify({instruction:instruction.value})
    });
    const data = await response.json();
    if (data.error) {
      editStatus.textContent = data.error;
      return;
    }
    if (!response.ok || !data.html || !data.name) throw Error();
    codeEl.value = data.html;
    savedCode = codeEl.value;
    savedName = nameField.value = data.name;
    appIcon = data.icon;
    showPreview();
    instruction.value = '';
    document.getElementById('savedAt').textContent = 'Last saved just now';
    const versions = document.createElement('a');
    versions.href = base+'/versions';
    versions.textContent = 'Version history';
    document.getElementById('app-version-link').replaceChildren(versions);
    document.getElementById('page-title').textContent = 'Edit ' + data.name;
    editStatus.textContent = 'Changes saved. Try the updated preview below.';
  } catch (_) {
    editStatus.textContent = 'Couldn’t confirm the result. Check Versions before trying again to avoid paying twice.';
  } finally {
    active = false;
    clearInterval(clock);
    clearInterval(poll);
    controls.forEach(el => el.disabled = false);
    applyEdit.textContent = 'Apply';
  }
});

codeEl.addEventListener('keydown', function(e) {
  if (e.key === 'Tab') {
    e.preventDefault();
    var start = this.selectionStart, end = this.selectionEnd;
    this.value = this.value.substring(0, start) + '  ' + this.value.substring(end);
    this.selectionStart = this.selectionEnd = start + 2;
  }
});

function showPreview() {
  clearTimeout(previewTimer);
  const draft = codeEl.value !== savedCode;
  document.getElementById('preview-title').textContent = draft ? 'Unsaved preview' : 'Preview';
  if (draft) {
    preview.srcdoc = codeEl.value;
    return;
  }
  // Use the same document as Open App, without granting the editor a service bridge.
  preview.src = '/apps/' + encodeURIComponent(editSlug) + '?raw=1';
  preview.removeAttribute('srcdoc');
}

function updatePreview() { showPreview(); }

function saveApp() {
  var name = document.getElementById('appName').value.trim();
  var newSlug = document.getElementById('appSlugInput').value.trim().toLowerCase().replace(/[^a-z0-9-]/g,'').replace(/^-|-$/g,'');
  var desc = document.getElementById('appDesc').value.trim();
  var tags = (document.getElementById('appTags').value || '').trim();
  var html = codeEl.value.trim();
  if (!name) { document.getElementById('statusMsg').textContent = 'App name is required'; return; }
  if (!html) { document.getElementById('statusMsg').textContent = 'No code to save'; return; }

  saveButton.disabled = true;
  // If slug changed, rename first
  if (newSlug && newSlug !== editSlug) {
    document.getElementById('statusMsg').textContent = 'Renaming...';
    fetch('/apps/' + editSlug, {
      method: 'PATCH',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ slug: newSlug })
    }).then(function(r){ return r.json(); }).then(function(data){
      if (data.error) { saveButton.disabled = false; document.getElementById('statusMsg').textContent = data.error; return; }
      editSlug = data.slug || newSlug;
      document.getElementById('open-saved-app').href = '/apps/' + encodeURIComponent(editSlug);
      document.getElementById('appSlugInput').value = editSlug;
      doSave();
    }).catch(function(e){ saveButton.disabled = false; document.getElementById('statusMsg').textContent = e.message; });
    return;
  }
  doSave();
  function doSave() {
  document.getElementById('statusMsg').textContent = 'Saving...';
  fetch('/apps/' + editSlug, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: name, icon: appIcon, description: desc, tags: tags, html: html, public: document.getElementById('appPublic').checked })
  })
  .then(function(r) {
    if (!r.ok) {
      return r.text().then(function(t) {
        try { var j = JSON.parse(t); throw new Error(j.error || 'Save failed'); }
        catch(e) { if (e.message) throw e; throw new Error('Save failed (status ' + r.status + ')'); }
      });
    }
    return r.json();
  })
  .then(function(data) {
    if (data.error) { document.getElementById('statusMsg').textContent = data.error; return; }
    savedCode = html;
    savedName = name;
    if (codeEl.value.trim() === html) codeEl.value = html;
    showPreview();
    var now = new Date();
    var months = ['Jan','Feb','Mar','Apr','May','Jun','Jul','Aug','Sep','Oct','Nov','Dec'];
    var ts = now.getDate() + ' ' + months[now.getMonth()] + ' ' + now.getFullYear() + ' ' + String(now.getHours()).padStart(2,'0') + ':' + String(now.getMinutes()).padStart(2,'0');
    document.getElementById('savedAt').textContent = 'Last saved ' + ts;
    document.getElementById('statusMsg').textContent = 'Saved!';
    setTimeout(function() { document.getElementById('statusMsg').textContent = ''; }, 3000);
  })
  .catch(function(e) { document.getElementById('statusMsg').textContent = e.message || 'Save failed'; })
  .finally(function(){ saveButton.disabled = false; });
  } // end doSave
}

function copyCode() {
  navigator.clipboard.writeText(codeEl.value).then(function() {
    document.getElementById('statusMsg').textContent = 'Copied!';
    setTimeout(function() { document.getElementById('statusMsg').textContent = ''; }, 2000);
  });
}

function deleteApp() {
  if (!confirm('Delete this app? This cannot be undone.')) return;
  fetch('/apps/' + editSlug + '/delete', { method: 'POST' })
  .then(function(r) { if (r.ok) window.location.href = '/apps'; else throw new Error('Delete failed'); })
  .catch(function(e) { document.getElementById('statusMsg').textContent = e.message; });
}

const actions={deleteApp,copyCode,updatePreview,saveApp};
document.querySelectorAll('[data-app-action]').forEach(button=>button.addEventListener('click',()=>actions[button.dataset.appAction]?.()));
}

if(typeof document!=='undefined'){
 document.querySelectorAll('[data-app-browse]').forEach(link=>{link.hash=location.hash;});
 const path=location.pathname;
 if(['/maps','/routes','/transit','/web'].includes(path)){
  const main=document.querySelector('main');
  if(main && !main.querySelector('.app-introduction')){
   const bar=document.createElement('div');bar.className='view-share';
   const button=document.createElement('button');button.type='button';button.textContent='Share link';
   const status=document.createElement('span');status.setAttribute('role','status');bar.append(button,status);main.appendChild(bar);
   const shared=new URLSearchParams(location.hash.slice(1));
   const form=path==='/maps'?document.getElementById('map-directions'):path==='/routes'?document.querySelector('form[action="/routes"]'):null;
   if(form)for(const key of ['from','to','mode'])if(shared.has(key)&&form.elements[key])form.elements[key].value=shared.get(key);
   if(form && shared.get('from')?.trim() && shared.get('to')?.trim()){
    const modes=['drive','walk','cycle','transit'];
    if(!modes.includes(form.elements.mode.value))form.elements.mode.value='drive';
    if(document.body.classList.contains('signed-in')){
     status.textContent='Loading shared route…';
     // Consume the journey once; refresh must not repeat a paid lookup.
     // Keep independent map-view coordinates and zoom in the shared fragment.
     const remaining=new URLSearchParams(location.hash.slice(1));
     for(const key of ['from','to','mode'])remaining.delete(key);
     const fragment=remaining.toString();
     history.replaceState(history.state,'',location.pathname+location.search+(fragment?'#'+fragment:''));
     setTimeout(()=>form.requestSubmit(),0);
    }else status.textContent='Shared journey loaded. Sign in to get directions.';
   }
   button.addEventListener('click',async()=>{
    const url=new URL(location.href);url.hash='';const state=new URLSearchParams();
    if(form){url.search='';for(const key of ['from','to','mode'])if(form.elements[key]?.value)state.set(key,form.elements[key].value);}
    if(path==='/maps'){
     const map=document.getElementById('map');if(map){url.search='';url.searchParams.set('style',map.dataset.style);for(const [key,attr] of [['lat','viewLat'],['lon','viewLon'],['z','viewZoom'],['pinlat','pinLat'],['pinlon','pinLon']])if(map.dataset[attr])state.set(key,map.dataset[attr]);}
    }
    if(path==='/transit'){url.search='';const q=document.getElementById('xquery')?.value.trim();if(q)state.set('q',q);const stop=document.getElementById('xstops')?.dataset.selectedStop;if(stop)state.set('stop',stop);}
    url.hash=state.toString();
    try{if(navigator.share)await navigator.share({title:document.title,url:url.href});else{await navigator.clipboard.writeText(url.href);status.textContent='Link copied';}}catch(error){if(error.name!=='AbortError'){status.textContent='Copy this link: ';const a=document.createElement('a');a.href=url.href;a.textContent=url.href;status.append(a);}}
   });
  }
 }
}

// Visible views check once a minute when idle. A refresh may request a shorter
// delay while work is active, easing to 30 seconds for prolonged work. Failures
// back off separately. Never overlap requests or keep
// timers running in hidden/offline pages. Returning to a view refreshes it once.
function muPollDelay(started, base) {
  return Math.min(30000, base * 2 ** Math.min(4, Math.floor(Math.max(0, Date.now() - started) / 60000)));
}
function muPollWait(delay) {
  return new Promise(resolve => {
    function done() {
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', resume);
      window.removeEventListener('online', resume);
      resolve();
    }
    function resume() { if (!document.hidden && navigator.onLine) done(); }
    const timer = setTimeout(done, delay);
    document.addEventListener('visibilitychange', resume);
    window.addEventListener('online', resume);
  });
}
function muPoll(refresh, initial = 60000) {
  let timer, busy = false, stopped = false, again = false, failures = 0, activeSince = null;
  const visible = () => !stopped && !document.hidden && navigator.onLine;
  function schedule(delay) {
    clearTimeout(timer);
    if (visible()) timer = setTimeout(run, delay);
  }
  async function run() {
    clearTimeout(timer);
    if (!visible()) return;
    if (busy) { again = true; return; }
    busy = true;
    let delay = 60000;
    try {
      delay = await refresh() || 60000; failures = 0;
      if (delay < 60000) {
        if (activeSince === null) activeSince = Date.now();
        delay = muPollDelay(activeSince, delay);
      } else activeSince = null;
    }
    catch (_) { delay = Math.min(60000 * 2 ** failures++, 300000); }
    finally { busy = false; const retry = again; again = false; schedule(retry ? 0 : delay); }
  }
  function resume() { clearTimeout(timer); if (visible()) run(); }
  document.addEventListener('visibilitychange', resume);
  window.addEventListener('online', resume);
  window.addEventListener('offline', () => clearTimeout(timer));
  window.addEventListener('pagehide', () => { stopped = true; clearTimeout(timer); });
  window.addEventListener('pageshow', event => { if (event.persisted) { stopped = false; resume(); } });
  schedule(initial);
  return run;
}

// Only active builds render a watcher. The server handles redirects and retry links.
(function () {
  if (typeof document === 'undefined') return;
  const watch = document.querySelector('[data-build-watch]');
  if (!watch) return;
  const state = watch.querySelector('[data-build-state]');
  const detail = watch.querySelector('[data-build-detail]');
  muPoll(async () => {
    const response = await fetch(location.href, { headers: { Accept: 'application/json' }, cache: 'no-store' });
    if (!response.ok || response.redirected) throw Error('Build status unavailable');
    const build = await response.json();
    if (build.state === 'complete' || build.state === 'failed') {
      location.reload();
      return;
    }
    state.textContent = build.state;
    detail.textContent = build.error || '';
    return 5000;
  }, 5000);
})();

// Update only message/list regions. Composers, focus and drafts stay mounted.
(function () {
  if (typeof document === 'undefined') return;
  const reader = document.querySelector('[data-inbox-watch]');
  const list = document.querySelector('[data-inbox-list]');
  if (!reader && !list) return;
  let stopped = false;
  function delay() {
    return reader && (reader.querySelector('[data-work-pending="true"]') || reader.querySelector('[data-inbox-state]')?.textContent.trim()) ? 3000 : 60000;
  }
  async function check() {
    if (stopped || document.hidden || !navigator.onLine) return;
    if (window.getSelection()?.toString()) return;
    const region = reader ? reader.querySelector('[data-inbox-messages]') : list;
    if (!region || region.contains(document.activeElement) || region.querySelector('input[name="id"]:checked')) return;
    // Never replace messages while an existing synchronous streaming client
    // is writing into the same reader.
    if (reader?.querySelector('button[type="submit"]:disabled')) return;
    const response = await fetch(location.href, {headers: {Accept: 'text/html'}, cache: 'no-store', signal: AbortSignal.timeout(15000)});
    if (!response.ok || response.redirected || !response.headers.get('content-type')?.includes('text/html')) throw Error('Inbox refresh failed');
    const page = new DOMParser().parseFromString(await response.text(), 'text/html');
    const incoming = page.querySelector(reader ? '[data-inbox-messages]' : '[data-inbox-list]');
    if (!incoming || stopped || document.hidden || window.getSelection()?.toString()) return;
    if (region.contains(document.activeElement) || region.querySelector('input[name="id"]:checked')) return;
    const y = window.scrollY;
    if (reader) {
      const state = reader.querySelector('[data-inbox-state]');
      const nextState = page.querySelector('[data-inbox-state]');
      if (state && nextState) state.textContent = nextState.textContent;
      const old = new Map(Array.from(region.children).map(node => [node.dataset.messageId, node]));
      // Reuse unchanged messages so open disclosures and embedded media survive.
      const nodes = Array.from(incoming.children).map(node => (old.get(node.dataset.messageId)?.innerHTML === node.innerHTML ? old.get(node.dataset.messageId) : node));
      if (nodes.length !== region.children.length || nodes.some((node,i) => node !== region.children[i])) {
        region.replaceChildren(...nodes);
      }
    } else if (region.innerHTML !== incoming.innerHTML) {
      region.replaceChildren(...incoming.childNodes);
    }
    window.scrollTo(window.scrollX, y);
    return delay();
  }
  window.addEventListener('pagehide', () => { stopped = true; });
  window.addEventListener('pageshow', event => { if (event.persisted) stopped = false; });
  const refresh = muPoll(check, delay());
  document.addEventListener('mu:activity', refresh);
  if(list)document.addEventListener('mu:answer',refresh);
})();

// The remaining controls run in pages, never in the push service worker.
if (typeof document !== 'undefined') {
// App passwords are displayed once; copying never sends them elsewhere.
document.querySelector('[data-copy-password]')?.addEventListener('click',async()=>{
 const field=document.querySelector('#app-password'),status=document.querySelector('[data-copy-status]');
 try{await navigator.clipboard.writeText(field.value);status.textContent='Copied.';}catch{field.select();status.textContent='Select and copy the password.';}
});

// Keep bookmarked setup sections useful on the Tokens page.
(function(){
 if(location.pathname!=='/account/tokens') return;
 const kind=location.hash==='#app-passwords'?'mail':location.hash==='#api-tokens'?'api':'';
 if(kind) { const url=new URL(location.href);url.searchParams.set('add',kind);url.hash='create-token-form';location.replace(url.pathname+url.search+url.hash); }
})();

// Recipient choice stays in the composer; replies retain their existing destination.
document.querySelectorAll('[data-inbox-compose]').forEach(function(form){
 const choices=form.querySelectorAll('[name="mode"]');
 const to=form.querySelector('[name="to"]');
 if(!choices.length || !to)return;
 function update(){const email=form.querySelector('[name="mode"]:checked').value==='email';to.hidden=!email;to.disabled=!email;}
 choices.forEach(choice=>choice.addEventListener('change',update));update();
});

// Event pages share formatting and timezone defaults with the main client.
document.querySelectorAll('[data-local-timezone]').forEach(field=>{
 if(!field.value){try{field.value=Intl.DateTimeFormat().resolvedOptions().timeZone||'';}catch{}}
});
formatEventTimes(document);

// Native disclosures work without JavaScript; dismiss menus consistently.
if(typeof document!=='undefined'){
 const menus=()=>document.querySelectorAll('.account-menu[open],.runtime-more[open],.action-menu[open]');
 document.addEventListener('click',event=>{menus().forEach(menu=>{if(!menu.contains(event.target))menu.open=false;});});
 document.addEventListener('keydown',event=>{if(event.key==='Escape')menus().forEach(menu=>{menu.open=false;menu.querySelector('summary').focus();});});
 document.addEventListener('focusin',event=>{menus().forEach(menu=>{if(!menu.contains(event.target))menu.open=false;});});
}

// Fill Home's cold cache after paint; leave its composer and draft untouched.
(()=>{
 const target=document.querySelector('#home-overview-content');
 if(!target)return;
 let attempts=0,refreshing=false,timer,lastRefresh=0;
 async function refresh(){
  if(!target.isConnected||document.hidden||refreshing||attempts++>=15)return;
  refreshing=true;lastRefresh=Date.now();
  try{
   const response=await fetch(target.dataset.source||'/home?view=overview',{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(10000)});
   if(!response.ok)return;
   const data=await response.json();
   if(!target.isConnected)return;
   const shortcuts=target.querySelector('.service-shortcuts');
   const focused=shortcuts?.contains(document.activeElement)?document.activeElement.getAttribute('href'):null;
   target.innerHTML=data.html;
   const updated=target.querySelector('.service-shortcuts');if(updated&&focused){Array.from(updated.querySelectorAll('a')).find(a=>a.getAttribute('href')===focused)?.focus({preventScroll:true});}
   const weather=document.querySelector("#home-weather");if(weather)weather.innerHTML=data.weather;
   target.dataset.pending=String(data.pending);
   if(data.pending)timer=setTimeout(refresh,2000);
  }catch{}finally{refreshing=false;}
 }
 function resume(){
  if(document.hidden||Date.now()-lastRefresh<1000)return;
  clearTimeout(timer);attempts=0;refresh();
 }
 document.addEventListener('visibilitychange',resume);
 window.addEventListener('focus',resume);
 window.addEventListener('pageshow',event=>{if(event.persisted)resume();});
 if(target.dataset.pending==='true')timer=setTimeout(refresh,1500);
})();

// Video controls share the app bundle; only the player API is loaded by Watch.
if(typeof document !== "undefined" && document.querySelector(".video-embed") && document.getElementById("audioBtn")){

  (function(){
    var player, timer;
    var embed=document.querySelector('.video-embed');
    var audio=document.getElementById('audioBtn');
    var play=document.getElementById('playBtn');
    var time=document.getElementById('audioTime');
    var status=document.getElementById('playbackStatus');
    var params=new URLSearchParams(location.search);
    var sequence=params.get('queue');
    function queueAction(action){
      if(!sequence||window.parent===window)return;
      window.parent.postMessage({type:'mu-video-queue',action:action,id:params.get('id'),sequence:sequence},location.origin);
    }
    for(const [key,id] of [['previous','previousVideo'],['next','nextVideo']]){
      var button=document.getElementById(id);
      button.hidden=!sequence||params.get(key)!=='1';
      button.onclick=()=>queueAction(key);
    }
    play.disabled=true;
    function updateState(){
      if(!player||!player.getPlayerState)return;
      var playing=player.getPlayerState()===1;
      play.textContent=playing?'⏸':'▶';
      play.setAttribute('aria-label',playing?'Pause':'Play');
    }
    function fmt(s){s=Math.floor(s||0);var m=Math.floor(s/60),r=s%60;return m+':'+(r<10?'0':'')+r;}
    audio.addEventListener('click',function(){
      var on=embed.classList.toggle('audio-only');
      document.getElementById('audioVis').hidden=!on;
      audio.textContent=on?'▶ Show video':'♫ Audio only';
      audio.setAttribute('aria-pressed',String(on));
      document.getElementById('audioControls').hidden=!on;
      clearInterval(timer);
      updateState();
      if(on){
        timer=setInterval(function(){
          if(!player||!player.getCurrentTime)return;
          time.textContent=fmt(player.getCurrentTime())+' / '+fmt(player.getDuration());
          updateState();
        },500);
      }else{time.textContent='';}
    });
    play.addEventListener('click',function(){
      if(!player||!player.getPlayerState)return;
      player.getPlayerState()===1?player.pauseVideo():player.playVideo();
    });
    function initPlayer(){
      if(player)return;
      player=new YT.Player('ytplayer',{events:{
        onReady:function(){play.disabled=false;updateState();},
        onStateChange:function(event){
          updateState();
          if(event.data===1)status.textContent='';
          if(event.data===0)queueAction('ended');
        },
        onAutoplayBlocked:function(){status.textContent='Press Play to continue.';},
        onError:function(){status.textContent='Playback unavailable. Try opening on YouTube.';play.disabled=true;}
      }});
    }
    window.onYouTubeIframeAPIReady=initPlayer;
    if(window.YT&&window.YT.Player)initPlayer();
    if(params.get('audio')==='1')audio.click();
  })();


}

if(typeof document !== "undefined"){
 document.querySelectorAll("[data-submit-on-change]").forEach(select=>select.addEventListener("change",()=>select.form.requestSubmit()));
}

// Keep the source cover visible when a publisher image cannot load.
if(typeof document !== 'undefined'){
 const revealCover = img => { if(img.matches?.('img[data-cover-image]'))img.hidden=true; };
 document.addEventListener('error', event => revealCover(event.target), true);
 document.querySelectorAll('img[data-cover-image]').forEach(img => {
  if(img.complete && img.naturalWidth===0)revealCover(img);
 });
}

// Filter the already rendered service directory without a round trip.
if (typeof document !== 'undefined') {
  const initServiceFilter = () => {
    const form = document.querySelector('[data-service-filter]');
    if (!form) return;
    const input = form.querySelector('input[name="q"]');
    const cards = Array.from(document.querySelectorAll('[data-service-search]'));
    const empty = document.querySelector('[data-service-empty]');
    const filter = () => {
      const query = input.value.trim().toLowerCase();
      let count = 0;
      cards.forEach(card => {
        card.hidden = !card.dataset.serviceSearch.includes(query);
        if (!card.hidden) count++;
      });
      if (empty) empty.hidden = count !== 0;
    };
    input.addEventListener('input', filter);
    form.addEventListener('submit', event => { event.preventDefault(); filter(); });
    filter();
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', initServiceFilter);
  else initServiceFilter();
}

// Server diagnostics may scan stores; load them after the page is visible.
(()=>{
 const target=document.querySelector('[data-server-snapshot]');
 if(!target||target.dataset.pending!=='true')return;
 let attempts=0;
 async function refresh(){
  if(!target.isConnected||attempts++>=30)return;
  try{
   const response=await fetch('/admin/server?view=snapshot',{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(10000)});
   if(!response.ok)return;
   const data=await response.json();
   target.innerHTML=data.html;
   if(data.pending)setTimeout(refresh,2000);
  }catch{if(target.isConnected)setTimeout(refresh,3000);}
 }
 setTimeout(refresh,1000);
})();

}

if(typeof document!=='undefined'){
function imgCookie(n){var m=document.cookie.match('(^|;)\\s*'+n+'\\s*=\\s*([^;]+)');return m?m.pop():'';}
function imgGenerate(){
 var p=document.getElementById('img-prompt').value.trim();
 if(!p){return;}
 var btn=document.getElementById('img-go'),st=document.getElementById('img-status');
 btn.disabled=true;st.textContent='Generating… this takes up to a minute.';
 fetch('/images',{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':imgCookie('csrf_token')},credentials:'same-origin',body:JSON.stringify({prompt:p})})
 .then(function(r){return r.json().then(function(j){return {ok:r.ok,j:j}})})
 .then(function(res){
  btn.disabled=false;
  if(!res.ok||res.j.error){st.textContent=res.j.error||'Failed';return;}
  st.textContent='';
  // Show it here, where the person is looking. This used to render the
  // image and then immediately reload the page, so nobody ever saw it —
  // you landed back on /images and had to scroll to find your own picture.
  var r=document.getElementById('img-result');
  r.innerHTML='<a href="'+res.j.url+'" target="_blank"><img src="'+res.j.url+'" alt="" class="img-full"></a>'+
              '<div class="form-actions"><button type="button" data-id="'+res.j.id+'" data-next="true" data-image-share class="mini-btn">Share</button>'+
              '<button type="button" data-id="'+res.j.id+'" data-image-delete class="mini-btn btn-danger">Delete</button></div>'+
              '<p data-image-status role="status" class="text-sm text-muted">Saved to your images.</p>';
  r.scrollIntoView({block:'nearest'});
  // Add it to the gallery too, so the page matches what a reload would show.
  var g=document.getElementById('img-gallery'),e=document.getElementById('img-empty');if(e)e.remove();
  if(g){
   var d=document.createElement('div');d.className='relative';
   d.innerHTML='<a href="'+res.j.url+'" target="_blank"><img src="'+res.j.url+'" alt="" class="w-full rounded-lg d-block"></a>';
   g.insertBefore(d,g.firstChild);
  }
  document.getElementById('img-prompt').value='';
 }).catch(function(err){btn.disabled=false;st.textContent='Error: '+err;});
}
function imgShare(btn){
 var id=btn.dataset.id,next=btn.dataset.next==='true';
 btn.disabled=true;
 fetch('/images',{method:'POST',headers:{'Content-Type':'application/json','X-CSRF-Token':imgCookie('csrf_token')},credentials:'same-origin',body:JSON.stringify({id:id,public:next})})
 .then(function(r){return r.json().then(function(j){return {ok:r.ok,j:j}})})
 .then(function(res){
  btn.disabled=false;
  if(!res.ok||res.j.error){return;}
  if(next){btn.textContent='Shared ✓';btn.dataset.next='false';}
  else{btn.textContent='Share';btn.dataset.next='true';}
 }).catch(function(){btn.disabled=false;});
}

async function imgDelete(btn){
 if(!window.confirm('Delete this image? This cannot be undone.'))return;
 var status=btn.parentElement.parentElement.querySelector('[data-image-status]');
 btn.disabled=true;
 if(status)status.textContent='Deleting…';
 try{
  var response=await fetch('/images',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json','X-CSRF-Token':getCsrfToken()},body:JSON.stringify({id:btn.dataset.id,action:'delete'})});
  var result=await response.json();
  if(!response.ok||!result.deleted)throw Error(result.error||'Could not delete the image. Please try again.');
  // Reload the collection so public and search copies disappear as well.
  window.location.assign('/images');
 }catch(error){
  btn.disabled=false;
  if(status)status.textContent=error.message||'Could not delete the image. Please try again.';
 }
}
 document.addEventListener('click',function(event){var button=event.target.closest('[data-image-delete]');if(button){event.preventDefault();imgDelete(button);}});
document.addEventListener('submit',function(event){if(event.target.matches('[data-image-generate]')){event.preventDefault();imgGenerate();}});
document.addEventListener('click',function(event){var button=event.target.closest('[data-image-share]');if(button){imgShare(button);}});
}

if (typeof document !== "undefined") {
// Keep the edition stable while someone reads, types or follows up.
(()=>{
 const greeting=document.querySelector('[data-public-greeting]');
 if(!greeting)return;
 function greet(){
   const hour=new Date().getHours();
   const period=hour<12?'morning':hour<18?'afternoon':'evening';
   greeting.textContent='Good '+period+', how can I help?';
 }
 greet();
 const form=document.querySelector('[data-demo-form]');
 let last=Date.now();
 async function refresh(){
   if(document.hidden || Date.now()-last<300000 || !greeting.isConnected)return;
   last=Date.now();
   greet();
   try{
     const response=await fetch('/?view=live',{redirect:'error',signal:AbortSignal.timeout(10000)});
     if(!response.ok)return;
     const data=await response.json();
     const live=document.getElementById('guest-live');
     if(!live||!greeting.isConnected)return;
     if(!live.contains(document.activeElement))live.outerHTML=data.cards;
     const recent=document.getElementById('guest-recent');
     if(recent && data.recent && !recent.contains(document.activeElement))recent.outerHTML=data.recent;
     if(form?.querySelector('textarea').value||form?.matches(':focus-within')||document.querySelector('[data-demo-responses] .turn'))return;
     if(form)form.dataset.edition=data.edition;
   }catch{/* Retain the last visible edition on network failure. */}
 }
 setInterval(refresh,300000);
 document.addEventListener('visibilitychange',refresh);
})();

// Public introduction: bounded server-side, with no saved private thread.
(()=>{'use strict';
 const form=document.querySelector('[data-demo-form]');if(!form)return;
 const input=form.querySelector('textarea'),button=form.querySelector('button'),log=document.querySelector('[data-demo-responses]'),status=document.querySelector('[data-demo-status]');
 const resize=fitComposer(input);
 const history=[];let busy=false;
 input.addEventListener('keydown',event=>{
  if(event.key==='Enter'&&!event.repeat&&!event.shiftKey&&!event.altKey&&!event.isComposing&&event.keyCode!==229){event.preventDefault();if(!busy)form.requestSubmit();}
 });
 form.addEventListener('submit',async event=>{
  event.preventDefault();const prompt=input.value.trim();if(busy||!prompt)return;busy=true;button.disabled=true;status.textContent='';document.body.classList.add('demo-active');log.setAttribute('aria-busy','true');
  const turn=document.createElement('section');turn.className='turn';const question=document.createElement('div');question.className='request';question.textContent=prompt;const answer=document.createElement('div');answer.className='answer';answer.textContent='Working…';turn.append(question,answer);log.append(turn);input.value='';resize();input.focus({preventScroll:true});form.scrollIntoView({block:'nearest'});
  try{
   const response=await fetch('/',{method:'POST',credentials:'same-origin',headers:{'Content-Type':'application/json','X-CSRF-Token':decodeURIComponent((document.cookie.match(/(?:^|; )csrf_token=([^;]+)/)||[])[1]||'')},body:JSON.stringify({prompt,edition:form.dataset.edition,history:history.slice(-4)}),signal:AbortSignal.timeout(50000)});
   const result=await response.json();if(!response.ok){const error=Error(result.error||'Please try again.');error.status=response.status;throw error;}answer.innerHTML=result.html;history.push({Role:'user',Text:prompt},{Role:'assistant',Text:result.text.slice(0,2000)});
   if(history.length>4)history.splice(0,2);
   if(document.activeElement===input)turn.scrollIntoView({block:'nearest'});
  }catch(error){answer.textContent=error.message;if(!input.value){input.value=prompt;resize();}if(error.status===429){const link=document.createElement('a');link.href='/login';link.textContent='Sign in to continue';answer.replaceChildren(link);}}
  finally{busy=false;button.disabled=false;log.removeAttribute('aria-busy');}
 });
})();

(()=>{
 const box=document.querySelector('[data-group-invitation]');if(!box)return;
 const key='micro-group-invite-'+box.dataset.groupInvitation;
 try {
  const token=location.hash.slice(1);
  if(/^(?:[a-f0-9]{64}|[A-Za-z0-9_-]{22})$/.test(token)){sessionStorage.setItem(key,token);history.replaceState(null,'',location.pathname+location.search);}
  const saved=sessionStorage.getItem(key)||'';
  if(saved)fetch(location.pathname+location.search,{method:'POST',headers:{'Content-Type':'application/x-www-form-urlencoded'},body:new URLSearchParams({action:'preview',token:saved})}).then(r=>r.json()).then(info=>{const p=box.querySelector('[data-invitation-description]');if(p)p.textContent=info.name?'@'+info.inviter+' invited you to '+info.name+'. Members can read earlier group conversations. Your personal messages stay private.':info.error||'Invitation unavailable.';}).catch(()=>{});
  const field=box.querySelector('[data-invitation-token]');if(field){field.value=sessionStorage.getItem(key)||'';field.form.addEventListener('submit',()=>sessionStorage.removeItem(key));}
 } catch (_) {}
})();

(()=>{
var topic="";
let roomWs;
let currentRoomId = null;
let roomRetries = 0;
let roomPending = null;
const roomMessageIDs = new Set();
function roomStatus(text, ready) {
 const status=document.getElementById('room-status'); if(status)status.textContent=text;
 const send=document.querySelector('#chat-form button'); if(send)send.disabled=!ready;
}

function connectRoomWebSocket(roomId) {
  if (roomWs && roomWs.readyState === WebSocket.OPEN && currentRoomId === roomId) {
    return;
  }

  if (roomWs) {
    roomWs.close();
  }

  const isReconnect = currentRoomId === roomId;
  currentRoomId = roomId;

  if (!isReconnect) {
    roomPending = null;
    roomMessageIDs.clear();
    const messagesDiv = document.getElementById('messages');
    if (messagesDiv) {
      messagesDiv.innerHTML = '';
    }
  }

  const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
  roomStatus('Connecting…', false);
  const socket = roomWs = new WebSocket(protocol + '//' + window.location.host + '/chat?id=' + roomId);

  roomWs.onopen = function() {
    if(roomWs !== socket)return;
    roomRetries = 0;
    roomStatus('', true);
  };

  roomWs.onmessage = function(event) {
    if(roomWs !== socket)return;
    const msg = JSON.parse(event.data);

    if (msg.type === 'receipt') {
      if (roomPending && msg.message_id === roomPending.id) {
        if (msg.status === 'saved') completeRoomMessage(msg.message_id);
        else { roomPending.sending = false; roomStatus(msg.error || 'Message not saved. Try again.', true); }
      }
      return;
    }
    if (msg.wire_id && msg.username === roomFromPage()?.username) completeRoomMessage(msg.wire_id);
    if (msg.type === 'user_list') {
      updateUserList(msg.users);
    } else {
      displayRoomMessage(msg, true);
    }
  };

  roomWs.onclose = function(event) {
    if(roomWs !== socket)return;
    if(roomPending) roomPending.sending = false;
    roomStatus('Disconnected. Reconnecting…', false);
    if (event.code === 1013 && event.reason) {
      showToast(event.reason, 'error');
    }
    if(event.code === 1008) { roomStatus(event.reason || 'Sign in again to continue.', false); return; }
    if (roomFromPage()?.authenticated && currentRoomId === roomId) {
      if(roomRetries >= 5) { roomStatus('Connection lost. Reload to reconnect.', false); return; }
      const delay = Math.min(1000 * (2 ** roomRetries++), 16000);
      setTimeout(() => { if(roomWs === socket && roomFromPage()?.id === roomId) connectRoomWebSocket(roomId); }, delay);
    }
  };

  roomWs.onerror = function(error) {
    console.error('WebSocket error:', error);
  };
}

function displayRoomMessage(msg, shouldScroll = true) {
  const messagesDiv = document.getElementById('messages');
  if (!messagesDiv || (msg.system && /^@\S+ (joined|left)$/.test(msg.content))) return;

  const messageKey = msg.id || JSON.stringify([msg.username, msg.timestamp, msg.content, msg.system]);
  if(roomMessageIDs.has(messageKey)) return;
  roomMessageIDs.add(messageKey);
  const msgDiv = document.createElement('div');
  msgDiv.className = 'message';

  const when = msg.timestamp ? Math.floor(Date.parse(msg.timestamp) / 1000) : 0;
  const timeSpan = when > 0 ?
    ' <span class="msg-when" data-timestamp="' + when + '">' + timeAgo(when) + '</span>' : '';

  if (msg.system) {
    msgDiv.className = 'message message-system';
    msgDiv.textContent = msg.content;
    if (timeSpan) msgDiv.innerHTML = msgDiv.innerHTML + timeSpan;
    messagesDiv.appendChild(msgDiv);
    if (shouldScroll) messagesDiv.scrollTop = messagesDiv.scrollHeight;
    return;
  }

  const byline = document.createElement('span');
  byline.className = msg.is_llm ? 'llm' : 'you';
  if(msg.is_llm) byline.textContent = msg.username || 'Assistant';
  else {
    const author = document.createElement('a');
    author.href = '/@' + encodeURIComponent(msg.username || '');
    author.textContent = msg.username || '';
    byline.appendChild(author);
  }
  byline.insertAdjacentHTML('beforeend', timeSpan);

  let content;
  if (msg.is_llm) {
    content = renderMarkdown(msg.content);
  } else {
    content = msg.content.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
    content = linkifyText(content);
    content = '<p>' + content.replace(/\n/g, '<br>') + '</p>';
  }

  msgDiv.appendChild(byline);
  msgDiv.insertAdjacentHTML('beforeend', content);
  messagesDiv.appendChild(msgDiv);

  if (shouldScroll) {
    messagesDiv.scrollTop = messagesDiv.scrollHeight;
  }
}

function linkifyText(text) {
  const urlRegex = /(https?:\/\/[^\s]+)/g;
  return text.replace(urlRegex, '<a href="$1" target="_blank" rel="noopener noreferrer">$1</a>');
}

function renderMarkdown(text) {
  var esc = function (s) {
    return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;');
  };

  var fences = [];
  var src = esc(text).replace(/```[a-z]*\n?([\s\S]*?)```/g, function (_, code) {
    fences.push(code);
    return '\u0000FENCE' + (fences.length - 1) + '\u0000';
  });

  var inline = function (s) {
    return s
      .replace(/`([^`]+?)`/g, '<code>$1</code>')
      .replace(/\*\*([^*]+?)\*\*/g, '<strong>$1</strong>')
      .replace(/(^|[^*])\*([^*]+?)\*/g, '$1<em>$2</em>')
      .replace(/\[([^\]]+?)\]\((https?:\/\/[^)\s]+?)\)/g,
        '<a href="$2" target="_blank" rel="noopener noreferrer">$1</a>');
  };

  var out = [];
  var list = null; // 'ul' or 'ol' while one is open
  var closeList = function () {
    if (list) { out.push('</' + list + '>'); list = null; }
  };
  var openList = function (kind) {
    if (list !== kind) { closeList(); out.push('<' + kind + '>'); list = kind; }
  };

  var lines = src.split('\n');
  var para = [];
  var flushPara = function () {
    if (para.length) { out.push('<p>' + inline(para.join('<br>')) + '</p>'); para = []; }
  };

  for (var i = 0; i < lines.length; i++) {
    var line = lines[i];
    var fence = line.match(/^\u0000FENCE(\d+)\u0000$/);
    if (fence) {
      flushPara(); closeList();
      out.push('<pre><code>' + fences[+fence[1]] + '</code></pre>');
      continue;
    }
    if (!line.trim()) { flushPara(); closeList(); continue; }

    var heading = line.match(/^(#{1,6})\s+(.*)$/);
    if (heading) {
      flushPara(); closeList();
      var level = Math.min(heading[1].length + 2, 4);
      out.push('<h' + level + '>' + inline(heading[2]) + '</h' + level + '>');
      continue;
    }
    var bullet = line.match(/^\s*[-*+]\s+(.*)$/);
    if (bullet) {
      flushPara(); openList('ul');
      out.push('<li>' + inline(bullet[1]) + '</li>');
      continue;
    }
    var numbered = line.match(/^\s*\d+[.)]\s+(.*)$/);
    if (numbered) {
      flushPara(); openList('ol');
      out.push('<li>' + inline(numbered[1]) + '</li>');
      continue;
    }
    var quote = line.match(/^&gt;\s?(.*)$/);
    if (quote) {
      flushPara(); closeList();
      out.push('<blockquote>' + inline(quote[1]) + '</blockquote>');
      continue;
    }
    if (/^\s*([-*_])\s*\1\s*\1[\s\-*_]*$/.test(line)) {
      flushPara(); closeList();
      out.push('<hr>');
      continue;
    }
    para.push(line);
  }
  flushPara(); closeList();

  return out.join('');
}

function updateUserList(users) {
  var container = document.getElementById('chat-users');
  if (!container) {
    var messagesDiv = document.getElementById('messages');
    if (!messagesDiv) return;
    container = document.createElement('div');
    container.id = 'chat-users';
    messagesDiv.insertBefore(container, messagesDiv.firstChild);
  }
  container.replaceChildren();
  (users || []).forEach(function(u) {
    var link = document.createElement('a');
    link.href = '/@' + encodeURIComponent(u);
    link.title = 'View profile';
    link.textContent = '@' + u;
    container.appendChild(link);
  });
}

function sendRoomMessage(form) {
  const input = form.querySelector('[name="prompt"]');
  if (!input) return;

  const content = input.value.trim();

  if (content && roomWs && roomWs.readyState === WebSocket.OPEN) {
    if(roomPending?.sending) return;
    if(!roomPending || roomPending.content !== content) roomPending = {id: crypto.randomUUID(), content, sending: false};
    roomPending.sending = true;
    roomStatus('Sending…', false);
    roomWs.send(JSON.stringify({ content, message_id: roomPending.id }));
  } else if(content) { roomStatus('Not connected yet. Your message has not been sent.', false);
  }
}

function completeRoomMessage(id) {
  if(!roomPending || roomPending.id !== id) return;
  const input = document.querySelector('#chat-form [name="prompt"]');
  if(input && input.value.trim() === roomPending.content) input.value = '';
  roomPending = null;
  roomStatus('', true);
}

function roomFromPage() {
  const el = document.getElementById('room-data');
  if (!el) return null;
  try {
    const d = JSON.parse(el.textContent);
    return d && d.id ? d : null;
  } catch (e) {
    return null;
  }
}

function initRoomChat() {
  const currentRoomData = roomFromPage();

  if (!currentRoomData) {
    if (roomWs) { roomWs.close(); roomWs = null; }
    currentRoomId = null;
    return;
  }

  {
    topic = currentRoomData.title;

    const topicInput = document.getElementById('topic');
    if (topicInput) {
      topicInput.value = currentRoomData.title;
    }

    if(currentRoomData.authenticated && !currentRoomData.encrypted) connectRoomWebSocket(currentRoomData.id);

    const chatForm = document.getElementById('chat-form');
    if (chatForm) {
      chatForm.hidden = !!currentRoomData.encrypted;
      chatForm.onsubmit = function(e) {
        e.preventDefault();
        sendRoomMessage(this);
        return false;
      };

      const input = chatForm.querySelector('[name="prompt"]');
      if (input) {
        input.onkeydown = function(e) { if(e.key==='Enter'&&(e.ctrlKey||e.metaKey)&&!e.shiftKey&&!e.altKey&&!e.isComposing&&e.keyCode!==229) { e.preventDefault(); chatForm.requestSubmit(); } };
        input.placeholder = 'Type your message...';
      }
    }
  }
}

if(document.readyState === 'loading') document.addEventListener('DOMContentLoaded', initRoomChat); else initRoomChat();
window.addEventListener('pageshow', e => { if(e.persisted) { roomRetries=0; initRoomChat(); } });
window.addEventListener('pagehide', () => { currentRoomId=null; if(roomWs){const s=roomWs;roomWs=null;s.close();} });


})();

}

// One live work projection for personal chats, Inbox and shared rooms.
(function(){
 if(typeof document === 'undefined'||document.body?.classList?.contains('root-conversation'))return;
 const inFlight=new WeakSet();
 async function refresh(root){
  if(inFlight.has(root)||document.hidden||!navigator.onLine)return;
  const source=root.dataset.conversationActivity;inFlight.add(root);
  try{
   const response=await fetch(source,{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(15000)});
   if(!root.isConnected||root.dataset.conversationActivity!==source)return;
   if(response.status===401||response.status===403||response.status===404){root.replaceChildren();root.dataset.workPending='false';root.dataset.deliveries='[]';delete root.dataset.rendered;return;}
   if(!response.ok)throw Error('Activity refresh failed');
   const result=await response.json();
   if(!root.isConnected||root.dataset.conversationActivity!==source)return;
   const pending=String(result.pending===true), deliveries=JSON.stringify(result.deliveries||[]);
   const changed=(root.dataset.workPending!==pending&&(pending==='true'||root.dataset.workPending!==undefined))||(root.dataset.deliveries!==undefined&&root.dataset.deliveries!==deliveries);
   root.dataset.workPending=pending;root.dataset.deliveries=deliveries;
   if(root.dataset.rendered!==result.html&&!root.contains(document.activeElement)){const expanded=!!root.querySelector('details[open]');root.innerHTML=result.html;root.dataset.rendered=result.html;if(expanded&&root.querySelector('details'))root.querySelector('details').open=true;}
   if(changed)document.dispatchEvent(new Event('mu:activity'));
  }finally{inFlight.delete(root);}
 }
 const update=muPoll(async()=>{
  const roots=Array.from(document.querySelectorAll('[data-conversation-activity]'));
  await Promise.all(roots.map(refresh));
  return roots.some(root=>root.dataset.workPending==='true')?5000:60000;
 },0);
 document.addEventListener('mu:conversation',update);
})();

if (typeof document !== 'undefined') {
  const initReferenceIndex = () => {
    const wide = matchMedia('(min-width:901px)');
    document.querySelectorAll('[data-reference-index]').forEach(index => {
      const fit = () => { index.open = wide.matches; };
      fit(); wide.addEventListener('change', fit);
    });
  };
  if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', initReferenceIndex);
  else initReferenceIndex();
}

// Explain the two installed experiences once, without changing installation identity.
(function () {
 if (typeof document === 'undefined') return;
 if (!(window.matchMedia('(display-mode: standalone)').matches || navigator.standalone)) return;
 if (location.pathname !== '/home') return;
 try { if (localStorage.getItem('mu-install-experiences-v1')) return; } catch (_) { return; }
 const main = document.querySelector('main');
 if (!main) return;
 const notice = document.createElement('section'); notice.className = 'record-card';
 const text = document.createElement('p'); text.textContent = 'The Micro PWA opens your full home. The standalone assistant client is available separately.';
 const actions = document.createElement('div'); actions.className = 'form-actions';
 const open = document.createElement('a'); open.className = 'btn'; open.href = '/app/'; open.textContent = 'Open client';
 const dismiss = document.createElement('button'); dismiss.type = 'button'; dismiss.textContent = 'Dismiss';
 dismiss.addEventListener('click', () => { try { localStorage.setItem('mu-install-experiences-v1', '1'); } catch (_) {} notice.remove(); });
 actions.append(open, dismiss); notice.append(text, actions); main.prepend(notice);
})();

// A hosted agent app is a customer view, with no background network polling.
if (typeof document !== 'undefined') (function () {
 const base=document.body.dataset.agentApp;
 if(!base)return;
 const $=selector=>document.querySelector(selector);
 const status=$('[data-app-status]');
 const report=text=>{if(status)status.textContent=text;};
 if('serviceWorker' in navigator)navigator.serviceWorker.register(base+'sw.js',{scope:base}).catch(()=>{});
 let install;
 window.addEventListener('beforeinstallprompt',event=>{event.preventDefault();install=event;$('[data-app-install]').hidden=false;});
 $('[data-app-install]').addEventListener('click',async()=>{if(!install)return;await install.prompt();install=null;$('[data-app-install]').hidden=true;});
 window.addEventListener('appinstalled',()=>{$('[data-app-install]').hidden=true;});
 window.addEventListener('offline',()=>report('You’re offline. Reconnect to send your message.'));
 window.addEventListener('online',()=>report('Back online.'));
 const form=$('[data-app-chat]');if(!form)return;
 const messages=$('[data-app-messages]'),chats=$('[data-app-chats]');
 let current='',busy=false;
 // Booking IDs identify purchases, never authorize them. Ownership is checked
 // on the server. Keep only booking recovery references, never chat text/tokens.
 const key='agent-app-booking:'+base;
 let session=new URL(location.href).searchParams.get('session')||'';
 const read=key=>{try{return sessionStorage.getItem(key)||'';}catch{return '';}};
 const save=(key,value)=>{try{sessionStorage.setItem(key,value);}catch{}};
 session=session||read(key);if(session)save(key,session);
 let reference=read(key+':reference');
 async function request(path,body){
  const response=await fetch(base+path,{method:body===undefined?'GET':'POST',credentials:'same-origin',cache:'no-store',headers:{'Content-Type':'application/json','X-CSRF-Token':getCsrfToken()},body:body===undefined?undefined:JSON.stringify(body)});
  if(!response.ok)throw Error((await response.text()).trim()||'Request failed');return response.json();
 }
 function append(role,text){const row=document.createElement('article');row.className='record-card';const label=document.createElement('strong');label.textContent=role==='person'?'You':document.title;const content=document.createElement('div');content.className='agent-app-text';content.textContent=text;row.append(label,content);messages.appendChild(row);}
 async function list(){const rows=await request('chats');chats.replaceChildren(new Option('New chat',''));rows.forEach(row=>chats.add(new Option(row.title,row.id)));chats.value=current;}
 async function open(id){current=id;messages.replaceChildren();if(id){const rows=await request('chats/'+encodeURIComponent(id));rows.forEach(row=>append(row.role,row.text));}chats.value=id;}
 chats.addEventListener('change',()=>{if(busy){chats.value=current;return;}open(chats.value).catch(e=>report(e.message));});
 $('[data-app-new]').addEventListener('click',()=>{if(!busy)open('').catch(e=>report(e.message));});
 form.addEventListener('submit',async event=>{
  event.preventDefault();if(busy)return;const prompt=form.elements.prompt.value.trim();if(!prompt)return;
  busy=true;form.querySelector('button').disabled=true;chats.disabled=true;report('Thinking…');
  try{const result=await request('chat',{prompt,thread:current,session});current=result.thread;form.elements.prompt.value='';report('');await open(current);await list();}
  catch(e){report(e.message);}
  finally{busy=false;form.querySelector('button').disabled=false;chats.disabled=false;}
 });
 const book=$('[data-app-book]'),check=$('[data-app-check]'),start=$('[data-app-start]'),payment=$('[data-app-session]');
 function showSession(s){
  session=s.id;save(key,session);check.hidden=false;start.hidden=s.status!=='paid';
  payment.textContent=s.status==='active'?'Session active until '+new Date(s.ends_at*1000).toLocaleTimeString():s.status==='paid'?'Payment confirmed. Start when you’re ready.':s.status==='expired'?'Session ended. Book another session to continue.':'Waiting for payment confirmation. After paying, press Check payment.';
  book.textContent=s.status==='pending'?'Continue payment':'Book a private session';
  if(s.status==='expired'){reference='';save(key+':reference','');}
  if(s.thread&&!current)open(s.thread).catch(e=>report(e.message));
 }
 if(book){
  book.addEventListener('click',async()=>{book.disabled=true;try{
   if(!reference){reference=crypto.randomUUID();save(key+':reference',reference);}
   const s=await request('checkout',{reference});showSession(s);
   if(s.status==='pending')location.assign(s.checkout_url);else if(s.status==='expired'){report('This checkout expired. Press Book again for a new session.');}
  }catch(e){report(e.message);}finally{book.disabled=false;}});
  check.addEventListener('click',()=>request('session/'+encodeURIComponent(session)).then(showSession).catch(e=>report(e.message)));
  start.addEventListener('click',async()=>{start.disabled=true;try{showSession(await request('session/'+encodeURIComponent(session),{}));}catch(e){report(e.message);}finally{start.disabled=false;}});
 }
 list().then(()=>{if(book&&session)return request('session/'+encodeURIComponent(session)).then(showSession);}).catch(e=>report(e.message));
})();

if(typeof document!=='undefined')document.addEventListener('click',event=>{
 const button=event.target.closest('[data-app-description]');if(!button)return;
 const card=button.closest('.app-directory-card'),dialog=document.createElement('dialog');dialog.className='app-description-dialog';
 const title=document.createElement('h2');title.id='app-description-title';title.textContent=card.querySelector('h2').textContent;
 dialog.setAttribute('aria-labelledby',title.id);
 const description=document.createElement('p');description.textContent=button.getAttribute('data-app-description');
 const close=document.createElement('button');close.textContent='Close';close.addEventListener('click',()=>dialog.close());
 dialog.append(title,description,close);document.body.append(dialog);dialog.addEventListener('close',()=>{dialog.remove();button.focus();},{once:true});dialog.showModal();
});

(function appServices(){
 if(typeof document==='undefined')return;
 document.querySelectorAll('[data-all-services]').forEach(all=>{
   const group=all.closest('details');
   const services=[...group.querySelectorAll('[name=app_service]')];
   function update(){
     const count=services.filter(box=>box.checked).length;
     all.checked=count===services.length;
     all.indeterminate=count>0&&count<services.length;
   }
   all.closest('label').hidden=false;
   all.addEventListener('change',()=>services.forEach(box=>box.checked=all.checked));
   group.addEventListener('change',update);
   update();
 });
})();

(function publishingPrice(){
 if(typeof document==='undefined')return;
 const form=document.querySelector('.app-sharing form');
 if(!form)return;
 function update(){
   const button=form.querySelector('[data-public-action]');
   const visibility=form.querySelector('[name=visibility]:checked')?.value;
   if(button){
     const actions={private:'Make private',unlisted:'Share by link',public:button.dataset.publicAction};
     button.textContent=visibility===button.dataset.current?'Save changes':actions[visibility]||'Save changes';
   }
   const choice=form.querySelector('[name=pricing]:checked')?.value;
   form.querySelectorAll('[data-price-option]').forEach(el=>el.hidden=el.dataset.priceOption!==choice);
   const price=form.elements.usd,estimate=form.querySelector('[data-estimate]');
   if(!price||!estimate)return;
   const cents=Math.round(Number(price.value)*100);
   estimate.textContent=/^\d{1,2}(\.\d{0,2})?$/.test(price.value)&&cents>=100?
     'You receive $'+((cents-Math.round(cents/10))/100).toFixed(2)+' before Stripe fees.':'Enter $1 to $99.99.';
 }
 form.addEventListener('input',update);
 update();
})();

if(typeof document!=='undefined')document.querySelector('[data-app-copy-link]')?.addEventListener('click',async()=>{
 const link=document.querySelector('[data-app-share-link]'),status=document.querySelector('[data-app-share-status]');
 try{await navigator.clipboard.writeText(link.href);status.textContent='Link copied.';}catch{status.textContent='Copy this link: '+link.href;}
});

// Account-separated, device-local recently opened videos. No polling or API calls.
(function videoRecents(){
 if(typeof document==='undefined')return;
 const opened=document.querySelector('[data-video-opened]'),section=document.querySelector('[data-video-recent]'),source=opened||section;if(!source)return;
 const key='mu-video-recent:'+source.dataset.owner,valid=id=>typeof id==='string'&&/^[A-Za-z0-9_-]{11}$/.test(id);
 function read(){try{const rows=JSON.parse(localStorage.getItem(key)||'[]');if(!Array.isArray(rows))return [];const seen=new Set();return rows.filter(r=>r&&valid(r.id)&&typeof r.title==='string'&&!seen.has(r.id)&&seen.add(r.id)).slice(0,12);}catch{return [];}}
 function write(rows){try{localStorage.setItem(key,JSON.stringify(rows));}catch{}}
 if(opened&&valid(opened.dataset.videoId)){const row={id:opened.dataset.videoId,title:(opened.dataset.title||'Video').slice(0,240),channel:(opened.dataset.channel||'').slice(0,160)};write([row,...read().filter(v=>v.id!==row.id)].slice(0,12));}
 if(!section)return;
 function render(){
  const rows=read(),list=section.querySelector('[data-video-recent-list]');
  list.replaceChildren();
  section.hidden=rows.length===0;
  for(const row of rows){
   const item=document.createElement('li'),link=document.createElement('a');
   link.className='video-recent-link';
   link.href='/video?id='+encodeURIComponent(row.id);
   const thumb=document.createElement('img');
   thumb.src='/video/thumb?id='+encodeURIComponent(row.id);
   thumb.alt='';
   thumb.loading='lazy';
   thumb.width=96;
   thumb.height=54;
   thumb.addEventListener('error',()=>thumb.classList.add('video-recent-thumb-unavailable'),{once:true});
   const details=document.createElement('span'),title=document.createElement('strong');
   title.textContent=row.title||'Video';
   details.append(title);
   if(typeof row.channel==='string'&&row.channel){
    const channel=document.createElement('span');
    channel.className='text-muted text-sm';
    channel.textContent=row.channel;
    details.append(channel);
   }
   link.append(thumb,details);
   item.append(link);
   list.append(item);
  }
 }
 section.querySelector('[data-video-clear]').addEventListener('click',()=>{try{localStorage.removeItem(key);}catch{}render();});
 window.addEventListener('pageshow',render);
 window.addEventListener('storage',e=>{if(e.key===key)render();});
 render();
})();

// The player swaps only catalogue tiles. Links still open normally without JS.
(()=>{
 if(typeof document==='undefined')return;
 const player=document.querySelector('[data-kids-player]');
 if(!player)return;
 const open=player.querySelector('a');
 let frame=player.querySelector('iframe');
 const suffix=frame.hasAttribute('sandbox')?'?raw=1':'?widget=1';
 const tiles=Array.from(document.querySelectorAll('[data-kids-catalogue] .launcher-tile'));
 function select(path){
  for(const t of tiles){
   if(t.getAttribute('href')===path)t.setAttribute('aria-current','true');
   else t.removeAttribute('aria-current');
  }
 }
 select(open.getAttribute('href'));
 document.addEventListener('click',e=>{
  if(e.defaultPrevented||e.button!==0||e.metaKey||e.ctrlKey||e.shiftKey||e.altKey)return;
  const link=e.target.closest('[data-kids-catalogue] .launcher-tile,[data-kids-recent] .launcher-tile');
  if(!link)return;
  const path=link.getAttribute('href');
  const tile=tiles.find(t=>t.getAttribute('href')===path);
  if(!tile||!/^\/apps\/[a-z0-9-]+$/.test(path))return;
  e.preventDefault();
  if(open.getAttribute('href')!==path){
   const title=tile.textContent.trim();
   const next=frame.cloneNode(false);
   next.title=title;next.src=path+suffix;
   frame.replaceWith(next);frame=next;
   player.querySelector('h2').textContent=title;
   open.href=path;
   select(path);
  }
  tile.dispatchEvent(new Event('mu:kids-play',{bubbles:true}));
  player.scrollIntoView({block:'nearest'});
  frame.focus({preventScroll:true});
 });
})();

// Account-separated local launch history. No requests, polling, prompts or message bodies.
(()=>{
 if(typeof document==='undefined')return;
 const context=document.querySelector('[data-recent-owner]');if(!context)return;
 const key='mu-recent:'+context.dataset.recentOwner,limit=12;
 let services=[];try{services=JSON.parse(document.querySelector('[data-recent-services]').textContent);}catch{}
 const kinds={app:'App',service:'Service',agent:'Agent',thread:'Thread'};
 const threadPath=path=>path.startsWith('/inbox/')?'/inbox':path;
 function safe(row){
  if(!row||!kinds[row.kind]||typeof row.title!=='string'||typeof row.url!=='string')return null;
  let u;try{u=new URL(row.url,location.origin)}catch{return null}
  if(u.origin!==location.origin||!row.url.startsWith('/')||row.url.startsWith('//')||u.hash)return null;
  if(row.kind==='app'&&!/^\/apps\/[a-z0-9-]+$/.test(u.pathname))return null;
  if(row.kind==='agent'&&!/^\/agent\/[a-zA-Z0-9_-]+$/.test(u.pathname))return null;
  if(row.kind==='service'&&!services.some(s=>s.url===u.pathname))return null;
  if(row.kind==='thread'){
   u.pathname=threadPath(u.pathname);
   if(!/^\/(agent(?:\/[a-zA-Z0-9_-]+)?|inbox|chat)$/.test(u.pathname))return null;
   const param=u.pathname.startsWith('/agent')?'session':'id';const id=u.searchParams.get(param);
   if(!id||id.length>200||!/^[a-zA-Z0-9_.:@-]+$/.test(id))return null;
   u.search='';u.searchParams.set(param,id);
  }else u.search='';
  // Resolve current resource icons instead of retaining old generic history icons.
  let icon='/chat.png';
  if(row.kind==='app')icon=u.pathname+'/icon.svg';
  else if(row.kind==='service')icon=services.find(s=>s.url===u.pathname).icon;
  else if(row.kind==='agent')icon='/agent.svg';
  else if(u.pathname==='/inbox')icon='/email.svg';

  return {kind:row.kind,title:row.title.slice(0,120),url:u.pathname+u.search,icon};
 }
 function read(){try{const data=JSON.parse(localStorage.getItem(key)||'[]');return Array.isArray(data)?data.map(safe).filter(Boolean).slice(0,limit):[]}catch{return []}}
 function remember(row){row=safe(row);if(!row)return;try{localStorage.setItem(key,JSON.stringify([row,...read().filter(x=>x.url!==row.url)].slice(0,limit)))}catch{}render()}
 // Validate browser history against the live app, not the bounded Home grid.
 // GET preserves unlisted-app access; no-store bypasses the icon's day-long cache.
 const appChecks=new Map();
 function checkApp(row){
  if(appChecks.has(row.url))return appChecks.get(row.url);
  appChecks.set(row.url,'pending');
  fetch(row.icon,{credentials:'same-origin',cache:'no-store',redirect:'error',signal:AbortSignal.timeout(8000)}).then(response=>{
   if(response.status===404||response.status===410){
    try{localStorage.setItem(key,JSON.stringify(read().filter(item=>item.url!==row.url)))}catch{}
    appChecks.set(row.url,'missing');
   }else appChecks.set(row.url,response.ok?'available':'failed');
  }).catch(()=>appChecks.set(row.url,'failed')).finally(render);
  return 'pending';
 }
 document.querySelector('[data-kids-catalogue]')?.addEventListener('mu:kids-play',e=>{
  const tile=e.target;
  remember({kind:'app',title:tile.textContent.trim(),url:tile.getAttribute('href')});
 });
 function renderKids(section){
  const grid=section.querySelector('.launcher-grid');
  grid.replaceChildren();
  // History supplies ordering only. Never display stored titles or arbitrary URLs.
  const tiles=new Map(Array.from(document.querySelectorAll('[data-kids-catalogue] .launcher-tile'),tile=>[tile.getAttribute('href'),tile]));
  for(const row of read()){
   if(row.kind!=='app'||!tiles.has(row.url))continue;
   const copy=tiles.get(row.url).cloneNode(true);
   copy.removeAttribute('aria-current');
   grid.append(copy);
   tiles.delete(row.url);
   if(grid.children.length===4)break;
  }
  section.hidden=!grid.children.length;
 }
 function render(){
  const kids=document.querySelector('[data-kids-recent]');
  if(kids)return renderKids(kids);
  const list=document.querySelector('[data-home-recent]');if(!list)return;list.replaceChildren();const rows=read().filter(row=>row.kind==='app'?checkApp(row)!=='missing':list.dataset.appsOnly===undefined);for(const row of rows.slice(0,4)){
  // Reuse the server-rendered Apps tile, including its current name and versioned icon.
  const templates=document.querySelector('[data-home-app-tiles]');
  const tile=row.kind==='app'&&Array.from(templates?.content.querySelectorAll('[data-home-app]')||[]).find(t=>t.getAttribute('href')===row.url);
  if(tile&&appChecks.get(row.url)!=='failed'){const link=tile.cloneNode(true);link.removeAttribute('data-home-app');link.className='recent-row';const img=link.querySelector('img');if(img)img.onerror=()=>{img.onerror=null;img.src='/apps.svg'};const kind=document.createElement('small');kind.className='text-muted';kind.textContent=kinds[row.kind];link.append(kind);list.append(link);continue;}
  const link=document.createElement('a');link.className='recent-row';link.href=row.url;const img=document.createElement('img');img.src=row.kind==='app'&&appChecks.get(row.url)==='failed'?'/apps.svg':row.icon;img.onerror=()=>{img.onerror=null;img.src='/apps.svg'};img.alt='';img.width=56;img.height=56;const label=document.createElement('span');label.textContent=row.title;const kind=document.createElement('small');kind.className='text-muted';kind.textContent=kinds[row.kind];link.append(img,label,kind);list.append(link);
 }document.querySelector('[data-home-no-recent]').hidden=list.children.length>0;const clear=document.querySelector('[data-recent-clear]');if(clear)clear.hidden=list.children.length===0;}
 function visit(){
  const marked=document.querySelector('[data-recent-kind]');if(marked){remember({kind:marked.dataset.recentKind,title:marked.dataset.recentTitle,url:marked.dataset.recentUrl,icon:marked.dataset.recentIcon});return;}
  const u=new URL(location.href),form=document.querySelector('#command-form');
  if(document.querySelector('[data-home-workspace]')&&form?.dataset.thread&&!form.closest('[data-home-prompt]')){
   remember({kind:'thread',title:document.querySelector('[data-edit-thread]')?.textContent||'Micro chat',url:(form.dataset.path||'/agent/micro')+'?session='+encodeURIComponent(form.dataset.thread),icon:'/chat.png'});return;
  }
  if(/^\/agent\/[a-zA-Z0-9_-]+$/.test(u.pathname)){
   remember({kind:'agent',title:form?.dataset.agentName||'Agent',url:u.pathname,icon:'/icon-192.png'});
  }
  const path=threadPath(u.pathname);
  const thread=path.startsWith('/agent')?(u.searchParams.get('session')||u.searchParams.get('continue')||form?.dataset.thread):u.searchParams.get('id');
  if(thread&&/^\/(agent(?:\/[a-zA-Z0-9_-]+)?|inbox|chat)$/.test(path)){
   const heading=document.querySelector('[data-edit-thread],.ib-subject');remember({kind:'thread',title:heading?.textContent||document.title.replace(/ \| (?:Micro|Mu)$/,''),url:path+'?'+(path.startsWith('/agent')?'session':'id')+'='+encodeURIComponent(thread),icon:'/chat.png'});return;
  }
  const service=services.find(s=>s.url===u.pathname);if(service)remember({kind:'service',title:service.title,url:service.url,icon:service.icon});
 }
 // Migrate the former app-only history once, preserving its ordering.
 if(document.querySelector('[data-home-workspace]'))try{const oldKey='mu-home-last-app:'+context.dataset.recentOwner;if(!localStorage.getItem(key)){const old=JSON.parse(localStorage.getItem(oldKey)||'[]');if(Array.isArray(old))for(const slug of old.slice(0,4).reverse()){const tile=Array.from(document.querySelector('[data-home-app-tiles]')?.content.querySelectorAll('[data-home-app]')||[]).find(t=>t.dataset.homeApp===slug);if(tile)remember({kind:'app',title:tile.textContent,url:tile.getAttribute('href'),icon:tile.querySelector('img')?.getAttribute('src')});}}localStorage.removeItem(oldKey);}catch{}
 document.querySelector('[data-recent-clear]')?.addEventListener('click',()=>{try{localStorage.removeItem(key)}catch{}render()});
 document.addEventListener('mu:recent-thread',e=>remember({kind:'thread',title:e.detail?.title,url:e.detail?.url,icon:'/chat.png'}));
 document.addEventListener('mu:conversation',()=>{if(!document.querySelector('[data-home-workspace]'))visit()});
 window.addEventListener('pageshow',e=>{if(e.persisted)appChecks.clear();visit();render()});window.addEventListener('storage',e=>{if(e.key===key)render()});visit();render();
})();

// Explicit dictation for Home. Never starts automatically or sends a prompt.
(()=>{
 if(typeof document==='undefined')return;
 const root=document.querySelector('[data-home-prompt],.root-conversation'),API=window.SpeechRecognition||window.webkitSpeechRecognition;
 if(!root||!API)return;
 const input=root.querySelector('textarea'),form=root.querySelector('form'),send=root.querySelector('button[type="submit"]');if(!input||!form||!send)return;
 const button=document.createElement('button');button.type='button';button.className='dictation-button';button.setAttribute('aria-label','Dictate to Micro');button.setAttribute('aria-pressed','false');button.title='Dictate to Micro';button.innerHTML=microphoneIcon();send.before(button);
 const status=document.createElement('p');status.className='dictation-status text-muted';status.setAttribute('role','status');form.append(status);
 let recognition=null,consent=false;
 function finish(){recognition=null;button.setAttribute('aria-pressed','false');button.setAttribute('aria-label','Dictate to Micro');}
 function stop(){if(recognition)recognition.stop();}
 button.addEventListener('click',()=>{
  if(recognition){stop();return;}if(send.disabled)return;
  if(!consent&&!window.confirm('Your browser may send audio to its speech recognition provider. Continue?'))return;consent=true;
  const rec=new API();recognition=rec;const draft=input.value;rec.interimResults=false;rec.continuous=false;
  button.setAttribute('aria-pressed','true');button.setAttribute('aria-label','Stop dictation');status.textContent='Listening… Tap the microphone to stop.';
  rec.onresult=e=>{if(recognition!==rec)return;let text='';for(let i=0;i<e.results.length;i++)text+=e.results[i][0].transcript+' ';input.value=(draft+(draft?' ':'')+text.trim()).slice(0,input.maxLength>0?input.maxLength:8000);input.dispatchEvent(new Event('input',{bubbles:true}));status.textContent='Review your words, then send.';};
  rec.onerror=()=>{status.textContent='Could not hear you. You can try again or type your message.';finish();};
  rec.onend=()=>{if(recognition===rec){finish();if(status.textContent.startsWith('Listening'))status.textContent='Dictation stopped.';}};
  try{rec.start();}catch{status.textContent='Microphone unavailable. You can type your message.';finish();}
 });
 form.addEventListener('submit',()=>{if(recognition){const rec=recognition;finish();rec.abort();}});
 document.addEventListener('visibilitychange',()=>{if(document.hidden)stop();});window.addEventListener('pagehide',stop);
})();

// Refresh a cold calendar once after Home paints; never replace the prompt or poll.
(()=>{
 if(typeof document==='undefined')return;
 if(!document.querySelector('[data-home-widgets]'))return;
 // Home no longer renders the Feed overview. A cold forecast must load
 // independently of the calendar and any in-flight Inbox update.
 const pending=document.querySelector('#home-weather [data-weather-pending]');
 if(pending)refreshWeather();
 async function refreshWeather(){
   try{
     const response=await fetch('/home?view=widgets&refresh=weather',{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(20000)});
     if(!response.ok||response.redirected)return;
     const data=await response.json();
     if(pending.isConnected&&data.weather&&typeof data.weather==='string')pending.parentElement.innerHTML=data.weather;
   }catch{} // The Weather link remains usable if the provider is unavailable.
 }
 let generation=0;
 async function refresh(inboxOnly){
   const version=++generation;
   try{
     const response=await fetch('/home?view=widgets'+(inboxOnly?'&refresh=inbox':''),{credentials:'same-origin',cache:'no-store',headers:{Accept:'application/json'},signal:AbortSignal.timeout(15000)});
     if(!response.ok||response.redirected)return;
     const data=await response.json();
     if(version!==generation)return;
     const update=document.querySelector('[data-ask-update]');
     if(update&&typeof data.line==='string'&&typeof data.question==='string'){
       update.textContent=data.line;
       update.dataset.askUpdate=data.question;
     }
     const widgets=document.querySelector('[data-home-widgets]');
     if(widgets&&typeof data.html==='string'){
       const parent=widgets.parentElement;
       widgets.outerHTML=data.html;
       formatEventTimes(parent);
     }
   }catch{} // Preserve the current cards on a failed refresh.
 }
 document.addEventListener('mu:answer',()=>refresh(true));
 if(document.querySelector('[data-home-widgets][data-refresh="true"]'))refresh(false);
})();

function formatEventTimes(root){
root.querySelectorAll('time[data-event-time]').forEach(el=>{
 const date=new Date(el.dateTime);
 if(!isNaN(date.getTime()))el.textContent=date.toLocaleString(undefined,{weekday:'short',day:'numeric',month:'short',hour:'2-digit',minute:'2-digit'});
});
}

// Pin directly from a listing without losing the active search or filters.
// The normal form remains a working no-JS fallback.
if(typeof document!=='undefined'){
 document.addEventListener('submit',async event=>{
  const form=event.target;
  if(!form.matches('[data-home-shortcut-form]'))return;
  const button=form.querySelector('button[name="shortcut"]');
  if(!button||button.disabled)return;
  event.preventDefault();
  const body=new URLSearchParams(new FormData(form));
  body.set('shortcut',button.value);
  button.disabled=true;
  try{
   const response=await fetch(form.action,{method:'POST',credentials:'same-origin',headers:{Accept:'application/json'},body});
   if(!response.ok)throw new Error('Could not update Home ('+response.status+').');
   const result=await response.json();
   if(typeof result.pinned!=='boolean')throw new Error('Could not confirm the Home shortcut.');
   button.value=result.pinned?'remove':'add';
   button.textContent=result.pinned?'Unpin':'Pin';
   const label=result.pinned?'Unpin from Home':'Pin to Home';
   button.setAttribute('aria-label',label);
   button.title=label;
  }catch(error){alert(error.message||'Could not update Home. Please try again.');}
  finally{button.disabled=false;}
 });
}

// A catalogue refresh has one completion request, never a polling loop.
(function () {
 if (typeof document === 'undefined') return;
 const status = document.querySelector('[data-app-catalog-loading]');
 if (!status) return;
 fetch('/apps/-/catalog?wait=1', {credentials: 'same-origin', headers: {Accept: 'text/html'}, signal: AbortSignal.timeout(15000)})
  .then(response => { if (!response.ok) throw new Error('App directory unavailable'); return response.text(); })
  .then(body => {
   const next = new DOMParser().parseFromString(body, 'text/html').querySelector('main');
   const current = document.querySelector('main');
   if (!next || !current) throw new Error('App directory unavailable');
   current.replaceWith(document.importNode(next, true));
  })
  .catch(() => { status.textContent = 'The app directory could not be refreshed. Reload this page to try again.'; });
})();

// Voice note recording uses the shared shell and account-scoped audio endpoint.
;(() => {
  if (typeof document === 'undefined') return;
  const root = document.querySelector('[data-audio-recorder]');
  if (!root || !window.MediaRecorder || !navigator.mediaDevices?.getUserMedia) return;
  const get = name => root.querySelector('[data-audio-' + name + ']');
  const start = get('start'), stop = get('stop'), preview = get('preview');
  const save = get('save'), discard = get('discard'), actions = get('save-actions');
  const status = get('status');
  const limit = 10 * 1024 * 1024;
  let recorder, stream, recording, objectURL, timer;
  let chunks = [], size = 0, failed = false;
  const release = () => {
    clearTimeout(timer);
    if (stream) stream.getTracks().forEach(track => track.stop());
    stream = null;
  };
  const reset = () => {
    if (objectURL) URL.revokeObjectURL(objectURL);
    objectURL = null;
    recording = null;
    preview.removeAttribute('src');
    preview.load();
    preview.hidden = true;
    actions.hidden = true;
    start.hidden = false;
    start.disabled = false;
    stop.hidden = true;
  };
  root.hidden = false;
  start.onclick = async () => {
    start.disabled = true;
    status.textContent = 'Waiting for microphone permission…';
    try {
      stream = await navigator.mediaDevices.getUserMedia({audio: true});
      const formats = ['audio/webm;codecs=opus', 'audio/ogg;codecs=opus', 'audio/mp4'];
      const mimeType = formats.find(type => MediaRecorder.isTypeSupported(type));
      recorder = new MediaRecorder(stream, mimeType ? {mimeType, audioBitsPerSecond: 48000} : {audioBitsPerSecond: 48000});
      chunks = []; size = 0; failed = false;
      recorder.ondataavailable = e => {
        size += e.data.size;
        if (size > limit) {
          failed = true;
          if (recorder.state !== 'inactive') recorder.stop();
        } else if (e.data.size) chunks.push(e.data);
      };
      recorder.onerror = () => {
        failed = true;
        if (recorder.state !== 'inactive') recorder.stop();
        release();
        reset();
        status.textContent = 'Recording failed. Try recording again or uploading an audio file.';
      };
      recorder.onstop = () => {
        release();
        stop.hidden = true;
        if (failed || !size) {
          reset();
          status.textContent = failed && size > limit ? 'Recording exceeded 10 MB. Try a shorter recording.' : 'No recording was captured. Try again.';
          return;
        }
        recording = new Blob(chunks, {type: recorder.mimeType});
        chunks = [];
        objectURL = URL.createObjectURL(recording);
        preview.src = objectURL;
        preview.hidden = false;
        actions.hidden = false;
        status.textContent = 'Listen before saving. Your recording has not been uploaded.';
      };
      recorder.start(1000);
      start.hidden = true;
      stop.hidden = false;
      status.textContent = 'Recording…';
      timer = setTimeout(() => {
        if (recorder.state !== 'inactive') recorder.stop();
      }, 5 * 60 * 1000);
    } catch (error) {
      release();
      reset();
      status.textContent = 'Could not access your microphone. Check permission or upload an audio file.';
    }
  };
  stop.onclick = () => {
    if (recorder?.state === 'recording') recorder.stop();
  };
  discard.onclick = () => {
    reset();
    status.textContent = 'Recording discarded.';
  };
  save.onclick = async () => {
    if (!recording) return;
    save.disabled = discard.disabled = true;
    status.textContent = 'Saving recording…';
    const ext = recording.type.includes('mp4') ? 'm4a' : recording.type.includes('ogg') ? 'ogg' : 'webm';
    const form = new FormData();
    form.append('action', 'upload');
    form.append('name', get('name').value.trim() || 'Voice note');
    form.append('file', recording, 'voice-note.' + ext);
    const csrf = document.querySelector('form[action="/audio"] input[name="_csrf"]').value;
    try {
      const response = await fetch('/audio', {method: 'POST', headers: {'Accept': 'application/json', 'X-CSRF-Token': csrf}, body: form});
      const data = await response.json();
      if (!response.ok || !data.success) throw new Error();
      reset();
      location.href = '/audio';
    } catch {
      status.textContent = 'Could not save your recording. You can try again without recording it again.';
      save.disabled = discard.disabled = false;
    }
  };
  window.addEventListener('pagehide', release);
})();

// Provider setup is shared by first run and Admin. Test only from the authenticated
// Admin form, keeping the operator's unsaved key in the password input.
if (typeof document !== 'undefined') document.querySelectorAll('[data-ai-provider-form]').forEach(box => {
  const provider = box.querySelector('[name="provider"]');
  const key = box.querySelector('[name="key"]');
  const base = box.querySelector('[name="base_url"]');
  const model = box.querySelector('[name="model"]');
  const fields = box.querySelector('[data-ai-connection-fields]');
  const local = box.querySelector('[data-ai-local-fields]');
  const link = box.querySelector('[data-ai-key-link]');
  const help = box.querySelector('[data-ai-key-help]');
  const options = box.querySelector('datalist');
  const check = box.querySelector('[data-ai-check]');
  const status = box.querySelector('[data-ai-status]');
  let generation = 0;
  const refresh = changed => {
    const p = provider.value;
    const opt = provider.options[provider.selectedIndex];
    const selected = p && p !== 'later';
    fields.hidden = !selected;
    local.hidden = p !== 'local';
    key.disabled = model.disabled = !selected;
    base.disabled = !selected || p !== 'local';
    link.hidden = !opt?.dataset.keyUrl;
    if (opt?.dataset.keyUrl) link.href = opt.dataset.keyUrl;
    help.textContent = p === 'local' ? 'Optional for local servers. A saved key is reused only for the same endpoint.' : 'Leave blank to keep an existing key for this provider.';
    if (changed) {
      generation++;
      key.value = '';
      model.value = opt?.dataset.model || '';
      options.replaceChildren();
      if (status) status.textContent = '';
    }
    if (check) check.disabled = !selected;
  };
  provider.addEventListener('change', () => refresh(true));
  for (const input of [key, base]) input.addEventListener('input', () => {
    generation++;
    options.replaceChildren();
    if (status) status.textContent = '';
    if (check) check.disabled = !provider.value;
  });
  refresh(false);
  if (!check) return;
  check.addEventListener('click', async () => {
    const attempt = ++generation;
    const body = new URLSearchParams(new FormData(box));
    body.set('action', 'ai_check');
    status.textContent = 'Checking model catalog…';
    check.disabled = true;
    try {
      const response = await fetch('/admin/config', {
        method: 'POST', credentials: 'same-origin', headers: {Accept: 'application/json'}, body
      });
      if (attempt !== generation) return;
      const data = await response.json();
      if (data.error || !response.ok) throw new Error(data.error || 'Connection check failed.');
      options.replaceChildren();
      for (const id of data.models || []) {
        const option = document.createElement('option');
        option.value = id;
        options.appendChild(option);
      }
      if (!model.value && data.models?.length === 1) model.value = data.models[0];
      status.textContent = 'Catalog reachable. ' + (data.models?.length || 0) + ' advertised models. ' + (data.key_accepted ? 'API key accepted.' : 'API key not verified.') + ' Choose or type a chat model ID.';
    } catch (err) {
      if (attempt === generation) status.textContent = err.message || 'Connection check failed.';
    } finally {
      if (attempt === generation) check.disabled = !provider.value;
    }
  });
});
