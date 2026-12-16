  // Permission UI belongs to the trusted host, never the sandboxed app.
  var permissionQueue=[],activePermission=null;
  var permissionGrants=new Set();
  var permissionPanel=document.getElementById('app-permission');
  var showcaseEntry=document.getElementById('showcase-entry');
  var showcaseError=document.getElementById('showcase-error');
  var allowButton=document.getElementById('app-permission-allow');
  var cancelButton=document.getElementById('app-permission-cancel');
  function showPermission(){
    if(activePermission||!permissionQueue.length)return;
    activePermission=permissionQueue.shift();
    if(activePermission.scope&&permissionGrants.has(activePermission.scope)){finishPermission(true);return;}
    document.getElementById('app-permission-title').textContent=activePermission.title;
    document.getElementById('app-permission-body').textContent=activePermission.body;
    document.getElementById('app-permission-detail').textContent=activePermission.detail||'';
    document.getElementById('app-permission-details').open=false;
    document.getElementById('app-permission-allow').textContent=activePermission.allow||'Allow request';
    document.getElementById('app-permission-details').hidden=!!activePermission.showcase;
    document.getElementById('showcase-field').hidden=!activePermission.showcase;
    showcaseError.hidden=true;
    showcaseError.textContent='';
    allowButton.disabled=false;
    permissionPanel.hidden=false;
    if(activePermission.showcase){
      showcaseEntry.value='';
      showcaseEntry.setCustomValidity('');
      showcaseEntry.focus();
      return;
    }
    document.getElementById('app-permission-cancel').focus();
  }
  async function finishPermission(allowed){
    if(!activePermission)return;
    if(allowed&&activePermission.showcase){
      var pending=activePermission;
      if(pending.sending)return;
      var value=showcaseEntry.value.trim();
      var valid=/^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$/;
      allowed=valid.test(value)?value:'';
      if(!allowed){
        try{
          var url=new URL(value,location.origin);
          var match=url.pathname.match(/^\/apps\/([^/]+)\/?$/);
          if(url.origin===location.origin&&match&&valid.test(match[1]))allowed=match[1];
          else if(/^https:\/\//i.test(value)&&url.origin!==location.origin&&!url.username&&!url.password&&!url.port&&url.hostname.includes('.')&&!/^[0-9.]+$/.test(url.hostname))allowed=url.href;
        }catch{}
      }
      if(!allowed){
        showcaseEntry.setCustomValidity('Enter a Micro app slug or a public HTTPS link.');
        showcaseEntry.reportValidity();
        return;
      }
      pending.sending=true;
      allowButton.disabled=true;
      cancelButton.disabled=true;
      allowButton.textContent='Submitting…';
      showcaseEntry.readOnly=true;
      showcaseError.hidden=true;
      try{
        allowed=await pending.showcase(allowed);
      }catch(err){
        if(activePermission!==pending)return;
        showcaseError.textContent=err.message||'Could not submit this app.';
        showcaseError.hidden=false;
        showcaseEntry.focus();
        return;
      }finally{
        if(activePermission===pending){
          pending.sending=false;
          allowButton.disabled=false;
          cancelButton.disabled=false;
          allowButton.textContent=pending.allow;
          showcaseEntry.readOnly=false;
        }
      }
      if(activePermission!==pending)return;
    }
    if(activePermission.showcase){
      cancelButton.disabled=false;
      showcaseEntry.readOnly=false;
      showcaseError.hidden=true;
      allowButton.disabled=false;
    }
    if(activePermission.showcase)showcaseEntry.value='';
    var item=activePermission;activePermission=null;permissionPanel.hidden=true;
    if(allowed&&item.scope){permissionGrants.add(item.scope);if(access)access.hidden=false;}
    item.resolve(allowed);showPermission();
    if(!activePermission&&frame)frame.focus();
  }
  function requestPermission(id,title,body,detail,allow,scope,showcase){
    if(scope&&permissionGrants.has(scope))return Promise.resolve(true);
    if(!permissionPanel||permissionQueue.length>=8)return Promise.resolve(false);
    return new Promise(function(resolve){permissionQueue.push({id:id,title:title,body:body,detail:detail,allow:allow,scope:scope,showcase:showcase,resolve:resolve});showPermission()});
  }
  function cancelPermissions(id){
    if(id===undefined)permissionGrants.clear();
    var cancelled=permissionQueue.filter(function(p){return id===undefined||p.id===id});
    permissionQueue=permissionQueue.filter(function(p){return id!==undefined&&p.id!==id});
    cancelled.forEach(function(p){p.resolve(false)});
    if(activePermission&&(id===undefined||activePermission.id===id))finishPermission(false);
  }
  if(showcaseEntry){
    showcaseEntry.addEventListener('input',function(){showcaseEntry.setCustomValidity('')});
    showcaseEntry.addEventListener('keydown',function(e){
      if(e.key==='Enter'&&!e.isComposing&&activePermission&&activePermission.showcase){
        e.preventDefault();finishPermission(true);
      }
    });
  }
  if(permissionPanel){
    document.getElementById('app-permission-allow').addEventListener('click',function(){finishPermission(true)});
    document.getElementById('app-permission-cancel').addEventListener('click',function(){finishPermission(false)});
    permissionPanel.addEventListener('keydown',function(e){if(e.key==='Escape'&&!cancelButton.disabled){e.preventDefault();finishPermission(false)}});
  }
  window.addEventListener('pagehide',function(){cancelPermissions()});
