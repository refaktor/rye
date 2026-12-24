//go:build !require_codesig
// +build !require_codesig

package security

// RequireCodeSigning reports false for normal builds.
func RequireCodeSigning() bool {
	return false
}

// ValidateRequiredCodeSigningPolicy is a no-op for normal builds.
func ValidateRequiredCodeSigningPolicy(policy *SecurityPolicy) error {
	return nil
}
