package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

const (
	// Key size for AES-256
	keySize = 32
	// Version of the file format that uses a random key
	fileVersion = 2
)

// FallbackBackend provides encrypted file-based secret storage.
//
// The file is encrypted with a random key kept in a separate file that only
// the user can read. This protects a secrets file that leaks on its own. It
// does not protect against someone who can read both files.
type FallbackBackend struct {
	secrets map[string]string
	loadErr error
	path    string
	keyPath string
	// lockPath is a file that processes lock while they use the other two. It
	// stays empty, and it is separate because the secrets file gets replaced.
	lockPath string
	mu       sync.RWMutex
}

// encryptedData is the content of the secrets file. A file without a version
// uses the legacy format, the only one with a separate salt and nonce.
type encryptedData struct {
	Salt    []byte `json:"salt,omitempty"`
	Nonce   []byte `json:"nonce,omitempty"`
	Cipher  []byte `json:"cipher"`
	Version int    `json:"version,omitempty"`
}

// NewFallbackBackend creates a new fallback backend with encrypted file storage
func NewFallbackBackend() Backend {
	return openFallback(defaultFallbackPath())
}

func defaultFallbackPath() string {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}

	return filepath.Join(homeDir, ".drun", "secrets.enc")
}

// NewFallbackBackendWithPath creates a new fallback backend with a custom
// storage path. The key is stored next to it, with the extension .key.
//
// A file that cannot be read is reported by the first operation that needs it.
func NewFallbackBackendWithPath(storagePath string) Backend {
	return openFallback(storagePath)
}

func openFallback(storagePath string) *FallbackBackend {
	base := strings.TrimSuffix(storagePath, ".enc")
	f := &FallbackBackend{
		path:     storagePath,
		keyPath:  base + ".key",
		lockPath: base + ".lock",
		secrets:  make(map[string]string),
	}
	if _, err := os.Stat(storagePath); errors.Is(err, fs.ErrNotExist) {
		return f // Nothing is stored yet, so do not create any file
	}

	unlock, lockErr := f.lock()
	if lockErr == nil {
		defer unlock()
	}
	var legacy bool
	legacy, f.loadErr = f.load()
	if legacy && lockErr == nil && f.loadErr == nil {
		// Replace the weak encryption now. The secrets are usable even if this
		// fails, and the next change tries again and reports the error.
		_ = f.save()
	}
	return f
}

// Set stores a secret value
func (f *FallbackBackend) Set(key, value string) error {
	return f.update(func() { f.secrets[key] = value })
}

// Get retrieves a secret value
func (f *FallbackBackend) Get(key string) (string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	if f.loadErr != nil {
		return "", f.loadErr
	}
	value, ok := f.secrets[key]
	if !ok {
		return "", ErrSecretNotFound
	}
	return value, nil
}

// Delete removes a secret
func (f *FallbackBackend) Delete(key string) error {
	return f.update(func() { delete(f.secrets, key) })
}

// Exists checks if a secret exists
func (f *FallbackBackend) Exists(key string) (bool, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	_, ok := f.secrets[key]
	return ok, f.loadErr
}

// List returns all secret keys
func (f *FallbackBackend) List() ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()

	return slices.Collect(maps.Keys(f.secrets)), f.loadErr
}

