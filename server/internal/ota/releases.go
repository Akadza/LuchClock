package ota

import (
 "context"
 "database/sql"
 "encoding/json"
 "errors"
 "fmt"
 "os"
 "strings"
)

const Stable = "stable"
const Test = "test"

// ReleaseInfo is management metadata, NOT part of the controller wire format.
type ReleaseInfo struct {
 Release
 Channel string `json:"channel"`
 Protected bool `json:"protected"`
}

// Migration is transactional. Old images are conservatively stable. Rebuild
// last confirmed/previous and observed state from durable job evidence.
func migrateReleases(tx *sql.Tx) error {
 if _,e:=tx.Exec(`
 ALTER TABLE release ADD COLUMN channel TEXT NOT NULL DEFAULT 'stable' CHECK(channel IN ('stable','test'));
 ALTER TABLE release ADD COLUMN available INTEGER NOT NULL DEFAULT 1 CHECK(available IN (0,1));
 ALTER TABLE release ADD COLUMN added_order INTEGER NOT NULL DEFAULT 0;
 CREATE TABLE device_image(device TEXT PRIMARY KEY, confirmed_elf TEXT NOT NULL DEFAULT '', previous_elf TEXT NOT NULL DEFAULT '', observed_elf TEXT NOT NULL DEFAULT '');
 CREATE INDEX job_device ON job(device);
 `);e!=nil{return e}
 ctx:=context.Background()
 for _,id:=range []string{"clock-1","clock-2","clock-3","clock-4"} {
  j,e:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE device=? AND json_extract(CAST(payload AS TEXT),'$.state')='succeeded' ORDER BY rowid DESC LIMIT 1",id))
  if e==nil {if e=confirm(ctx,tx,id,j.Release.ELF,j.OriginalELF);e!=nil{return e}} else if !errors.Is(e,ErrMissing){return e}
  j,e=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE device=? AND json_extract(CAST(payload AS TEXT),'$.state') IN ('succeeded','failed','rolled_back') ORDER BY rowid DESC LIMIT 1",id))
  if e==nil {
   elf:=j.OriginalELF;if j.State=="succeeded"{elf=j.Release.ELF}
   if ValidHash(elf){if e=observe(ctx,tx,id,elf);e!=nil{return e}}
  }else if !errors.Is(e,ErrMissing){return e}
 }
 _,e:=tx.Exec("PRAGMA user_version=2")
 return e
}

func observe(ctx context.Context,tx *sql.Tx,device,elf string)error{
 _,e:=tx.ExecContext(ctx,`INSERT INTO device_image(device,observed_elf) VALUES(?,?)
 ON CONFLICT(device) DO UPDATE SET observed_elf=excluded.observed_elf
 WHERE observed_elf!=excluded.observed_elf`,device,elf)
 return e
}
func confirm(ctx context.Context,tx *sql.Tx,device,elf,previous string)error{
 _,e:=tx.ExecContext(ctx,`INSERT INTO device_image(device,confirmed_elf,previous_elf,observed_elf) VALUES(?,?,?,?)
 ON CONFLICT(device) DO UPDATE SET confirmed_elf=excluded.confirmed_elf,previous_elf=excluded.previous_elf,observed_elf=excluded.observed_elf`,device,elf,previous,elf)
 return e
}

type protection struct { sha,elf map[string]bool }
func protectedImages(ctx context.Context,tx *sql.Tx)(protection,error){
 p:=protection{map[string]bool{},map[string]bool{}}
 rows,e:=tx.QueryContext(ctx,"SELECT confirmed_elf,previous_elf,observed_elf FROM device_image")
 if e!=nil{return p,e}
 for rows.Next(){var a,b,c string;if e=rows.Scan(&a,&b,&c);e!=nil{rows.Close();return p,e};for _,v:=range []string{a,b,c}{if v!=""{p.elf[v]=true}}}
 e=rows.Err();rows.Close();if e!=nil{return p,e}
 j,e:=scanJob(tx.QueryRowContext(ctx,"SELECT payload FROM job WHERE active=1"))
 if e==nil{p.sha[j.Release.SHA256]=true;if j.OriginalELF!=""{p.elf[j.OriginalELF]=true}}else if !errors.Is(e,ErrMissing){return p,e}
 return p,nil
}
func (p protection) has(r Release)bool{return p.sha[r.SHA256]||p.elf[r.ELF]}

