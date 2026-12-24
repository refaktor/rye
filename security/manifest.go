package security

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProjectManifestFormat identifies a signed Rye project manifest.
const ProjectManifestFormat = "rye-project-manifest"

// ProjectManifestVersion is the current manifest schema version.
const ProjectManifestVersion = 1

// ProjectManifest is a signed list of file hashes for a multi-file Rye project.
// The manifest itself is signed with an Ed25519 key; individual covered files do
// not need their own ;ryesig trailer.
type ProjectManifest struct {
	Format  string            `json:"format"`
	Version int               `json:"version"`
	Root    string            `json:"root"`
	Files   map[string]string `json:"files"` // relative path -> hex SHA-256
}

type projectManifestIndex struct {
	root   string
	hashes map[string]string // canonical absolute path -> hex SHA-256
}

var projectManifests []projectManifestIndex

// ResetProjectManifests clears all registered project manifests (used in tests).
func ResetProjectManifests() {
	projectManifests = nil
}

// RegisterProjectManifests loads and verifies signed project manifests. The paths
// come from a trusted policy (root-owned or embedded). Loading is atomic: no
// manifest is registered if any manifest fails to load or verify.
func RegisterProjectManifests(paths []string) error {
	var idxs []projectManifestIndex
	for _, rawPath := range paths {
		path := strings.TrimSpace(rawPath)
		if path == "" {
			continue
		}
		idx, err := loadProjectManifest(path)
		if err != nil {
			return fmt.Errorf("project manifest %s: %w", path, err)
		}
		idxs = append(idxs, idx)
	}
	projectManifests = append(projectManifests, idxs...)
	return nil
}

// loadProjectManifest reads a manifest and its sidecar signature, verifies the
// signature against the trusted keys, and builds a canonical path -> hash index.
func loadProjectManifest(manifestPath string) (projectManifestIndex, error) {
	manifestBytes, err := os.ReadFile(manifestPath)
	if err != nil {
		return projectManifestIndex{}, err
	}

	sigHexBytes, err := os.ReadFile(manifestPath + ".sig")
	if err != nil {
		return projectManifestIndex{}, fmt.Errorf("failed to read signature sidecar: %w", err)
	}
	sigHex := strings.TrimSpace(string(sigHexBytes))
	sigBytes, err := hex.DecodeString(sigHex)
	if err != nil {
		return projectManifestIndex{}, fmt.Errorf("invalid manifest signature encoding: %w", err)
	}
	if !VerifySignature(manifestBytes, sigBytes) {
		return projectManifestIndex{}, fmt.Errorf("manifest signature is not valid with any trusted public key")
	}

	var manifest ProjectManifest
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return projectManifestIndex{}, fmt.Errorf("invalid manifest JSON: %w", err)
	}
	if manifest.Format != ProjectManifestFormat {
		return projectManifestIndex{}, fmt.Errorf("unsupported manifest format %q", manifest.Format)
	}
	if manifest.Version != ProjectManifestVersion {
		return projectManifestIndex{}, fmt.Errorf("unsupported manifest version %d", manifest.Version)
	}

	root, err := cleanAbsPath(manifest.Root)
	if err != nil {
		return projectManifestIndex{}, fmt.Errorf("invalid manifest root: %w", err)
	}
	if len(manifest.Files) == 0 {
		return projectManifestIndex{}, fmt.Errorf("manifest contains no files")
	}

	hashes := make(map[string]string, len(manifest.Files))
	for rel, sum := range manifest.Files {
		abs, err := cleanManifestFile(root, rel)
		if err != nil {
			return projectManifestIndex{}, fmt.Errorf("invalid manifest entry %q: %w", rel, err)
		}
		trimmed := strings.TrimSpace(sum)
		if !validSHA256(trimmed) {
			return projectManifestIndex{}, fmt.Errorf("invalid hash for %q", rel)
		}
		hashes[abs] = strings.ToLower(trimmed)
	}

	return projectManifestIndex{root: root, hashes: hashes}, nil
}

// cleanManifestFile joins a manifest root and relative path, rejecting paths that
// escape the root or are absolute.
func cleanManifestFile(root, rel string) (string, error) {
	if rel == "" {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(rel) {
		return "", fmt.Errorf("absolute path not allowed")
	}
	cleaned := filepath.Clean(rel)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes project root")
	}
	joined := filepath.Join(root, cleaned)
	// Re-check containment on a component boundary after joining.
	relToRoot, err := filepath.Rel(root, joined)
	if err != nil {
		return "", err
	}
	if relToRoot == ".." || strings.HasPrefix(relToRoot, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("path escapes project root")
	}
	return filepath.Clean(joined), nil
}

// ManifestAllowsFile reports whether the file at path is covered by a verified
// project manifest and its content hash matches. Matching is by literal cleaned
// absolute path (symlinks are not resolved), so symlinked files must be signed
// individually rather than covered by a manifest.
func ManifestAllowsFile(path string, content []byte) bool {
	if len(projectManifests) == 0 {
		return false
	}
	abs, err := cleanAbsPath(path)
	if err != nil {
		return false
	}
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])
	for _, idx := range projectManifests {
		if idx.root == abs {
			// The path is the project root itself (a directory), not a file.
			continue
		}
		if h, ok := idx.hashes[abs]; ok && h == hexSum {
			return true
		}
	}
	return false
}

// cleanAbsPath returns a cleaned absolute path without resolving symlinks. It is
// used for manifest roots, whose files are matched by their literal on-disk path.
func cleanAbsPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("empty path")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func validSHA256(s string) bool {
	if len(s) != sha256.Size*2 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}
