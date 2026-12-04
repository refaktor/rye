//go:build !wasm && !no_baseio
// +build !wasm,!no_baseio

package util

import (
	"github.com/refaktor/keyboard"
)

func BeforeExit() {
	keyboard.Close()
}