func releaseCatalog(ctx context.Context,tx *sql.Tx)([]ReleaseInfo,error){
 p,e:=protectedImages(ctx,tx);if e!=nil{return nil,e}
 rows,e:=tx.QueryContext(ctx,"SELECT payload,channel FROM release WHERE available=1 ORDER BY added_order DESC,rowid DESC")
 if e!=nil{return nil,e};defer rows.Close()
 list:=[]ReleaseInfo{}
 for rows.Next(){
  var r ReleaseInfo;var data []byte
  if e=rows.Scan(&data,&r.Channel);e==nil{e=json.Unmarshal(data,&r.Release)}
  if e!=nil{return nil,e};r.Protected=r.Channel==Stable||p.has(r.Release);list=append(list,r)
 }
 return list,rows.Err()
}

// Keep the latest ten test entries, plus every protected older test entry.
// Return the exact retirement candidates. No stable image is auto-retired.
func rotate(ctx context.Context,tx *sql.Tx)error{
 list,e:=releaseCatalog(ctx,tx);if e!=nil{return e}
 tests:=0
 for _,r:=range list{
  if r.Channel!=Test{continue}
  tests++
  if tests>KeepTestReleases&&!r.Protected {
   if _,e=tx.ExecContext(ctx,"UPDATE release SET available=0 WHERE sha=?",r.SHA256);e!=nil{return e}
  }
 }
 var n int
 if e=tx.QueryRowContext(ctx,"SELECT count(*) FROM release WHERE available=1").Scan(&n);e!=nil{return e}
 if n>MaxReleases{return errors.New("release capacity reached: protected or stable images; retire an unused release explicitly")}
 return nil
}

// Any unlink is AFTER its tombstone was durably committed, under a fresh
// SQLite writer lock. Reimport and cleanup cannot race. A crash before
// cleanup leaves a harmless orphan, retried by later import/prune.
func (s *Store) cleanup(ctx context.Context)error{
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return e};defer tx.Rollback()
 files,e:=os.ReadDir(s.dir);if e!=nil{return e}
 changed:=false
 for _,f:=range files{
  name:=f.Name();sha:=strings.TrimSuffix(name,".bin")
  if sha==name||!ValidHash(sha){continue}
  var available int
  e=tx.QueryRowContext(ctx,"SELECT available FROM release WHERE sha=?",sha).Scan(&available)
  if e!=nil&&!errors.Is(e,sql.ErrNoRows){return e}
  if e==nil&&available==1{continue}
  // Only names generated by this store, never arbitrary operator paths.
  if !f.Type().IsRegular(){return fmt.Errorf("unexpected artifact type: %s",name)}
  if e=os.Remove(s.imagePath(sha));e!=nil&&!errors.Is(e,os.ErrNotExist){return e};changed=true
 }
 if changed{if e=syncDir(s.dir);e!=nil{return e}}
 return tx.Commit()
}
func syncDir(path string)error{
 d,e:=os.Open(path);if e!=nil{return e};defer d.Close();return d.Sync()
}

