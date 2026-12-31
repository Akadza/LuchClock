package adminauth

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCredentialsAndSessions(t *testing.T) {
	path:=filepath.Join(t.TempDir(),"admins.json")
	const pass1="first-strong-pass-test"
	const pass2="second-strong-pass-test"
	if err:=SetPassword(path,"admin1",pass1);err!=nil { t.Fatal(err) }
	if err:=SetPassword(path,"admin2",pass2);err!=nil { t.Fatal(err) }
	if err:=SetPassword(path,"admin3",pass1);err==nil { t.Fatal("third account allowed") }
	if err:=SetPassword(path,"admin1","short");err==nil { t.Fatal("short password allowed") }
	data,err:=os.ReadFile(path)
	if err!=nil || strings.Contains(string(data),pass1) || strings.Contains(string(data),pass2) { t.Fatal("plaintext password persisted",err) }
	c,err:=Load(path)
	if err!=nil { t.Fatal(err) }
	if !c.Verify("admin1",pass1) || c.Verify("admin1",pass2) || !c.Verify("admin2",pass2) || c.Verify("missing",pass1) {
		t.Fatal("account verification")
	}
	m:=New(c)
	now:=time.Now()
	m.now=func()time.Time{return now}
	token,err:=m.Login("test1","admin1",pass1)
	if err!=nil { t.Fatal(err) }
	if user,ok:=m.User(token);!ok || user!="admin1" { t.Fatal("session invalid") }
	m.Logout(token)
	if _,ok:=m.User(token);ok { t.Fatal("logout did not revoke session") }
	token,err=m.Login("test1","admin2",pass2)
	if err!=nil { t.Fatal(err) }
	now=now.Add(IdleTTL-time.Second)
 if _,ok:=m.Check(token);!ok { t.Fatal("passive read rejected before idle timeout") }
 now=now.Add(time.Second)
 if _,ok:=m.Check(token);ok { t.Fatal("passive read prolonged idle session") }
 if _,ok:=m.User(token);ok { t.Fatal("idle session still valid") }
	token,err=m.Login("test1","admin1",pass1)
	if err!=nil { t.Fatal(err) }
	steps:=int(SessionTTL/(IdleTTL/2))
	for i:=0;i<steps;i++ {
		now=now.Add(IdleTTL/2)
		if _,ok:=m.User(token);!ok && i!=steps-1 { t.Fatal("session expired prematurely",i) }
	}
	if _,ok:=m.User(token);ok { t.Fatal("absolute timeout not enforced") }
	for i:=0;i<maxPerIP;i++ {
		if _,err:=m.Login("test2","admin1","wrong");!errors.Is(err,ErrDenied) { t.Fatal(err) }
	}
	if _,err:=m.Login("test2","admin1",pass1);!errors.Is(err,ErrRate) { t.Fatal("rate limit missing",err) }
	now=now.Add(attemptWindow)
	if _,err:=m.Login("test2","admin1",pass1);err!=nil { t.Fatal("rate window did not reset",err) }
	if err:=SetPassword(path,"admin1","new-strong-pass-test");err!=nil { t.Fatal(err) }
	rotated,err:=Load(path)
	if err!=nil || rotated.Verify("admin1",pass1) || !rotated.Verify("admin2",pass2) || !rotated.Verify("admin1","new-strong-pass-test") {
		t.Fatal("rotation failed",err)
	}
	if err:=os.Chmod(path,0644);err!=nil { t.Fatal(err) }
	if _,err:=Load(path);err==nil { t.Fatal("world-readable credential file accepted") }
}
