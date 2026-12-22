//go:build darwin

package secrets

/*
#cgo CFLAGS: -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <Security/Security.h>
#include <stdlib.h>

// hasTeam reports whether the program at path is signed by a developer team.
static Boolean hasTeam(const char *path, CFIndex length) {
	Boolean found = false;
	CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, length, false);
	if (url == NULL) {
		return false;
	}
	SecStaticCodeRef code = NULL;
	CFDictionaryRef info = NULL;
	if (SecStaticCodeCreateWithPath(url, kSecCSDefaultFlags, &code) == errSecSuccess &&
	    SecCodeCopySigningInformation(code, kSecCSSigningInformation, &info) == errSecSuccess) {
		found = CFDictionaryContainsKey(info, kSecCodeInfoTeamIdentifier);
	}
	if (info != NULL) {
		CFRelease(info);
	}
	if (code != NULL) {
		CFRelease(code);
	}
	CFRelease(url);
	return found;
}
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"github.com/keybase/go-keychain"
)

// keychainService is the name under which the keychain lists the secrets
const keychainService = "com.phillarmonic.drun"

// signedByTeam reports whether the program at path is signed by a developer
// team, for example with a Developer ID certificate.
func signedByTeam(path string) bool {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	return C.hasTeam(cPath, C.CFIndex(len(path))) != 0
}

// allowKeychainPrompts sets whether macOS may open a dialog, for example to
// ask for access. Without dialogs, the call that needs one returns an error.
func allowKeychainPrompts(allowed bool) {
	var value C.Boolean
	if allowed {
		value = 1
	}
	C.SecKeychainSetUserInteractionAllowed(value)
}

// KeychainBackend provides macOS Keychain storage
type KeychainBackend struct {
	service string
}

// NewKeychainBackend creates a new macOS Keychain backend
func NewKeychainBackend() (Backend, error) {
	return &KeychainBackend{service: keychainService}, nil
}

// item returns a keychain item for a key. macOS rejects a request that does
// not name the class of the item.
func (k *KeychainBackend) item(key string) keychain.Item {
	item := keychain.NewItem()
	item.SetSecClass(keychain.SecClassGenericPassword)
	item.SetService(k.service)
	if key != "" {
		item.SetAccount(key)
	}
	return item
}

// probe reports whether the keychain can store secrets. It never opens a
// dialog. Afterwards dialogs are allowed again, except in CI, where nobody can
// answer them.
func (k *KeychainBackend) probe() error {
	allowKeychainPrompts(false)
	defer allowKeychainPrompts(os.Getenv("CI") == "")

	// Processes that start together must not use the same entry.
	key := fmt.Sprintf("drun-test-access-%d", os.Getpid())
	if err := k.Set(key, "test"); err != nil {
		return err
	}
	return k.Delete(key)
}

// Set stores a secret in the keychain
func (k *KeychainBackend) Set(key, value string) error {
	item := k.item(key)
	item.SetData([]byte(value))
	item.SetSynchronizable(keychain.SynchronizableNo)
	item.SetAccessible(keychain.AccessibleWhenUnlocked)

	// Replace an existing item instead of updating it, so that it belongs to
	// this xdrun and can be read without a dialog. Another process may add the
	// same key in between, so try again a few times.
	var err error
	for range 5 {
		if err = k.Delete(key); err != nil {
			return err
		}
		if err = keychain.AddItem(item); !errors.Is(err, keychain.ErrorDuplicateItem) {
			return err
		}
	}
	return err
}

// Get retrieves a secret from the keychain
func (k *KeychainBackend) Get(key string) (string, error) {
	query := k.item(key)
	query.SetMatchLimit(keychain.MatchLimitOne)
	query.SetReturnData(true)

	results, err := keychain.QueryItem(query)
	if err != nil {
		if errors.Is(err, keychain.ErrorItemNotFound) {
			return "", ErrSecretNotFound
		}
		return "", err
	}

	if len(results) == 0 {
		return "", ErrSecretNotFound
	}

	return string(results[0].Data), nil
}

// Delete removes a secret from the keychain
func (k *KeychainBackend) Delete(key string) error {
	err := keychain.DeleteItem(k.item(key))
	if err != nil && !errors.Is(err, keychain.ErrorItemNotFound) {
		return err
	}
	return nil
}

// Exists checks if a secret exists in the keychain
func (k *KeychainBackend) Exists(key string) (bool, error) {
	query := k.item(key)
	query.SetMatchLimit(keychain.MatchLimitOne)
	query.SetReturnAttributes(true)

	results, err := keychain.QueryItem(query)
	if err != nil {
		if errors.Is(err, keychain.ErrorItemNotFound) {
			return false, nil
		}
		return false, err
	}

	return len(results) > 0, nil
}

// List returns all secret keys
func (k *KeychainBackend) List() ([]string, error) {
	query := k.item("")
	query.SetMatchLimit(keychain.MatchLimitAll)
	query.SetReturnAttributes(true)

	results, err := keychain.QueryItem(query)
	if err != nil {
		if errors.Is(err, keychain.ErrorItemNotFound) {
			return []string{}, nil
		}
		return nil, err
	}

	keys := make([]string, 0, len(results))
	for _, item := range results {
		keys = append(keys, item.Account)
	}

	return keys, nil
}

// detectKeychain returns the keychain, or the fallback file if the keychain
// cannot be used. Secrets from the file move to the keychain.
//
// macOS lets only the program that stored a secret read, replace, or delete it.
// It recognizes a new version of the program by its developer team, so without
// one, every upgrade would lock users out of their secrets.
func detectKeychain() (Backend, string, error) {
	path, _ := os.Executable() // An empty path counts as unsigned
	if !signedByTeam(path) {
		return NewFallbackBackend(), "fallback (this xdrun has no developer signature, which the keychain needs)", nil
	}
	backend, reason := chooseKeychain(&KeychainBackend{service: keychainService}, openFallback(defaultFallbackPath()))
	return backend, reason, nil
}

func chooseKeychain(target *KeychainBackend, file *FallbackBackend) (backend Backend, backendType string) {
	if err := target.probe(); err != nil {
		return file, fmt.Sprintf("fallback (keychain unavailable: %v)", err)
	}
	if err := file.moveTo(target); err != nil {
		return file, fmt.Sprintf("fallback (could not move secrets to the keychain: %v)", err)
	}
	return target, "keychain"
}