func (s *Store) publish(ctx context.Context,r Release,stage,channel string)(Release,error){
 if e:=s.cleanup(ctx);e!=nil{return r,e}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return r,e};defer tx.Rollback()
 var old []byte;var oldChannel string;var available int
 e=tx.QueryRowContext(ctx,"SELECT payload,channel,available FROM release WHERE sha=?",r.SHA256).Scan(&old,&oldChannel,&available)
 exists:=e==nil
 if e!=nil&&!errors.Is(e,sql.ErrNoRows){return r,e}
 if exists{
  if oldChannel!=channel{return r,errors.New("release already has another channel; use promote for a test release")}
  if e=json.Unmarshal(old,&r);e!=nil{return r,e}
 }else{
  var sha string
  e=tx.QueryRowContext(ctx,"SELECT sha FROM release WHERE version=?",r.Version).Scan(&sha)
  if e==nil{return r,errors.New("firmware version already used by different bytes")}
  if !errors.Is(e,sql.ErrNoRows){return r,e}
 }
 // Preserve original immutable metadata, including unique version identity,
 // on reimport. A restored image is counted as newly available for rotation.
 if !exists||available==0{
  var order int64
  if e=tx.QueryRowContext(ctx,"SELECT coalesce(max(added_order),0)+1 FROM release").Scan(&order);e!=nil{return r,e}
  if exists{
   _,e=tx.ExecContext(ctx,"UPDATE release SET available=1,added_order=? WHERE sha=?",order,r.SHA256)
  }else{
   var data []byte;data,e=json.Marshal(r);if e==nil{_,e=tx.ExecContext(ctx,"INSERT INTO release(sha,version,payload,channel,added_order) VALUES(?,?,?,?,?)",r.SHA256,r.Version,data,channel,order)}
  }
  if e!=nil{return r,e}
  if e=rotate(ctx,tx);e!=nil{return r,e}
 }
 // Link only after capacity & victim selection. DB commit follows file fsync.
 // Never overwrite, even if a stale file was left after a crash.
 target:=s.imagePath(r.SHA256)
 if e=os.Link(stage,target);e!=nil {
  if !errors.Is(e,os.ErrExist){return r,e}
  existing,err:=readLimited(target,MaxImage);if err!=nil||digest(existing)!=r.SHA256{return r,errors.New("existing image differs")}
 }
 if e=os.Chmod(target,0400);e!=nil{return r,e}
 f,e:=os.Open(target);if e!=nil{return r,e};e=f.Sync();f.Close();if e!=nil{return r,e}
 if e=syncDir(s.dir);e!=nil{return r,e}
 if e=tx.Commit();e!=nil{return r,e}
 if e=s.cleanup(ctx);e!=nil{return r,fmt.Errorf("release committed; cleanup failed (retry prune): %w",e)}
 return r,nil
}

// Promote pins an existing test release as stable. Does not schedule it.
func (s *Store) Promote(ctx context.Context,sha string)error{
 if !ValidHash(sha){return ErrInvalid}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return e};defer tx.Rollback()
 if _,e=release(ctx,tx,sha);e!=nil{return e}
 if _,e=tx.ExecContext(ctx,"UPDATE release SET channel='stable' WHERE sha=?",sha);e!=nil{return e}
 return tx.Commit()
}

// Explicit operator retirement allows an obsolete stable image to be removed,
// but never an active, observed, confirmed or previous-known-good image.
func (s *Store) Retire(ctx context.Context,sha string)error{
 if !ValidHash(sha){return ErrInvalid}
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return e};defer tx.Rollback()
 r,e:=release(ctx,tx,sha);if e!=nil{return e}
 p,e:=protectedImages(ctx,tx);if e!=nil{return e};if p.has(r){return ErrConflict}
 if _,e=tx.ExecContext(ctx,"UPDATE release SET available=0 WHERE sha=?",sha);e!=nil{return e}
 if e=tx.Commit();e!=nil{return e}
 return s.cleanup(ctx)
}
func (s *Store) Prune(ctx context.Context)error{
 tx,e:=s.db.BeginTx(ctx,nil);if e!=nil{return e};defer tx.Rollback()
 if e=rotate(ctx,tx);e!=nil{return e}
 if e=tx.Commit();e!=nil{return e}
 return s.cleanup(ctx)
}
