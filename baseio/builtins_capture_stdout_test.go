package baseio

import (
	"testing"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
	"github.com/refaktor/rye/loader"
)

func evalCaptureScript(t *testing.T, src string) *env.ProgramState {
	t.Helper()
	block, idx := loader.LoadStringNoPEG(src, false)
	ps := env.NewProgramStateOLD(block.(env.Block).Series, idx)
	evaldo.RegisterBuiltins(ps)
	Register(ps)
	evaldo.Eval(ps)
	return ps
}

func TestCaptureStdoutReturnsCapturedOutputOnSuccess(t *testing.T) {
	ps := evalCaptureScript(t, `capture-stdout { print "hello" }`)
	if ps.ErrorFlag || ps.FailureFlag {
		t.Fatalf("unexpected flags error=%v failure=%v result=%v", ps.ErrorFlag, ps.FailureFlag, ps.Res)
	}
	out, ok := ps.Res.(env.String)
	if !ok || out.Value != "hello\n" {
		t.Fatalf("capture-stdout returned %#v, want String(hello\\n)", ps.Res)
	}
}

func TestCaptureStdoutPreservesFailureInsideTry(t *testing.T) {
	ps := evalCaptureScript(t, `try { capture-stdout { print "before" fail "boom" } }`)
	if ps.ErrorFlag || ps.FailureFlag {
		t.Fatalf("try should clear flags, got error=%v failure=%v", ps.ErrorFlag, ps.FailureFlag)
	}
	if _, ok := ps.Res.(*env.Error); !ok {
		t.Fatalf("capture-stdout swallowed failure and returned %#v, want error", ps.Res)
	}
}

func TestCaptureStdoutPreservesUnhandledFailureOutsideTry(t *testing.T) {
	ps := evalCaptureScript(t, `capture-stdout { print "before" fail "boom" }`)
	if _, ok := ps.Res.(*env.Error); !ok {
		t.Fatalf("expected error result, got %#v", ps.Res)
	}
	if !ps.FailureFlag && !ps.ErrorFlag {
		t.Fatal("capture-stdout cleared failure/error state")
	}
}
