package security

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// PolicySource indicates where the security policy came from
type PolicySource string

const (
	PolicySourceNone     PolicySource = "none"
	PolicySourceCLI      PolicySource = "cli"
	PolicySourceSystem   PolicySource = "system"   // /etc/rye/
	PolicySourceEmbedded PolicySource = "embedded" // Compiled into binary
)

// SecurityPolicy represents a complete security configuration
type SecurityPolicy struct {
	// Metadata
	Version     string       `yaml:"version"`
	Description string       `yaml:"description,omitempty"`
	Source      PolicySource `yaml:"-"` // Set at runtime, not from file
	SourcePath  string       `yaml:"-"` // Policy file path when loaded from disk

	// Seccomp configuration
	Seccomp struct {
		Enabled bool   `yaml:"enabled"`
		Profile string `yaml:"profile"` // "strict", "readonly"
		Action  string `yaml:"action"`  // "errno", "kill", "trap", "log"
	} `yaml:"seccomp"`

	// Landlock configuration
	Landlock struct {
		Enabled bool     `yaml:"enabled"`
		Profile string   `yaml:"profile"` // "readonly", "readexec", "custom"
		Paths   []string `yaml:"paths"`   // For custom profile: "/path:rw" format
	} `yaml:"landlock"`

	// Unshare configuration (namespace isolation via re-exec, Linux only)
	Unshare struct {
		Enabled bool `yaml:"enabled"`
		Fs      bool `yaml:"fs"`  // Isolate filesystem: bind-mount CWD into tmpfs jail (default true)
		Net     bool `yaml:"net"` // Isolate network namespace (default true)
		Pid     bool `yaml:"pid"` // Isolate PID namespace (default true)
		Uts     bool `yaml:"uts"` // Isolate UTS/hostname namespace (default true)
	} `yaml:"unshare"`

	// Code signing configuration
	CodeSig struct {
		Enforced         bool     `yaml:"enforced"`
		PublicKeys       []string `yaml:"public_keys,omitempty"`       // Inline hex-encoded keys
		PublicKeysFile   string   `yaml:"public_keys_file,omitempty"`  // Path to file with keys (must be root-owned)
		ProjectManifests []string `yaml:"project_manifests,omitempty"` // Signed project manifest files
	} `yaml:"codesig"`

	// Policy enforcement
	Mandatory bool `yaml:"mandatory"` // If true, cannot be relaxed by CLI flags

	// AppliesTo restricts a scoped system policy to project directories or
	// individual script files. It is only used for files in /etc/rye/policies/.
	AppliesTo []string `yaml:"applies_to,omitempty"`

	// Allowed paths for scripts (if empty, any script can run)
	AllowedScriptPaths []string `yaml:"allowed_script_paths,omitempty"`
}

// System policy locations.
//
//   - mandatory.yaml applies globally to every invocation and overrides all
//     other policy files.
//   - policies/*.yaml are scoped by their applies_to field to specific project
//     directories or script files.
//   - security.yaml is the global default when no scoped policy matches.
var SystemPolicyPaths = []string{
	"/etc/rye/mandatory.yaml",
	"/etc/rye/security.yaml",
}

// SystemPoliciesDir contains optional scoped system policies (*.yaml / *.yml).
var SystemPoliciesDir = "/etc/rye/policies"

const (
	systemMandatoryPolicyPath = "/etc/rye/mandatory.yaml"
	systemDefaultPolicyPath   = "/etc/rye/security.yaml"
)

type scopedPolicyCandidate struct {
	path   string
	policy *SecurityPolicy
}

