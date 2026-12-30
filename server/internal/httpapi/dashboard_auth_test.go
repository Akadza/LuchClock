package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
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
	srv:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
		switch r.URL.Path {
		case "/":
			page:=httptest.NewRecorder()
			h.ServeHTTP(page,r)
			html:=bytes.Replace(page.Body.Bytes(),[]byte("</head>"),[]byte(`<script defer src="/smoke.js"></script></head>`),1)
			staticAsset("text/html; charset=utf-8",html)(w,r)
		case "/smoke.js": staticAsset("application/javascript",[]byte(adminSmoke))(w,r)
		case "/smoke-result":
			w.WriteHeader(204)
			select{case result<-r.URL.Query().Get("status"):default:}
		default: h.ServeHTTP(w,r)
		}
	}))
	defer srv.Close()
	// Pin only this ephemeral test certificate; no global certificate bypass.
	pin:=sha256.Sum256(srv.Certificate().RawSubjectPublicKeyInfo)
	ctx,cancel:=context.WithTimeout(context.Background(),30*time.Second)
	defer cancel()
	cmd:=exec.CommandContext(ctx,chrome,"--headless","--disable-gpu","--no-first-run",
		"--ignore-certificate-errors-spki-list="+base64.StdEncoding.EncodeToString(pin[:]),
		"--user-data-dir="+t.TempDir(),"--window-size=1280,720",srv.URL)
	if err:=cmd.Start();err!=nil { t.Fatal(err) }
	exit:=make(chan error,1)
	go func(){exit<-cmd.Wait()}()
	select{
	case status:=<-result:
		cancel();<-exit
		if status!="ok" { t.Fatalf("secure browser: %s",status) }
	case err:=<-exit: t.Fatalf("Chrome exited: %v",err)
	}
	srv.CloseClientConnections()
	if got:=reg.Journals().Config().Limits["server"];got!=120 { t.Fatal("admin write not persisted",got) }
}

const adminSmoke = `
(async function(){
  const get=id=>document.getElementById(id);
  const wait=async check=>{
    for(let i=0;i<200;i++){if(check())return;await new Promise(r=>setTimeout(r,25));}
    throw new Error('timeout '+get('auth-feedback').textContent+' '+get('limits-feedback').textContent);
  };
  if(document.documentElement.scrollHeight>innerHeight)throw new Error('page overflow');
  get('limits-open').click();
  await wait(()=>get('auth-dialog').open);
  get('auth-user').value='browseradmin';
  get('auth-password').value='test-browser-password';
  get('auth-submit').click();
  await wait(()=>get('limits-dialog').open&&!get('limits-fields').disabled);
  const input=get('limits-fields').querySelector('[name=server]');
  input.value='120';input.dispatchEvent(new Event('input',{bubbles:true}));
  get('limits-save').click();
  await wait(()=>!get('limits-dialog').open);
  if(get('auth-button').textContent!=='Выйти')throw new Error('no signed-in state');
  get('auth-button').click();
  await wait(()=>get('auth-button').textContent==='Войти');
  const res=await fetch('/api/v1/auth/session');
  if((await res.json()).authenticated)throw new Error('logout failed');
  get('limits-open').click();
  await wait(()=>get('auth-dialog').open);
  document.body.dataset.smoke='ok';
})().catch(err=>{document.body.dataset.smoke=err.message})
.finally(()=>fetch('/smoke-result?status='+encodeURIComponent(document.body.dataset.smoke)));
`
