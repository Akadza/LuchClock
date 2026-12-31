package adminauth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

const (
	SessionTTL = 8*time.Hour
	IdleTTL = 30*time.Minute
	attemptWindow = time.Minute
	maxPerIP = 5
	maxGlobal = 30
	maxSessions = 32
)

var (
	ErrDenied = errors.New("invalid credentials")
	ErrRate = errors.New("too many attempts")
)

type session struct {
	user string
	expires, last time.Time
}
type window struct {
	start time.Time
	count int
}

// Manager stores only token digests and bounded, in-memory state. Restart
// revokes sessions. Login rate is checked before invoking the expensive KDF.
type Manager struct {
	credentials *Credentials
	mu sync.Mutex
	sessions map[[32]byte]session
	attempts map[string]window
	global window
	slots chan struct{}
	now func()time.Time
}

func New(c *Credentials) *Manager {
	return &Manager{credentials:c, sessions:map[[32]byte]session{},
		attempts:map[string]window{}, slots:make(chan struct{},2), now:time.Now}
}
func (m *Manager) allowAttempt(peer string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for key, w := range m.attempts { if now.Sub(w.start)>=attemptWindow { delete(m.attempts,key) } }
	if m.global.count == 0 || now.Sub(m.global.start)>=attemptWindow { m.global=window{start:now} }
	w, ok := m.attempts[peer]
	if !ok { w=window{start:now} }
	if w.count>=maxPerIP || m.global.count>=maxGlobal { return false }
	w.count++
	m.attempts[peer]=w
	m.global.count++
	return true
}
func (m *Manager) Login(peer, username, password string) (string,error) {
	if !m.allowAttempt(peer) { return "",ErrRate }
	select {
	case m.slots<-struct{}{}:
		defer func(){<-m.slots}()
	default:
		return "",ErrRate
	}
	if !m.credentials.Verify(username,password) { return "",ErrDenied }
	var raw [32]byte
	if _,err:=rand.Read(raw[:]); err!=nil { return "",err }
	key:=sha256.Sum256(raw[:])
	m.mu.Lock()
	defer m.mu.Unlock()
	now:=m.now()
	m.clean(now)
	if len(m.sessions)>=maxSessions { return "",ErrRate }
	m.sessions[key]=session{user:username,expires:now.Add(SessionTTL),last:now}
	return base64.RawURLEncoding.EncodeToString(raw[:]),nil
}
func tokenKey(token string)([32]byte,bool){
	if len(token)!=43 { return [32]byte{},false }
	b,err:=base64.RawURLEncoding.Strict().DecodeString(token)
	if err!=nil || len(b)!=32 { return [32]byte{},false }
	return sha256.Sum256(b),true
}
func (m *Manager) clean(now time.Time) {
	for k,s:=range m.sessions {
		if !now.Before(s.expires) || now.Sub(s.last)>=IdleTTL { delete(m.sessions,k) }
	}
}
func (m *Manager) User(token string) (string,bool) {
 return m.user(token,true)
}
// Check validates a session without prolonging its idle lifetime. Passive
// status polling (e.g. OTA progress) is not administrator activity.
func (m *Manager) Check(token string) (string,bool) {
 return m.user(token,false)
}
func (m *Manager) user(token string,renew bool) (string,bool) {
	key,ok:=tokenKey(token)
	if !ok { return "",false }
	m.mu.Lock()
	defer m.mu.Unlock()
	now:=m.now()
	m.clean(now)
	s,ok:=m.sessions[key]
	if !ok { return "",false }
	if renew { s.last=now; m.sessions[key]=s }
	return s.user,true
}
func (m *Manager) Logout(token string) {
	key,ok:=tokenKey(token)
	if !ok { return }
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions,key)
}
