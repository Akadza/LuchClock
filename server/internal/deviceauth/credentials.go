// Package deviceauth handles high-entropy controller credentials and the
// dedicated private TLS endpoint. No browser credentials are used here.
package deviceauth

import (
 "crypto/rand"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/netip"
 "os"
)

const maxFile = 64 * 1024
var IDs = [4]string{"clock-1", "clock-2", "clock-3", "clock-4"}

type credentialFile struct {
 Version int `json:"version"`
 Hashes map[string]string `json:"sha256"`
}

type Credentials struct { hashes map[string][32]byte }

// Tokens are random 256-bit values encoded as 64 lowercase hex characters.
func NewToken() (string,error) {
 var b [32]byte
 if _, err := rand.Read(b[:]); err != nil { return "",err }
 return hex.EncodeToString(b[:]),nil
}
func validToken(s string) bool {
 if len(s)!=64 { return false }
 for _,c:=range s { if !(c>='0'&&c<='9'||c>='a'&&c<='f') { return false } }
 return true
}

func readPrivate(path string) ([]byte,error) {
 f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
 info,err:=f.Stat()
 if err!=nil||!info.Mode().IsRegular()||info.Mode().Perm()&0077!=0||info.Size()>maxFile {
  return nil,errors.New("expected a regular private file (0600, <=64 KiB)")
 }
 b,err:=io.ReadAll(io.LimitReader(f,maxFile+1))
 if len(b)>maxFile{return nil,errors.New("private file too large")}
 return b,err
}

func Load(path string) (*Credentials,error) {
 b,err:=readPrivate(path);if err!=nil{return nil,err}
 var d credentialFile
 if err:=json.Unmarshal(b,&d);err!=nil||d.Version!=1||len(d.Hashes)!=len(IDs) {return nil,errors.New("invalid device credentials")}
 c:=&Credentials{hashes:make(map[string][32]byte)}
 seen:=map[[32]byte]bool{}
 for _,id:=range IDs {
  h:=d.Hashes[id]
  if !validToken(h){return nil,errors.New("missing or invalid device credential digest")}
  raw,_:=hex.DecodeString(h);var value [32]byte;copy(value[:],raw)
  if seen[value]{return nil,errors.New("duplicate device credential digest")}
  seen[value]=true;c.hashes[id]=value
 }
 return c,nil
}

func (c *Credentials) Verify(id, token string) bool {
 if c==nil||!validToken(token){return false}
 expected,known:=c.hashes[id]
 actual:=sha256.Sum256([]byte(token))
 match:=subtle.ConstantTimeCompare(expected[:],actual[:])==1
 return known&&match
}

// PrivateAddress accepts only a concrete RFC1918 IPv4 endpoint, never wildcard.
func PrivateAddress(s string) (netip.AddrPort,error) {
 a,err:=netip.ParseAddrPort(s)
 if err!=nil||!a.Addr().Is4()||!a.Addr().IsPrivate()||a.Port()==0||a.Port()==80||a.Port()==8080 {
  return netip.AddrPort{},fmt.Errorf("device listener requires a private IPv4 address and separate port (e.g. 192.168.3.86:8443)")
 }
 return a,nil
}

type Enrollment struct {
 Version int `json:"version"`
 ID string `json:"device_id"`
 Address string `json:"address"`
 Token string `json:"token"`
 CA string `json:"ca_pem"`
}

func LoadEnrollment(path,id string) (Enrollment,error) {
 b,err:=readPrivate(path);if err!=nil{return Enrollment{},err}
 var e Enrollment
 if err:=json.Unmarshal(b,&e);err!=nil||e.Version!=1||e.ID!=id||!validToken(e.Token)||e.CA=="" {
  return Enrollment{},errors.New("invalid device enrollment")
 }
 if _,err:=PrivateAddress(e.Address);err!=nil{return Enrollment{},err}
 return e,nil
}
