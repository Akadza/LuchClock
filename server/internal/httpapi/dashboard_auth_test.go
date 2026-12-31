package httpapi

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/devices"
)

func TestBrowserAdminLoginAndSave(t *testing.T) {
	var chrome string
	for _, name := range []string{"google-chrome","chromium","chromium-browser"} {
		if exec.Command(name,"--version").Run()==nil { chrome=name;break }
	}
	if chrome=="" { t.Skip("Chrome unavailable") }
	path:=filepath.Join(t.TempDir(),"admins.json")
	if err:=adminauth.SetPassword(path,"browseradmin","test-browser-password");err!=nil { t.Fatal(err) }
	c,err:=adminauth.Load(path)
	if err!=nil { t.Fatal(err) }
	manager:=adminauth.New(c)
	reg:=devices.NewRegistry()
	defer reg.Journals().Close()
	h:=adminDashboard(handlerForRegistry(reg,false,sameOriginDashboard,"admin"),manager)
	result:=make(chan string,1)
	srv:=httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path {
		case "/":
			page:=httptest.NewRecorder()
			h.ServeHTTP(page,r)
			html:=page.Body.Bytes()
			if r.URL.Query().Get("login")!="" {
				// Mimic a password manager filling the initial visible HTML
				// before our dashboard script runs. No real password profile.
				html=bytes.Replace(html,[]byte(`<script defer src="/assets/dashboard.js"></script>`),
					[]byte(`<script defer src="/prefill.js"></script><script defer src="/assets/dashboard.js"></script>`),1)
			}
			html=bytes.Replace(html,[]byte("</head>"),[]byte(`<script defer src="/smoke.js"></script></head>`),1)
			staticAsset("text/html; charset=utf-8",html)(w,r)
		case "/prefill.js": staticAsset("application/javascript",[]byte(adminPrefill))(w,r)
		case "/smoke.js": staticAsset("application/javascript",[]byte(adminSmoke))(w,r)
		case "/smoke-result":
			w.WriteHeader(204)
			select{case result<-r.URL.Query().Get("status"):default:}
		default: h.ServeHTTP(w,r)
		}
	}))
	defer srv.Close()
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	cmd:=browserCommand(t,ctx,chrome,srv.URL)
	if err:=cmd.Start();err!=nil { t.Fatal(err) }
	exit:=make(chan error,1)
	go func(){exit<-cmd.Wait()}()
	select{
	case status:=<-result:
		cancel();<-exit
		if status!="ok" { t.Fatalf("HTTP browser: %s",status) }
	case err:=<-exit: t.Fatalf("Chrome exited: %v",err)
	}
	srv.CloseClientConnections()
	if got:=reg.Journals().Config().Limits["server"];got!=120 { t.Fatal("admin write not persisted",got) }
}

const adminPrefill = `
(() => {
  const get=id=>document.getElementById(id);
  if(!get('auth-dialog').open) throw new Error('password manager needs an initially visible form');
  if(get('auth-user').autocomplete!=='username'||get('auth-password').autocomplete!=='current-password') throw new Error('bad autocomplete attributes');
  get('auth-user').value='browseradmin';
  get('auth-password').value='test-browser-password';
  document.body.dataset.prefilled='yes';
})();
`

