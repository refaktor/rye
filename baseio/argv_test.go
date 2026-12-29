package baseio

import (
	"github.com/refaktor/rye/env"
	"testing"
)

func TestArgvBuiltinsPreserveBoundaries(t *testing.T) {
	ps := env.NewProgramState()
	ps.ProcessArgs = []string{"007", "", "a b", "1.00", "--dry-run"}
	raw := builtins_baseio["rye-runtime//Args\\strings?"].Fn(ps, nil, nil, nil, nil, nil).(env.Block)
	for i, want := range ps.ProcessArgs {
		if got := raw.Series.Get(i).(env.String).Value; got != want {
			t.Fatalf("got %q want %q", got, want)
		}
	}
	legacy := builtins_baseio["rye-runtime//Args?"].Fn(ps, nil, nil, nil, nil, nil).(env.Block)
	if legacy.Series.Get(0).(env.Integer).Value != 7 {
		t.Fatal("legacy numeric conversion changed")
	}
	joined := builtins_baseio["rye-runtime//Args\\raw?"].Fn(ps, nil, nil, nil, nil, nil).(env.String)
	if joined.Value != "007  a b 1.00 --dry-run" {
		t.Fatal(joined)
	}
	ps.ProcessArgs = []string{}
	if builtins_baseio["rye-runtime//Args\\strings?"].Fn(ps, nil, nil, nil, nil, nil).(env.Block).Series.Len() != 0 {
		t.Fatal("empty override ignored")
	}
}
