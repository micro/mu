  var mediaDialog;
  function mediaRequest(op,args,target,id){
    if(op!=='media.play'&&op!=='media.recent')return false;
    if(csrf()!==pageCSRF){reply(target,id,null,'Your sign-in changed. Reload this app.');return true;}
    if(op==='media.play'){
      if(!/^[A-Za-z0-9_-]{11}$/.test(String(args.id||''))){reply(target,id,null,'Invalid video ID');return true;}
      if(mediaDialog){mediaDialog.close();mediaDialog.remove();}
      var dialog=document.createElement('dialog');mediaDialog=dialog;dialog.className='app-media-player';dialog.setAttribute('aria-label','Video player');
      function item(v){var value=typeof v==='string'?{id:v}:v;return value&&typeof value.id==='string'&&/^[A-Za-z0-9_-]{11}$/.test(value.id)?{id:value.id,title:typeof value.title==='string'?value.title.slice(0,240):''}:null}
      var queue=Array.isArray(args.queue)?args.queue.map(item).filter(Boolean).slice(0,200):[];var index=queue.findIndex(function(v){return v.id===args.id});if(index<0){queue=[{id:args.id,title:''}];index=0}if(!queue[index].title&&typeof args.title==='string')queue[index].title=args.title.slice(0,240);
      var heading=document.createElement('h2');heading.className='app-media-title';heading.id='app-media-title';heading.setAttribute('aria-live','polite');dialog.setAttribute('aria-labelledby',heading.id);
      var bar=document.createElement('div');bar.className='form-actions';var previous=document.createElement('button');previous.type='button';previous.textContent='Previous';var next=document.createElement('button');next.type='button';next.textContent='Next';bar.append(previous,next);var close=document.createElement('button');close.textContent='Back to app';close.type='button';bar.append(close);
      var player=document.createElement('iframe');player.title='Micro video player';player.allow='autoplay; fullscreen';player.allowFullscreen=true;
      var sequence=0;
      previous.hidden=next.hidden=!!args.audio;
      function navigate(){
        var current=queue[index];
        heading.textContent=current.title||'Video '+(index+1)+' of '+queue.length;
        player.title=heading.textContent;
        var params=new URLSearchParams({id:current.id,autoplay:'1',queue:String(++sequence)});
        if(args.audio)params.set('audio','1');
        if(index>0)params.set('previous','1');
        if(index<queue.length-1)params.set('next','1');
        player.src='/video?'+params;
        previous.disabled=index===0;
        next.disabled=index===queue.length-1;
      }
      function move(step){
        var targetIndex=index+step;
        if(targetIndex>=0&&targetIndex<queue.length){
          index=targetIndex;
          navigate();
        }
      }
      function onPlayback(event){
        var data=event.data;
        if(event.origin!==location.origin||event.source!==player.contentWindow||
          !data||data.type!=='mu-video-queue'||data.sequence!==String(sequence)||data.id!==queue[index].id)return;
        if(data.action==='ended'||data.action==='next')move(1);
        if(data.action==='previous')move(-1);
      }
      previous.onclick=function(){move(-1)};
      next.onclick=function(){move(1)};
      window.addEventListener('message',onPlayback);
      navigate();
      dialog.append(heading,bar,player);
      document.body.append(dialog);
      close.onclick=function(){dialog.close()};
      dialog.addEventListener('close',function(){
        window.removeEventListener('message',onPlayback);
        player.removeAttribute('src');dialog.remove();
        if(mediaDialog===dialog)mediaDialog=null;
        frame.focus();
      });
      dialog.showModal();close.focus();reply(target,id,{opened:true},null);return true;
    }
    var generation=accessGeneration;
    requestPermission(id,'Share recent videos?','Share your recent videos and searches from this browser with '+SLUG+'. Allow while this app is open; revoke access above at any time. Searches may include other people who used this browser.','','Allow for this page','media.recent').then(function(allowed){
    if(!allowed){reply(target,id,null,'History sharing declined');return;}
    if(csrf()!==pageCSRF||generation!==accessGeneration){reply(target,id,null,'Your sign-in or app changed. Reload this app.');return;}
    function read(key){try{var a=JSON.parse(localStorage.getItem(key)||'[]');return Array.isArray(a)?a:[]}catch(e){return []}}
    var videos=read('mu-video-recent:'+MEDIA_OWNER).filter(function(v){return v&&/^[A-Za-z0-9_-]{11}$/.test(v.id)&&typeof v.title==='string'}).slice(0,12).map(function(v){return{id:v.id,title:v.title.slice(0,240),channel:String(v.channel||'').slice(0,160)}});
    var searches=read('mu_recent_video_searches').map(function(v){return typeof v==='string'?v:v&&v.query}).filter(function(v){return typeof v==='string'&&v.trim()}).slice(0,10).map(function(v){return v.slice(0,256)});
    reply(target,id,{videos:videos,searches:searches},null);
    });return true;
  }