// LoadSecurityPolicy loads security policy with the following precedence:
// 1. Embedded policy (highest - compiled into binary)
// 2. /etc/rye/mandatory.yaml (global mandatory override)
// 3. Matching scoped policy in /etc/rye/policies/*.yaml (most specific path wins)
// 4. /etc/rye/security.yaml (global default)
// 5. CLI flags (lowest; only for development features, never code signing)
//
// An existing but insecure or malformed system policy is a fatal error. Local
// .ryesec files are intentionally not loaded because their directory is usually
// user-writable and therefore cannot be trusted for enforcement.
func LoadSecurityPolicy(scriptPath string, cliPolicy *SecurityPolicy) (*SecurityPolicy, error) {
	// 1. Check for embedded policy first (highest priority)
	if embeddedPolicy := GetEmbeddedPolicy(); embeddedPolicy != nil {
		embeddedPolicy.Source = PolicySourceEmbedded
		return embeddedPolicy, nil
	}
	if RequireCodeSigning() {
		return nil, fmt.Errorf("require_codesig build requires an embedded security policy")
	}

	// 2. Global mandatory system policy always wins.
	policy, err := loadSystemPolicyIfExists(systemMandatoryPolicyPath)
	if err != nil {
		return nil, err
	}
	if policy != nil {
		policy.Source = PolicySourceSystem
		return policy, nil
	}

	// 3. Scoped system policies selected by canonical script path.
	policy, err = loadScopedSystemPolicy(scriptPath)
	if err != nil {
		return nil, err
	}
	if policy != nil {
		policy.Source = PolicySourceSystem
		return policy, nil
	}

	// 4. Global default system policy.
	policy, err = loadSystemPolicyIfExists(systemDefaultPolicyPath)
	if err != nil {
		return nil, err
	}
	if policy != nil {
		policy.Source = PolicySourceSystem
		return policy, nil
	}

	// 5. Fall back to CLI policy
	if cliPolicy != nil {
		cliPolicy.Source = PolicySourceCLI
		return cliPolicy, nil
	}

	// No policy found
	return &SecurityPolicy{Source: PolicySourceNone}, nil
}

// loadSystemPolicyIfExists loads a root-owned global policy if it exists.
func loadSystemPolicyIfExists(path string) (*SecurityPolicy, error) {
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to stat security policy %s: %w", path, err)
	}
	policy, err := loadPolicyFromFile(path)
	if err != nil {
		return nil, fmt.Errorf("security policy %s: %w", path, err)
	}
	if len(policy.AppliesTo) > 0 {
		return nil, fmt.Errorf("security policy %s: applies_to is only supported in %s", path, SystemPoliciesDir)
	}
	policy.SourcePath = path
	return policy, nil
}

// loadScopedSystemPolicy loads all policies in SystemPoliciesDir and selects
// the most specific policy whose applies_to matches scriptPath.
func loadScopedSystemPolicy(scriptPath string) (*SecurityPolicy, error) {
	info, err := os.Stat(SystemPoliciesDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to stat system policies directory %s: %w", SystemPoliciesDir, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("system policies path %s is not a directory", SystemPoliciesDir)
	}
	if err := verifyFileSecure(SystemPoliciesDir, info); err != nil {
		return nil, fmt.Errorf("system policies directory %s is insecure: %w", SystemPoliciesDir, err)
	}

	entries, err := os.ReadDir(SystemPoliciesDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read system policies directory %s: %w", SystemPoliciesDir, err)
	}

	var candidates []scopedPolicyCandidate
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		path := filepath.Join(SystemPoliciesDir, entry.Name())
		policy, err := loadPolicyFromFile(path)
		if err != nil {
			return nil, fmt.Errorf("security policy %s: %w", path, err)
		}
		hasScope := false
		for _, scope := range policy.AppliesTo {
			if strings.TrimSpace(scope) != "" {
				hasScope = true
				break
			}
		}
		if !hasScope {
			return nil, fmt.Errorf("security policy %s: scoped policy requires a non-empty applies_to", path)
		}
		candidates = append(candidates, scopedPolicyCandidate{path: path, policy: policy})
	}

	return selectScopedPolicy(scriptPath, candidates)
}

// selectScopedPolicy picks the matching policy with the longest canonical scope
// path. Equal-specificity matches are rejected as ambiguous.
func selectScopedPolicy(scriptPath string, candidates []scopedPolicyCandidate) (*SecurityPolicy, error) {
	if scriptPath == "" {
		return nil, nil
	}
	var best *scopedPolicyCandidate
	bestLen := -1
	for i := range candidates {
		matchLen, ok := policyMatchLength(scriptPath, candidates[i].policy.AppliesTo)
		if !ok {
			continue
		}
		if matchLen > bestLen {
			best = &candidates[i]
			bestLen = matchLen
		} else if matchLen == bestLen {
			return nil, fmt.Errorf("ambiguous system security policies %s and %s both match %s",
				best.path, candidates[i].path, scriptPath)
		}
	}
	if best == nil {
		return nil, nil
	}
	best.policy.SourcePath = best.path
	return best.policy, nil
}

