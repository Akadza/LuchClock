// Package ota manages immutable signed application images and durable OTA jobs.
// It does not decide when a motor may stop or when new firmware is healthy.
package ota

import (
 "context"
 "crypto/rsa"
 "crypto/sha256"
 "crypto/x509"
 "encoding/binary"
 "encoding/hex"
 "encoding/pem"
 "errors"
 "fmt"
 "io"
 "os"
 "os/exec"
 "path/filepath"
 "regexp"
 "strings"
 "time"
)

const (
 Version = 1
 Profile = "luchclock-esp32s3-v1"
 MaxImage = 8 * 1024 * 1024
 signatureSector = 4096
)
var cleanVersion = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+\-]{0,30}$`)
func digest(data []byte) string { d:=sha256.Sum256(data); return hex.EncodeToString(d[:]) }
func ValidHash(s string) bool { b,e:=hex.DecodeString(s);return e==nil&&len(b)==32&&s==strings.ToLower(s) }
func validID(s string) bool { b,e:=hex.DecodeString(s);return e==nil&&len(b)==16&&s==strings.ToLower(s) }

type Release struct {
 SHA256 string `json:"sha256"`
 Size int64 `json:"size_bytes"`
 Version string `json:"firmware_version"`
 ELF string `json:"elf_sha256"`
 IDF string `json:"idf_version"`
 Profile string `json:"profile"`
 SecureVersion uint32 `json:"secure_version"`
 KeySHA256 string `json:"signing_key_sha256"`
 ImportedAt time.Time `json:"imported_at"`
}

// Only signed ESP32-S3 application images are admitted. This is a structural
// compatibility check, not signature verification; espsecure does the latter.
func inspectImage(b []byte) (Release,error) {
 var r Release
 if len(b)<2*signatureSector||len(b)>MaxImage||len(b)%signatureSector!=0||
 b[0]!=0xe9||b[1]==0||b[1]>16||binary.LittleEndian.Uint16(b[12:14])!=9||
 binary.LittleEndian.Uint32(b[28:32])<256||
 binary.LittleEndian.Uint32(b[32:36])!=0xabcd5432||
 b[len(b)-signatureSector]!=0xe7||b[len(b)-signatureSector+1]!=2 {
  return r,errors.New("expected a signed ESP32-S3 app image, not flash/bootloader/partitions")
 }
 field:=func(start,n int)string { return strings.TrimRight(string(b[start:start+n]),"\x00") }
 r.Version=field(48,32); project:=field(80,32);r.IDF=field(144,32)
 if project!="luchclock"||!cleanVersion.MatchString(r.Version)||!cleanVersion.MatchString(r.IDF) {
  return Release{},errors.New("app project must be luchclock; invalid version or IDF version")
 }
 r.SecureVersion=binary.LittleEndian.Uint32(b[36:40])
 r.ELF=hex.EncodeToString(b[176:208])
 if r.ELF==strings.Repeat("0",64) {return Release{},errors.New("missing application ELF digest")}
 r.SHA256=digest(b);r.Size=int64(len(b));r.Profile=Profile
 return r,nil
}
func readLimited(path string,limit int64)([]byte,error) {
 f,e:=os.Open(path);if e!=nil{return nil,e};defer f.Close()
 st,e:=f.Stat();if e!=nil{return nil,e};if !st.Mode().IsRegular()||st.Size()>limit{return nil,errors.New("not a bounded regular file")}
 b,e:=io.ReadAll(io.LimitReader(f,limit+1));if e==nil&&int64(len(b))>limit {e=errors.New("file too large")};return b,e
}
func publicKeyFingerprint(data []byte)(string,error){
 block,rest:=pem.Decode(data)
 if block==nil||len(strings.TrimSpace(string(rest)))!=0{return "",errors.New("expected one RSA public PEM")}
 var key any;var err error
 switch block.Type{
 case "PUBLIC KEY":key,err=x509.ParsePKIXPublicKey(block.Bytes)
 case "RSA PUBLIC KEY":key,err=x509.ParsePKCS1PublicKey(block.Bytes)
 default:return "",errors.New("expected public key, never private signing key")
 }
 if err!=nil{return "",err};rsaKey,ok:=key.(*rsa.PublicKey)
 if !ok||rsaKey.N.BitLen()!=3072||rsaKey.E!=65537{return "",errors.New("expected RSA-3072 public key with exponent 65537")}
 der,err:=x509.MarshalPKIXPublicKey(rsaKey);if err!=nil{return "",err};return digest(der),nil
}
func (s *Store) key()([]byte,string,error){
 b,e:=readLimited(filepath.Join(s.dir,"signing-public.pem"),16384);if e!=nil{return nil,"",e}
 fp,e:=publicKeyFingerprint(b);return b,fp,e
}

// Import verifies the exact staged bytes with Espressif's official espsecure
// executable (v2 signature verification). The verifier is an operator-installed
// trusted executable, never supplied by a network request. No signing key lives here.
func (s *Store) Import(ctx context.Context, path, verifier string)(Release,error){
 return s.ImportChannel(ctx,path,verifier,Stable)
}

func (s *Store) ImportChannel(ctx context.Context,path,verifier,channel string)(Release,error){
 if channel!=Stable&&channel!=Test{return Release{},ErrInvalid}
 b,e:=readLimited(path,MaxImage);if e!=nil{return Release{},e}
 return s.importBytes(ctx,b,verifier,channel)
}

// Stream input from SSH without an unbounded upload or a temporary remote file.
func (s *Store) ImportReader(ctx context.Context,reader io.Reader,verifier,channel string)(Release,error){
 if channel!=Stable&&channel!=Test{return Release{},ErrInvalid}
 b,e:=io.ReadAll(io.LimitReader(reader,MaxImage+1));if e!=nil{return Release{},e}
 if len(b)>MaxImage{return Release{},errors.New("file too large")}
 return s.importBytes(ctx,b,verifier,channel)
}

func (s *Store) importBytes(ctx context.Context,b []byte,verifier,channel string)(Release,error){
 r,e:=inspectImage(b);if e!=nil{return r,e}
 key,fp,e:=s.key();if e!=nil{return r,e}
 if !filepath.IsAbs(verifier){return r,errors.New("espsecure executable must be an absolute path")}
 stage,e:=os.MkdirTemp(s.dir,".import-");if e!=nil{return r,e};defer os.RemoveAll(stage)
 image:=filepath.Join(stage,"app.bin");pub:=filepath.Join(stage,"key.pem")
 if e=os.WriteFile(image,b,0600);e!=nil{return r,e}
 if e=os.WriteFile(pub,key,0600);e!=nil{return r,e}
 verifyCtx,cancel:=context.WithTimeout(ctx,60*time.Second);defer cancel()
 cmd:=exec.CommandContext(verifyCtx,verifier,"verify-signature","--version","2","--keyfile",pub,image)
 if e=cmd.Run();e!=nil{return r,fmt.Errorf("espsecure signature verification failed: %w",e)}
 verified,e:=readLimited(image,MaxImage);if e!=nil||digest(verified)!=r.SHA256{return r,errors.New("staged image changed during verification")}
 r.KeySHA256=fp;r.ImportedAt=time.Now().UTC()
 return s.publish(ctx,r,image,channel)
}