const adminSmoke = `
(async function(){
  const get=id=>document.getElementById(id);
  const wait=async check=>{
    for(let i=0;i<200;i++){if(check())return;await new Promise(r=>setTimeout(r,25));}
    throw new Error('timeout '+get('auth-feedback').textContent+' '+get('limits-feedback').textContent);
  };
  if(document.documentElement.scrollHeight>innerHeight)throw new Error('page overflow');
  const stage=sessionStorage.getItem('smoke-stage');
  if(!stage) {
    if(!get('ota-link').hidden)throw new Error('anonymous OTA link visible');
    if(!get('limits-open').hidden)throw new Error('anonymous limits control visible');
    if((await fetch('/api/v1/ota')).status!==401)throw new Error('anonymous OTA API visible');
    sessionStorage.setItem('smoke-stage','login-for-limits');
    await wait(()=>!get('auth-button').hidden);
    get('auth-button').click();
    return;
  }
  await wait(()=>get('auth-dialog').open);
  if(document.body.dataset.prefilled!=='yes'||get('auth-user').value!=='browseradmin'||get('auth-password').value!=='test-browser-password') {
    throw new Error('page erased password-manager values');
  }
  if(location.search.includes('login='))throw new Error('stale login navigation');
  if(stage==='login-for-limits') {
    get('auth-submit').click();
    await wait(()=>!get('auth-dialog').open&&!get('limits-open').hidden);
    if(get('limits-open').closest('.journal-panel'))throw new Error('limits still in journal');
    get('limits-open').click();
    await wait(()=>get('limits-dialog').open&&!get('limits-fields').disabled);
    const input=get('limits-fields').querySelector('[name=server]');
    input.value='120';input.dispatchEvent(new Event('input',{bubbles:true}));
    get('limits-save').click();
    await wait(()=>!get('limits-dialog').open);
    if(get('auth-button').textContent!=='Выйти')throw new Error('no signed-in state');
    if(get('ota-link').hidden||get('ota-link').previousElementSibling!==get('limits-open')||get('auth-button').previousElementSibling!==get('ota-link'))throw new Error('admin actions order');
    const actions=['limits-open','ota-link','auth-button'].map(id=>get(id).getBoundingClientRect());
    for(const action of actions) {
      if(Math.abs(action.y-actions[0].y)>0.1||Math.abs(action.height-actions[0].height)>0.1)throw new Error('misaligned admin actions');
    }
    if(getComputedStyle(get('auth-button')).backgroundColor===getComputedStyle(get('ota-link')).backgroundColor)throw new Error('logout not differentiated');
    if(!(await fetch('/api/v1/ota')).ok)throw new Error('admin OTA API unavailable');
    if(!(await fetch('/ota')).ok)throw new Error('admin OTA page unavailable');
    if(get('auth-password').value!=='')throw new Error('password retained after sign-in');
    const originalStream=source;
    const originalBody=document.body;
    const enterOTA=async()=>{
      await wait(()=>location.pathname==='/ota'&&!get('ota-view').hidden&&get('ota-jobs').children.length>0);
      if(document.body!==originalBody||source!==originalStream)throw new Error('OTA reloaded shell/SSE');
      if(!get('dashboard-view').hidden||!get('limits-open').hidden)throw new Error('dashboard controls on OTA');
      if(document.documentElement.scrollHeight>innerHeight+1)throw new Error('OTA overflow '+document.documentElement.scrollHeight+'/'+innerHeight+' main='+get('ota-view').getBoundingClientRect().bottom+' body='+document.body.getBoundingClientRect().bottom);
    };
    const enterHome=async()=>{
      await wait(()=>location.pathname==='/'&&get('ota-view').hidden&&!get('dashboard-view').hidden);
      if(document.body!==originalBody||source!==originalStream)throw new Error('home reloaded shell/SSE');
      if(get('ota-jobs').children.length||get('ota-releases').children.length)throw new Error('private data retained');
    };
    get('ota-link').click(); await enterOTA();
    get('ota-link').click(); await enterHome();
    history.back(); await enterOTA();
    history.forward(); await enterHome();
    get('ota-link').click(); await enterOTA();
    // Revocation through the ordinary logout action clears the active OTA.
    get('auth-button').click(); await enterHome();
    await wait(()=>get('auth-button').textContent==='Войти');
    if(!get('ota-link').hidden)throw new Error('OTA still visible after logout');
    if(!get('limits-open').hidden)throw new Error('limits still visible after logout');
    history.back(); await enterHome();
    history.forward(); await enterHome();
    if((await fetch('/api/v1/ota')).status!==401)throw new Error('OTA still accessible after logout');
    const res=await fetch('/api/v1/auth/session');
    if((await res.json()).authenticated)throw new Error('logout failed');
    sessionStorage.setItem('smoke-stage','relogin');
    get('auth-button').click();
    return;
  }
  if(stage!=='relogin')throw new Error('unexpected stage');
  const res=await fetch('/api/v1/auth/session');
  if((await res.json()).authenticated)throw new Error('autofill must not auto-submit');
  get('auth-close').click();
  await wait(()=>!get('auth-dialog').open&&get('auth-password').value==='');
  await fetch('/smoke-result?status=ok');
})().catch(err=>fetch('/smoke-result?status='+encodeURIComponent(err.message)));
`
