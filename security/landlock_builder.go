package security

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/landlock-lsm/go-landlock/landlock"
)

type LandlockBuilder struct {
	paths     []string // rw allow list
	execPaths []string // execute allow list
	toCwd     bool
	applied   bool
}

func NewLandlockBuilder() *LandlockBuilder { return &LandlockBuilder{} }

func (b *LandlockBuilder) LimitToCwd() { b.toCwd = true }

func (b *LandlockBuilder) AllowPath(p string) { b.paths = append(b.paths, p) }
func (b *LandlockBuilder) AllowExec(p string) { b.execPaths = append(b.execPaths, p) }

func (b *LandlockBuilder) Enforce() error {
	if b.applied {
		return fmt.Errorf("landlock already enforced")
	}
	// Limit to CWD: allow RW within CWD (dirs and files)
	if b.toCwd {
		base := "."
		if wd, err := os.Getwd(); err == nil {
			base = wd
		}
		if abs, err := filepath.Abs(base); err == nil {
			base = abs
		}
		if err := landlock.V1.BestEffort().RestrictPaths(landlock.RWDirs(base), landlock.RWFiles(base)); err != nil {
			return err
		}
	}
	// RW allow list
	for _, p := range b.paths {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			if err := landlock.V1.BestEffort().RestrictPaths(landlock.RWDirs(p), landlock.RWFiles(p)); err != nil {
				return err
			}
		} else {
			if err := landlock.V1.BestEffort().RestrictPaths(landlock.RWFiles(p)); err != nil {
				return err
			}
		}
	}
	// Exec allow list: directories grant RX recursively; individual files grant
	// read + execute only for that file (do not widen access to the whole parent dir).
	for _, p := range b.execPaths {
		fi, err := os.Stat(p)
		if err != nil {
			return fmt.Errorf("stat landlock exec path %s: %w", p, err)
		}
		var rule landlock.Rule
		if fi.IsDir() {
			rule = landlock.RODirs(p)
		} else {
			// ROFiles grants read + execute for this single file (narrower than
			// the previous behavior, which opened the whole parent directory).
			rule = landlock.ROFiles(p)
		}
		if err := landlock.V1.BestEffort().RestrictPaths(rule); err != nil {
			return err
		}
	}
	b.applied = true
	return nil
}
