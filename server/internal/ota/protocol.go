package ota

import (
 "context"
 "encoding/json"
 "errors"
 "time"
)

// Poll is independent of the high-frequency telemetry exchange. Device
// identity comes exclusively from the authenticated route, never this body.
type Poll struct {
 Version int `json:"protocol_version"`
 Session string `json:"session_id"`
 Boot string `json:"boot_id"`
 Firmware string `json:"firmware_version"`
 ELF string `json:"running_elf_sha256"`
 Profile string `json:"profile"`
 KeySHA256 string `json:"signing_key_sha256"`
 SlotBytes int64 `json:"slot_bytes"`
 SecureVersion uint32 `json:"secure_version"`
 Signed bool `json:"signed_updates"`
 Rollback bool `json:"rollback_enabled"`
 Ready bool `json:"ready"`
 PendingJob string `json:"pending_job_id,omitempty"`
}
type Offer struct{
 ID string `json:"job_id"`
 Release Release `json:"release"`
 State string `json:"state"`
 AckSequence uint64 `json:"ack_sequence"`
 Path string `json:"download_path"`
}
type PollReply struct{
 Version int `json:"protocol_version"`
 Job *Offer `json:"job"`
 Receipt *Ack `json:"receipt,omitempty"`
 Blocked string `json:"blocked,omitempty"`
}
func (s *Store) Poll(ctx context.Context,device string,p Poll)(PollReply,error){
 out:=PollReply{Version:Version}
 if p.Version!=Version||!deviceOK(device)||!validID(p.Boot)||!validID(p.Session)||
 !ValidHash(p.ELF)||!ValidHash(p.KeySHA256)||!cleanVersion.MatchString(p.Firmware)||
 p.SlotBytes<=0||p.SlotBytes>16*1024*1024||len(p.Profile)>64||(p.PendingJob!=""&&!validID(p.PendingJob)){return out,ErrInvalid}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return out,e};defer tx.Rollback()
 if e=observe(ctx,tx,device,p.ELF);e!=nil{return out,e}
 // A durable terminal receipt lets a rebooted controller clear its NVS
 // record even if it lost the final ACK before changing boot/session.
 if p.PendingJob!="" {
  pending,err:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE id=? AND device=?",p.PendingJob,device))
  if errors.Is(err,ErrMissing){out.Blocked="local_job_unknown";return out,tx.Commit()};if err!=nil{return out,err}
  if !pending.active(){out.Receipt=&Ack{Version,pending.ID,pending.Sequence,pending.State};return out,tx.Commit()}
 }
 j,e:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE active=1 AND device=?",device))
 if errors.Is(e,ErrMissing){return out,tx.Commit()};if e!=nil{return out,e}
 if j.State=="queued" {
  switch{
  case p.Profile!=j.Release.Profile||p.KeySHA256!=j.Release.KeySHA256||
     p.SecureVersion!=j.Release.SecureVersion||!p.Signed||!p.Rollback:
   out.Blocked="incompatible"
  case p.SlotBytes<j.Release.Size:out.Blocked="slot_too_small"
  case p.ELF==j.Release.ELF:
   j.transition("cancelled","already_installed");if e=save(ctx,tx,j);e!=nil{return out,e}
  case !p.Ready:out.Blocked="not_ready"
  default:
   j.OriginalBoot=p.Boot;j.OriginalELF=p.ELF;j.transition("offered","")
   if e=save(ctx,tx,j);e!=nil{return out,e}
  }
 }
 if j.State=="queued"&&j.Blocked!=out.Blocked{j.Blocked=out.Blocked;j.Updated=time.Now().UTC();if e=save(ctx,tx,j);e!=nil{return out,e}}
 if j.State!="queued"&&j.active(){
  // Always return the SAME job after reconnect/reboot. A controller must
  // reconcile its persistent local OTA record, never blindly reinstall.
  out.Job=&Offer{j.ID,j.Release,j.State,j.Sequence,"/api/v1/controllers/"+device+"/ota/jobs/"+j.ID+"/image"}
 }
 return out,tx.Commit()
}
type Report struct {
 Version int `json:"protocol_version"`
 Session string `json:"session_id"`
 JobID string `json:"job_id"`
 Sequence uint64 `json:"sequence"`
 Boot string `json:"boot_id"`
 Firmware string `json:"firmware_version"`
 ELF string `json:"running_elf_sha256"`
 State string `json:"state"`
 Bytes int64 `json:"bytes_written"`
 Code string `json:"code,omitempty"`
 Confirmed bool `json:"app_confirmed"`
 Safe bool `json:"safe_to_release"`
}
type Ack struct{
 Version int `json:"protocol_version"`
 JobID string `json:"job_id"`
 Sequence uint64 `json:"ack_sequence"`
 State string `json:"state"`
}
func reportHash(p Report)string{
 // Session changes on server restart; exact logical retry must remain valid.
 p.Session="";b,_:=json.Marshal(p);return digest(b)
}
func (s *Store) Report(ctx context.Context,device string,p Report)(Ack,error){
 var ack Ack
 if p.Version!=Version||!validID(p.Session)||!validID(p.JobID)||!validID(p.Boot)||
 !ValidHash(p.ELF)||!cleanVersion.MatchString(p.Firmware)||p.Sequence==0||p.Sequence>1<<63-1||
 p.Bytes<0||len(p.Code)>31||(p.Code!=""&&!cleanVersion.MatchString(p.Code)){return ack,ErrInvalid}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return ack,e};defer tx.Rollback()
 j,e:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE id=? AND device=?",p.JobID,device));if e!=nil{return ack,e}
 hash:=reportHash(p)
 if p.Sequence==j.Sequence&&hash==j.ReportHash{return Ack{Version,j.ID,j.Sequence,j.State},tx.Commit()}
 if p.Sequence<=j.Sequence||!j.active()||j.State=="queued"||p.Bytes<j.Bytes||p.Bytes>j.Release.Size{return ack,ErrConflict}
 // Allow a post-reboot terminal report even if intermediate reports were lost.
 // A controller must not delay local boot validation just because the server is down.
 original:=p.ELF==j.OriginalELF
 target:=p.ELF==j.Release.ELF&&p.Firmware==j.Release.Version
 newBoot:=p.Boot!=j.OriginalBoot
 switch p.State{
 case "downloading":
  if !original||(j.State!="offered"&&j.State!="downloading"){return ack,ErrConflict}
 case "verifying":
  if !original||p.Bytes!=j.Release.Size||(j.State!="offered"&&j.State!="downloading"&&j.State!="verifying"){return ack,ErrConflict}
 case "rebooting":
  if !original||p.Bytes!=j.Release.Size||(j.State!="offered"&&j.State!="downloading"&&j.State!="verifying"&&j.State!="rebooting"){return ack,ErrConflict}
 case "validating":
  if !newBoot||!target||p.Bytes!=j.Release.Size{return ack,ErrConflict}
 case "succeeded":
  if !newBoot||!target||p.Bytes!=j.Release.Size||!p.Confirmed||!p.Safe{return ack,ErrConflict}
 case "failed":
  if !original||!p.Safe||p.Code==""||p.Confirmed{return ack,ErrConflict}
 case "rolled_back":
  if !original||!newBoot||!p.Safe||p.Code==""||p.Confirmed{return ack,ErrConflict}
 default:return ack,ErrInvalid
 }
 if p.State!="succeeded"&&(p.Confirmed||(p.State!="failed"&&p.State!="rolled_back"&&p.Safe)){return ack,ErrInvalid}
 if p.State!=j.State {j.transition(p.State,p.Code)}else{j.Updated=time.Now().UTC()}
 j.Bytes=p.Bytes;j.Sequence=p.Sequence;j.ReportHash=hash
 if e=save(ctx,tx,j);e!=nil{return ack,e}
 if p.State=="succeeded" {
  if e=confirm(ctx,tx,device,j.Release.ELF,j.OriginalELF);e!=nil{return ack,e}
 }else if p.State=="failed"||p.State=="rolled_back" {
  if e=observe(ctx,tx,device,j.OriginalELF);e!=nil{return ack,e}
 }
 return Ack{Version,j.ID,j.Sequence,j.State},tx.Commit()
}
