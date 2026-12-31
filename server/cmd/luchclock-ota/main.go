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
 if len(os.Args)<2{log.Fatal("usage: luchclock-ota {import|list|schedule|cancel|resolve} [flags]")}
 command:=os.Args[1];fs:=flag.NewFlagSet(command,flag.ExitOnError)
 home,e:=os.UserHomeDir();if e!=nil{log.Fatal(e)}
 dir:=fs.String("dir",filepath.Join(home,".local/share/luchclock/ota"),"private OTA store")
 file:=fs.String("file","","signed ESP32-S3 application .bin")
 verifier:=fs.String("espsecure","","absolute path to official espsecure executable")
 sha:=fs.String("sha","","release SHA-256")
 device:=fs.String("device","","clock-1 through clock-4")
 job:=fs.String("job","","OTA job ID")
 confirmed:=fs.Bool("verified-safe",false,"confirm physical controller has been checked and cannot activate old job")
 _=fs.Parse(os.Args[2:]);if fs.NArg()!=0{log.Fatal("unexpected arguments")}
 s,e:=ota.Open(*dir);if e!=nil{log.Fatal(e)};defer s.Close()
 ctx:=context.Background();var result any
 switch command{
 case "import":if *file==""||*verifier==""{log.Fatal("import requires -file and -espsecure")};result,e=s.Import(ctx,*file,*verifier)
 case "list":result,e=s.Status(ctx)
 case "schedule":result,e=s.Schedule(ctx,*device,*sha)
 case "cancel":result,e=s.End(ctx,*job,false)
 case "resolve":if !*confirmed{log.Fatal("resolve requires physical verification and -verified-safe")};result,e=s.End(ctx,*job,true)
 default:log.Fatal("unknown OTA command")
 }
 if e!=nil{log.Fatal(e)}
 b,e:=json.MarshalIndent(result,"","  ");if e!=nil{log.Fatal(e)};fmt.Println(string(b))
}
