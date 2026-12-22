//go:build linux

package secrets

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/zalando/go-keyring"
)

const (
	secretServiceName = "drun"
	// A locked keyring may wait for a password dialog, so limit how long
	// startup waits before using the fallback file instead.
	secretServiceProbeTimeout = 5 * time.Second
)

// keyringClient is the part of go-keyring that the backend uses. Tests can
// replace it to simulate a service that does not answer.
type keyringClient interface {
	Set(service, user, password string) error
	Get(service, user string) (string, error)
	Delete(service, user string) error
}

type goKeyring struct{}

func (goKeyring) Set(service, user, password string) error {
	return keyring.Set(service, user, password)
}

func (goKeyring) Get(service, user string) (string, error) {
	return keyring.Get(service, user)
}

func (goKeyring) Delete(service, user string) error {
	return keyring.Delete(service, user)
}

// SecretServiceBackend provides Linux Secret Service storage (GNOME Keyring, KWallet)
// with an index file for listing keys
type SecretServiceBackend struct {
	service      string
	client       keyringClient
	indexPath    string
	probeTimeout time.Duration
	mu           sync.RWMutex
}

// NewSecretServiceBackend creates a new Linux Secret Service backend
func NewSecretServiceBackend() (Backend, error) {
	return newSecretServiceBackend()
}

func newSecretServiceBackend() (*SecretServiceBackend, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		homeDir = "."
	}

	secretsDir := filepath.Join(homeDir, ".drun")
	_ = os.MkdirAll(secretsDir, 0o700)

	indexPath := filepath.Join(secretsDir, "secrets-index.json")

	return &SecretServiceBackend{
		service:      secretServiceName,
		indexPath:    indexPath,
		probeTimeout: secretServiceProbeTimeout,
		client:       goKeyring{},
	}, nil
}

// probe reports whether the secret service can store secrets. The entry name
// is unique per process, so processes that start together do not use the same
// entry. The service may wait for a password dialog when the keyring is
// locked, so the probe gives up after a time limit.
func (s *SecretServiceBackend) probe() error {
	key := fmt.Sprintf("drun-test-access-%d", os.Getpid())
	done := make(chan error, 1)
	go func() {
		if err := s.client.Set(s.service, key, "test"); err != nil {
			done <- err
			return
		}
		done <- s.client.Delete(s.service, key)
	}()

	timeout := s.probeTimeout
	if timeout <= 0 {
		timeout = secretServiceProbeTimeout
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		return fmt.Errorf("secret service did not respond within %s", timeout)
	}
}

// Set stores a secret in the secret service
func (s *SecretServiceBackend) Set(key, value string) error {
	if err := s.client.Set(s.service, key, value); err != nil {
		return err
	}
	// Update index
	return s.addToIndex(key)
}

// Get retrieves a secret from the secret service
func (s *SecretServiceBackend) Get(key string) (string, error) {
	value, err := s.client.Get(s.service, key)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return "", ErrSecretNotFound
		}
		return "", err
	}
	return value, nil
}

// Delete removes a secret from the secret service
func (s *SecretServiceBackend) Delete(key string) error {
	err := s.client.Delete(s.service, key)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	// Update index
	return s.removeFromIndex(key)
}

// Exists checks if a secret exists in the secret service
func (s *SecretServiceBackend) Exists(key string) (bool, error) {
	_, err := s.client.Get(s.service, key)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

// List returns all secret keys
func (s *SecretServiceBackend) List() ([]string, error) {
	return s.loadIndex()
}

// addToIndex adds a key to the index file
func (s *SecretServiceBackend) addToIndex(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	keys, err := s.loadIndexUnsafe()
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	// Check if key already exists
	if slices.Contains(keys, key) {
		return nil // Already in index
	}

	keys = append(keys, key)
	return s.saveIndexUnsafe(keys)
}

// removeFromIndex removes a key from the index file
func (s *SecretServiceBackend) removeFromIndex(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	keys, err := s.loadIndexUnsafe()
	if err != nil && !os.IsNotExist(err) {
		return err
	}

	// Filter out the key
	newKeys := make([]string, 0, len(keys))
	for _, k := range keys {
		if k != key {
			newKeys = append(newKeys, k)
		}
	}

	return s.saveIndexUnsafe(newKeys)
}

// loadIndex loads the index file (thread-safe)
func (s *SecretServiceBackend) loadIndex() ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.loadIndexUnsafe()
}

// loadIndexUnsafe loads the index file (not thread-safe, caller must lock)
func (s *SecretServiceBackend) loadIndexUnsafe() ([]string, error) {
	data, err := os.ReadFile(s.indexPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}

	var keys []string
	if err := json.Unmarshal(data, &keys); err != nil {
		return nil, err
	}

	return keys, nil
}

// saveIndexUnsafe saves the index file (not thread-safe, caller must lock)
func (s *SecretServiceBackend) saveIndexUnsafe(keys []string) error {
	data, err := json.Marshal(keys)
	if err != nil {
		return err
	}

	return os.WriteFile(s.indexPath, data, 0o600)
}

// detectSecretService returns the secret service, or the fallback file if the
// service cannot be used. Secrets from the file move to the service.
func detectSecretService() (Backend, string, error) {
	target, err := newSecretServiceBackend()
	if err != nil {
		return NewFallbackBackend(), fmt.Sprintf("fallback (secret service unavailable: %v)", err), nil
	}
	backend, reason := chooseSecretService(target, openFallback(defaultFallbackPath()))
	return backend, reason, nil
}

func chooseSecretService(target *SecretServiceBackend, file *FallbackBackend) (backend Backend, backendType string) {
	if err := target.probe(); err != nil {
		return file, fmt.Sprintf("fallback (secret service unavailable: %v)", err)
	}
	if err := file.moveTo(target); err != nil {
		return file, fmt.Sprintf("fallback (could not move secrets to the secret service: %v)", err)
	}
	return target, "secret-service"
}
