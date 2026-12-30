package adminauth

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
)

const (
	Rounds = 600_000
	MinPassword = 12
	MaxPassword = 256
	maxAccounts = 2
	maxFile = 4096
)

var validUsername = regexp.MustCompile(`^[a-zA-Z0-9._-]{1,32}$`)

type Account struct {
	Username string `json:"username"`
	Salt []byte `json:"salt"`
	Hash []byte `json:"hash"`
}

type fileData struct {
	Version int `json:"version"`
	Accounts []Account `json:"accounts"`
}

// Credentials are immutable after loading. Updating a local file and restarting
// the process revokes all old sessions. No password is persisted.
type Credentials struct {
	accounts map[string]Account
	dummy Account
}

func derive(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, Rounds, 32)
}

func readFile(path string) (fileData, error) {
	f, err := os.Open(path)
	if err != nil { return fileData{}, err }
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > maxFile {
		return fileData{}, errors.New("admin file must be a regular private file (0600)")
	}
	d := json.NewDecoder(io.LimitReader(f, maxFile+1))
	d.DisallowUnknownFields()
	var data fileData
	if err := d.Decode(&data); err != nil || d.Decode(new(any)) != io.EOF ||
		data.Version != 1 || len(data.Accounts) < 1 || len(data.Accounts) > maxAccounts {
		return fileData{}, errors.New("invalid admin file")
	}
	seen := map[string]bool{}
	for _, a := range data.Accounts {
		if !validUsername.MatchString(a.Username) || len(a.Salt) != 16 || len(a.Hash) != 32 || seen[a.Username] {
			return fileData{}, errors.New("invalid admin account")
		}
		seen[a.Username] = true
	}
	return data, nil
}

func Load(path string) (*Credentials, error) {
	data, err := readFile(path)
	if err != nil { return nil, err }
	c := &Credentials{accounts: map[string]Account{}, dummy:Account{Salt:make([]byte,16), Hash:make([]byte,32)}}
	for _, a := range data.Accounts { c.accounts[a.Username] = a }
	if _, err := rand.Read(c.dummy.Salt); err != nil { return nil, err }
	if _, err := rand.Read(c.dummy.Hash); err != nil { return nil, err }
	return c, nil
}

func (c *Credentials) Verify(username, password string) bool {
	if len(password) == 0 || len(password) > MaxPassword { return false }
	a, known := c.accounts[username]
	if !known { a = c.dummy }
	hash, err := derive(password, a.Salt)
	if err != nil { return false }
	match := subtle.ConstantTimeCompare(hash, a.Hash) == 1
	return known && match
}

// SetPassword adds or replaces an account atomically, retaining the other one.
func SetPassword(path, username, password string) error {
	if !validUsername.MatchString(username) || len(password) < MinPassword || len(password) > MaxPassword {
		return fmt.Errorf("username: 1–32 ASCII letters/digits/._-; password: %d–%d bytes", MinPassword, MaxPassword)
	}
	data, err := readFile(path)
	if errors.Is(err, os.ErrNotExist) { data = fileData{Version:1} } else if err != nil { return err }
	index := -1
	for i, a := range data.Accounts { if a.Username == username { index = i; break } }
	if index < 0 && len(data.Accounts) >= maxAccounts { return errors.New("two admin accounts already configured") }
	a := Account{Username:username, Salt:make([]byte,16)}
	if _, err := rand.Read(a.Salt); err != nil { return err }
	a.Hash, err = derive(password, a.Salt)
	if err != nil { return err }
	if index == -1 { data.Accounts = append(data.Accounts,a) } else { data.Accounts[index] = a }
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir,0700); err != nil { return err }
	f, err := os.CreateTemp(dir, ".admins-*")
	if err != nil { return err }
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(data); err != nil { return err }
	if err := f.Sync(); err != nil { return err }
	if err := f.Close(); err != nil { return err }
	if err := os.Rename(f.Name(), path); err != nil { return err }
	d, err := os.Open(dir)
	if err != nil { return err }
	defer d.Close()
	return d.Sync()
}
