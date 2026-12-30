package deviceauth

import (
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/hex"
 "encoding/json"
 "encoding/pem"
 "errors"
 "math/big"
 "net"
 "os"
 "path/filepath"
 "time"
)

// RFC 5280 sentinel for no defined expiry. Actual ESP-IDF verification remains
// a hardware acceptance test. Never disable certificate validation.
var lastDate = time.Date(9999,12,31,23,59,59,0,time.UTC)

func serial() (*big.Int,error) {
 n,err:=rand.Int(rand.Reader,new(big.Int).Lsh(big.NewInt(1),128))
 if err==nil {n.Add(n,big.NewInt(1))}
 return n,err
}

func keyPEM(key *ecdsa.PrivateKey) ([]byte,error) {
 b,err:=x509.MarshalPKCS8PrivateKey(key);if err!=nil{return nil,err}
 return pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:b}),nil
}

func issueCA(now time.Time) ([]byte,[]byte,error) {
 key,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{return nil,nil,err}
 n,err:=serial();if err!=nil{return nil,nil,err}
 ca:=&x509.Certificate{SerialNumber:n,Subject:pkix.Name{CommonName:"LuchClock device CA"},
  NotBefore:now.Add(-24*time.Hour),NotAfter:lastDate,
  IsCA:true,BasicConstraintsValid:true,MaxPathLenZero:true,
  KeyUsage:x509.KeyUsageCertSign|x509.KeyUsageCRLSign}
 der,err:=x509.CreateCertificate(rand.Reader,ca,ca,&key.PublicKey,key);if err!=nil{return nil,nil,err}
 k,err:=keyPEM(key);if err!=nil{return nil,nil,err}
 return pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),k,nil
}
func issueServer(address string,caPEM,keyBytes []byte,now time.Time) ([]byte,error) {
 a,err:=PrivateAddress(address);if err!=nil{return nil,err}
 p,err:=tls.X509KeyPair(caPEM,keyBytes);if err!=nil{return nil,err}
 ca,err:=x509.ParseCertificate(p.Certificate[0]);if err!=nil{return nil,err}
 if !ca.IsCA||now.Before(ca.NotBefore)||!now.Before(ca.NotAfter){return nil,errors.New("invalid CA")}
 key,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if err!=nil{return nil,err}
 n,err:=serial();if err!=nil{return nil,err}
 cert:=&x509.Certificate{SerialNumber:n,Subject:pkix.Name{CommonName:a.Addr().String()},
  IPAddresses:[]net.IP{net.IP(a.Addr().AsSlice())},NotBefore:now.Add(-24*time.Hour),NotAfter:ca.NotAfter,
  BasicConstraintsValid:true,KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
 der,err:=x509.CreateCertificate(rand.Reader,cert,ca,&key.PublicKey,p.PrivateKey);if err!=nil{return nil,err}
 k,err:=keyPEM(key);if err!=nil{return nil,err}
 return append(pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),k...),nil
}

// Initialize writes an all-or-nothing private bundle. Existing provisioning
// is never overwritten. Keep offline/ and enrollment/ in a protected backup
// outside the service account once provisioning is complete.
func Initialize(dir,address string) error {
 if _,err:=PrivateAddress(address);err!=nil{return err}
 if _,err:=os.Lstat(dir);!os.IsNotExist(err){return errors.New("provisioning directory already exists or is inaccessible")}
 parent:=filepath.Dir(dir)
 if err:=os.MkdirAll(parent,0700);err!=nil{return err}
 temp,err:=os.MkdirTemp(parent,".device-init-");if err!=nil{return err}
 defer os.RemoveAll(temp)
 for _,sub:=range []string{"runtime","offline","enrollment"}{
  if err:=os.Mkdir(filepath.Join(temp,sub),0700);err!=nil{return err}
 }
 ca,key,err:=issueCA(time.Now());if err!=nil{return err}
 bundle,err:=issueServer(address,ca,key,time.Now());if err!=nil{return err}
 write:=func(name string,b []byte)error{return os.WriteFile(filepath.Join(temp,name),b,0600)}
 for name,b:=range map[string][]byte{"offline/ca.key":key,"offline/ca.crt":ca,"runtime/ca.crt":ca,"runtime/server.pem":bundle}{
  if err:=write(name,b);err!=nil{return err}
 }
 data:=credentialFile{Version:1,Hashes:map[string]string{}}
 for _,id:=range IDs{
  token,err:=NewToken();if err!=nil{return err}
  hash:=sha256.Sum256([]byte(token));data.Hashes[id]=hex.EncodeToString(hash[:])
  b,err:=json.MarshalIndent(Enrollment{Version:1,ID:id,Address:address,Token:token,CA:string(ca)},"","  ");if err!=nil{return err}
  if err:=write("enrollment/"+id+".json",b);err!=nil{return err}
 }
 b,err:=json.MarshalIndent(data,"","  ");if err!=nil{return err}
 if err:=write("runtime/devices.json",b);err!=nil{return err}
 return os.Rename(temp,dir)
}

// Reissue replaces only the leaf certificate and key atomically. For a leaked
// old key, reissue alone is NOT revocation; replace the CA trust on every ESP.
func Reissue(runtimeDir,offlineDir,address string) error {
 ca,err:=readPrivate(filepath.Join(offlineDir,"ca.crt"));if err!=nil{return err}
 key,err:=readPrivate(filepath.Join(offlineDir,"ca.key"));if err!=nil{return err}
 current,err:=readPrivate(filepath.Join(runtimeDir,"ca.crt"));if err!=nil{return err}
 if string(current)!=string(ca){return errors.New("offline CA differs from runtime CA")}
 b,err:=issueServer(address,ca,key,time.Now());if err!=nil{return err}
 f,err:=os.CreateTemp(runtimeDir,".server-");if err!=nil{return err}
 defer os.Remove(f.Name());defer f.Close()
 if _,err:=f.Write(b);err!=nil{return err}
 if err:=f.Sync();err!=nil{return err}
 if err:=f.Close();err!=nil{return err}
 return os.Rename(f.Name(),filepath.Join(runtimeDir,"server.pem"))
}

// TLSConfig verifies the configured certificate's IP SAN and validity against
// the expected private CA before starting the listener.
func TLSConfig(dir,address string) (*tls.Config,error) {
 a,err:=PrivateAddress(address);if err!=nil{return nil,err}
 b,err:=readPrivate(filepath.Join(dir,"server.pem"));if err!=nil{return nil,err}
 ca,err:=readPrivate(filepath.Join(dir,"ca.crt"));if err!=nil{return nil,err}
 p,err:=tls.X509KeyPair(b,b);if err!=nil{return nil,err}
 leaf,err:=x509.ParseCertificate(p.Certificate[0]);if err!=nil{return nil,err}
 roots:=x509.NewCertPool();if !roots.AppendCertsFromPEM(ca){return nil,errors.New("invalid CA")}
 if _,err:=leaf.Verify(x509.VerifyOptions{Roots:roots,DNSName:a.Addr().String()});err!=nil{return nil,err}
 return &tls.Config{MinVersion:tls.VersionTLS12,Certificates:[]tls.Certificate{p},NextProtos:[]string{"http/1.1"}},nil
}
