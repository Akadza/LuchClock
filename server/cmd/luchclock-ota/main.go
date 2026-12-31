// Local operator tool. No firmware upload or activation over the HTTP UI.
package main

import (
 "context"
 "encoding/json"
 "flag"
 "fmt"
 "log"
 "os"
 "path/filepath"

 "github.com/Akadza/LuchClock/server/internal/ota"
)

func main(){
 if len(os.Args)<2{log.Fatal("usage: luchclock-ota {import|list|schedule|promote|retire|prune|history|versions|cancel|resolve} [flags]")}
 command:=os.Args[1];fs:=flag.NewFlagSet(command,flag.ExitOnError)
 home,e:=os.UserHomeDir();if e!=nil{log.Fatal(e)}
 dir:=fs.String("dir",filepath.Join(home,".local/share/luchclock/ota"),"private OTA store")
 file:=fs.String("file","","signed ESP32-S3 application .bin")
 stdin:=fs.Bool("stdin",false,"read signed app from standard input (SSH)")
 verifier:=fs.String("espsecure","","absolute path to official espsecure executable")
 channel:=fs.String("channel",ota.Stable,"release channel: stable or test")
 sha:=fs.String("sha","","release SHA-256")
 device:=fs.String("device","","clock-1 through clock-4; optional explicit scheduling on import")
 job:=fs.String("job","","OTA job ID")
 before:=fs.Int64("before",0,"history/versions pagination cursor, 0 for newest")
 limit:=fs.Int("limit",100,"history/versions page size, 1–1000")
 confirmed:=fs.Bool("verified-safe",false,"confirm physical controller has been checked and cannot activate old job")
 _=fs.Parse(os.Args[2:]);if fs.NArg()!=0{log.Fatal("unexpected arguments")}
 // Validate import target before making any change. Never infer a target.
 if command=="import" {
  if (*file!="")==*stdin||*verifier==""{log.Fatal("import requires exactly one of -file/-stdin and -espsecure")}
  if *device!=""&&*device!="clock-1"&&*device!="clock-2"&&*device!="clock-3"&&*device!="clock-4"{log.Fatal("invalid controller")}
 }
 s,e:=ota.Open(*dir);if e!=nil{log.Fatal(e)};defer s.Close()
 ctx:=context.Background();var result any
 switch command{
 case "import":
  var r ota.Release
  if *stdin{r,e=s.ImportReader(ctx,os.Stdin,*verifier,*channel)}else{r,e=s.ImportChannel(ctx,*file,*verifier,*channel)}
  if e!=nil{break}
  if *device==""{result=r;break}
  j,err:=s.Schedule(ctx,*device,r.SHA256)
  if err!=nil{log.Fatalf("release %s imported; scheduling failed: %v (check list before retry)",r.SHA256,err)}
  result=struct{Release ota.Release `json:"release"`;Job ota.Job `json:"job"`}{r,j}
 case "list":result,e=s.Status(ctx)
 case "schedule":result,e=s.Schedule(ctx,*device,*sha)
 case "promote":e=s.Promote(ctx,*sha);result=map[string]string{"promoted":*sha}
 case "retire":e=s.Retire(ctx,*sha);result=map[string]string{"retired":*sha}
 case "prune":e=s.Prune(ctx);result=map[string]bool{"pruned":true}
 case "history":result,e=s.History(ctx,*before,*limit)
 case "versions":result,e=s.Versions(ctx,*before,*limit)
 case "cancel":result,e=s.End(ctx,*job,false)
 case "resolve":if !*confirmed{log.Fatal("resolve requires physical verification and -verified-safe")};result,e=s.End(ctx,*job,true)
 default:log.Fatal("unknown OTA command")
 }
 if e!=nil{log.Fatal(e)}
 b,e:=json.MarshalIndent(result,"","  ");if e!=nil{log.Fatal(e)};fmt.Println(string(b))
}
