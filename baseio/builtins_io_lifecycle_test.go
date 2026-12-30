package baseio

import (
	"os"
	"strings"
	"testing"

	"github.com/refaktor/rye/env"
)

func callIOTestBuiltin(t *testing.T, name string, ps *env.ProgramState, args ...env.Object) env.Object {
	t.Helper()
	builtin, ok := Builtins_io[name]
	if !ok {
		t.Fatalf("unknown builtin %q", name)
	}
	padded := make([]env.Object, 5)
	copy(padded, args)
	return builtin.Fn(ps, padded[0], padded[1], padded[2], padded[3], padded[4])
}

func TestFileWriterFlushAndClosePersistData(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "rye-writer-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file.Name())

	ps := env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
	writer := callIOTestBuiltin(t, "file//Writer", ps, *env.NewNative(ps.Idx, file, "file"))
	if _, ok := writer.(*env.Error); ok {
		t.Fatalf("file//Writer failed: %s", writer.Inspect(*ps.Idx))
	}

	// This write is small enough to stay in the bufio buffer until flush.
	if res := callIOTestBuiltin(t, "writer//Write", ps, writer, *env.NewString("first")); res == nil || ps.FailureFlag {
		t.Fatalf("writer//Write failed: %v", res)
	}
	if res := callIOTestBuiltin(t, "writer//Flush", ps, writer); res == nil || ps.FailureFlag {
		t.Fatalf("writer//Flush failed: %v", res)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first" {
		t.Fatalf("after flush got %q, want %q", data, "first")
	}

	if res := callIOTestBuiltin(t, "writer//Write", ps, writer, *env.NewString("-second")); res == nil || ps.FailureFlag {
		t.Fatalf("second writer//Write failed: %v", res)
	}
	if res := callIOTestBuiltin(t, "writer//Close", ps, writer); res == nil || ps.FailureFlag {
		t.Fatalf("writer//Close failed: %v", res)
	}
	data, err = os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first-second" {
		t.Fatalf("after close got %q, want %q", data, "first-second")
	}
}

func TestFileReaderCloseReleasesUnderlyingFile(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "rye-reader-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(file.Name())
	if _, err := file.WriteString("content"); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, os.SEEK_SET); err != nil {
		t.Fatal(err)
	}

	ps := env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
	reader := callIOTestBuiltin(t, "file//Reader", ps, *env.NewNative(ps.Idx, file, "file"))
	if res := callIOTestBuiltin(t, "reader//Close", ps, reader); res == nil || ps.FailureFlag {
		t.Fatalf("reader//Close failed: %v", res)
	}
	if _, err := file.Stat(); err == nil {
		t.Fatal("reader//Close did not close the underlying file")
	}
}

func TestCopyWrongNativeTypeReturnsErrorInsteadOfPanicking(t *testing.T) {
	ps := env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
	notAReader := *env.NewNative(ps.Idx, 42, "not-a-reader")
	notAWriter := *env.NewNative(ps.Idx, 42, "not-a-writer")

	res := callIOTestBuiltin(t, "reader//Copy", ps, notAReader, notAWriter)
	err, ok := res.(*env.Error)
	if !ok {
		t.Fatalf("expected error, got %T", res)
	}
	if !ps.FailureFlag {
		t.Fatal("expected FailureFlag to be set")
	}
	if !strings.Contains(err.Message, "reader//Copy") {
		t.Fatalf("error does not name the builtin: %q", err.Message)
	}
}

func TestWriterWriteReportsContentArgumentIndex(t *testing.T) {
	ps := env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
	writer := *env.NewNative(ps.Idx, os.Stdout, "writer")
	res := callIOTestBuiltin(t, "writer//Write", ps, writer, *env.NewInteger(1))
	err, ok := res.(*env.Error)
	if !ok {
		t.Fatalf("expected error, got %T", res)
	}
	if !strings.Contains(err.Message, "argument 2") {
		t.Fatalf("error should report argument 2, got %q", err.Message)
	}
}
