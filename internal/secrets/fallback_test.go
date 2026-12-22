package secrets

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
)

func mustSet(t *testing.T, b Backend, key, value string) {
	t.Helper()
	if err := b.Set(key, value); err != nil {
		t.Fatalf("Set(%q): %v", key, err)
	}
}

func wantValue(t *testing.T, b Backend, key, want string) {
	t.Helper()
	got, err := b.Get(key)
	if err != nil {
		t.Fatalf("Get(%q): %v", key, err)
	}
	if got != want {
		t.Errorf("Get(%q) = %q, want %q", key, got, want)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// writeLegacyFile writes the format of xdrun v2.33.1, whose key came from seed.
func writeLegacyFile(t *testing.T, path, seed string, secrets map[string]string) {
	t.Helper()

	plaintext, err := json.Marshal(secrets)
	if err != nil {
		t.Fatal(err)
	}
	salt := bytes.Repeat([]byte{7}, 32)
	master, err := pbkdf2.Key(sha256.New, seed, []byte("drun-salt"), 100000, 32)
	if err != nil {
		t.Fatal(err)
	}
	key, err := pbkdf2.Key(sha256.New, string(master), salt, 100000, 32)
	if err != nil {
		t.Fatal(err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatal(err)
	}
	nonce := bytes.Repeat([]byte{9}, gcm.NonceSize())
	data, err := json.Marshal(map[string][]byte{
		"salt": salt, "nonce": nonce, "cipher": gcm.Seal(nil, nonce, plaintext, nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func legacySeed() string {
	homeDir, _ := os.UserHomeDir()
	hostname, _ := os.Hostname()
	return homeDir + ":" + hostname + ":drun-secrets"
}

func TestFallbackBackend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.enc")
	backend := NewFallbackBackendWithPath(path)

	mustSet(t, backend, "test_key", "test_value")
	mustSet(t, backend, "key1", "value1")
	mustSet(t, backend, "key2", "value2")
	wantValue(t, backend, "test_key", "test_value")

	if err := backend.Delete("test_key"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if exists, err := backend.Exists("test_key"); exists || err != nil {
		t.Errorf("Exists after delete = %v, %v", exists, err)
	}

	// A new backend sees the same content.
	reopened := NewFallbackBackendWithPath(path)
	keys, err := reopened.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	slices.Sort(keys)
	if !slices.Equal(keys, []string{"key1", "key2"}) {
		t.Errorf("List = %v", keys)
	}
	wantValue(t, reopened, "key1", "value1")
}

func TestFallbackFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "secrets.enc")

	backend := NewFallbackBackendWithPath(path)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("opening an empty store created files: %v, %v", entries, err)
	}

	mustSet(t, backend, "password", "super_secret_password_123")
	data := mustRead(t, path)
	if bytes.Contains(data, []byte("super_secret")) || bytes.Contains(data, []byte("password")) {
		t.Error("the secrets file contains plain text")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("%s has mode %v, want 0600", entry.Name(), info.Mode().Perm())
		}
	}
	if !slices.Equal(names, []string{"secrets.enc", "secrets.key", "secrets.lock"}) {
		t.Errorf("files = %v", names)
	}
}

func TestFallbackKeysDiffer(t *testing.T) {
	first, second := filepath.Join(t.TempDir(), "secrets.enc"), filepath.Join(t.TempDir(), "secrets.enc")
	mustSet(t, NewFallbackBackendWithPath(first), "key", "value")
	mustSet(t, NewFallbackBackendWithPath(second), "key", "value")

	// The same user on the same machine must not get the same key twice.
	if err := os.WriteFile(second, mustRead(t, first), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewFallbackBackendWithPath(second).Get("key"); err == nil {
		t.Error("a store opened a file that was encrypted with another key")
	}
}

func TestFallbackConvertsLegacyFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.enc")
	writeLegacyFile(t, path, legacySeed(), map[string]string{"app:token": "old-value"})

	wantValue(t, NewFallbackBackendWithPath(path), "app:token", "old-value")

	var envelope encryptedData
	if err := json.Unmarshal(mustRead(t, path), &envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.Version != fileVersion || envelope.Salt != nil {
		t.Errorf("the file was not converted: version %d", envelope.Version)
	}
	wantValue(t, NewFallbackBackendWithPath(path), "app:token", "old-value")
}

// A store that cannot be read must report it and must never be overwritten.
func TestFallbackKeepsUnreadableFile(t *testing.T) {
	newStore := func(t *testing.T, path string) {
		mustSet(t, NewFallbackBackendWithPath(path), "key", "value")
	}
	tests := map[string]func(t *testing.T, path string){
		"missing key": func(t *testing.T, path string) {
			newStore(t, path)
			if err := os.Remove(strings.TrimSuffix(path, ".enc") + ".key"); err != nil {
				t.Fatal(err)
			}
		},
		"truncated key": func(t *testing.T, path string) {
			newStore(t, path)
			if err := os.WriteFile(strings.TrimSuffix(path, ".enc")+".key", []byte("short"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"legacy file from another host": func(t *testing.T, path string) {
			writeLegacyFile(t, path, "/home/me:old-name:drun-secrets", map[string]string{"key": "value"})
		},
		"newer version": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(`{"version":99,"cipher":"AAAA"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		},
		"damaged file": func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
				t.Fatal(err)
			}
		},
	}

	for name, setup := range tests {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "secrets.enc")
			setup(t, path)
			before := mustRead(t, path)

			backend := NewFallbackBackendWithPath(path)
			if _, err := backend.Get("key"); err == nil || !strings.Contains(err.Error(), path) {
				t.Errorf("Get error = %v, want one that names the file", err)
			}
			if _, err := backend.Exists("key"); err == nil {
				t.Error("Exists reported no error")
			}
			if _, err := backend.List(); err == nil {
				t.Error("List reported no error")
			}
			if err := backend.Set("other", "value"); err == nil {
				t.Error("Set reported no error")
			}
			if err := backend.Delete("key"); err == nil {
				t.Error("Delete reported no error")
			}
			if !bytes.Equal(before, mustRead(t, path)) {
				t.Error("the unreadable file was changed")
			}
		})
	}
}

func TestFallbackSeesOtherWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.enc")
	first, second := NewFallbackBackendWithPath(path), NewFallbackBackendWithPath(path)

	mustSet(t, first, "a", "1")
	mustSet(t, second, "b", "2") // Opened before a was stored

	reopened := NewFallbackBackendWithPath(path)
	wantValue(t, reopened, "a", "1")
	wantValue(t, reopened, "b", "2")
}

// Every backend locks the files on its own, as separate processes do.
func TestFallbackParallelWriters(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		t.Run(fmt.Sprintf("legacy=%v", legacy), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "secrets.enc")
			if legacy {
				writeLegacyFile(t, path, legacySeed(), map[string]string{"old": "value"})
			}

			const writers = 16
			var wg sync.WaitGroup
			for i := range writers {
				wg.Go(func() {
					if err := NewFallbackBackendWithPath(path).Set(fmt.Sprintf("key%d", i), "value"); err != nil {
						t.Errorf("Set: %v", err)
					}
				})
			}
			wg.Wait()

			reopened := NewFallbackBackendWithPath(path)
			for i := range writers {
				wantValue(t, reopened, fmt.Sprintf("key%d", i), "value")
			}
			if legacy {
				wantValue(t, reopened, "old", "value")
			}
		})
	}
}

// brokenBackend accepts secrets and returns something else.
type brokenBackend struct{ FallbackBackend }

func (*brokenBackend) Set(string, string) error   { return nil }
func (*brokenBackend) Get(string) (string, error) { return "wrong", nil }

func TestFallbackMoveKeepsFileOnFailure(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.enc")
	mustSet(t, NewFallbackBackendWithPath(path), "key", "value")

	file := openFallback(path)
	if err := file.moveTo(&brokenBackend{}); err == nil {
		t.Error("moveTo reported no error")
	}
	wantValue(t, file, "key", "value")
	wantValue(t, NewFallbackBackendWithPath(path), "key", "value")
}

func TestFallbackKeepsSymlink(t *testing.T) {
	dir := t.TempDir()
	link, target := filepath.Join(dir, "secrets.enc"), filepath.Join(dir, "real.enc")
	mustSet(t, NewFallbackBackendWithPath(link), "a", "1")
	if err := os.Rename(link, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symbolic links are not available: %v", err)
	}

	mustSet(t, NewFallbackBackendWithPath(link), "b", "2")

	if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced: %v, %v", info, err)
	}
	wantValue(t, NewFallbackBackendWithPath(link), "b", "2")
}

func TestSecureRandom(t *testing.T) {
	bytes, err := SecureRandom(32)
	if err != nil {
		t.Fatalf("Failed to generate random bytes: %v", err)
	}

	if len(bytes) != 32 {
		t.Errorf("Expected 32 bytes, got %d", len(bytes))
	}

	// Generate another set and verify they're different
	bytes2, _ := SecureRandom(32)

	same := true
	for i := range bytes {
		if bytes[i] != bytes2[i] {
			same = false
			break
		}
	}

	if same {
		t.Error("Two random generations should not be identical")
	}
}
