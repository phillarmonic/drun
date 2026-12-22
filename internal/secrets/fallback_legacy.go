package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"errors"
	"os"
)

// Iterations for PBKDF2 in the legacy format
const legacyIterations = 100000

// decryptLegacy reads the format that xdrun wrote up to v2.33.1. Its key came
// from the home directory and the host name, which are easy to guess, so this
// format is only read, never written.
func decryptLegacy(envelope encryptedData) ([]byte, error) {
	homeDir, _ := os.UserHomeDir()
	hostname, _ := os.Hostname()
	seed := homeDir + ":" + hostname + ":drun-secrets"

	master, err := pbkdf2.Key(sha256.New, seed, []byte("drun-salt"), legacyIterations, keySize)
	if err != nil {
		return nil, err
	}
	key, err := pbkdf2.Key(sha256.New, string(master), envelope.Salt, legacyIterations, keySize)
	if err != nil {
		return nil, err
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(envelope.Nonce) != gcm.NonceSize() {
		return nil, errors.New("invalid nonce size")
	}

	plaintext, err := gcm.Open(nil, envelope.Nonce, envelope.Cipher, nil)
	if err != nil {
		return nil, errors.New("it is damaged, or it was written under another computer name or home directory")
	}
	return plaintext, nil
}
