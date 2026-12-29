package baseio

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/refaktor/rye/env"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type trackingBody struct {
	reader io.Reader
	closed bool
}

func (b *trackingBody) Read(p []byte) (int, error) {
	if b.reader == nil {
		return 0, io.EOF
	}
	return b.reader.Read(p)
}

func (b *trackingBody) Close() error {
	b.closed = true
	return nil
}

func withDefaultTransport(t *testing.T, transport roundTripFunc) {
	t.Helper()
	original := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: transport}
	t.Cleanup(func() { http.DefaultClient = original })
}

func newTestProgramState() *env.ProgramState {
	return env.NewProgramStateOLD(*env.NewTSeries(nil), env.NewIdxs())
}

func TestHTTPURIOpenReturnsReaderKindAndClosesErrorBody(t *testing.T) {
	body := &trackingBody{reader: strings.NewReader("ok")}
	withDefaultTransport(t, func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       body,
		}, nil
	})

	ps := newTestProgramState()
	uri := env.NewUri1(ps.Idx, "http://example.test/data")
	res := callIOTestBuiltin(t, "http-uri//Open", ps, *uri)
	native, ok := res.(env.Native)
	if !ok {
		t.Fatalf("http-uri//Open returned %T, want native", res)
	}
	if kind := ps.Idx.GetWord(native.Kind.Index); kind != "reader" {
		t.Fatalf("returned kind %q, want reader", kind)
	}
	if body.closed {
		t.Fatal("successful open must not close the response body")
	}
	read := callIOTestBuiltin(t, "reader//Read\\string", ps, native)
	readString, ok := read.(env.String)
	if !ok || readString.Value != "ok" {
		t.Fatalf("read %v, want ok", read)
	}
	if closeRes := callIOTestBuiltin(t, "reader//Close", ps, native); closeRes == nil || ps.FailureFlag {
		t.Fatalf("reader//Close failed: %v", closeRes)
	}
	if !body.closed {
		t.Fatal("reader//Close did not close the HTTP response body")
	}

	errorBody := &trackingBody{reader: strings.NewReader("failure")}
	withDefaultTransport(t, func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusInternalServerError,
			Header:     make(http.Header),
			Body:       errorBody,
		}, nil
	})
	ps = newTestProgramState()
	uri = env.NewUri1(ps.Idx, "http://example.test/error")
	res = callIOTestBuiltin(t, "http-uri//Open", ps, *uri)
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected error for 500 response, got %T", res)
	}
	if !errorBody.closed {
		t.Fatal("non-2xx response body was not closed")
	}
}

func TestHTTPGetPropagatesBodyReadError(t *testing.T) {
	body := &trackingBody{reader: errorReader{}}
	withDefaultTransport(t, func(req *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     make(http.Header),
			Body:       body,
		}, nil
	})

	ps := newTestProgramState()
	uri := env.NewUri1(ps.Idx, "http://example.test/data")
	res := callIOTestBuiltin(t, "http-uri//Get", ps, *uri)
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected read error, got %T", res)
	}
	if !body.closed {
		t.Fatal("response body should be closed even when reading fails")
	}
}

type errorReader struct{}

func (errorReader) Read([]byte) (int, error) {
	return 0, errors.New("body read failed")
}

