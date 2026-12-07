  // Permission UI belongs to the trusted host, never the sandboxed app.
  var permissionQueue=[],activePermission=null;
  var permissionGrants=new Set();
  var permissionPanel=document.getElementById('app-permission');
  function showPermission(){
    if(activePermission||!permissionQueue.length)return;
    activePermission=permissionQueue.shift();
    if(activePermission.scope&&permissionGrants.has(activePermission.scope)){finishPermission(true);return;}
    document.getElementById('app-permission-title').textContent=activePermission.title;
    document.getElementById('app-permission-body').textContent=activePermission.body;
    document.getElementById('app-permission-detail').textContent=activePermission.detail||'';
    document.getElementById('app-permission-details').open=false;
    document.getElementById('app-permission-allow').textContent=activePermission.allow||'Allow request';
    permissionPanel.hidden=false;
    document.getElementById('app-permission-cancel').focus();
  }
  function finishPermission(allowed){
    if(!activePermission)return;
    var item=activePermission;activePermission=null;permissionPanel.hidden=true;
    if(allowed&&item.scope){permissionGrants.add(item.scope);if(access)access.hidden=false;}
    item.resolve(allowed);showPermission();
    if(!activePermission&&frame)frame.focus();
  }
  function requestPermission(id,title,body,detail,allow,scope){
    if(scope&&permissionGrants.has(scope))return Promise.resolve(true);
    if(!permissionPanel||permissionQueue.length>=8)return Promise.resolve(false);
    return new Promise(function(resolve){permissionQueue.push({id:id,title:title,body:body,detail:detail,allow:allow,scope:scope,resolve:resolve});showPermission()});
  }
  function cancelPermissions(id){
    if(id===undefined)permissionGrants.clear();
    var cancelled=permissionQueue.filter(function(p){return id===undefined||p.id===id});
    permissionQueue=permissionQueue.filter(function(p){return id!==undefined&&p.id!==id});
    cancelled.forEach(function(p){p.resolve(false)});
    if(activePermission&&(id===undefined||activePermission.id===id))finishPermission(false);
  }
  if(permissionPanel){
    document.getElementById('app-permission-allow').addEventListener('click',function(){finishPermission(true)});
    document.getElementById('app-permission-cancel').addEventListener('click',function(){finishPermission(false)});
    permissionPanel.addEventListener('keydown',function(e){if(e.key==='Escape'){e.preventDefault();finishPermission(false)}});
  }
  window.addEventListener('pagehide',function(){cancelPermissions()});
