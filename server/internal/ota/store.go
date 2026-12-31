package ota

import (
 "context"
 "crypto/rand"
 "database/sql"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "net/url"
 "os"
 "path/filepath"
 "time"

 _ "github.com/mattn/go-sqlite3"
)

var (
 ErrInvalid=errors.New("ota_invalid")
 ErrConflict=errors.New("ota_conflict")
 ErrMissing=errors.New("ota_not_found")
)
const MaxReleases=32
const MaxJobs=1000

type Store struct { db *sql.DB; dir string }
const schema=`
CREATE TABLE IF NOT EXISTS release(sha TEXT PRIMARY KEY, version TEXT UNIQUE NOT NULL, payload BLOB NOT NULL);
CREATE TABLE IF NOT EXISTS job(id TEXT PRIMARY KEY, device TEXT NOT NULL, active INTEGER NOT NULL CHECK(active IN (0,1)), payload BLOB NOT NULL);
CREATE UNIQUE INDEX IF NOT EXISTS one_active ON job(active) WHERE active=1;
`

func Open(dir string)(*Store,error){
 if !filepath.IsAbs(dir){return nil,errors.New("OTA directory must be absolute")}
 if e:=os.MkdirAll(dir,0700);e!=nil{return nil,e}
 st,e:=os.Lstat(dir);if e!=nil{return nil,e};if !st.IsDir()||st.Mode().Perm()&0077!=0{return nil,errors.New("OTA directory must be private (0700)")}
 path:=filepath.Join(dir,"state.sqlite3")
 f,e:=os.OpenFile(path,os.O_CREATE|os.O_RDWR,0600);if e!=nil{return nil,e}
 st,e=f.Stat();f.Close();if e!=nil{return nil,e};if !st.Mode().IsRegular()||st.Mode().Perm()&0077!=0{return nil,errors.New("OTA database must be private")}
 u:=url.URL{Scheme:"file",Path:path};q:=u.Query();q.Set("_busy_timeout","3000");q.Set("_journal_mode","WAL");q.Set("_synchronous","FULL");q.Set("_txlock","immediate");u.RawQuery=q.Encode()
 db,e:=sql.Open("sqlite3",u.String());if e!=nil{return nil,e};db.SetMaxOpenConns(1)
 tx,e:=db.Begin();if e!=nil{db.Close();return nil,e}
 var version,appID int
 e=tx.QueryRow("PRAGMA user_version").Scan(&version)
 if e==nil{e=tx.QueryRow("PRAGMA application_id").Scan(&appID)}
 if e==nil&&((version==0&&appID!=0)||(version==1&&appID!=1280267329)){e=errors.New("not a LuchClock OTA database")}
 if e==nil&&version!=0&&version!=1{e=errors.New("unsupported OTA database schema")}
 if e==nil&&version==0{_,e=tx.Exec(schema+"PRAGMA application_id=1280267329; PRAGMA user_version=1;")}
 if e==nil{e=tx.Commit()}else{tx.Rollback()}
 if e!=nil{db.Close();return nil,e}
 return &Store{db:db,dir:dir},nil
}
func (s *Store) Close()error{return s.db.Close()}
func (s *Store) imagePath(sha string)string{return filepath.Join(s.dir,sha+".bin")}
func (s *Store) publish(ctx context.Context,r Release,stage string)error{
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return e};defer tx.Rollback()
 var old []byte
 e=tx.QueryRowContext(ctx,"SELECT payload FROM release WHERE sha=?",r.SHA256).Scan(&old)
 if e==nil{return tx.Commit()};if !errors.Is(e,sql.ErrNoRows){return e}
 var n int
 if e=tx.QueryRowContext(ctx,"SELECT count(*) FROM release").Scan(&n);e!=nil{return e};if n>=MaxReleases{return errors.New("release capacity reached")}
 // Hold the writer transaction through publication; never overwrite a release.
 // A crash before commit can leave an orphan file; reimport validates it.
 target:=s.imagePath(r.SHA256)
 if e=os.Link(stage,target);e!=nil {
  if !errors.Is(e,os.ErrExist){return e}
  existing,err:=readLimited(target,MaxImage);if err!=nil||digest(existing)!=r.SHA256{return errors.New("existing image differs")}
 }
 if e=os.Chmod(target,0400);e!=nil{return e}
 f,e:=os.Open(target);if e!=nil{return e};e=f.Sync();f.Close();if e!=nil{return e}
 d,e:=os.Open(s.dir);if e!=nil{return e};e=d.Sync();d.Close();if e!=nil{return e}
 data,e:=json.Marshal(r);if e!=nil{return e}
 if _,e=tx.ExecContext(ctx,"INSERT INTO release(sha,version,payload) VALUES(?,?,?)",r.SHA256,r.Version,data);e!=nil{return e}
 return tx.Commit()
}
type queryer interface{QueryRowContext(context.Context,string,...any)*sql.Row}
func release(ctx context.Context,q queryer,sha string)(Release,error){
 var r Release;var data []byte
 e:=q.QueryRowContext(ctx,"SELECT payload FROM release WHERE sha=?",sha).Scan(&data)
 if errors.Is(e,sql.ErrNoRows){return r,ErrMissing};if e!=nil{return r,e};e=json.Unmarshal(data,&r);return r,e
}
type Transition struct { State string `json:"state"`; At time.Time `json:"at"`; Code string `json:"code,omitempty"` }
type Job struct{
 ID string `json:"id"`
 Device string `json:"device"`
 Release Release `json:"release"`
 State string `json:"state"`
 Blocked string `json:"blocked,omitempty"`
 Created time.Time `json:"created_at"`
 Updated time.Time `json:"updated_at"`
 Bytes int64 `json:"bytes_written"`
 Sequence uint64 `json:"report_sequence"`
 ReportHash string `json:"last_report_sha256,omitempty"`
 OriginalBoot string `json:"original_boot_id,omitempty"`
 OriginalELF string `json:"original_elf_sha256,omitempty"`
 History []Transition `json:"history"`
}
func (j Job) active()bool{
 switch j.State{case "succeeded","failed","rolled_back","cancelled","resolved":return false};return true
}
func (j *Job) transition(state,code string){
 now:=time.Now().UTC();j.State=state;j.Blocked="";j.Updated=now;j.History=append(j.History,Transition{state,now,code})
}
func scanJob(row *sql.Row)(Job,error){
 var j Job;var data []byte;e:=row.Scan(&data);if errors.Is(e,sql.ErrNoRows){return j,ErrMissing};if e!=nil{return j,e};e=json.Unmarshal(data,&j);return j,e
}
func save(ctx context.Context,tx *sql.Tx,j Job)error{
 data,e:=json.Marshal(j);if e!=nil{return e};_,e=tx.ExecContext(ctx,"UPDATE job SET active=?,payload=? WHERE id=?",j.active(),data,j.ID);return e
}
func deviceOK(id string)bool{return id=="clock-1"||id=="clock-2"||id=="clock-3"||id=="clock-4"}
func (s *Store) Schedule(ctx context.Context,id,sha string)(Job,error){
 var j Job
 if !deviceOK(id)||!ValidHash(sha){return j,ErrInvalid}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return j,e};defer tx.Rollback()
 var n int
 if e=tx.QueryRowContext(ctx,"SELECT count(*) FROM job WHERE active=1").Scan(&n);e!=nil{return j,e};if n>0{return j,ErrConflict}
 if e=tx.QueryRowContext(ctx,"SELECT count(*) FROM job").Scan(&n);e!=nil{return j,e};if n>=MaxJobs{return j,errors.New("job history capacity reached")}
 r,e:=release(ctx,tx,sha);if e!=nil{return j,e}
 _,fp,e:=s.key();if e!=nil||fp!=r.KeySHA256{return j,errors.New("release signing key does not match configured public key")}
 // Validate the immutable image again when an operator schedules it.
 b,e:=readLimited(s.imagePath(sha),MaxImage);if e!=nil||digest(b)!=sha{return j,errors.New("artifact missing or modified")}
 var random [16]byte;if _,e=rand.Read(random[:]);e!=nil{return j,e}
 j=Job{ID:hex.EncodeToString(random[:]),Device:id,Release:r,Created:time.Now().UTC()}
 j.transition("queued","");data,e:=json.Marshal(j);if e!=nil{return j,e}
 if _,e=tx.ExecContext(ctx,"INSERT INTO job(id,device,active,payload) VALUES(?,?,1,?)",j.ID,id,data);e!=nil{return j,e}
 return j,tx.Commit()
}
// Cancel is allowed before any offer. Resolve is explicit manual recovery,
// only after verifying locally that the old job cannot still activate.
func (s *Store) End(ctx context.Context,id string,resolve bool)(Job,error){
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return Job{},e};defer tx.Rollback()
 j,e:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE id=?",id));if e!=nil{return j,e}
 if !j.active()||(!resolve&&j.State!="queued"){return j,ErrConflict}
 if resolve {j.transition("resolved","operator_verified_safe")}else{j.transition("cancelled","operator_cancelled")}
 if e=save(ctx,tx,j);e!=nil{return j,e};return j,tx.Commit()
}
type Status struct{
 Enabled bool `json:"enabled"`
 ProtocolVersion int `json:"protocol_version"`
 Releases []Release `json:"releases"`
 Jobs []Job `json:"jobs"`
}
func (s *Store) Status(ctx context.Context)(Status,error){
 result:=Status{true,Version,[]Release{},[]Job{}}
 // Use a single read snapshot to avoid showing half a transition.
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return result,e};defer tx.Rollback()
 rows,e:=tx.QueryContext(ctx,"SELECT payload FROM release ORDER BY rowid DESC");if e!=nil{return result,e}
 for rows.Next(){var data []byte;var r Release;if e=rows.Scan(&data);e==nil{e=json.Unmarshal(data,&r)};if e!=nil{rows.Close();return result,e};result.Releases=append(result.Releases,r)}
 e=rows.Err();rows.Close();if e!=nil{return result,e}
 rows,e=tx.QueryContext(ctx,"SELECT payload FROM job ORDER BY active DESC,rowid DESC LIMIT 50");if e!=nil{return result,e}
 for rows.Next(){var data []byte;var j Job;if e=rows.Scan(&data);e==nil{e=json.Unmarshal(data,&j)};if e!=nil{rows.Close();return result,e};result.Jobs=append(result.Jobs,j)}
 e=rows.Err();rows.Close();if e!=nil{return result,e};return result,tx.Commit()
}
// OpenImage authorizes only the currently active offered job for this device.
// No DB transaction/registry lock is held during streaming.
func (s *Store) OpenImage(ctx context.Context,device,id string)(*os.File,Release,error){
 if !validID(id){return nil,Release{},ErrMissing}
 j,e:=scanJob(s.db.QueryRowContext(ctx,"SELECT payload FROM job WHERE id=? AND device=? AND active=1",id,device));if e!=nil{return nil,Release{},e}
 if j.State!="offered"&&j.State!="downloading"{return nil,Release{},ErrConflict}
 f,e:=os.Open(s.imagePath(j.Release.SHA256));if e!=nil{return nil,Release{},e}
 st,e:=f.Stat();if e!=nil||!st.Mode().IsRegular()||st.Size()!=j.Release.Size{f.Close();return nil,Release{},fmt.Errorf("artifact unavailable")}
 return f,j.Release,nil
}
