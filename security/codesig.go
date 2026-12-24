//go:build !windows
// +build !windows

// codesig.go - Code signature key file loading for Unix-like systems.
//
// Code signing is configured through embedded policies, root-owned system
// policies (/etc/rye/*.yaml), or a require_codesig build.

package security

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
)

// LoadPublicKeysFromFile replaces trusted public keys from a key file.
func LoadPublicKeysFromFile(filePath string) error {
	return loadPublicKeysFile(filePath, true)
}

// AppendPublicKeysFromFile appends trusted public keys from a key file.
func AppendPublicKeysFromFile(filePath string) error {
	return loadPublicKeysFile(filePath, false)
}

// loadPublicKeysFile loads trusted public keys from a file.
// The file and its directory must be root-owned and not group/other writable.
func loadPublicKeysFile(filePath string, replace bool) error {
	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return fmt.Errorf("failed to stat public keys file: %w", err)
	}
	if !fileInfo.Mode().IsRegular() {
		return fmt.Errorf("public keys file %s is not a regular file", filePath)
	}

	mode := fileInfo.Mode()
	if mode&0022 != 0 {
		return fmt.Errorf("public keys file %s has insecure permissions: %s - should not be writable by group or others", filePath, mode.String())
	}

	if runtime.GOOS != "windows" {
		stat, ok := fileInfo.Sys().(*syscall.Stat_t)
		if ok && stat.Uid != 0 {
			return fmt.Errorf("public keys file %s must be owned by root (current uid: %d)", filePath, stat.Uid)
		}
	}

	dirPath := filepath.Dir(filePath)
	dirInfo, err := os.Stat(dirPath)
	if err != nil {
		return fmt.Errorf("failed to stat public keys directory: %w", err)
	}
	if err := verifyFileSecure(dirPath, dirInfo); err != nil {
		return fmt.Errorf("public keys directory %s is insecure: %w", dirPath, err)
	}

	file, err := os.Open(filePath)
	if err != nil {
		return fmt.Errorf("failed to open public keys file: %w", err)
	}
	defer file.Close()

	var keys []string
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		keys = append(keys, line)
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("error reading public keys file: %w", err)
	}
	if len(keys) == 0 {
		return fmt.Errorf("no valid public keys found in %s", filePath)
	}

	return loadPublicKeysFromStrings(keys, replace)
}
