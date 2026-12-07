  var mediaDialog;
  function mediaRequest(op,args,target,id){
    if(op!=='media.play'&&op!=='media.recent')return false;
    if(csrf()!==pageCSRF){reply(target,id,null,'Your sign-in changed. Reload this app.');return true;}
    if(op==='media.play'){
      if(!/^[A-Za-z0-9_-]{11}$/.test(String(args.id||''))){reply(target,id,null,'Invalid video ID');return true;}
      if(mediaDialog){mediaDialog.close();mediaDialog.remove();}
      var dialog=document.createElement('dialog');mediaDialog=dialog;dialog.className='app-media-player';dialog.setAttribute('aria-label','Video player');
      var queue=Array.isArray(args.queue)?args.queue.filter(function(v){return typeof v==='string'&&/^[A-Za-z0-9_-]{11}$/.test(v)}).slice(0,200):[];if(queue.indexOf(args.id)<0)queue=[args.id];var index=queue.indexOf(args.id);
      var bar=document.createElement('div');bar.className='form-actions';var previous=document.createElement('button');previous.type='button';previous.textContent='Previous';var next=document.createElement('button');next.type='button';next.textContent='Next';bar.append(previous,next);var close=document.createElement('button');close.textContent='Back to app';close.type='button';bar.append(close);
      var player=document.createElement('iframe');player.title='Mu video player';player.allow='autoplay; fullscreen';player.allowFullscreen=true;
      function navigate(){player.src='/video?id='+encodeURIComponent(queue[index])+(args.audio?'&audio=1':'');previous.disabled=index===0;next.disabled=index===queue.length-1;}previous.onclick=function(){if(index>0){index--;navigate()}};next.onclick=function(){if(index<queue.length-1){index++;navigate()}};navigate();
      dialog.append(bar,player);document.body.append(dialog);close.onclick=function(){dialog.close()};dialog.addEventListener('close',function(){player.removeAttribute('src');dialog.remove();if(mediaDialog===dialog)mediaDialog=null;frame.focus()});dialog.showModal();close.focus();reply(target,id,{opened:true},null);return true;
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
