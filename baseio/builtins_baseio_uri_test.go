package baseio

import (
	"testing"

	"github.com/refaktor/rye/env"
)

func TestFileURIBuiltinsRejectNonFileSchemes(t *testing.T) {
	names := []string{
		"file-uri//Import",
		"file-uri//Import\\live",
		"file-uri//Load",
		"load\\mod\\file",
		"load\\live",
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			ps := env.NewProgramState()
			uri := *env.NewUri1(ps.Idx, "http://example.com/script.rye")

			result := builtins_baseio[name].Fn(ps, uri, nil, nil, nil, nil)

			if !ps.FailureFlag {
				t.Fatalf("expected failure flag for non-file URI")
			}
			if _, ok := result.(*env.Error); !ok {
				t.Fatalf("expected error for non-file URI, got %T: %#v", result, result)
			}
		})
	}
}
