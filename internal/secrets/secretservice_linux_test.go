//go:build linux

package secrets

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zalando/go-keyring"
)

func TestSecretServiceFallbackWhenUnavailable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	keyring.MockInitWithError(errors.New("secret service is not running"))

	backend, backendType, err := detectBackendWithType()
	if err != nil {
		t.Fatalf("detectBackendWithType: %v", err)
	}
	if _, ok := backend.(*FallbackBackend); !ok {
		t.Fatalf("backend = %T, want the fallback file", backend)
	}
	if !strings.Contains(backendType, "secret service is not running") {
		t.Errorf("backend type = %q, want the reason the service was skipped", backendType)
	}

	mustSet(t, backend, "demo:probe", "value")
	if _, err := os.Stat(filepath.Join(home, ".drun", "secrets.enc")); err != nil {
		t.Errorf("the fallback file was not written: %v", err)
	}
}

func TestSecretServiceUsedWhenAvailable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	keyring.MockInit()

	backend, backendType, err := detectBackendWithType()
	if err != nil {
		t.Fatalf("detectBackendWithType: %v", err)
	}
	if _, ok := backend.(*SecretServiceBackend); !ok {
		t.Fatalf("backend = %T, want the secret service", backend)
	}
	if backendType != "secret-service" {
		t.Errorf("backend type = %q, want secret-service", backendType)
	}

	mustSet(t, backend, "demo:probe", "value")
	wantValue(t, backend, "demo:probe", "value")
	if exists, existsErr := backend.Exists("demo:probe"); !exists || existsErr != nil {
		t.Errorf("Exists = %v, %v", exists, existsErr)
	}
	keys, err := backend.List()
	if err != nil || len(keys) != 1 || keys[0] != "demo:probe" {
		t.Errorf("List = %v, %v", keys, err)
	}
	if err := backend.Delete("demo:probe"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := backend.Get("demo:probe"); !errors.Is(err, ErrSecretNotFound) {
		t.Errorf("Get after delete = %v, want ErrSecretNotFound", err)
	}
}

func TestSecretServiceTakesOverFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	keyring.MockInit()

	path := filepath.Join(home, ".drun", "secrets.enc")
	file := NewFallbackBackendWithPath(path)
	mustSet(t, file, "both", "new")
	mustSet(t, file, "only-file", "value")

	target, err := newSecretServiceBackend()
	if err != nil {
		t.Fatal(err)
	}
	target.service = fmt.Sprintf("drun-test-%d-%s", os.Getpid(), t.Name())

	backend, backendType := chooseSecretService(target, openFallback(path))
	if backendType != "secret-service" {
		t.Fatalf("backend type = %q, want secret-service", backendType)
	}
	wantValue(t, backend, "both", "new")
	wantValue(t, backend, "only-file", "value")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file still exists: %v", err)
	}
}

type blockedKeyring struct {
	unblock <-chan struct{}
}

func (b blockedKeyring) Set(string, string, string) error {
	<-b.unblock
	return nil
}

func (blockedKeyring) Get(string, string) (string, error) {
	return "", ErrSecretNotFound
}

func (blockedKeyring) Delete(string, string) error {
	return nil
}

func TestSecretServiceFallsBackWhenUnresponsive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets.enc")
	mustSet(t, NewFallbackBackendWithPath(path), "key", "value")

	unblock := make(chan struct{})
	defer close(unblock)
	target := &SecretServiceBackend{
		service:      "drun-test",
		indexPath:    filepath.Join(t.TempDir(), "secrets-index.json"),
		probeTimeout: 50 * time.Millisecond,
		client:       blockedKeyring{unblock: unblock},
	}

	start := time.Now()
	backend, backendType := chooseSecretService(target, openFallback(path))
	elapsed := time.Since(start)

	if _, ok := backend.(*FallbackBackend); !ok {
		t.Fatalf("backend = %T, want the fallback file", backend)
	}
	if !strings.Contains(backendType, "did not respond") {
		t.Errorf("backend type = %q, want a timeout reason", backendType)
	}
	if elapsed > time.Second {
		t.Errorf("falling back took %s, want it within the time limit", elapsed)
	}
	wantValue(t, backend, "key", "value")
}
