//go:build !tinygo
// +build !tinygo

package loader

import (
	"fmt"

	"github.com/refaktor/rye/security"
)

// checkCodeSignatureInput enforces code signing when either explicitly requested
// (for example by the load\sig builtin) or enabled by policy/build lock.
func checkCodeSignatureInput(input string, requested bool) error {
	if !requested && !security.CodeSigningActive() {
		return nil
	}
	return verifyCodeSignature(input)
}

func verifyCodeSignature(content string) error {
	payload, signature, err := extractCodeSignature(content)
	if err != nil {
		return err
	}
	if !security.VerifySignature(payload, signature) {
		return fmt.Errorf("code signature is not valid with any trusted public key")
	}
	return nil
}

// extractCodeSignature uses the shared signature format parser so the loader
// and signing tool can never drift apart.
func extractCodeSignature(content string) ([]byte, []byte, error) {
	return security.ParseCodeSignature(content)
}
