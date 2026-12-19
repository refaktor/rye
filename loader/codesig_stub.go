//go:build tinygo && !require_codesig
// +build tinygo,!require_codesig

package loader

// Tightly constrained TinyGo builds do not include code-signature support.
// Locked builds (require_codesig) use codesig_required_unsupported.go instead.
func checkCodeSignatureInput(input string, requested bool) error {
	return nil
}
