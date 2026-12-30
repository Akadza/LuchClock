package deviceauth

import (
 "crypto/x509"
 "os"
 "path/filepath"
 "testing"
)

func TestProvisionAndReissue(t *testing.T) {
 dir:=filepath.Join(t.TempDir(),"provision")
 const address="192.168.3.86:8443"
 if err:=Initialize(dir,address);err!=nil{t.Fatal(err)}
 if err:=Initialize(dir,address);err==nil{t.Fatal("overwrote existing credentials")}
 runtime:=filepath.Join(dir,"runtime")
 creds,err:=Load(filepath.Join(runtime,"devices.json"));if err!=nil{t.Fatal(err)}
 for i,id:=range IDs {
  e,err:=LoadEnrollment(filepath.Join(dir,"enrollment",id+".json"),id)
  if err!=nil||!creds.Verify(id,e.Token)||creds.Verify(IDs[(i+1)%4],e.Token){t.Fatal("credential separation",err)}
 }
 cfg,err:=TLSConfig(runtime,address);if err!=nil{t.Fatal(err)}
 leaf,err:=x509.ParseCertificate(cfg.Certificates[0].Certificate[0]);if err!=nil||leaf.NotAfter.Year()!=9999{t.Fatal("certificate validity",err)}
 if _,err:=TLSConfig(runtime,"192.168.3.87:8443");err==nil{t.Fatal("wrong IP accepted")}
 if err:=Reissue(runtime,filepath.Join(dir,"offline"),address);err!=nil{t.Fatal(err)}
 next,err:=TLSConfig(runtime,address);if err!=nil{t.Fatal(err)}
 if string(cfg.Certificates[0].Certificate[0])==string(next.Certificates[0].Certificate[0]){t.Fatal("leaf unchanged")}
 if err:=os.Chmod(filepath.Join(runtime,"devices.json"),0644);err!=nil{t.Fatal(err)}
 if _,err:=Load(filepath.Join(runtime,"devices.json"));err==nil{t.Fatal("insecure file accepted")}
}
