package ota

import (
 "context"
 "encoding/json"
)

type HistoryPage struct {
 Jobs []Job `json:"jobs"`
 NextBefore int64 `json:"next_before,omitempty"`
}
type VersionRecord struct{
 Release
 Channel string `json:"channel"`
 Available bool `json:"available"`
}
type VersionsPage struct {
 Versions []VersionRecord `json:"versions"`
 NextBefore int64 `json:"next_before,omitempty"`
}

func (s *Store) History(ctx context.Context,before int64,limit int)(HistoryPage,error){
 out:=HistoryPage{Jobs:[]Job{}}
 if before<0||limit<1||limit>1000{return out,ErrInvalid}
 rows,e:=s.db.QueryContext(ctx,"SELECT rowid,payload FROM job WHERE (?=0 OR rowid<?) ORDER BY rowid DESC LIMIT ?",before,before,limit+1)
 if e!=nil{return out,e};defer rows.Close()
 var last int64
 for rows.Next(){
  var id int64;var data []byte;var j Job
  if e=rows.Scan(&id,&data);e!=nil{return out,e}
  if len(out.Jobs)==limit{out.NextBefore=last;break}
  if e=json.Unmarshal(data,&j);e!=nil{return out,e}
  out.Jobs=append(out.Jobs,j);last=id
 }
 return out,rows.Err()
}
func (s *Store) Versions(ctx context.Context,before int64,limit int)(VersionsPage,error){
 out:=VersionsPage{Versions:[]VersionRecord{}}
 if before<0||limit<1||limit>1000{return out,ErrInvalid}
 rows,e:=s.db.QueryContext(ctx,"SELECT rowid,payload,channel,available FROM release WHERE (?=0 OR rowid<?) ORDER BY rowid DESC LIMIT ?",before,before,limit+1)
 if e!=nil{return out,e};defer rows.Close()
 var last int64
 for rows.Next(){
  var id int64;var data []byte;var r VersionRecord
  if e=rows.Scan(&id,&data,&r.Channel,&r.Available);e!=nil{return out,e}
  if len(out.Versions)==limit{out.NextBefore=last;break}
  if e=json.Unmarshal(data,&r.Release);e!=nil{return out,e}
  out.Versions=append(out.Versions,r);last=id
 }
 return out,rows.Err()
}
