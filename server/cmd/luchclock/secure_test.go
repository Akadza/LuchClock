package main

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Akadza/LuchClock/server/internal/adminauth"
	"github.com/Akadza/LuchClock/server/internal/httpapi"
)

func TestSecureListeners(t *testing.T) {
	addrs, err := net.InterfaceAddrs()
	if err != nil { t.Fatal(err) }
	var ip netip.Addr
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && p.Addr().Is4() && p.Addr().IsPrivate() { ip=p.Addr(); break }
	}
	if !ip.IsValid() { t.Skip("no RFC1918 IPv4 interface") }
	available:=func(host string)string{
		t.Helper()
		l,err:=net.Listen("tcp4",host+":0")
		if err!=nil { t.Fatal(err) }
		addr:=l.Addr().String();l.Close();return addr
	}
	localAddr,httpsAddr,httpAddr:=available("127.0.0.1"),available(ip.String()),available(ip.String())
	lan,err:=httpapi.ParseLANAccess(httpsAddr,ip.String()+"/32")
	if err!=nil { t.Fatal(err) }
	dir:=t.TempDir()
	certPath,keyPath,adminFile:=filepath.Join(dir,"cert.pem"),filepath.Join(dir,"key.pem"),filepath.Join(dir,"admins.json")
	private,err:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader)
	if err!=nil { t.Fatal(err) }
	now:=time.Now()
	template:=&x509.Certificate{SerialNumber:big.NewInt(1), Subject:pkix.Name{CommonName:"test"},
		NotBefore:now.Add(-time.Hour), NotAfter:now.Add(time.Hour), IPAddresses:[]net.IP{net.IP(ip.AsSlice())},
		KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid:true}
	der,err:=x509.CreateCertificate(rand.Reader,template,template,&private.PublicKey,private)
	if err!=nil { t.Fatal(err) }
	keyDER,err:=x509.MarshalPKCS8PrivateKey(private)
	if err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(certPath,pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der}),0600);err!=nil { t.Fatal(err) }
	if err:=os.WriteFile(keyPath,pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:keyDER}),0600);err!=nil { t.Fatal(err) }
	if err:=adminauth.SetPassword(adminFile,"admin1","test-secure-password");err!=nil { t.Fatal(err) }
	if _,err:=loadSecureLAN(&lan,ip.String()+"/32",certPath,"",adminFile,httpAddr);err==nil {
		t.Fatal("partial secure configuration accepted")
	}
	secure,err:=loadSecureLAN(&lan,ip.String()+"/32",certPath,keyPath,adminFile,httpAddr)
	if err!=nil { t.Fatal(err) }
	cert,err:=x509.ParseCertificate(der)
	if err!=nil { t.Fatal(err) }
	pool:=x509.NewCertPool();pool.AddCert(cert)
	client:=&http.Client{Timeout:2*time.Second, Transport:&http.Transport{ForceAttemptHTTP2:true,TLSClientConfig:&tls.Config{RootCAs:pool}},
		CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	defer client.CloseIdleConnections()
	ctx,cancel:=context.WithCancel(context.Background())
	defer cancel()
	done:=make(chan error,1)
	go func(){done<-runWithOptions(ctx,localAddr,filepath.Join(dir,"db.sqlite3"),100,&lan,secure)}()
	for i:=0;;i++ {
		r,err:=client.Get("https://"+httpsAddr+"/healthz")
		if err==nil { r.Body.Close();if r.StatusCode==200 { break } }
		if i>=100 { t.Fatalf("secure listener readiness: %v",err) }
		select{case err:=<-done:t.Fatal(err);default:}
		time.Sleep(20*time.Millisecond)
	}
	stream,err:=client.Get("https://"+httpsAddr+"/api/v1/devices/stream")
	if err!=nil { t.Fatal(err) }
	line,err:=bufio.NewReader(stream.Body).ReadString('\n')
	stream.Body.Close()
	if err!=nil || stream.StatusCode!=200 || !strings.HasPrefix(line,"retry: ") { t.Fatal("secure SSE",line,err) }
	r,err:=client.Get("http://"+httpAddr+"/")
	if err!=nil { t.Fatal(err) }
	r.Body.Close()
	if r.StatusCode!=200 || r.Header.Get("Location")!="" { t.Fatal("HTTP viewer did not load",r.Status,r.Header) }
	req,err:=http.NewRequest("POST","https://"+httpsAddr+"/api/v1/auth/login",strings.NewReader(`{"username":"admin1","password":"test-secure-password"}`))
	if err!=nil { t.Fatal(err) }
	req.Header.Set("Content-Type","application/json")
	req.Header.Set("Origin","https://"+httpsAddr)
	req.Header.Set("X-LuchClock","dashboard")
	r,err=client.Do(req)
	if err!=nil { t.Fatal(err) }
	r.Body.Close()
	if r.StatusCode!=200 || len(r.Cookies())!=1 || !r.Cookies()[0].Secure { t.Fatal("secure login",r.Status) }
	req,err=http.NewRequest("PUT","http://"+httpAddr+"/api/v1/journals/limits",strings.NewReader(`{"version":1,"limits":{"server":120,"clock-1":100,"clock-2":100,"clock-3":100,"clock-4":100}}`))
	if err!=nil { t.Fatal(err) }
	req.Header.Set("Content-Type","application/json")
	req.Header.Set("X-LuchClock","dashboard")
	req.Header.Set("Origin","http://"+httpAddr)
	r,err=client.Do(req)
	if err!=nil { t.Fatal(err) }
	r.Body.Close()
	if r.StatusCode!=403 { t.Fatal("HTTP write accepted",r.Status) }

	cancel()
	select{
	case err:=<-done:if err!=nil { t.Fatal(err) }
	case <-time.After(7*time.Second):t.Fatal("secure listeners did not stop")
	}
}
