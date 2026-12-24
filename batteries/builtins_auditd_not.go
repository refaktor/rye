//go:build b_wasm || no_auditd
// +build b_wasm no_auditd

package batteries

import (
	"github.com/refaktor/rye/env"
)

var Builtins_auditd = map[string]*env.Builtin{}
