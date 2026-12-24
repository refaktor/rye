//go:build !embed_security && !require_codesig
// +build !embed_security,!require_codesig

package security

// GetEmbeddedPolicy returns nil when no policy is embedded.
// This stub is used when building without the embed_security or require_codesig tags.
func GetEmbeddedPolicy() *SecurityPolicy {
	return nil
}

// IsEmbeddedBuild returns false for non-embedded builds.
func IsEmbeddedBuild() bool {
	return false
}