// policyMatchLength returns the longest matching applies_to scope for a script.
func policyMatchLength(scriptPath string, scopes []string) (int, bool) {
	scriptAbs, err := canonicalPath(scriptPath)
	if err != nil || scriptAbs == "" {
		return 0, false
	}
	best := -1
	for _, rawScope := range scopes {
		scope := strings.TrimSpace(rawScope)
		if scope == "" {
			continue
		}
		scopeAbs, err := canonicalPath(scope)
		if err != nil {
			continue
		}
		if pathMatchesScope(scriptAbs, scopeAbs) && len(scopeAbs) > best {
			best = len(scopeAbs)
		}
	}
	if best < 0 {
		return 0, false
	}
	return best, true
}

// canonicalPath returns a cleaned absolute path, resolving symlinks when the
// path exists. This prevents symlink/path-prefix bypasses in scope matching.
func canonicalPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(abs); err == nil {
		abs = resolved
	}
	return filepath.Clean(abs), nil
}

// pathMatchesScope checks exact file match or containment within a directory
// using path components, not raw string prefixes.
func pathMatchesScope(scriptAbs, scopeAbs string) bool {
	if scriptAbs == scopeAbs {
		return true
	}
	if info, err := os.Stat(scopeAbs); err == nil && !info.IsDir() {
		return false
	}
	rel, err := filepath.Rel(scopeAbs, scriptAbs)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// loadPolicyFromFile loads a policy from a YAML file with security checks
func loadPolicyFromFile(filePath string) (*SecurityPolicy, error) {
	// Check if file exists
	info, err := os.Stat(filePath)
	if err != nil {
		return nil, err
	}

	// Security check: verify file ownership and permissions
	if err := verifyFileSecure(filePath, info); err != nil {
		return nil, fmt.Errorf("security policy file %s is insecure: %w", filePath, err)
	}

	dirPath := filepath.Dir(filePath)
	dirInfo, err := os.Stat(dirPath)
	if err != nil {
		return nil, fmt.Errorf("failed to stat security policy directory %s: %w", dirPath, err)
	}
	if err := verifyFileSecure(dirPath, dirInfo); err != nil {
		return nil, fmt.Errorf("security policy directory %s is insecure: %w", dirPath, err)
	}

	// Read and parse the file
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("failed to read policy file: %w", err)
	}

	var policy SecurityPolicy
	if err := yaml.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("failed to parse policy file: %w", err)
	}

	return &policy, nil
}

// ApplySecurityPolicy applies the given security policy
func ApplySecurityPolicy(policy *SecurityPolicy) error {
	if policy == nil {
		return nil
	}
	if err := ValidateRequiredCodeSigningPolicy(policy); err != nil {
		return err
	}

	// Check if policy has any meaningful security features enabled
	hasSecurityFeatures := policy.Seccomp.Enabled ||
		policy.Landlock.Enabled ||
		policy.CodeSig.Enforced ||
		policy.Unshare.Enabled ||
		len(policy.AllowedScriptPaths) > 0

	// Log policy source only if there are actual security features or policy is not from CLI
	if policy.Source != PolicySourceNone &&
		(hasSecurityFeatures || policy.Source != PolicySourceCLI) {
		if policy.SourcePath != "" {
			fmt.Fprintf(os.Stderr, "\033[2;37mSecurity policy loaded from: %s (%s)\033[0m\n", policy.Source, policy.SourcePath)
		} else {
			fmt.Fprintf(os.Stderr, "\033[2;37mSecurity policy loaded from: %s\033[0m\n", policy.Source)
		}
	}

	// Apply landlock before seccomp. Landlock setup itself needs syscalls that
	// a restrictive seccomp profile would otherwise block. Landlock restrictions
	// persist after the seccomp filter is installed.
	if policy.Landlock.Enabled {
		landlockConfig := LandlockConfig{
			Enabled: true,
			Profile: policy.Landlock.Profile,
			Paths:   policy.Landlock.Paths,
		}
		if err := InitLandlock(landlockConfig); err != nil {
			return fmt.Errorf("failed to apply landlock policy: %w", err)
		}
	}

	// Apply seccomp
	if policy.Seccomp.Enabled {
		seccompConfig := SeccompConfig{
			Enabled: true,
			Profile: policy.Seccomp.Profile,
			Action:  policy.Seccomp.Action,
		}
		if err := InitSeccomp(seccompConfig); err != nil {
			return fmt.Errorf("failed to apply seccomp policy: %w", err)
		}
	}

	// Apply code signing
	if policy.CodeSig.Enforced {
		keysLoaded := false

		// First load inline keys (these are compiled into embedded policies).
		if len(policy.CodeSig.PublicKeys) > 0 {
			if err := LoadPublicKeysFromStrings(policy.CodeSig.PublicKeys); err != nil {
				return fmt.Errorf("failed to load inline public keys: %w", err)
			}
			keysLoaded = true
		}

		// Then add keys from a root-owned key file, if configured.
		if policy.CodeSig.PublicKeysFile != "" {
			var err error
			if keysLoaded {
				err = AppendPublicKeysFromFile(policy.CodeSig.PublicKeysFile)
			} else {
				err = LoadPublicKeysFromFile(policy.CodeSig.PublicKeysFile)
			}
			if err != nil {
				return fmt.Errorf("failed to load public keys from file: %w", err)
			}
			keysLoaded = true
		}

		if !keysLoaded || len(TrustedPublicKeys) == 0 {
			return fmt.Errorf("code signing enforced but no public keys provided (use public_keys or public_keys_file)")
		}

		CurrentCodeSigEnabled = true
		fmt.Fprintf(os.Stderr, "\033[2;37mCode signing enabled with %d trusted key(s)\033[0m\n", len(TrustedPublicKeys))
	}

	// Register signed project manifests. These allow imported project files to be
	// covered by a manifest hash even without a per-file ;ryesig trailer.
	if policy.CodeSig.Enforced {
		if err := RegisterProjectManifests(policy.CodeSig.ProjectManifests); err != nil {
			return err
		}
		if len(projectManifests) > 0 {
			fmt.Fprintf(os.Stderr, "\033[2;37mRegistered %d signed project manifest(s)\033[0m\n", len(projectManifests))
		}
	}

	return nil
}

