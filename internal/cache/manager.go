// Package cache provides a caching layer for remote includes using SoloDB
package cache

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	solodb "github.com/phillarmonic/SoloDB"
)

// Manager handles caching of remote includes with expiration.
//
// Every xdrun process shares one cache file, and a task can start another
// xdrun. The manager therefore opens the database for each operation and never
// holds it while a task runs, which would lock the other processes out.
type Manager struct {
	path       string
	expiration time.Duration
	mu         sync.Mutex
	disabled   bool
}

// Stats provides cache statistics
type Stats struct {
	Keys        int
	FileBytes   int64
	LiveRecords int64
	Hits        int64
	Misses      int64
}

// NewManager creates a new cache manager with SoloDB. It does not open the
// database, so a run that never uses the cache never touches the file.
func NewManager(expiration time.Duration, disabled bool) (*Manager, error) {
	if disabled {
		return &Manager{
			disabled:   true,
			expiration: expiration,
		}, nil
	}

	// Get user home directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get home directory: %w", err)
	}

	// Create ~/.drun directory
	drunDir := filepath.Join(homeDir, ".drun")
	if mkdirErr := os.MkdirAll(drunDir, 0o750); mkdirErr != nil {
		return nil, fmt.Errorf("failed to create .drun directory: %w", mkdirErr)
	}

	return &Manager{
		path:       filepath.Join(drunDir, "cache.solo"),
		expiration: expiration,
	}, nil
}

// withDB opens the database, runs fn, and closes the database again.
func (m *Manager) withDB(readOnly bool, fn func(*solodb.DB) error) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	db, err := solodb.Open(solodb.Options{
		Path:       m.path,
		Durability: solodb.SyncBatch, // Balance between safety and performance
		ReadOnly:   readOnly,
	})
	if err != nil {
		return fmt.Errorf("failed to open cache database: %w", err)
	}
	return errors.Join(fn(db), db.Close())
}

// GenerateKey creates a cache key from a URL and optional ref
func GenerateKey(url, ref string) string {
	h := sha256.New()
	h.Write([]byte(url))
	if ref != "" {
		h.Write([]byte(":"))
		h.Write([]byte(ref))
	}
	return "remote:" + hex.EncodeToString(h.Sum(nil))[:32] // Use first 32 chars
}

// Get retrieves content from cache
// Returns: content, hit (true if found and not expired), error
func (m *Manager) Get(key string) ([]byte, bool, error) {
	if m.disabled {
		return nil, false, nil
	}

	var content []byte
	err := m.withDB(true, func(db *solodb.DB) error {
		rc, _, _, err := db.GetBlob(key)
		if err != nil {
			return err
		}
		defer func() { _ = rc.Close() }()

		content, err = io.ReadAll(rc)
		return err
	})
	// A missing file means that nothing has been cached yet.
	if errors.Is(err, solodb.ErrNotFound) || errors.Is(err, solodb.ErrExpired) || errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("cache read error: %w", err)
	}

	return content, true, nil
}

// GetStale retrieves content from cache as a fallback after a failed fetch
func (m *Manager) GetStale(key string) ([]byte, bool) {
	// SoloDB does not return expired entries, so this only finds an entry that
	// another process stored after our own lookup missed.
	content, hit, err := m.Get(key)
	return content, hit && err == nil
}

// Set stores content in cache with expiration
func (m *Manager) Set(key string, content []byte, expiration time.Duration) error {
	if m.disabled {
		return nil
	}

	expiryTime := time.Now().Add(expiration)
	err := m.withDB(false, func(db *solodb.DB) error {
		return db.SetBlob(key, bytes.NewReader(content), int64(len(content)), expiryTime)
	})
	if err != nil {
		return fmt.Errorf("cache write error: %w", err)
	}

	return nil
}

// Delete removes a key from cache
func (m *Manager) Delete(key string) error {
	if m.disabled {
		return nil
	}

	return m.withDB(false, func(db *solodb.DB) error { return db.Delete(key) })
}

// Stats returns cache statistics
func (m *Manager) Stats() Stats {
	if m.disabled {
		return Stats{}
	}

	var dbStats solodb.Stats
	err := m.withDB(true, func(db *solodb.DB) error {
		dbStats = db.Stats()
		return nil
	})
	if err != nil {
		return Stats{}
	}
	return Stats{
		Keys:        dbStats.Keys,
		FileBytes:   dbStats.FileBytes,
		LiveRecords: int64(dbStats.LiveRecords),
		// Hits and Misses would be tracked separately
	}
}

// Compact triggers manual compaction to reclaim disk space
func (m *Manager) Compact() error {
	if m.disabled {
		return nil
	}

	return m.withDB(false, (*solodb.DB).Compact)
}

// Close is a no-op, because no operation leaves the database open
func (m *Manager) Close() error {
	return nil
}