func TestFileURIWriteAcceptsBytesAndGoBytes(t *testing.T) {
	dir := t.TempDir()
	ps := newTestProgramState()

	textPath := filepath.Join(dir, "bytes.txt")
	textURI := env.NewFileUri(ps.Idx, textPath)
	res := callIOTestBuiltin(t, "file-uri//Write", ps, *textURI, *env.NewBytes([]byte("from-bytes")))
	if _, ok := res.(*env.Error); ok {
		t.Fatalf("file-uri//Write with env.Bytes failed: %s", res.Inspect(*ps.Idx))
	}
	data, err := os.ReadFile(textPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "from-bytes" {
		t.Fatalf("wrote %q, want from-bytes", data)
	}

	nativePath := filepath.Join(dir, "go-bytes.bin")
	nativeURI := env.NewFileUri(ps.Idx, nativePath)
	goBytes := *env.NewNative(ps.Idx, []byte{1, 2, 3}, "Go-bytes")
	res = callIOTestBuiltin(t, "file-uri//Write", ps, *nativeURI, goBytes)
	if _, ok := res.(*env.Error); ok {
		t.Fatalf("file-uri//Write with Go-bytes failed: %s", res.Inspect(*ps.Idx))
	}
	data, err = os.ReadFile(nativePath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(data, []byte{1, 2, 3}) {
		t.Fatalf("wrote %v, want [1 2 3]", data)
	}
}

func TestFileURIWriteRejectsWrongNativeKind(t *testing.T) {
	ps := newTestProgramState()
	uri := env.NewFileUri(ps.Idx, filepath.Join(t.TempDir(), "wrong.bin"))
	wrong := *env.NewNative(ps.Idx, []byte("data"), "not-bytes")
	res := callIOTestBuiltin(t, "file-uri//Write", ps, *uri, wrong)
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected error, got %T", res)
	}
}

func TestFileURIAppendPreservesExistingContent(t *testing.T) {
	dir := t.TempDir()
	ps := newTestProgramState()

	path := filepath.Join(dir, "append.txt")
	uri := env.NewFileUri(ps.Idx, path)
	if err := os.WriteFile(path, []byte("first"), 0644); err != nil {
		t.Fatal(err)
	}

	res := callIOTestBuiltin(t, "file-uri//Append", ps, *uri, *env.NewString("-second"))
	if _, ok := res.(*env.Error); ok {
		t.Fatalf("file-uri//Append failed: %s", res.Inspect(*ps.Idx))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first-second" {
		t.Fatalf("appended file contains %q, want %q", data, "first-second")
	}

	res = callIOTestBuiltin(t, "file-uri//Append", ps, *uri, *env.NewBytes([]byte("-third")))
	if _, ok := res.(*env.Error); ok {
		t.Fatalf("file-uri//Append with bytes failed: %s", res.Inspect(*ps.Idx))
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "first-second-third" {
		t.Fatalf("appended file contains %q, want %q", data, "first-second-third")
	}
}

func TestFileURIAppendCreatesMissingFile(t *testing.T) {
	dir := t.TempDir()
	ps := newTestProgramState()
	path := filepath.Join(dir, "new-append.txt")
	uri := env.NewFileUri(ps.Idx, path)

	res := callIOTestBuiltin(t, "file-uri//Append", ps, *uri, *env.NewString("created"))
	if _, ok := res.(*env.Error); ok {
		t.Fatalf("file-uri//Append failed: %s", res.Inspect(*ps.Idx))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "created" {
		t.Fatalf("appended file contains %q, want %q", data, "created")
	}
}

func TestWriteBytesRejectsMislabelledByteSlice(t *testing.T) {
	ps := newTestProgramState()
	wrong := *env.NewNative(ps.Idx, "not a byte slice", "Go-bytes")
	res := callIOTestBuiltin(t, "write\\bytes", ps, wrong, *env.NewString(filepath.Join(t.TempDir(), "out.bin")))
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected error, got %T", res)
	}
}

func TestFileURIExtAcceptsString(t *testing.T) {
	ps := newTestProgramState()
	res := callIOTestBuiltin(t, "file-uri//Ext?", ps, *env.NewString("data/file.temp.png"))
	ext, ok := res.(env.String)
	if !ok || ext.Value != ".png" {
		t.Fatalf("got %v, want .png", res)
	}
}

func TestReadonlyWriterWriteBlocksFilesButAllowsOtherWriters(t *testing.T) {
	t.Setenv("RYE_SECCOMP_PROFILE", "readonly")

	file, err := os.CreateTemp(t.TempDir(), "rye-readonly-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	ps := newTestProgramState()
	writer := callIOTestBuiltin(t, "file//Writer", ps, *env.NewNative(ps.Idx, file, "file"))
	res := callIOTestBuiltin(t, "writer//Write", ps, writer, *env.NewString("blocked"))
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected readonly write error, got %T", res)
	}

	ps = newTestProgramState()
	var buf bytes.Buffer
	bufferWriter := *env.NewNative(ps.Idx, &buf, "writer")
	res = callIOTestBuiltin(t, "writer//Write", ps, bufferWriter, *env.NewString("allowed"))
	if _, ok := res.(*env.Error); ok || ps.FailureFlag {
		t.Fatalf("non-file writer should be allowed in readonly mode: %v", res)
	}
	if buf.String() != "allowed" {
		t.Fatalf("buffer got %q, want allowed", buf.String())
	}
}

func TestFileCloseOnBufferedWriterFlushes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file-close.txt")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	ps := newTestProgramState()
	writer := callIOTestBuiltin(t, "file//Writer", ps, *env.NewNative(ps.Idx, file, "file"))
	if res := callIOTestBuiltin(t, "writer//Write", ps, writer, *env.NewString("buffered")); res == nil || ps.FailureFlag {
		t.Fatalf("writer//Write failed: %v", res)
	}
	if res := callIOTestBuiltin(t, "file//Close", ps, writer); res == nil || ps.FailureFlag {
		t.Fatalf("file//Close failed: %v", res)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "buffered" {
		t.Fatalf("file//Close lost buffered data: got %q", data)
	}
}

func TestFileStatWorksOnBufferedWriter(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "rye-stat-*")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString("1234"); err != nil {
		t.Fatal(err)
	}

	ps := newTestProgramState()
	writer := callIOTestBuiltin(t, "file//Writer", ps, *env.NewNative(ps.Idx, file, "file"))
	stat := callIOTestBuiltin(t, "file//Stat", ps, writer)
	if _, ok := stat.(*env.Error); ok {
		t.Fatalf("file//Stat on buffered writer failed: %s", stat.Inspect(*ps.Idx))
	}
	size := callIOTestBuiltin(t, "file-info//Size?", ps, stat)
	sizeInt, ok := size.(env.Integer)
	if !ok || sizeInt.Value != 4 {
		t.Fatalf("file-info//Size? got %v, want 4", size)
	}
}

func TestFileSeekEndRejectsNonFile(t *testing.T) {
	ps := newTestProgramState()
	notAFile := *env.NewNative(ps.Idx, strings.NewReader("data"), "reader")
	res := callIOTestBuiltin(t, "file//Seek\\end", ps, notAFile)
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected error, got %T", res)
	}
}

