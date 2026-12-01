// Shared, local activity controls for sandboxed apps. No storage or network.
(function () {
 'use strict';
 if (typeof window === 'undefined' || !window.mu) return;
 let state = {instruction:'', hints:[], level:'', attempts:0}, hintIndex=0, generation=0;
 const views=new Set();
 const text=(value,max)=>typeof value==='string'?value.slice(0,max):'';
 function stop(){generation++;if(window.speechSynthesis)window.speechSynthesis.cancel();}
 function snapshot(){return {instruction:state.instruction,level:state.level,attempts:state.attempts,hints:state.hints.map(h=>({text:h.text}))};}
 function say(message, status){
  stop(); const current=generation;
  if(!window.speechSynthesis||!window.SpeechSynthesisUtterance){status.textContent=message+' Ask a grown-up to read this with you.';return;}
  const speech=new window.SpeechSynthesisUtterance(message);speech.lang='en-GB';speech.rate=.85;
  speech.onerror=()=>{if(current===generation)status.textContent=message+' Voice unavailable. Read together instead.';};
  window.speechSynthesis.speak(speech);
 }
 function clearHighlights(){for(const v of views){for(const el of v.highlighted)el.classList.remove('mu-learning-highlight');v.highlighted=[];}}
 function set(activity){
  stop();clearHighlights();activity=activity||{};
  state={instruction:text(activity.instruction,4000),level:text(activity.level,80),attempts:0,hints:Array.isArray(activity.hints)?activity.hints.slice(0,8).map(h=>typeof h==='string'?{text:text(h,1000),target:''}:{text:text(h&&h.text,1000),target:text(h&&h.target,120)}).filter(h=>h.text):[]};
  hintIndex=0;for(const v of views){v.status.textContent='';v.help.disabled=!state.hints.length;v.hear.disabled=!state.instruction;}
 }
 function mount(container,options){
  if(!container||typeof container.append!=='function')throw new TypeError('A controls container is required');
  options=options||{};
  const root=document.createElement('section');root.className='mu-learning-controls';root.setAttribute('aria-label','Activity help');
  const row=document.createElement('div');row.className='mu-learning-buttons';
  function button(label,action){const b=document.createElement('button');b.type='button';b.textContent=label;b.addEventListener('click',action);row.append(b);return b;}
  const status=document.createElement('p');status.setAttribute('role','status');status.setAttribute('aria-live','polite');
  const v={root,status,highlighted:[],hear:null,help:null};
  v.hear=button('Hear it',()=>{status.textContent=state.instruction;say(state.instruction,status);});
  v.help=button('Help me',()=>{
   clearHighlights();const hint=state.hints[Math.min(hintIndex++,state.hints.length-1)];if(!hint)return;
   if(typeof options.onHint==='function')options.onHint();
   status.textContent=hint.text;say(hint.text,status);
   // IDs resolve only inside this app's document. Never accept HTML/selectors.
   const target=hint.target&&document.getElementById(hint.target);
   if(target){target.classList.add('mu-learning-highlight');v.highlighted.push(target);}
  });
  button('Stop audio',stop);
  if(typeof options.retry==='function')button('Try again',()=>{stop();options.retry();});
  if(typeof options.next==='function')button('Next',()=>{stop();options.next();});
  v.hear.disabled=!state.instruction;v.help.disabled=!state.hints.length;
  root.append(row,status);container.append(root);views.add(v);
  return {destroy(){stop();for(const el of v.highlighted)el.classList.remove('mu-learning-highlight');views.delete(v);root.remove();}};
 }
 const style=document.createElement('style');style.textContent='.mu-learning-controls{margin:12px 0}.mu-learning-buttons{display:flex;flex-wrap:wrap;gap:8px}.mu-learning-buttons button{font:inherit;min-height:44px;padding:8px 12px;cursor:pointer}.mu-learning-buttons button:focus-visible{outline:3px solid #547863;outline-offset:2px}.mu-learning-controls p:empty{display:none}.mu-learning-highlight{outline:3px solid #b17716!important;outline-offset:4px}';document.head.append(style);
 window.mu.learning=Object.freeze({set,mount,stop,snapshot,attempt(){state.attempts=Math.min(1000,state.attempts+1);}});
 window.addEventListener('pagehide',stop);
 document.addEventListener('visibilitychange',()=>{if(document.hidden)stop();});
})();