// MergePolicies merges a base policy with overrides
// Only allows overrides to be MORE restrictive, not less
func MergePolicies(base, override *SecurityPolicy) *SecurityPolicy {
	if base == nil {
		return override
	}
	if override == nil {
		return base
	}

	result := *base // Copy base

	// If base is mandatory, don't allow any relaxation
	if base.Mandatory {
		// Can only ADD restrictions
		if override.Seccomp.Enabled && !result.Seccomp.Enabled {
			result.Seccomp = override.Seccomp
		}
		if override.Landlock.Enabled && !result.Landlock.Enabled {
			result.Landlock = override.Landlock
		}
		if override.CodeSig.Enforced && !result.CodeSig.Enforced {
			result.CodeSig = override.CodeSig
		}
	} else {
		// Non-mandatory: override takes precedence but we log it
		if override.Seccomp.Enabled {
			result.Seccomp = override.Seccomp
		}
		if override.Landlock.Enabled {
			result.Landlock = override.Landlock
		}
		if override.CodeSig.Enforced {
			result.CodeSig = override.CodeSig
		}
	}

	return &result
}

// ValidateScriptPath checks if a script is allowed to run under this policy.
func (p *SecurityPolicy) ValidateScriptPath(scriptPath string) error {
	if len(p.AllowedScriptPaths) == 0 {
		return nil // No restrictions
	}
	if strings.TrimSpace(scriptPath) == "" {
		return fmt.Errorf("script path is required when allowed_script_paths is set")
	}

	absScript, err := canonicalPath(scriptPath)
	if err != nil {
		return fmt.Errorf("cannot resolve script path: %w", err)
	}

	for _, allowed := range p.AllowedScriptPaths {
		absAllowed, err := canonicalPath(strings.TrimSpace(allowed))
		if err != nil {
			continue
		}
		if pathMatchesScope(absScript, absAllowed) {
			return nil
		}
	}

	return fmt.Errorf("script %s is not in allowed paths", scriptPath)
}

// String returns a human-readable description of the policy
func (p *SecurityPolicy) String() string {
	var parts []string

	parts = append(parts, fmt.Sprintf("Source: %s", p.Source))

	if p.Seccomp.Enabled {
		parts = append(parts, fmt.Sprintf("Seccomp: %s (action: %s)", p.Seccomp.Profile, p.Seccomp.Action))
	}

	if p.Landlock.Enabled {
		parts = append(parts, fmt.Sprintf("Landlock: %s", p.Landlock.Profile))
		if len(p.Landlock.Paths) > 0 {
			parts = append(parts, fmt.Sprintf("  Paths: %v", p.Landlock.Paths))
		}
	}

	if p.CodeSig.Enforced {
		parts = append(parts, fmt.Sprintf("CodeSig: enforced (%d keys)", len(p.CodeSig.PublicKeys)))
	}

	if p.Mandatory {
		parts = append(parts, "Mandatory: yes (cannot be relaxed)")
	}

	return strings.Join(parts, "\n")
}
