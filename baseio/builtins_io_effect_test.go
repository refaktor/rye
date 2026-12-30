package baseio

import (
	"testing"

	"github.com/refaktor/rye/env"
)

func TestBaseioBuiltinsHaveExplicitEffect(t *testing.T) {
	maps := map[string]map[string]*env.Builtin{
		"builtins_baseio":      builtins_baseio,
		"builtins_printing":    builtins_printing_extra,
		"builtins_io":          Builtins_io,
		"builtins_cmd":         Builtins_cmd,
		"builtins_http":        Builtins_http,
		"builtins_os":          Builtins_os,
		"builtins_table_files": Builtins_table_files,
	}
	for file, builtins := range maps {
		for name, bi := range builtins {
			if bi.Effect == env.EffectUnspecified {
				t.Errorf("%s: builtin %q has no explicit Effect tag", file, name)
			}
		}
	}
}