// lock keeps other processes away from the files until unlock is called
func (f *FallbackBackend) lock() (unlock func(), err error) {
	if mkdirErr := os.MkdirAll(filepath.Dir(f.lockPath), 0o700); mkdirErr != nil {
		return nil, mkdirErr
	}
	file, err := os.OpenFile(f.lockPath, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := lockFile(file); err != nil {
		return nil, errors.Join(fmt.Errorf("cannot lock %s: %w", f.lockPath, err), file.Close())
	}
	return func() { _ = file.Close() }, nil // Closing the file releases the lock
}

// update applies a change to the current content of the file. It reads the
// file again first, to keep what another process stored in the meantime, and
// it never replaces a file that it could not read.
func (f *FallbackBackend) update(change func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	unlock, err := f.lock()
	if err != nil {
		return err
	}
	defer unlock()

	if _, f.loadErr = f.load(); f.loadErr != nil {
		return f.loadErr
	}
	change()
	return f.save()
}

// moveTo stores all secrets in another backend and removes the secrets file.
// It keeps the file unless the other backend returns every secret correctly.
// An entry in the file replaces the one in the other backend, because the file
// is only written while that backend is unavailable.
func (f *FallbackBackend) moveTo(target Backend) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if _, err := os.Stat(f.path); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	unlock, err := f.lock()
	if err != nil {
		return err
	}
	defer unlock()

	if _, f.loadErr = f.load(); f.loadErr != nil {
		return f.loadErr
	}
	for key, value := range f.secrets {
		if err := target.Set(key, value); err != nil {
			return err
		}
		stored, err := target.Get(key)
		if err != nil {
			return err
		}
		if stored != value {
			return fmt.Errorf("the stored value of %s is different", key)
		}
	}
	if err := os.Remove(f.path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// save encrypts and saves secrets to disk. The caller holds the lock.
func (f *FallbackBackend) save() error {
	data, err := json.Marshal(f.secrets)
	if err != nil {
		return err
	}

	key, err := f.readKey()
	if errors.Is(err, fs.ErrNotExist) {
		if key, err = SecureRandom(keySize); err == nil {
			err = replaceFile(f.keyPath, key)
		}
	}
	if err != nil {
		return err
	}

	encrypted, err := encrypt(key, data)
	if err != nil {
		return err
	}
	return replaceFile(f.path, encrypted)
}

// load decrypts and loads secrets from disk, and reports whether the file uses
// the legacy format
func (f *FallbackBackend) load() (legacy bool, err error) {
	f.secrets = make(map[string]string)

	data, err := os.ReadFile(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil // No secrets file yet, that's okay
	}
	if err != nil {
		return false, err
	}

	var envelope encryptedData
	if jsonErr := json.Unmarshal(data, &envelope); jsonErr != nil {
		return false, fmt.Errorf("secrets file %s is damaged: %w", f.path, jsonErr)
	}

	var plaintext []byte
	switch envelope.Version {
	case 0:
		plaintext, err = decryptLegacy(envelope)
	case fileVersion:
		var key []byte
		if key, err = f.readKey(); err == nil {
			plaintext, err = decrypt(key, envelope.Cipher)
		}
	default:
		err = fmt.Errorf("format version %d needs a newer xdrun", envelope.Version)
	}
	if err != nil {
		return false, fmt.Errorf("cannot decrypt secrets file %s: %w", f.path, err)
	}
	if jsonErr := json.Unmarshal(plaintext, &f.secrets); jsonErr != nil {
		return false, fmt.Errorf("secrets file %s is damaged: %w", f.path, jsonErr)
	}
	return envelope.Version == 0, nil
}

// readKey reads the encryption key
func (f *FallbackBackend) readKey() ([]byte, error) {
	key, err := os.ReadFile(f.keyPath)
	if err != nil {
		return nil, err
	}
	if len(key) != keySize {
		return nil, fmt.Errorf("secrets key %s is damaged: expected %d bytes, found %d", f.keyPath, keySize, len(key))
	}
	return key, nil
}

// newGCM returns AES-256-GCM that generates a random nonce for each message
// and stores it in front of the ciphertext
func newGCM(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCMWithRandomNonce(block)
}

// encrypt encrypts data using AES-256-GCM and returns the file content
func encrypt(key, plaintext []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	ciphertext := gcm.Seal(nil, nil, plaintext, nil) // #nosec G407 -- this mode generates the nonce itself
	return json.Marshal(encryptedData{Version: fileVersion, Cipher: ciphertext})
}

// decrypt decrypts data using AES-256-GCM
func decrypt(key, ciphertext []byte) ([]byte, error) {
	gcm, err := newGCM(key)
	if err != nil {
		return nil, err
	}
	return gcm.Open(nil, nil, ciphertext, nil)
}

// replaceFile writes a file in one step, so a crash leaves either the old or
// the new content
func replaceFile(path string, data []byte) error {
	// Keep a symbolic link in place and replace the file that it points to.
	if target, err := filepath.EvalSymlinks(path); err == nil {
		path = target
	}

	tmp, err := os.CreateTemp(filepath.Dir(path), ".secrets-*") // Mode 0600
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err = errors.Join(err, tmp.Sync(), tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

// SecureRandom generates cryptographically secure random bytes
func SecureRandom(n int) ([]byte, error) {
	b := make([]byte, n)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return nil, err
	}
	return b, nil
}
