package journal

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestReceiptMigrationRetentionAndRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "journal.sqlite3")
	defaults := map[string]int{"a": 1}
	s, err := Open(path, defaults)
	if err != nil { t.Fatal(err) }
	if err := s.Append(sample(0,"a")); err != nil { t.Fatal(err) }
	// Recreate exactly the v1 schema with the existing records intact.
	if _, err := s.db.Exec("DROP TABLE receipt_cursors; PRAGMA user_version=1"); err != nil { t.Fatal(err) }
	if err:=s.Close();err!=nil{t.Fatal(err)}
	s,err=Open(path,defaults);if err!=nil{t.Fatal(err)}
	if mustRead(t,s,"a").Revision!=1 { t.Fatal("migration lost journal") }
	batch:=[]SequencedRecord{{1,sample(1,"a")},{2,sample(2,"a")}}
	if ack,err:=s.AppendSequenced("a","boot",batch);err!=nil || ack!=2{t.Fatalf("append: %d %v",ack,err)}
	if err:=s.Close();err!=nil{t.Fatal(err)}
	s,err=Open(path,defaults);if err!=nil{t.Fatal(err)}
	defer s.Close()
	if ack,err:=s.Receipt("a","boot");err!=nil || ack!=2{t.Fatalf("receipt: %d %v",ack,err)}
	if ack,err:=s.AppendSequenced("a","boot",batch);err!=nil || ack!=2 || s.Revision("a")!=3{t.Fatalf("duplicate: %d %v",ack,err)}
	if _,err:=s.AppendSequenced("a","boot",[]SequencedRecord{{4,sample(4,"a")}});!errors.Is(err,ErrSequenceGap){t.Fatalf("gap: %v",err)}
	if _,err:=s.AppendSequenced("a","boot",[]SequencedRecord{{3,sample(3,"a")},{4,sample(4,"missing")}});err==nil{t.Fatal("failed batch accepted")}
	if ack,err:=s.Receipt("a","boot");err!=nil || ack!=2 || s.Revision("a")!=3{t.Fatal("partial transaction committed")}
	for i:=0;i<10;i++{
		if _,err:=s.AppendSequenced("a",string(rune('a'+i)),[]SequencedRecord{{1,sample(i,"a")}});err!=nil{t.Fatal(err)}
	}
	var n int
	if err:=s.db.QueryRow("SELECT count(*) FROM receipt_cursors").Scan(&n);err!=nil || n!=8{t.Fatalf("cursor count %d %v",n,err)}
	checkDB(t,s,1)
}
