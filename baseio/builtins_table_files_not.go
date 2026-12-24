//go:build no_table
// +build no_table

package baseio

import "github.com/refaktor/rye/env"

// Builtins_table_files is empty when the no_table build tag is active.
// This removes the excelize (xlsx) dependency.
var Builtins_table_files = map[string]*env.Builtin{}
