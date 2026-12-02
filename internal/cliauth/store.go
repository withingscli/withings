package cliauth

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	service             = "withings"
	account             = "withings-credentials"
	keyringProbeAccount = "availability-probe"

	renameAttempts   = 10
	renameRetryDelay = 20 * time.Millisecond
)

type Method string

const (
	MethodOAuth Method = "oauth"
	MethodToken Method = "token"
)

type Credentials struct {
	Method       Method    `json:"method"`
	UserID       string    `json:"userid,omitempty"`
	Demo         bool      `json:"demo,omitempty"`
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token,omitempty"`
	Expiry       time.Time `json:"expiry"`
	Scopes       []string  `json:"scopes,omitempty"`
	RedirectURI  string    `json:"redirect_uri,omitempty"`
	ClientID     string    `json:"client_id,omitempty"`
	ClientSecret string    `json:"client_secret,omitempty"`
	SavedAt      time.Time `json:"saved_at"`
}

var ErrNotFound = errors.New("no stored credentials")

type Store interface {
	Save(Credentials) error
	Load() (Credentials, error)
	Delete() error
	Backend() string
}

func BackendLabel(s Store) string {
	if s.Backend() == "keyring" {
		return "OS keyring"
	}
	return "encrypted file"
}

func Open(configDir string) Store {
	if os.Getenv(EnvKeyringBackend) == "file" {
		return fileStore{dir: configDir}
	}
	if keyringAvailable() {
		return keyringStore{}
	}
	return fileStore{dir: configDir}
}

func keyringAvailable() bool {
	_, err := keyring.Get(service, keyringProbeAccount)
	return err == nil || errors.Is(err, keyring.ErrNotFound)
}

type keyringStore struct{}

func (keyringStore) Backend() string { return "keyring" }

func (keyringStore) Save(c Credentials) error {
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	return keyring.Set(service, account, string(b))
}

func (keyringStore) Load() (Credentials, error) {
	var c Credentials
	s, err := keyring.Get(service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	return c, json.Unmarshal([]byte(s), &c)
}

func (keyringStore) Delete() error {
	err := keyring.Delete(service, account)
	if errors.Is(err, keyring.ErrNotFound) {
		return ErrNotFound
	}
	return err
}

type fileStore struct{ dir string }

func (f fileStore) Backend() string { return "encrypted-file" }

func (f fileStore) credPath() string { return filepath.Join(f.dir, "credentials.enc") }
func (f fileStore) keyPath() string  { return filepath.Join(f.dir, "credentials.key") }

func (f fileStore) loadKey() ([]byte, error) {
	b, err := os.ReadFile(f.keyPath())
	if err != nil {
		return nil, err
	}
	if len(b) != keySize {
		return nil, fmt.Errorf("corrupt key file %s: want %d bytes, got %d", f.keyPath(), keySize, len(b))
	}
	return b, nil
}

const keySize = 32

func (f fileStore) loadOrCreateKey() ([]byte, error) {
	key, err := f.loadKey()
	if err == nil || !errors.Is(err, fs.ErrNotExist) {
		return key, err
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return nil, err
	}
	key = make([]byte, keySize)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	tmp, err := os.CreateTemp(f.dir, "credentials.key.tmp-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(key); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Link(tmp.Name(), f.keyPath()); err != nil {
		existing, lerr := f.loadKey()
		if lerr == nil {
			return existing, nil
		}
		if !errors.Is(lerr, fs.ErrNotExist) {
			return nil, lerr
		}
		return f.createKeyExclusive(key)
	}
	return key, nil
}

func (f fileStore) createKeyExclusive(key []byte) ([]byte, error) {
	kf, err := os.OpenFile(f.keyPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return f.loadKey()
		}
		return nil, err
	}
	if _, err := kf.Write(key); err != nil {
		_ = kf.Close()
		_ = os.Remove(f.keyPath())
		return nil, err
	}
	return key, kf.Close()
}

func (f fileStore) Save(c Credentials) error {
	key, err := f.loadOrCreateKey()
	if err != nil {
		return err
	}
	plain, err := json.Marshal(c)
	if err != nil {
		return err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return err
	}
	sealed := gcm.Seal(nonce, nonce, plain, nil)
	return writeFileAtomic(f.credPath(), sealed)
}

func writeFileAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	for attempt := 1; ; attempt++ {
		err = os.Rename(tmp.Name(), path)
		if err == nil || attempt >= renameAttempts {
			return err
		}
		time.Sleep(renameRetryDelay)
	}
}

func (f fileStore) Load() (Credentials, error) {
	var c Credentials
	sealed, err := os.ReadFile(f.credPath())
	if os.IsNotExist(err) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	key, err := f.loadKey()
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return c, fmt.Errorf("the credentials file exists but its key %s is missing", f.keyPath())
		}
		return c, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return c, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return c, err
	}
	if len(sealed) < gcm.NonceSize() {
		return c, errors.New("corrupt credentials file")
	}
	plain, err := gcm.Open(nil, sealed[:gcm.NonceSize()], sealed[gcm.NonceSize():], nil)
	if err != nil {
		return c, fmt.Errorf("decrypt credentials: %w", err)
	}
	return c, json.Unmarshal(plain, &c)
}

func (f fileStore) Delete() error {
	err := os.Remove(f.credPath())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if kerr := os.Remove(f.keyPath()); kerr != nil && !os.IsNotExist(kerr) {
		return kerr
	}
	if err != nil {
		return ErrNotFound
	}
	return nil
}
