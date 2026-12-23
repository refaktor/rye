// codesig_keys.go - Shared Ed25519 key loading and signature verification.

package security

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"strings"
)

// TrustedPublicKeys stores the list of trusted public keys.
var TrustedPublicKeys []ed25519.PublicKey

// CurrentCodeSigEnabled indicates whether a runtime security policy enabled
// code signature verification.
var CurrentCodeSigEnabled bool

// CodeSigningActive reports whether external code must be signed. It is true
// when either a policy enabled code signing or the binary was built with the
// require_codesig build tag.
func CodeSigningActive() bool {
	return CurrentCodeSigEnabled || RequireCodeSigning()
}

// LoadPublicKeysFromStrings replaces the trusted public keys with the provided
// hex-encoded Ed25519 public keys.
func LoadPublicKeysFromStrings(hexKeys []string) error {
	return loadPublicKeysFromStrings(hexKeys, true)
}

// loadPublicKeysFromStrings parses keys and either replaces or appends them.
// Existing keys are only modified after all provided keys validate successfully.
func loadPublicKeysFromStrings(hexKeys []string, replace bool) error {
	var keys []ed25519.PublicKey
	for i, rawKey := range hexKeys {
		hexKey := strings.TrimSpace(rawKey)
		if hexKey == "" {
			continue
		}

		pubKeyBytes, err := hex.DecodeString(hexKey)
		if err != nil {
			return fmt.Errorf("invalid public key format at index %d: %w", i, err)
		}
		if len(pubKeyBytes) != ed25519.PublicKeySize {
			return fmt.Errorf("invalid public key length at index %d: expected %d bytes, got %d",
				i, ed25519.PublicKeySize, len(pubKeyBytes))
		}
		keys = append(keys, ed25519.PublicKey(pubKeyBytes))
	}

	if len(keys) == 0 {
		return fmt.Errorf("no valid public keys provided")
	}

	if replace {
		TrustedPublicKeys = keys
	} else {
		TrustedPublicKeys = append(TrustedPublicKeys, keys...)
	}
	return nil
}

// VerifySignature verifies a signature against the content using trusted public
// keys. It does not treat disabled enforcement as a valid signature.
func VerifySignature(content []byte, signature []byte) bool {
	if len(signature) != ed25519.SignatureSize {
		return false
	}
	for _, pubKey := range TrustedPublicKeys {
		if len(pubKey) == ed25519.PublicKeySize && ed25519.Verify(pubKey, content, signature) {
			return true
		}
	}
	return false
}
