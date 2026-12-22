package secrets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/keybase/go-keychain"
)

// testKeychain returns a backend with its own service name, so the tests never
// touch real secrets. It skips the test only where no keychain can be used.
func testKeychain(t *testing.T) *KeychainBackend {
	t.Helper()
	t.Setenv("CI", "1") // No dialogs

	k := &KeychainBackend{service: fmt.Sprintf("com.phillarmonic.drun.test.%d.%s", os.Getpid(), t.Name())}
	err := k.probe()
	if errors.Is(err, keychain.ErrorInteractionNotAllowed) || errors.Is(err, keychain.ErrorNoSuchKeychain) ||
		errors.Is(err, keychain.ErrorNotAvailable) {
		t.Skipf("no usable keychain: %v", err)
	}
	if err != nil {
		t.Fatalf("the keychain rejected a secret: %v", err)
	}
	t.Cleanup(func() {
		keys, err := k.List()
		if err != nil {
			t.Errorf("List: %v", err)
		}
		for _, key := range keys {
			if err := k.Delete(key); err != nil {
				t.Errorf("Delete(%q): %v", key, err)
			}
		}
	})
	return k
}

func TestKeychainBackend(t *testing.T) {
	k := testKeychain(t)

	if _, err := k.Get("app:token"); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("Get of a missing key = %v, want ErrSecretNotFound", err)
	}
	if exists, err := k.Exists("app:token"); exists || err != nil {
		t.Errorf("Exists of a missing key = %v, %v", exists, err)
	}

	mustSet(t, k, "app:token", "first")
	mustSet(t, k, "app:token", "second")
	mustSet(t, k, "app:other", "third")
	wantValue(t, k, "app:token", "second")
	if exists, err := k.Exists("app:token"); !exists || err != nil {
		t.Errorf("Exists = %v, %v", exists, err)
	}
	keys, err := k.List()
	slices.Sort(keys)
	if err != nil || !slices.Equal(keys, []string{"app:other", "app:token"}) {
		t.Errorf("List = %v, %v", keys, err)
	}

	if err := k.Delete("app:token"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := k.Get("app:token"); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("Get after delete = %v, want ErrSecretNotFound", err)
	}
}

func TestKeychainParallelSet(t *testing.T) {
	k := testKeychain(t)

	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			if err := k.Set(fmt.Sprintf("key%d", i), "value"); err != nil {
				t.Errorf("Set: %v", err)
			}
		})
	}
	wg.Wait()
	for i := range 4 {
		wantValue(t, k, fmt.Sprintf("key%d", i), "value")
	}
}

func TestKeychainTakesOverFile(t *testing.T) {
	k := testKeychain(t)
	path := filepath.Join(t.TempDir(), "secrets.enc")
	mustSet(t, k, "both", "old")
	file := NewFallbackBackendWithPath(path)
	mustSet(t, file, "both", "new")
	mustSet(t, file, "only-file", "value")

	backend, backendType := chooseKeychain(k, openFallback(path))
	if backendType != "keychain" {
		t.Fatalf("backend type = %q, want keychain", backendType)
	}
	wantValue(t, backend, "both", "new")
	wantValue(t, backend, "only-file", "value")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file still exists: %v", err)
	}

	// The next start has nothing to move.
	if _, backendType = chooseKeychain(k, openFallback(path)); backendType != "keychain" {
		t.Errorf("second start: backend type = %q", backendType)
	}
}

// Without a developer team, the next version could not read the secrets.
func TestKeychainNeedsDeveloperTeam(t *testing.T) {
	path, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if signedByTeam(path) || signedByTeam("/does/not/exist") {
		t.Error("an unsigned program counts as signed by a team")
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	backend, backendType, err := detectBackendWithType()
	if _, ok := backend.(*FallbackBackend); !ok || err != nil {
		t.Errorf("backend = %T (%s), %v, want the fallback file", backend, backendType, err)
	}
}
