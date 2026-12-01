package loader

import (
	"testing"

	"github.com/refaktor/rye/env"
)

// Note: inputs have NO outer braces; LoadStringNoPEG wraps them.

func TestLoaderNoPEGURI(t *testing.T) {
	t.Run("URI parsing", func(t *testing.T) {
		input := `http://example.com`
		t.Logf("Testing input: %s", input)
		result, _ := LoadStringNoPEG(input, false)
		t.Logf("Result type: %T", result)

		block, ok := result.(env.Block)
		if !ok {
			t.Errorf("Expected result to be a Block, got %T", result)
			return
		}
		if block.Series.Len() != 1 {
			t.Errorf("Expected block to contain 1 item, got %d", block.Series.Len())
			return
		}
		uri, ok := block.Series.Get(0).(env.Uri)
		if !ok {
			t.Errorf("Expected item to be a URI, got %T", block.Series.Get(0))
			return
		}
		// uri.Path is the part after ://
		if uri.Path != "example.com" {
			t.Errorf("Expected URI path to be 'example.com', got '%s'", uri.Path)
		}
	})

	t.Run("URI with parenthesized host parameters", func(t *testing.T) {
		input := `mysql://invfoxsi@tcp(127.0.0.1)/invfoxsi`
		result, _ := LoadStringNoPEG(input, false)

		block, ok := result.(env.Block)
		if !ok || block.Series.Len() != 1 {
			t.Fatalf("expected one block item, got %T %v", result, result)
		}
		uri, ok := block.Series.Get(0).(env.Uri)
		if !ok {
			t.Fatalf("expected item to be a URI, got %T", block.Series.Get(0))
		}
		if got, want := uri.Path, `invfoxsi@tcp(127.0.0.1)/invfoxsi`; got != want {
			t.Errorf("URI path = %q, want %q", got, want)
		}
	})

	t.Run("URI with bracketed IPv6 host", func(t *testing.T) {
		input := `http://[::1]:8080/path`
		result, _ := LoadStringNoPEG(input, false)

		block, ok := result.(env.Block)
		if !ok || block.Series.Len() != 1 {
			t.Fatalf("expected one block item, got %T %v", result, result)
		}
		uri, ok := block.Series.Get(0).(env.Uri)
		if !ok {
			t.Fatalf("expected item to be a URI, got %T", block.Series.Get(0))
		}
		if got, want := uri.Path, `[::1]:8080/path`; got != want {
			t.Errorf("URI path = %q, want %q", got, want)
		}
	})

	t.Run("URI stops at unmatched closing delimiter", func(t *testing.T) {
		lex := NewLexer(`(mysql://invfoxsi@tcp(127.0.0.1)/invfoxsi)`)
		if tok := lex.NextToken(); tok.Type != NPEG_TOKEN_GROUP_START {
			t.Fatalf("first token = %v, want group start", tok)
		}
		tok := lex.NextToken()
		if tok.Type != NPEG_TOKEN_URI {
			t.Fatalf("second token = %v, want URI", tok)
		}
		if got, want := tok.Value, `mysql://invfoxsi@tcp(127.0.0.1)/invfoxsi`; got != want {
			t.Errorf("URI token = %q, want %q", got, want)
		}
		if next := lex.NextToken(); next.Type != NPEG_TOKEN_GROUP_END {
			t.Errorf("token after URI = %v, want group end", next)
		}
	})

	t.Run("Word followed by URI", func(t *testing.T) {
		input := `word http://example.com`
		t.Logf("Testing input: %s", input)
		result, _ := LoadStringNoPEG(input, false)

		block, ok := result.(env.Block)
		if !ok {
			t.Errorf("Expected result to be a Block, got %T", result)
			return
		}
		if block.Series.Len() != 2 {
			t.Errorf("Expected block to contain 2 items, got %d", block.Series.Len())
			return
		}
		uri, ok := block.Series.Get(1).(env.Uri)
		if !ok {
			t.Errorf("Expected second item to be a URI, got %T", block.Series.Get(1))
			return
		}
		if uri.Path != "example.com" {
			t.Errorf("Expected URI path to be 'example.com', got '%s'", uri.Path)
		}
	})
}
