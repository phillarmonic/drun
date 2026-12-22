package cache

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	solodb "github.com/phillarmonic/SoloDB"
)

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home) // os.UserHomeDir reads this on Windows
	m, err := NewManager(time.Minute, false)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	return m
}

func TestManagerOpensDatabaseOnlyWhenUsed(t *testing.T) {
	m := newTestManager(t)

	if _, hit, err := m.Get("missing"); hit || err != nil {
		t.Errorf("Get() on an empty cache = hit %v, error %v", hit, err)
	}
	if _, err := os.Stat(m.path); !os.IsNotExist(err) {
		t.Errorf("cache file exists before the first write: %v", err)
	}
}

func TestManagerReleasesDatabaseBetweenOperations(t *testing.T) {
	first := newTestManager(t)
	if err := first.Set("first", []byte("1"), time.Minute); err != nil {
		t.Fatalf("Set() error = %v", err)
	}

	// A nested xdrun does this while the parent still has its manager.
	second, err := NewManager(time.Minute, false)
	if err != nil {
		t.Fatalf("NewManager() error = %v", err)
	}
	if err = second.Set("second", []byte("2"), time.Minute); err != nil {
		t.Fatalf("second manager Set() error = %v", err)
	}
	if err = first.Set("third", []byte("3"), time.Minute); err != nil {
		t.Fatalf("Set() after another manager wrote, error = %v", err)
	}

	for key, want := range map[string]string{"first": "1", "second": "2", "third": "3"} {
		got, hit, getErr := first.Get(key)
		if getErr != nil || !hit || string(got) != want {
			t.Errorf("Get(%q) = %q, %v, %v, want %q", key, got, hit, getErr, want)
		}
	}

	db, err := solodb.Open(solodb.Options{Path: filepath.Join(filepath.Dir(first.path), "cache.solo")})
	if err != nil {
		t.Fatalf("database is still held: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestManagerExpiredEntryIsMiss(t *testing.T) {
	m := newTestManager(t)
	if err := m.Set("key", []byte("old"), -time.Minute); err != nil {
		t.Fatalf("Set() error = %v", err)
	}
	if _, hit, err := m.Get("key"); hit || err != nil {
		t.Errorf("Get() = hit %v, error %v, want a clean miss", hit, err)
	}
}

func TestManagerConcurrentUse(t *testing.T) {
	m := newTestManager(t)
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			key := string(rune('a' + i))
			if err := m.Set(key, []byte(key), time.Minute); err != nil {
				t.Errorf("Set(%q) error = %v", key, err)
			}
		})
	}
	wg.Wait()
	if got := m.Stats().Keys; got != 8 {
		t.Errorf("Stats().Keys = %d, want 8", got)
	}
}
