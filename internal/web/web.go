package web

var IndexHTML = []byte(`<!doctype html>
<html lang="en">
  <head>
    <meta charset="utf-8">
    <meta name="viewport" content="width=device-width, initial-scale=1">
    <title>f2bui</title>
    <link rel="stylesheet" href="/assets/app.css">
  </head>
  <body>
    <main id="app" class="loading-shell">
      <section class="panel boot-panel">
        <p class="eyebrow">Local Server Management UI</p>
        <h1>f2bui</h1>
        <p>Loading local fail2ban state...</p>
      </section>
    </main>
    <script src="/assets/app.js"></script>
  </body>
</html>`)

var assets = map[string][]byte{
	"app.css": []byte(`:root{color-scheme:light dark;font-family:Inter,system-ui,-apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;background:#f4f5f3;color:#17211b}body{margin:0}.loading-shell{min-height:100vh;display:grid;place-items:center;padding:24px}.shell{min-height:100vh;display:grid;grid-template-columns:224px 1fr}.nav{background:#132018;color:#eef4ef;padding:24px 18px;display:flex;flex-direction:column;gap:8px}.brand{font-weight:700;font-size:22px;margin-bottom:14px}.nav button{appearance:none;border:0;background:transparent;color:#cbd8cf;text-align:left;padding:9px 10px;border-radius:6px;cursor:pointer;font:inherit}.nav button:hover,.nav button.active{background:#26372d;color:#fff}.workspace{padding:28px;max-width:1180px}.workspace header{display:flex;align-items:flex-start;justify-content:space-between;gap:16px;margin-bottom:20px}.workspace h1{font-size:34px;margin:2px 0 0}.eyebrow{margin:0;color:#58645d}.panel{background:#fff;border:1px solid #d9ded9;border-radius:8px;padding:20px;box-shadow:0 1px 2px rgba(20,30,24,.05);margin-bottom:16px}.panel h2,.panel h3{margin:0 0 12px}.panel p{color:#59625d}.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(230px,1fr));gap:14px}.metric{border:1px solid #e1e5e0;border-radius:8px;padding:14px}.metric strong{display:block;font-size:26px;margin-top:4px}.form{display:grid;gap:10px;max-width:520px}.form.inline{grid-template-columns:repeat(auto-fit,minmax(150px,1fr));align-items:end;max-width:none}.field{display:grid;gap:5px}.field span{font-size:13px;color:#53615a}input,select,textarea{border:1px solid #cbd2cc;border-radius:6px;padding:9px 10px;font:inherit;background:#fff;color:#17211b}textarea{min-height:96px}button.primary,button.secondary{border:1px solid #23392d;border-radius:6px;padding:9px 12px;font:inherit;cursor:pointer}button.primary{background:#173522;color:#fff}button.secondary{background:#fff;color:#173522}.table{width:100%;border-collapse:collapse}.table th,.table td{border-bottom:1px solid #e4e8e4;text-align:left;padding:8px;font-size:14px}.notice{border-left:4px solid #2e6545;background:#eef6f0;padding:10px 12px;border-radius:6px}.error{border-left-color:#a13b33;background:#fff1ef;color:#6f221c}.muted{color:#637069}.module-actions{display:flex;gap:8px;flex-wrap:wrap}.json{white-space:pre-wrap;font-family:ui-monospace,SFMono-Regular,Menlo,monospace;font-size:12px;background:#111b15;color:#e6f2ea;border-radius:8px;padding:12px;overflow:auto;max-height:360px}@media(max-width:760px){.shell{grid-template-columns:1fr}.nav{flex-direction:row;overflow:auto;padding:12px}.brand{margin:0 8px 0 0;font-size:18px;white-space:nowrap}.workspace{padding:18px}.workspace header{display:block}.workspace h1{font-size:28px}.table{display:block;overflow:auto}}`),
	"app.js": []byte(`(function(){
  var app = document.getElementById('app');
  var token = window.localStorage.getItem('f2bui_token') || '';
  var modules = [
    ['setup','Guided Setup'],['overview','Overview'],['jails','Jails'],['bans','Bans'],['logs','Logs'],['reports','Reports'],['notifications','Notification Channels'],['audit','Audit'],['access','Trusted Proxy'],['settings','Settings / Diagnostics']
  ];

  function h(text){return String(text == null ? '' : text).replace(/[&<>"']/g,function(c){return {'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c];});}
  function api(path, options){
    options = options || {};
    options.headers = options.headers || {};
    if (token) options.headers.Authorization = 'Bearer ' + token;
    if (options.body && !options.headers['Content-Type']) options.headers['Content-Type'] = 'application/json';
    return fetch(path, options).then(function(res){return res.text().then(function(text){var data = text ? JSON.parse(text) : null; if(!res.ok){var err = new Error((data && data.error) || res.statusText); err.status=res.status; err.data=data; throw err;} return data;});});
  }
  function panel(title, body){return '<section class="panel"><h2>'+h(title)+'</h2>'+body+'</section>';}
  function table(rows, cols){if(!rows||!rows.length)return '<p class="muted">No data available.</p>';return '<table class="table"><thead><tr>'+cols.map(function(c){return '<th>'+h(c.label)+'</th>';}).join('')+'</tr></thead><tbody>'+rows.map(function(row){return '<tr>'+cols.map(function(c){return '<td>'+h(typeof c.value==='function'?c.value(row):row[c.value])+'</td>';}).join('')+'</tr>';}).join('')+'</tbody></table>';}
  function notice(text, error){return '<p class="notice '+(error?'error':'')+'">'+h(text)+'</p>';}

  function boot(){
    api('/api/setup/status').then(function(status){
      if(!status.initialized) renderSetup(status);
      else if(!token) renderLogin();
      else renderApp('overview');
    }).catch(function(err){app.innerHTML=panel('Cannot load f2bui',notice(err.message,true));});
  }
  function renderSetup(){
    app.className='loading-shell';
    app.innerHTML=panel('Create Local Administrator','<p class="muted">Use the one-time Initialization Token printed by <code>f2bui init-token</code>.</p><form id="setupForm" class="form"><label class="field"><span>Initialization Token</span><input name="token" autocomplete="one-time-code" required></label><label class="field"><span>Username</span><input name="username" value="admin" required></label><label class="field"><span>Password</span><input name="password" type="password" minlength="8" required></label><button class="primary" type="submit">Create administrator</button><p id="setupMessage"></p></form>');
    document.getElementById('setupForm').onsubmit=function(e){e.preventDefault();var f=e.target;api('/api/setup/admin',{method:'POST',body:JSON.stringify({token:f.token.value,username:f.username.value,password:f.password.value})}).then(renderLogin).catch(function(err){document.getElementById('setupMessage').innerHTML=notice(err.message,true);});};
  }
  function renderLogin(){
    app.className='loading-shell';
    app.innerHTML=panel('Log In','<form id="loginForm" class="form"><label class="field"><span>Username</span><input name="username" value="admin" required></label><label class="field"><span>Password</span><input name="password" type="password" required></label><button class="primary" type="submit">Log in</button><p id="loginMessage"></p></form>');
    document.getElementById('loginForm').onsubmit=function(e){e.preventDefault();var f=e.target;api('/api/login',{method:'POST',body:JSON.stringify({username:f.username.value,password:f.password.value})}).then(function(session){token=session.token;localStorage.setItem('f2bui_token',token);renderApp('overview');}).catch(function(err){document.getElementById('loginMessage').innerHTML=notice(err.message,true);});};
  }
  function renderApp(active){
    app.className='shell';
    app.innerHTML='<aside class="nav"><div class="brand">f2bui</div>'+modules.map(function(m){return '<button data-module="'+m[0]+'" class="'+(m[0]===active?'active':'')+'">'+h(m[1])+'</button>';}).join('')+'<button id="logout">Log out</button></aside><section class="workspace"><header><div><p class="eyebrow">Local Server Management UI</p><h1>'+h(label(active))+'</h1></div></header><div id="content">'+notice('Loading '+label(active)+'...')+'</div></section>';
    Array.prototype.forEach.call(app.querySelectorAll('[data-module]'),function(btn){btn.onclick=function(){renderApp(btn.getAttribute('data-module'));};});
    document.getElementById('logout').onclick=function(){token='';localStorage.removeItem('f2bui_token');renderLogin();};
    load(active);
  }
  function label(id){for(var i=0;i<modules.length;i++){if(modules[i][0]===id)return modules[i][1];}return id;}
  function content(html){document.getElementById('content').innerHTML=html;}
  function handle(err){if(err.status===401){token='';localStorage.removeItem('f2bui_token');renderLogin();return;}content(notice(err.message,true));}
  function load(module){
    if(module==='setup') return loadSetup();
    if(module==='overview') return api('/api/overview').then(function(d){content('<div class="grid"><div class="metric">Installed<strong>'+h(d.installed)+'</strong></div><div class="metric">Service<strong>'+h(d.serviceState)+'</strong></div><div class="metric">Current banned IPs<strong>'+h(d.totalBanned)+'</strong></div></div>'+panel('Operational Problems', d.operationalProblems&&d.operationalProblems.length?'<pre class="json">'+h(JSON.stringify(d.operationalProblems,null,2))+'</pre>':'<p class="muted">No current problems reported.</p>'));}).catch(handle);
    if(module==='jails') return api('/api/jails').then(function(rows){content(panel('Jails',table(rows,[{label:'Name',value:'name'},{label:'Status',value:'status'},{label:'Banned IPs',value:function(r){return (r.bannedIPs||[]).join(', ');}},{label:'Settings',value:function(r){return (r.settings||[]).map(function(s){return s.name+'='+s.value+' ('+s.source+')';}).join('; ');}}])));}).catch(handle);
    if(module==='bans') return loadBans();
    if(module==='logs') return api('/api/logs').then(function(rows){content(panel('Logs',table(rows,[{label:'Time',value:'time'},{label:'Jail',value:'jail'},{label:'IP',value:'ip'},{label:'Severity',value:'severity'},{label:'Message',value:'message'}])));}).catch(handle);
    if(module==='reports') return api('/api/reports?range=24h&groupBy=jail').then(function(d){content('<div class="grid"><div class="metric">Bans<strong>'+h(d.metrics&&d.metrics.bans)+'</strong></div><div class="metric">Unbans<strong>'+h(d.metrics&&d.metrics.unbans)+'</strong></div><div class="metric">Triggers<strong>'+h(d.metrics&&d.metrics.triggers)+'</strong></div></div>'+panel('Groups','<pre class="json">'+h(JSON.stringify(d.groups||{},null,2))+'</pre>'));}).catch(handle);
    if(module==='notifications') return loadNotifications();
    if(module==='audit') return api('/api/audit').then(function(rows){content(panel('Audit',table(rows,[{label:'Time',value:'time'},{label:'Actor',value:'actor'},{label:'Action',value:'action'},{label:'Result',value:'result'}])));}).catch(handle);
    if(module==='access') return loadAccess();
    if(module==='settings') return api('/api/settings').then(function(d){content(panel('Diagnostics','<pre class="json">'+h(JSON.stringify(d.diagnostics,null,2))+'</pre>'+(d.diagnosticsNextSteps?notice(d.diagnosticsNextSteps,true):notice('Diagnostics are healthy.')))+panel('Manifest','<pre class="json">'+h(JSON.stringify(d.manifest,null,2))+'</pre>')+panel('Uninstall', '<p>'+h(d.uninstallGuidance)+'</p>'));}).catch(handle);
  }
  function loadSetup(){api('/api/fail2ban/setup').then(function(d){var actions='<div class="module-actions">';if(d.nextAction==='install')actions+='<button class="primary" id="installFail2ban">Install fail2ban</button>';if(d.nextAction==='start')actions+='<button class="primary" id="startFail2ban">Start fail2ban</button>';actions+='</div>';content(panel('Guided Setup','<p>State: <strong>'+h(d.state)+'</strong></p><p>Next action: '+h(d.nextAction)+'</p>'+actions+'<p id="setupAction"></p>'));var install=document.getElementById('installFail2ban');if(install)install.onclick=function(){api('/api/fail2ban/install',{method:'POST'}).then(function(r){document.getElementById('setupAction').innerHTML=notice('Install action: '+r.succeeded);}).catch(function(err){document.getElementById('setupAction').innerHTML=notice(err.message,true);});};var start=document.getElementById('startFail2ban');if(start)start.onclick=function(){api('/api/fail2ban/start',{method:'POST'}).then(function(r){document.getElementById('setupAction').innerHTML=notice('Start action: '+r.succeeded);}).catch(function(err){document.getElementById('setupAction').innerHTML=notice(err.message,true);});};}).catch(handle);}
  function loadBans(){api('/api/bans').then(function(rows){content(panel('Bans','<form id="banForm" class="form inline"><label class="field"><span>Jail</span><input name="jail" placeholder="sshd"></label><label class="field"><span>IP</span><input name="ip" placeholder="203.0.113.10"></label><button class="primary" type="submit">Ban IP</button><button class="secondary" type="button" id="unbanBtn">Unban IP</button></form><p id="banMessage"></p>'+table(rows,[{label:'Jail',value:'jail'},{label:'IP',value:'ip'}])));var f=document.getElementById('banForm');f.onsubmit=function(e){e.preventDefault();api('/api/bans',{method:'POST',body:JSON.stringify({jail:f.jail.value,ip:f.ip.value})}).then(function(){loadBans();}).catch(function(err){document.getElementById('banMessage').innerHTML=notice(err.message,true);});};document.getElementById('unbanBtn').onclick=function(){api('/api/bans/unban',{method:'POST',body:JSON.stringify({jail:f.jail.value,ip:f.ip.value})}).then(function(){loadBans();}).catch(function(err){document.getElementById('banMessage').innerHTML=notice(err.message,true);});};}).catch(handle);}
  function loadNotifications(){api('/api/notifications/channels').then(function(rows){content(panel('Notification Channels','<form id="channelForm" class="form inline"><label class="field"><span>Name</span><input name="name" placeholder="ops"></label><label class="field"><span>Type</span><select name="type"><option value="email">Email</option><option value="webhook">Webhook</option><option value="telegram">Telegram</option></select></label><label class="field"><span>URL / Address</span><input name="target"></label><button class="primary" type="submit">Create channel</button></form><p id="channelMessage"></p>'+table(rows,[{label:'Name',value:'name'},{label:'Type',value:'type'},{label:'Enabled',value:'enabled'},{label:'Config',value:function(r){return JSON.stringify(r.config||{});}}])));var f=document.getElementById('channelForm');f.onsubmit=function(e){e.preventDefault();var config=f.type.value==='webhook'?{url:f.target.value}:{to:f.target.value};api('/api/notifications/channels',{method:'POST',body:JSON.stringify({name:f.name.value,type:f.type.value,enabled:true,config:config})}).then(function(){loadNotifications();}).catch(function(err){document.getElementById('channelMessage').innerHTML=notice(err.message,true);});};}).catch(handle);}
  function loadAccess(){api('/api/access').then(function(d){content(panel('Trusted Proxy','<form id="accessForm" class="form"><label class="field"><span>Listen Address</span><input name="listen" value="'+h(d.listenAddress||'127.0.0.1:7845')+'"></label><label class="field"><span>Trusted Proxies (CIDR, one per line)</span><textarea name="proxies">'+h((d.trustedProxies||[]).join('\n'))+'</textarea></label><button class="primary" type="submit">Save access settings</button><p id="accessMessage"></p></form>'));var f=document.getElementById('accessForm');f.onsubmit=function(e){e.preventDefault();api('/api/access',{method:'POST',body:JSON.stringify({listenAddress:f.listen.value,trustedProxies:f.proxies.value.split(/\n+/).map(function(v){return v.trim();}).filter(Boolean)})}).then(function(){document.getElementById('accessMessage').innerHTML=notice('Access settings saved.');}).catch(function(err){document.getElementById('accessMessage').innerHTML=notice(err.message,true);});};}).catch(handle);}
  boot();
})();`),
}

func Asset(name string) ([]byte, bool) {
	content, ok := assets[name]
	return content, ok
}
