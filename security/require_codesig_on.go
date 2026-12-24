//go:build require_codesig
// +build require_codesig

package security

import "fmt"

// Force a compile-time failure if a require_codesig build does not include a
// generated embedded policy with enforced code signing and inline keys.
var _ = GetEmbeddedPolicy
var _ = [1]int{}[1-embeddedCodeSigningReady]

// RequireCodeSigning reports that this binary was built in locked code-signing mode.
func RequireCodeSigning() bool {
	return true
}

// ValidateRequiredCodeSigningPolicy verifies the invariants of a locked build.
func ValidateRequiredCodeSigningPolicy(policy *SecurityPolicy) error {
	if policy == nil {
		return fmt.Errorf("require_codesig build: embedded security policy is missing")
	}
	if policy.Source != PolicySourceEmbedded {
		return fmt.Errorf("require_codesig build: embedded security policy is required")
	}
	if !policy.CodeSig.Enforced {
		return fmt.Errorf("require_codesig build: embedded policy must enforce codesig")
	}
	if len(policy.CodeSig.PublicKeys) == 0 {
		return fmt.Errorf("require_codesig build: embedded policy must contain inline codesig public_keys")
	}
	return nil
}
