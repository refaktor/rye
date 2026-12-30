package baseio

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/refaktor/rye/env"
)

func TestPrintingEffectsAreOutput(t *testing.T) {
	for name, builtin := range builtins_printing_extra {
		if builtin.Effect != env.EffOutput {
			t.Errorf("%s effect = %s, want output", name, builtin.Effect)
		}
	}
}

func TestSaveAndDetachEffects(t *testing.T) {
	for _, name := range []string{"save\\current", "save\\current\\secure"} {
		builtin := builtins_baseio[name]
		if builtin.Effect != env.EffOutput || builtin.Pure {
			t.Errorf("%s effect = %s, pure = %v", name, builtin.Effect, builtin.Pure)
		}
	}
	if got := Builtins_cmd["command//Detach!"].Effect; got != env.EffOutput {
		t.Errorf("command//Detach! effect = %s, want output", got)
	}
	if got := Builtins_os["sleep"].Effect; got != env.EffOutput {
		t.Errorf("sleep effect = %s, want output", got)
	}
	for _, name := range []string{"rye-runtime//Is-unshare-fs", "rye-runtime//Is-unshare-net", "rye-runtime//Is-unshare-pid", "rye-runtime//Is-unshare-uts", "rye-runtime//Unshare-config?", "rye-runtime//Is-unshare"} {
		builtin := builtins_baseio[name]
		if builtin.Effect != env.EffInput || builtin.Pure {
			t.Errorf("%s effect = %s, pure = %v", name, builtin.Effect, builtin.Pure)
		}
	}
	if got := builtins_baseio["rye-runtime//Require-unshared"].Effect; got != env.EffOutput {
		t.Errorf("Require-unshared effect = %s, want output", got)
	}
	if got := Builtins_os["net-iface//Addrs?"].Effect; got != env.EffInput {
		t.Errorf("net-iface//Addrs? effect = %s, want input", got)
	}
}

func TestHTTPQueryRejectsEmptyValue(t *testing.T) {
	ps := env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
	req := &http.Request{URL: &url.URL{RawQuery: "x"}}
	result := Builtins_http["Go-server-request//Query?"].Fn(ps,
		*env.NewNative(ps.Idx, req, "Go-server-request"),
		*env.NewString("x"), nil, nil, nil)
	if _, ok := result.(*env.Error); !ok {
		t.Fatalf("expected error for an empty query value, got %T", result)
	}
}