func TestFTPOperationsRejectWrongNativeInsteadOfPanicking(t *testing.T) {
	cases := []struct {
		name string
		args []env.Object
	}{
		{name: "ftp-connection//List", args: []env.Object{*env.NewString("/")}},
		{name: "ftp-connection//Cwd", args: []env.Object{*env.NewString("/")}},
		{name: "ftp-connection//Mkdir", args: []env.Object{*env.NewString("d")}},
		{name: "ftp-connection//Rmdir", args: []env.Object{*env.NewString("d")}},
		{name: "ftp-connection//Delete", args: []env.Object{*env.NewString("f")}},
		{name: "ftp-connection//Rename", args: []env.Object{*env.NewString("a"), *env.NewString("b")}},
		{name: "ftp-connection//Retrieve", args: []env.Object{*env.NewString("f")}},
		{name: "ftp-connection//Store", args: []env.Object{*env.NewString("f"), *env.NewString("data")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := newTestProgramState()
			wrong := *env.NewNative(ps.Idx, 42, "not-ftp")
			args := append([]env.Object{wrong}, tc.args...)
			res := callIOTestBuiltin(t, tc.name, ps, args...)
			if _, ok := res.(*env.Error); !ok {
				t.Fatalf("expected error, got %T", res)
			}
		})
	}
}

func TestUnixConnectionOperationsRejectWrongNative(t *testing.T) {
	cases := []struct {
		name string
		args []env.Object
	}{
		{name: "unix-connection//Write", args: []env.Object{*env.NewString("data")}},
		{name: "unix-connection//Read"},
		{name: "unix-connection//Close"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ps := newTestProgramState()
			wrong := *env.NewNative(ps.Idx, 42, "not-unix")
			args := append([]env.Object{wrong}, tc.args...)
			res := callIOTestBuiltin(t, tc.name, ps, args...)
			if _, ok := res.(*env.Error); !ok {
				t.Fatalf("expected error, got %T", res)
			}
		})
	}
}

func TestHTTPRequestHeaderRejectsWrongNative(t *testing.T) {
	ps := newTestProgramState()
	wrong := *env.NewNative(ps.Idx, 42, "not-request")
	header := *env.NewWord(ps.Idx.IndexWord("X-Test"))
	res := callIOTestBuiltin(t, "https-request//Header!", ps, wrong, header, *env.NewString("value"))
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected error, got %T", res)
	}
}

func TestHTTPResponseCloseBodyWorksForBothResponseKinds(t *testing.T) {
	for _, name := range []string{"https-response//Close-body!", "http-response//Close-body!"} {
		t.Run(name, func(t *testing.T) {
			body := &trackingBody{reader: strings.NewReader("x")}
			ps := newTestProgramState()
			response := *env.NewNative(ps.Idx, &http.Response{Body: body}, "response")
			res := callIOTestBuiltin(t, name, ps, response)
			if res == nil || ps.FailureFlag {
				t.Fatalf("%s failed: %v", name, res)
			}
			if !body.closed {
				t.Fatalf("%s did not close the body", name)
			}
		})
	}
}

func TestEmailSendFailsWithoutProfile(t *testing.T) {
	ps := newTestProgramState()
	res := callIOTestBuiltin(t, "email//Send", ps, *env.NewEmail("to@example.test"), *env.NewString("hello"))
	if _, ok := res.(*env.Error); !ok {
		t.Fatalf("expected missing-profile error, got %T", res)
	}
}

func TestWriterCloseDoesNotCloseStandardStreams(t *testing.T) {
	ps := newTestProgramState()
	stdout := *env.NewNative(ps.Idx, os.Stdout, "writer")
	res := callIOTestBuiltin(t, "writer//Close", ps, stdout)
	if res == nil || ps.FailureFlag {
		t.Fatalf("writer//Close on stdout failed: %v", res)
	}
	if _, err := os.Stdout.Write([]byte{}); err != nil {
		t.Fatalf("stdout was closed: %v", err)
	}
}
