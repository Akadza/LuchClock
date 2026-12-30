package main

import (
 "flag"
 "fmt"
 "log"
 "path/filepath"

 "github.com/Akadza/LuchClock/server/internal/deviceauth"
)

func main(){
 dir:=flag.String("dir","","private provisioning directory (new for initialization)")
 address:=flag.String("addr","","private server endpoint, e.g. 192.168.3.86:8443")
 reissue:=flag.Bool("reissue",false,"replace only leaf/key with same CA; restart service afterward")
 offline:=flag.String("offline","","offline CA directory for reissue (default DIR/offline)")
 flag.Parse()
 if *dir==""||*address==""||flag.NArg()!=0||(!*reissue&&*offline!=""){log.Fatal("use -dir PATH -addr IP:PORT [-reissue -offline CA_DIR]")}
 if *reissue{
  if *offline==""{*offline=filepath.Join(*dir,"offline")}
  if err:=deviceauth.Reissue(filepath.Join(*dir,"runtime"),*offline,*address);err!=nil{log.Fatal(err)}
  fmt.Println("Server certificate replaced. Restart LuchClock; keep the same CA on controllers.")
  return
 }
 if err:=deviceauth.Initialize(*dir,*address);err!=nil{log.Fatal(err)}
 fmt.Println("Device credentials created. Keep enrollment/ and offline/ in protected storage. Runtime uses runtime/ only.")
}
