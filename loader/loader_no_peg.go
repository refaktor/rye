// loader_no_peg.go
package loader

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/util"
)

// processHexEscapesNoPeg handles \xHH escape sequences in strings
func processHexEscapesNoPeg(s string) string {
	var result strings.Builder
	i := 0
	for i < len(s) {
		if i+3 < len(s) && s[i] == '\\' && s[i+1] == 'x' {
			// Try to parse two hex digits
			hexStr := s[i+2 : i+4]
			if val, err := strconv.ParseUint(hexStr, 16, 8); err == nil {
				result.WriteByte(byte(val))
				i += 4
				continue
			}
		}
		result.WriteByte(s[i])
		i++
	}
	return result.String()
}

// unescapeStringContent processes each escape exactly once. In particular,
// \\ followed by t must remain a literal backslash and t, not become a tab.
func unescapeStringContent(str string) string {
	var result strings.Builder
	for i := 0; i < len(str); i++ {
		if str[i] != '\\' || i+1 == len(str) {
			result.WriteByte(str[i])
			continue
		}
		i++
		switch str[i] {
		case '\\':
			result.WriteByte('\\')
		case '"':
			result.WriteByte('"')
		case 'n':
			result.WriteByte('\n')
		case 'r':
			result.WriteByte('\r')
		case 't':
			result.WriteByte('\t')
		case 'e':
			result.WriteByte('\x1b')
		case 'x':
			if i+2 < len(str) {
				if b, err := strconv.ParseUint(str[i+1:i+3], 16, 8); err == nil {
					result.WriteByte(byte(b))
					i += 2
					break
				}
			}
			result.WriteString(`\x`)
		default:
			result.WriteByte('\\')
			result.WriteByte(str[i])
		}
	}
	return result.String()
}

// splitDataPathValue splits a data-path token value into its segments on '.',
// but does not split inside quoted string segments.
func splitDataPathValue(value string) []string {
	var parts []string
	start := 0
	var quote byte
	for i := 0; i < len(value); i++ {
		c := value[i]
		if quote != 0 {
			if c == '\\' {
				i++ // skip escaped character
				continue
			}
			if c == quote {
				quote = 0
			}
			continue
		}
		if c == '"' || c == '`' {
			quote = c
			continue
		}
		if c == '.' {
			parts = append(parts, value[start:i])
			start = i + 1
		}
	}
	parts = append(parts, value[start:])
	return parts
}

// Token types for the non-PEG parser
const (
	NPEG_TOKEN_NONE = iota
	NPEG_TOKEN_WORD
	NPEG_TOKEN_SETWORD
	NPEG_TOKEN_LSETWORD
	NPEG_TOKEN_MODWORD
	NPEG_TOKEN_LMODWORD
	NPEG_TOKEN_GETWORD
	NPEG_TOKEN_OPWORD
	NPEG_TOKEN_DOTWORD
	NPEG_TOKEN_PIPEWORD
	NPEG_TOKEN_ONECHARPIPE
	NPEG_TOKEN_TAGWORD
	NPEG_TOKEN_KINDWORD
	NPEG_TOKEN_XWORD
	NPEG_TOKEN_EXWORD
	NPEG_TOKEN_GENWORD
	NPEG_TOKEN_NUMBER
	NPEG_TOKEN_DECIMAL
	NPEG_TOKEN_STRING
	NPEG_TOKEN_URI
	NPEG_TOKEN_EMAIL
	NPEG_TOKEN_FPATH
	NPEG_TOKEN_CPATH
	NPEG_TOKEN_OPCPATH
	NPEG_TOKEN_PIPECPATH
	NPEG_TOKEN_GETCPATH
	NPEG_TOKEN_DATAPATH
	NPEG_TOKEN_BLOCK_START
	NPEG_TOKEN_BLOCK_END
	NPEG_TOKEN_BBLOCK_START
	NPEG_TOKEN_BBLOCK_END
	NPEG_TOKEN_OPBBLOCK_START
	NPEG_TOKEN_LIST_BLOCK_START
	NPEG_TOKEN_LIST_BBLOCK_START
	NPEG_TOKEN_DICT_BLOCK_START
	NPEG_TOKEN_DICT_BBLOCK_START
	NPEG_TOKEN_GROUP_START
	NPEG_TOKEN_GROUP_END
	NPEG_TOKEN_OPGROUP_START
	NPEG_TOKEN_OPBLOCK_START
	NPEG_TOKEN_COMMA
	NPEG_TOKEN_VOID
	NPEG_TOKEN_COMMENT
	NPEG_TOKEN_SPACE
	NPEG_TOKEN_LOCATION_NODE
	NPEG_TOKEN_FLAGWORD
	NPEG_TOKEN_EOF
	NPEG_TOKEN_ERROR
)

const (
	ERR_NONE = iota
	ERR_UNKNOWN
	ERR_SPACING_OP
	ERR_SPACING_BLK
	ERR_SPACING_OTHR
)

// NoPEGToken represents a lexical token
type NoPEGToken struct {
	Type  int
	Value string
	Line  int
	Col   int
	Err   int
}

// Lexer tokenizes input string character by character
type Lexer struct {
	input      string
	pos        int
	readPos    int
	ch         byte
	line       int
	col        int
	startLine  int
	startCol   int
	tokenStart int
	// For LocationNode injection
	injectLocationNodes bool
	scriptPath          string
	lastNewlinePos      int
	pendingLocationNode *NoPEGToken
}

// NewLexer creates a new lexer
func NewLexer(input string) *Lexer {
	l := &Lexer{
		input: input,
		line:  1,
		col:   0,
	}
	// Initialize by reading the first character
	if len(input) > 0 {
		l.ch = input[0]
		l.readPos = 1
	}
	return l
}

// NewLexerWithLocationNodes creates a new lexer that injects LocationNodes at newlines
func NewLexerWithLocationNodes(input string, scriptPath string) *Lexer {
	l := &Lexer{
		input:               input,
		line:                1,
		col:                 0,
		injectLocationNodes: true,
		scriptPath:          scriptPath,
		lastNewlinePos:      0,
	}
	// Initialize by reading the first character
	if len(input) > 0 {
		l.ch = input[0]
		l.readPos = 1
	}
	return l
}

// NoPEGParser parses tokens into Rye values
type NoPEGParser struct {
	l            *Lexer
	currentToken NoPEGToken
	peekToken    NoPEGToken
	errors       []string
	wordIndex    *env.Idxs
}

// readChar reads the next character
func (l *Lexer) readChar() {
	if l.readPos >= len(l.input) {
		l.ch = 0
	} else {
		l.ch = l.input[l.readPos]
	}
	l.pos = l.readPos
	l.readPos++
	l.col++

	if l.ch == '\n' {
		l.line++
		l.col = 0
	}
}

// peekChar returns the next character without advancing
func (l *Lexer) peekChar() byte {
	if l.readPos >= len(l.input) {
		return 0
	}
	return l.input[l.readPos]
}

func (l *Lexer) peekCharOffs(offs int) byte {
	if l.readPos+offs >= len(l.input) {
		return 0
	}
	return l.input[l.readPos+offs]
}

// skipWhitespace skips whitespace characters
func (l *Lexer) skipWhitespace() {
	for l.ch == ' ' || l.ch == '\t' || l.ch == '\n' || l.ch == '\r' {
		// If we're injecting location nodes and we hit a newline, prepare a location node
		if l.injectLocationNodes && l.ch == '\n' && l.pendingLocationNode == nil {
			// Extract the source line that just ended
			sourceLine := l.extractSourceLine(l.lastNewlinePos, l.pos)
			l.pendingLocationNode = &NoPEGToken{
				Type:  NPEG_TOKEN_LOCATION_NODE,
				Value: sourceLine,
				Line:  l.line,
				Col:   1, // Location nodes are placed at the beginning of lines
			}
			l.lastNewlinePos = l.pos + 1 // Update position for next line
		}
		l.readChar()
		if l.pendingLocationNode != nil {
			return // Emit this line before scanning the next one.
		}
	}
}

// makeToken creates a token with the current position information
func (l *Lexer) makeToken(tokenType int, value string) NoPEGToken {
	return NoPEGToken{
		Type:  tokenType,
		Value: value,
		Line:  l.startLine,
		Col:   l.startCol,
	}
}

func (l *Lexer) makeTokenErr(tokenType int, value string, err int) NoPEGToken {
	return NoPEGToken{
		Type:  tokenType,
		Value: value,
		Line:  l.startLine,
		Col:   l.startCol,
		Err:   err,
	}
}

// startToken marks the beginning of a token
func (l *Lexer) startToken() {
	l.startLine = l.line
	l.startCol = l.col
	l.tokenStart = l.pos
}

// extractSourceLine extracts the source line between two positions
func (l *Lexer) extractSourceLine(start, end int) string {
	if start < 0 {
		start = 0
	}
	if end > len(l.input) {
		end = len(l.input)
	}
	if start >= end {
		return ""
	}
	line := l.input[start:end]
	// Remove the newline character if present
	if len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r') {
		line = line[:len(line)-1]
	}
	return line
}

// NextToken returns the next token from the input
func (l *Lexer) NextToken() NoPEGToken {

	// fmt.Println("NEXT TOKEN ENTER -->")
	// fmt.Println(l.pos)

	// Check if we have a pending LocationNode to return
	if l.pendingLocationNode != nil {
		token := *l.pendingLocationNode
		l.pendingLocationNode = nil
		return token
	}

	l.skipWhitespace()
	if l.pendingLocationNode != nil {
		token := *l.pendingLocationNode
		l.pendingLocationNode = nil
		return token
	}

	if l.ch == 0 {
		// Before EOF, check if we need to inject a final LocationNode for the last line
		if l.injectLocationNodes && l.lastNewlinePos < len(l.input) {
			sourceLine := l.extractSourceLine(l.lastNewlinePos, len(l.input))
			if sourceLine != "" {
				l.lastNewlinePos = len(l.input) // Prevent duplicate
				return l.makeToken(NPEG_TOKEN_LOCATION_NODE, sourceLine)
			}
		}
		return l.makeToken(NPEG_TOKEN_EOF, "")
	}

	l.startToken()

	switch l.ch {
	case '{':
		return l.readOneCharToken(NPEG_TOKEN_BLOCK_START, ERR_SPACING_BLK)
	case '}':
		return l.readOneCharToken(NPEG_TOKEN_BLOCK_END, ERR_SPACING_BLK)
	case '[':
		return l.readOneCharToken(NPEG_TOKEN_BBLOCK_START, ERR_SPACING_BLK)
	case ']':
		return l.readOneCharToken(NPEG_TOKEN_BBLOCK_END, ERR_SPACING_BLK)
	case '(':
		return l.readOneCharToken(NPEG_TOKEN_GROUP_START, ERR_SPACING_BLK)
	case ')':
		return l.readOneCharToken(NPEG_TOKEN_GROUP_END, ERR_SPACING_BLK)
	case ',':
		return l.readOneCharToken(NPEG_TOKEN_COMMA, ERR_SPACING_OTHR)
	case '_':
		if isTokenBoundary(l.peekChar()) {
			l.readChar()
			return l.makeToken(NPEG_TOKEN_VOID, "_")
		}
		return l.readWord()
	case '"', '`':
		return l.readString()
	case ':':
		nch := l.peekChar()
		if nch == ':' {
			l.readChar()
			return l.readLModWord()
		}
		return l.readLSetWord()
	case '?':
		return l.readGetWord()
	case '.', '+', '*', '/', '!': // taken for other tokens also - <
		// Special handling for ".[ ]" (OPBBLOCK) pattern
		if l.ch == '.' && l.peekChar() == '[' {
			l.readChar() // Skip '.'
			l.readChar() // Skip '['
			return l.makeToken(NPEG_TOKEN_OPBBLOCK_START, ".[")
		}
		// Special handling for ".( )" (OPGROUP) pattern
		if l.ch == '.' && l.peekChar() == '(' {
			l.readChar() // Skip '.'
			l.readChar() // Skip '('
			return l.makeToken(NPEG_TOKEN_OPGROUP_START, ".(")
		}
		// Special handling for ".{ }" (OPBLOCK) pattern
		if l.ch == '.' && l.peekChar() == '{' {
			l.readChar() // Skip '.'
			l.readChar() // Skip '{'
			return l.makeToken(NPEG_TOKEN_OPBLOCK_START, ".{")
		}
		// Special handling for "//" operator
		if l.ch == '/' && l.peekChar() == '/' && isTokenBoundary(l.peekCharOffs(1)) {
			l.readChar() // Skip first '/'
			l.readChar() // Skip second '/'
			return l.makeToken(NPEG_TOKEN_OPWORD, "//")
		}
		return l.readOpWord()
	case '|':
		return l.readPipeWord()
	case '\'':
		return l.readTagWord()
	case '<':
		pch := l.peekChar()
		if isTokenBoundary(pch) || pch == '-' || pch == '~' || pch == '=' || pch == '<' || pch == '>' {
			return l.readOpWord()
			// l.readChar()
			// return l.makeToken(NPEG_TOKEN_OPWORD, "<")
		}
		return l.readXWord()
	case '%':
		if isTokenBoundary(l.peekChar()) {
			l.readChar()
			return l.makeToken(NPEG_TOKEN_OPWORD, "%")
		}
		return l.readFPath()
	case ';':
		return l.readComment()
	case '~':
		pch := l.peekChar()
		if pch == '(' {
			// ~( is a kindword, even though '(' is normally a token boundary.
			return l.readKindWord()
		} else if isTokenBoundary(pch) {
			l.readChar()
			return l.makeToken(NPEG_TOKEN_OPWORD, "~")
		} else {
			// ~word is an op-word (same role as the older <word> x-word form).
			return l.readOpWord()
		}
	case '=':
		pch := l.peekChar()
		if isTokenBoundary(pch) {
			l.readChar()
			return l.makeToken(NPEG_TOKEN_OPWORD, "=")
		} else if pch == '>' || pch == '=' {
			// => and == are opwords
			return l.readOpWord()
		} else {
			return l.readPipeWord()
		}
	case '>':
		pch := l.peekChar()
		if isTokenBoundary(pch) || pch == '=' || pch == '>' {
			return l.readOpWord()
		} else {
			return l.readPipeWord()
		}
	case '@':
		// Check if it's a cpath (@/word or @/@/word)
		if l.peekChar() == '/' {
			l.readChar() // Skip '@'
			l.readChar() // Skip '/'

			// Read the rest of the path (can have multiple parts like @/one/two or @/@/word)
			for isWordCharacter(l.ch) || l.ch == '/' || l.ch == '@' {
				l.readChar()
			}

			// Ensure the token is followed by whitespace
			if !isTokenBoundary(l.ch) {
				invalidChar := l.ch
				tokenValue := l.input[l.tokenStart:l.pos]
				errMsg := fmt.Sprintf("Missing space after cpath '%s'. Found '%c' immediately after. Cpaths must be followed by whitespace.", tokenValue, invalidChar)
				return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
			}

			return l.makeToken(NPEG_TOKEN_CPATH, l.input[l.tokenStart:l.pos])
		}
		// Just '@' by itself is an opword
		l.readChar()
		if isTokenBoundary(l.ch) {
			return l.makeToken(NPEG_TOKEN_OPWORD, "@")
		}
		// If followed by other characters without whitespace, it's an error
		invalidChar := l.ch
		errMsg := fmt.Sprintf("Missing space after '@'. Found '%c' immediately after. '@' must be followed by whitespace or '/'.", invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	case '-':
		if isDigit(l.peekChar()) {
			// fmt.Println("***0")
			return l.readNumber()
		} else {
			pch := l.peekChar()
			// fmt.Println("***1")
			if pch == '-' {
				// Could be a long flag (--verbose), -- operator, or a multi-char op like -->
				third := l.peekCharOffs(1)
				if isTokenBoundary(third) {
					// -- followed by whitespace/EOF is the -- operator
					return l.readOpWord()
				}
				// If the third char is not a letter, it's not a valid flag (e.g. -->)
				// Route to readOpWord which will validate the operator combination
				if !isLetter(third) {
					return l.readOpWord()
				}
				return l.readFlagword()
			} else if pch == '>' {
				// -> is an opword
				return l.readOpWord()
			} else if isLetter(pch) {
				// Could be a short flag (-v)
				return l.readFlagword()
			} else if isTokenBoundary(pch) {
				l.readChar()
				// fmt.Println("***2")
				return l.makeToken(NPEG_TOKEN_OPWORD, "-")
			} else {
				// fmt.Println("***3")
				// return l.readOpWord()
				return l.readPipeWord()
			}
		}
	default:
		if isDigit(l.ch) {
			return l.readNumber()
		} else if isLetter(l.ch) {
			// Uppercase L and D are reserved collection prefixes; lowercase l and d
			// remain ordinary words before a standalone delimiter.
			if l.ch == 'L' && l.peekChar() == '{' {
				l.readChar() // Skip 'L'
				l.readChar() // Skip '{'
				return l.makeToken(NPEG_TOKEN_LIST_BLOCK_START, "L{")
			}
			if l.ch == 'L' && l.peekChar() == '[' {
				l.readChar() // Skip 'L'
				l.readChar() // Skip '['
				return l.makeToken(NPEG_TOKEN_LIST_BBLOCK_START, "L[")
			}
			if l.ch == 'D' && l.peekChar() == '{' {
				l.readChar() // Skip 'D'
				l.readChar() // Skip '{'
				return l.makeToken(NPEG_TOKEN_DICT_BLOCK_START, "D{")
			}
			if l.ch == 'D' && l.peekChar() == '[' {
				l.readChar() // Skip 'D'
				l.readChar() // Skip '['
				return l.makeToken(NPEG_TOKEN_DICT_BBLOCK_START, "D[")
			}
			// Try to parse as word or special type
			word := l.readWord()

			// Check if it's a set-word (word:)
			if word.Type == NPEG_TOKEN_WORD && l.ch == ':' {
				if l.peekChar() == ':' { // word::
					if isTokenBoundary(l.peekCharOffs(1)) {
						l.readChar()
						l.readChar()
						return l.makeToken(NPEG_TOKEN_MODWORD, l.input[l.tokenStart:l.pos])
					}
				}
				if isTokenBoundary(l.peekChar()) {
					l.readChar()
					return l.makeToken(NPEG_TOKEN_SETWORD, l.input[l.tokenStart:l.pos])
				}
			}

			// Check if it's a URI (word://)
			if word.Type == NPEG_TOKEN_WORD && l.ch == ':' && l.peekChar() == '/' && l.peekCharOffs(1) == '/' {
				l.readChar() // :
				l.readChar() // /
				l.readChar() // /

				return l.readURI()
			}

			if word.Type == NPEG_TOKEN_WORD && l.ch == '@' {
				// Read the rest of the URI
				for l.ch != 0 && !isTokenBoundary(l.ch) {
					l.readChar()
				}

				return l.makeToken(NPEG_TOKEN_EMAIL, l.input[l.tokenStart:l.pos])

			}

			// Check if it's a context path (word/word or word/word/word...)
			if word.Type == NPEG_TOKEN_WORD && l.ch == '/' {
				l.readChar()

				// Read the rest of the path (can have multiple parts like one/two/three,
				// and @ for parent-context navigation like word/@/word)
				for isWordCharacter(l.ch) || l.ch == '/' || l.ch == '@' {
					l.readChar()
				}

				return l.makeToken(NPEG_TOKEN_CPATH, l.input[l.tokenStart:l.pos])
			}

			// Check if it's a data path (word.seg.seg... e.g. person.0."age")
			if word.Type == NPEG_TOKEN_WORD && l.ch == '.' && isDataPathSegmentStart(l.peekChar()) {
				return l.readDataPath()
			}

			return word
		}

		// Unknown character - report error instead of silently ignoring
		invalidChar := l.ch
		l.readChar()
		errMsg := fmt.Sprintf("Unrecognized character '%c' (0x%02x) at line %d, column %d. This character cannot start a valid token.", invalidChar, invalidChar, l.startLine, l.startCol)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
	}
}

// isLetter checks if a character is a letter
func isLetter(ch byte) bool {
	return 'a' <= ch && ch <= 'z' || 'A' <= ch && ch <= 'Z' || ch == '_' || ch == '^' || ch == '`'
}

// isDigit checks if a character is a digit
func isDigit(ch byte) bool {
	return '0' <= ch && ch <= '9'
}

// isWordCharacter checks if a character can be part of a word
// Note: '.' is intentionally excluded. It is the data-path separator
// (word.0."key") and the dotword prefix (.word), so it cannot appear
// inside regular words.
func isWordCharacter(ch byte) bool {
	return isLetter(ch) || isDigit(ch) || ch == '-' || ch == '+' ||
		ch == '!' || ch == '*' || ch == '%' || ch == '>' || ch == '<' || ch == '\\' || ch == '?' || ch == '=' || ch == '_'
}

// isWhitespaceCh checks if a character is whitespace
func isWhitespaceCh(ch byte) bool {
	return ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r'
}

// isWhitespaceOrEOF checks if a character is whitespace or end of input
// This is a local helper to avoid conflicts with the isWhitespace function in loader.go
func isWhitespaceOrEOF(ch byte) bool {
	return isWhitespaceCh(ch) || ch == 0
}

// isStandaloneDelimiter checks the seven characters that separate tokens without spaces.
func isStandaloneDelimiter(ch byte) bool {
	return ch == '{' || ch == '}' || ch == '[' || ch == ']' ||
		ch == '(' || ch == ')' || ch == ','
}

// isTokenBoundary includes whitespace, EOF and the space-independent delimiters.
func isTokenBoundary(ch byte) bool {
	return isWhitespaceOrEOF(ch) || isStandaloneDelimiter(ch)
}

// readURI consumes a URI after its "://" prefix. Parentheses and square
// brackets are valid URI characters, so scan them as balanced pairs. An
// unmatched closing delimiter belongs to the surrounding Rye expression.
func (l *Lexer) readURI() NoPEGToken {
	closing := make([]byte, 0, 2)
	for l.ch != 0 && !isWhitespaceCh(l.ch) {
		switch l.ch {
		case '(':
			closing = append(closing, ')')
			l.readChar()
		case '[':
			closing = append(closing, ']')
			l.readChar()
		case ')', ']':
			if len(closing) == 0 || closing[len(closing)-1] != l.ch {
				return l.makeToken(NPEG_TOKEN_URI, l.input[l.tokenStart:l.pos])
			}
			closing = closing[:len(closing)-1]
			l.readChar()
		case '{', '}', ',':
			if len(closing) == 0 {
				return l.makeToken(NPEG_TOKEN_URI, l.input[l.tokenStart:l.pos])
			}
			l.readChar()
		default:
			l.readChar()
		}
	}
	return l.makeToken(NPEG_TOKEN_URI, l.input[l.tokenStart:l.pos])
}

// isSpecialChar checks if a character is a special character that should be treated as a separate token
func isSpecialChar(ch byte) bool {
	return ch == '{' || ch == '}' || ch == '[' || ch == ']' || ch == '(' || ch == ')' ||
		ch == ',' || ch == '+' || ch == '-' || ch == '*' || ch == '/' || ch == '.' ||
		ch == '>' || ch == '<' || ch == '|' || ch == '\\' || ch == ':' || ch == '?' ||
		ch == '~' || ch == '%' || ch == ';' || ch == '@'
}

// isOpStartChar checks if a character can start an operator token
func isOpStartChar(ch byte) bool {
	return ch == '+' || ch == '-' || ch == '*' || ch == '/' ||
		ch == '>' || ch == '<' || ch == '=' || ch == '!' ||
		ch == '?' || ch == '%' || ch == '~' || ch == '.' || ch == '@'
}

// validMultiCharOps defines the set of valid multi-character operators
var validMultiCharOps = map[string]bool{
	// Comparison operators
	"!=": true, "==": true, "<=": true, ">=": true, "<>": true,
	// Shift/arrow operators
	"<<": true, ">>": true, "->": true, "<-": true, "=>": true,
	// Tilde arrows
	"<~": true, "~>": true,
	// Range/increment operators
	"..": true, "++": true, "--": true,
	// Division
	"//": true,
	// Long arrows
	"-->": true, "<--": true,
	// Combined comparison
	"<=>": true,
}

// isValidOpWord checks if an operator word is valid
// Single char operators are always valid
// Multi-char operators must be in the validMultiCharOps map OR be a valid dotword/pipeword pattern
func isValidOpWord(tokenValue string) bool {
	// Single char is always valid
	if len(tokenValue) == 1 {
		return true
	}

	// Check if it's a known multi-char operator
	if validMultiCharOps[tokenValue] {
		return true
	}

	// Dotwords (.word) are valid - they start with . followed by word chars
	if tokenValue[0] == '.' {
		// Check if rest is a valid word (letters, digits, hyphens)
		rest := tokenValue[1:]
		if len(rest) > 0 {
			// Single operator char after . is valid (.+, .*, etc.)
			if len(rest) == 1 && isOpStartChar(rest[0]) {
				return true
			}
			// Multi-char operator after . is valid (.++, .--, .==, etc.)
			if validMultiCharOps[rest] {
				return true
			}
			// Word after . is valid (.add, .upper, etc.)
			if isLetter(rest[0]) || rest[0] == '-' {
				return true
			}
		}
		return false
	}

	// Check if it's a word-like operator (contains letters)
	hasLetter := false
	for i := 0; i < len(tokenValue); i++ {
		if isLetter(tokenValue[i]) {
			hasLetter = true
			break
		}
	}
	if hasLetter {
		return true
	}

	// Pure symbol combinations longer than 2 chars are suspicious
	// unless they're in the valid list
	if len(tokenValue) > 2 {
		return false
	}

	// Two-char symbol combinations not in the list are invalid
	return false
}

func (l *Lexer) readOneCharToken(tokenType int, _ int) NoPEGToken {
	l.readChar()
	return l.makeToken(tokenType, "")
}

// readWord reads a word token
func (l *Lexer) readWord() NoPEGToken {
	for isWordCharacter(l.ch) {
		l.readChar()
	}

	// Consume a trailing '/' as part of the word when it's not followed by a word character
	// (e.g. _/ should be a single WORD, not split into _ followed by /)
	// Except when followed by '@': word/@/word is a context path with parent navigation,
	// so the '/' must be left for the cpath detection in the caller.
	if l.ch == '/' && !isWordCharacter(l.peekChar()) && l.peekChar() != '@' {
		l.readChar()
	}

	// Ensure the word is followed by a token delimiter or a valid word terminator.
	// The seven standalone delimiters end words even when no space follows.
	// '.' is also a valid terminator here: the caller detects data-paths (word.seg.seg).
	if !isTokenBoundary(l.ch) && l.ch != ':' && l.ch != '@' && l.ch != '/' && l.ch != '.' {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after word '%s'. Found '%c' immediately after. Words must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_WORD, l.input[l.tokenStart:l.pos])
}

// isDataPathSegmentStart checks if a character can start a data-path segment
// that follows a '.' separator. Valid segments are:
//   - words (word keys):     person.name
//   - integers (indexes):    person.0  (also negative: person.-1)
//   - strings (string keys): person."name"
func isDataPathSegmentStart(ch byte) bool {
	return isLetter(ch) || isDigit(ch) || ch == '-' || ch == '"' || ch == '`'
}

// readDataPathStringSegment advances past a quoted string segment inside a
// data-path. It is called with l.ch at the opening quote. It handles escape
// sequences like readString, but does not enforce trailing whitespace.
// It returns "" on success, or an error message.
func (l *Lexer) readDataPathStringSegment() string {
	delimiter := l.ch
	multiline := delimiter == '`'
	l.readChar() // Skip opening quote

	for l.ch != 0 && l.ch != delimiter {
		// Handle escape sequences properly
		if l.ch == '\\' {
			l.readChar()
			if l.ch != 0 {
				l.readChar()
			}
		} else {
			if !multiline && (l.ch == '\n' || l.ch == '\r') {
				return fmt.Sprintf("Unescaped newline in double-quoted string starting at line %d, column %d. Use backtick-delimited strings for multiline content, or escape newlines as \\n.", l.startLine, l.startCol)
			}
			l.readChar()
		}
	}

	if l.ch == delimiter {
		l.readChar() // Skip closing quote
	} else {
		return fmt.Sprintf("Unterminated string starting at line %d, column %d. Missing closing quote ('%c').", l.startLine, l.startCol, delimiter)
	}

	return ""
}

// readDataPath reads the rest of a data-path token. It is called after the
// first word segment has been read, with l.ch at the first '.' separator.
// The full token value (including the leading word) is emitted as a single
// NPEG_TOKEN_DATAPATH token, which the parser then splits into segments.
func (l *Lexer) readDataPath() NoPEGToken {
	// Read segments separated by '.'
	for l.ch == '.' {
		l.readChar() // Skip '.'

		switch {
		case l.ch == '"' || l.ch == '`':
			// String segment
			if errMsg := l.readDataPathStringSegment(); errMsg != "" {
				return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
			}
		case isDigit(l.ch) || (l.ch == '-' && isDigit(l.peekChar())):
			// Integer segment (possibly negative)
			if l.ch == '-' {
				l.readChar()
			}
			for isDigit(l.ch) {
				l.readChar()
			}
		case isLetter(l.ch):
			// Word segment (literal word key)
			for isWordCharacter(l.ch) {
				l.readChar()
			}
		default:
			invalidChar := l.ch
			tokenValue := l.input[l.tokenStart:l.pos]
			errMsg := fmt.Sprintf("Invalid data path segment in '%s'. Found '%c' after '.'. Data path segments must be words, integers or strings.", tokenValue, invalidChar)
			return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
		}
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after data path '%s'. Found '%c' immediately after. Data paths must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_DATAPATH, l.input[l.tokenStart:l.pos])
}

// readString reads a string token.
// Backtick-delimited strings (`) may span multiple lines.
// Double-quote-delimited strings (") must not contain unescaped newlines.
func (l *Lexer) readString() NoPEGToken {
	delimiter := l.ch
	multiline := delimiter == '`'
	l.readChar() // Skip opening quote

	for l.ch != 0 && l.ch != delimiter {
		// Handle escape sequences properly
		if l.ch == '\\' {
			// Skip the backslash
			l.readChar()
			// Skip the escaped character (if any)
			if l.ch != 0 {
				l.readChar()
			}
		} else {
			// For double-quoted strings, an unescaped newline is an error
			if !multiline && (l.ch == '\n' || l.ch == '\r') {
				errMsg := fmt.Sprintf("Unescaped newline in double-quoted string starting at line %d, column %d. Use backtick-delimited strings for multiline content, or escape newlines as \\n.", l.startLine, l.startCol)
				return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
			}
			l.readChar()
		}
	}

	if l.ch == delimiter {
		l.readChar() // Skip closing quote
	} else {
		// Unterminated string - reached EOF without finding closing quote
		errMsg := fmt.Sprintf("Unterminated string starting at line %d, column %d. Missing closing quote ('%c').", l.startLine, l.startCol, delimiter)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
	}

	// Ensure the string is followed by a token delimiter
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		errMsg := fmt.Sprintf("Missing space after string. Found '%c' immediately after the closing quote. Strings must be followed by whitespace.", invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_STRING, l.input[l.tokenStart:l.pos])
}

// readNumber reads a number or decimal token
func (l *Lexer) readNumber() NoPEGToken {
	// Handle negative sign
	if l.ch == '-' {
		l.readChar()
	}

	// Read integer part
	for isDigit(l.ch) {
		l.readChar()
	}

	// fmt.Println(l.pos)
	// fmt.Println(l.col)

	// Check for decimal point
	if l.ch == '.' && isDigit(l.peekChar()) {
		l.readChar() // Skip decimal point

		// Read decimal part
		for isDigit(l.ch) {
			l.readChar()
		}

		// Ensure the decimal is followed by a token delimiter
		if !isTokenBoundary(l.ch) {
			invalidChar := l.ch
			decimalValue := l.input[l.tokenStart:l.pos]
			errMsg := fmt.Sprintf("Missing space after decimal number '%s'. Found '%c' immediately after. Numbers must be followed by whitespace.", decimalValue, invalidChar)
			return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
		}

		return l.makeToken(NPEG_TOKEN_DECIMAL, l.input[l.tokenStart:l.pos])
	}

	// Ensure the number is followed by a token delimiter
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		numberValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after number '%s'. Found '%c' immediately after. Numbers must be followed by whitespace.", numberValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_NUMBER, l.input[l.tokenStart:l.pos])
}

func determineLexerError(ch byte) int {
	switch ch {
	case '+', '-', '/', '*', '%':
		return ERR_SPACING_OP
	case '}', ']', ')', '{', '[', '(':
		return ERR_SPACING_BLK
	}
	return ERR_SPACING_OTHR
}

// readComment reads a comment token
func (l *Lexer) readComment() NoPEGToken {
	l.readChar() // Skip semicolon

	// Read until end of line or end of input
	for l.ch != 0 && l.ch != '\n' {
		l.readChar()
	}

	return l.makeToken(NPEG_TOKEN_COMMENT, l.input[l.tokenStart:l.pos])
}

// Placeholder implementations for other token types
func (l *Lexer) readLSetWord() NoPEGToken {
	l.readChar() // Skip colon

	// Read the word part
	for isWordCharacter(l.ch) {
		l.readChar()
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after lset-word '%s'. Found '%c' immediately after. Lset-words (starting with ':') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_LSETWORD, l.input[l.tokenStart:l.pos])
}

// Placeholder implementations for other token types
func (l *Lexer) readLModWord() NoPEGToken {
	l.readChar() // Skip colon

	// Read the word part
	for isWordCharacter(l.ch) {
		l.readChar()
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after lmod-word '%s'. Found '%c' immediately after. Lmod-words (starting with '::') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_LMODWORD, l.input[l.tokenStart:l.pos])
}

func (l *Lexer) readGetWord() NoPEGToken {
	l.readChar() // Skip question mark

	cpath := false
	slashPos := -1

	// Read the word part
	for isWordCharacter(l.ch) || l.ch == '/' {
		// Check if it's a context path (word/word)
		if l.ch == '/' {
			slashPos = l.pos
		}

		l.readChar()
	}

	// Only treat as context path if there's content after the slash
	if slashPos >= 0 && slashPos < l.pos-1 {
		cpath = true
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after get-word '%s'. Found '%c' immediately after. Get-words (starting with '?') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	if cpath {
		return l.makeToken(NPEG_TOKEN_GETCPATH, l.input[l.tokenStart:l.pos])
	}

	return l.makeToken(NPEG_TOKEN_GETWORD, l.input[l.tokenStart:l.pos])
}

func (l *Lexer) readOpWord() NoPEGToken {
	firstChar := l.ch
	l.readChar() // Skip first character

	cpath := false
	hasWordChars := false // track word chars before first '/'

	// Read the word part
	// Note: '.' is included explicitly (even though it is not a word character)
	// so that multi-dot operators like '..' remain valid opwords.
	for isWordCharacter(l.ch) || l.ch == '/' || l.ch == '<' || l.ch == '~' || l.ch == '.' {
		// Check if it's a context path (word/word)
		// For dot-prefixed tokens: only set cpath if word chars appeared before the slash.
		// This ensures './' is a dotword (/ is an op-word), while '.ctx/word' is an opcpath.
		if l.ch == '/' {
			if firstChar != '.' || hasWordChars {
				cpath = true
			}
		}
		if isLetter(l.ch) || isDigit(l.ch) {
			hasWordChars = true
		}

		l.readChar()
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after op-word '%s'. Found '%c' immediately after. Op-words (operators) must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	if cpath {
		return l.makeToken(NPEG_TOKEN_OPCPATH, l.input[l.tokenStart:l.pos])
	}

	tokenValue := l.input[l.tokenStart:l.pos]

	// Validate operator combinations - reject invalid symbol sequences
	if !isValidOpWord(tokenValue) {
		errMsg := fmt.Sprintf("Invalid operator '%s'. Unrecognized operator combination. Valid multi-character operators include: !=, ==, <=, >=, <>, <<, >>, ->, <-, =>, .., ++, //", tokenValue)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
	}

	// Distinguish between dotword (.word) and opword (symbolic operators)
	// Dotword: starts with '.' followed by word characters (e.g., .add, .upper, .+, .*)
	// Opword: symbolic operators like +, -, *, /, >, <, =, etc. or just '.' alone
	if firstChar == '.' && len(tokenValue) > 1 {
		// Check if it's a dotword (. followed by any valid word character except '.')
		// This includes letters, digits, hyphen, and single-char operators
		secondChar := tokenValue[1]
		if secondChar != '.' {
			// . followed by anything other than another . is a dotword
			return l.makeToken(NPEG_TOKEN_DOTWORD, tokenValue)
		}
	}

	return l.makeToken(NPEG_TOKEN_OPWORD, tokenValue)
}

func (l *Lexer) readPipeWord() NoPEGToken {
	l.readChar() // Skip prefix character ('|', '=', '>')

	cpath := false
	slashPos := -1

	// Read the word part
	for isWordCharacter(l.ch) || l.ch == '/' || l.ch == '<' {
		if l.ch == '/' {
			slashPos = l.pos
		}

		l.readChar()
	}

	// Only treat as cpath if there's content after the last '/'
	// (e.g. |/ is a pipeword, |/foo is a pipecpath)
	if slashPos >= 0 && slashPos < l.pos-1 {
		cpath = true
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after pipe-word '%s'. Found '%c' immediately after. Pipe-words (starting with '|', '=', or '>') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	if cpath {
		return l.makeToken(NPEG_TOKEN_PIPECPATH, l.input[l.tokenStart:l.pos])
	}

	// For '|' prefix, tokenStart already points to '|', so value is correct.
	// For '~'/'='/'>' prefix, we need to skip the already-advanced prefix char;
	// l.input[l.tokenStart:l.pos] already includes it, and l.tokenStart+1 strips it
	// but we need the full token including the prefix. l.readChar() advanced l.pos
	// past the prefix, so l.input[l.tokenStart:l.pos] already has the prefix.
	// Since the main switch already positioned us with l.ch as the prefix,
	// and l.startToken() was called before the switch, l.tokenStart IS the prefix.
	// So l.input[l.tokenStart:l.pos] is the correct full token for all cases.
	return l.makeToken(NPEG_TOKEN_PIPEWORD, l.input[l.tokenStart:l.pos])

}

func (l *Lexer) readTagWord() NoPEGToken {
	l.readChar() // Skip single quote

	// This is temporary added A single quote followed by single quote ('' ) it curently loads as an empty string,
	// but it doesn't really makes sense except in some dialects ... but there supporting ' ' for string in general would make sense
	// but then we would need to find another character for a very common 'lit-word ... I don't have such character right now as it needs to
	// be a common character that is not yet taken by other meanings and sort of means quoted .. :/ .. .special quotes don't make sense because they
	// make this common type more dubious to write, as people don't distinguish that well between ` ot ° or ˙ ` ... neither do I
	if l.ch == '\'' {
		l.readChar()
		if !isTokenBoundary(l.ch) {
			invalidChar := l.ch
			errMsg := fmt.Sprintf("Missing space after empty string ''. Found '%c' immediately after. Strings must be followed by whitespace.", invalidChar)
			return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
		}
		return l.makeToken(NPEG_TOKEN_STRING, l.input[l.tokenStart:l.pos])
	}

	// Read the word part
	for isWordCharacter(l.ch) {
		l.readChar()
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after tag-word '%s'. Found '%c' immediately after. Tag-words (starting with ''') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_TAGWORD, l.input[l.tokenStart:l.pos])
}

func (l *Lexer) readKindWord() NoPEGToken {
	l.readChar() // Skip tilde
	l.readChar() // Skip opening parenthesis

	// Read the word part
	for l.ch != 0 && l.ch != ')' {
		l.readChar()
	}

	if l.ch == ')' {
		l.readChar() // Skip closing parenthesis

		// Optional trailing tilde
		if l.ch == '~' {
			l.readChar()
		}
	} else {
		// Reached EOF without closing paren
		errMsg := fmt.Sprintf("Unterminated kindword starting at line %d, column %d. Missing closing parenthesis ')'.", l.startLine, l.startCol)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_UNKNOWN)
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after kind-word '%s'. Found '%c' immediately after. Kind-words (starting with '~(') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_KINDWORD, l.input[l.tokenStart:l.pos])
}

func (l *Lexer) readXWord() NoPEGToken {
	l.readChar() // Skip opening angle bracket

	// Check if it's an EXWord (</word>)
	if l.ch == '/' {
		l.readChar() // Skip slash

		// Read the word part
		for l.ch != 0 && l.ch != '>' {
			l.readChar()
		}

		if l.ch == '>' {
			l.readChar() // Skip closing angle bracket
		}

		// Ensure the token is followed by whitespace
		if !isTokenBoundary(l.ch) {
			invalidChar := l.ch
			tokenValue := l.input[l.tokenStart:l.pos]
			errMsg := fmt.Sprintf("Missing space after ex-word '%s'. Found '%c' immediately after. Ex-words (starting with '</') must be followed by whitespace.", tokenValue, invalidChar)
			return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
		}

		return l.makeToken(NPEG_TOKEN_EXWORD, l.input[l.tokenStart:l.pos])
	}

	// Regular XWord
	// Read until closing angle bracket
	for l.ch != 0 && l.ch != '>' {
		l.readChar()
	}

	if l.ch == '>' {
		l.readChar() // Skip closing angle bracket
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after x-word '%s'. Found '%c' immediately after. X-words (starting with '<') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_XWORD, l.input[l.tokenStart:l.pos])
}

func (l *Lexer) readFPath() NoPEGToken {
	l.readChar() // Skip percent sign

	// Read the path part
	for l.ch != 0 && !isTokenBoundary(l.ch) {
		l.readChar()
	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after file-path '%s'. Found '%c' immediately after. File-paths (starting with '%%') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_FPATH, l.input[l.tokenStart:l.pos])
}

// readFlagword reads a flag token (-v, --verbose, or -v|verbose)
func (l *Lexer) readFlagword() NoPEGToken {
	// possible inputs:
	// -v
	// --verbose
	// -v|verbose

	l.readChar() // Skip the first '-'

	shortForm := true

	// if second charater is also '-'
	if l.ch == '-' {
		shortForm = false
		// This is a long flag (--word)
		l.readChar() // Skip the second '-'
	}

	// Read the flag name
	if !isLetter(l.ch) {
		// Invalid flag - should start with a letter
		invalidChar := l.ch
		errMsg := fmt.Sprintf("Invalid flag format. Flags must start with a letter after '-', but found '%c'. Valid formats: -v, --verbose, or -v|verbose", invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, ERR_SPACING_OTHR)
	}

	// Read the single letter
	l.readChar()

	// Check if there's a pipe for combined short|long format (and it started with one -)
	if shortForm && l.ch == '|' {
		shortForm = false
		l.readChar() // Skip the '|'
	}

	if !shortForm {

		// Read the rest of long form part
		for isWordCharacter(l.ch) {
			l.readChar()
		}

	}

	// Ensure the token is followed by whitespace
	if !isTokenBoundary(l.ch) {
		invalidChar := l.ch
		tokenValue := l.input[l.tokenStart:l.pos]
		errMsg := fmt.Sprintf("Missing space after flag-word '%s'. Found '%c' immediately after. Flag-words (starting with '-') must be followed by whitespace.", tokenValue, invalidChar)
		return l.makeTokenErr(NPEG_TOKEN_ERROR, errMsg, determineLexerError(l.ch))
	}

	return l.makeToken(NPEG_TOKEN_FLAGWORD, l.input[l.tokenStart:l.pos])
}

// NewParserNoPEG creates a new parser
func NewParserNoPEG(input string, wordIndex *env.Idxs) *NoPEGParser {
	l := NewLexer(input)
	p := &NoPEGParser{
		l:         l,
		wordIndex: wordIndex,
	}
	return p
}

// NewParserNoPEGWithLocationNodes creates a new parser that injects LocationNodes
func NewParserNoPEGWithLocationNodes(input string, wordIndex *env.Idxs, scriptPath string) *NoPEGParser {
	l := NewLexerWithLocationNodes(input, scriptPath)
	p := &NoPEGParser{
		l:         l,
		wordIndex: wordIndex,
	}
	return p
}

// nextToken advances to the next token
func (p *NoPEGParser) nextToken() {
	p.currentToken = p.peekToken
	p.peekToken = p.l.NextToken()
}

// initTokens initializes the current and peek tokens
func (p *NoPEGParser) initTokens() {
	p.nextToken() // Set currentToken
	p.nextToken() // Set peekToken
}

// parseBlock parses a block of tokens
func (p *NoPEGParser) parseBlock(blockType int) (env.Object, error) {
	// Capture location information before skipping the opening token
	blockLine := p.currentToken.Line
	blockCol := p.currentToken.Col

	// Skip the opening token
	if p.peekToken.Type == NPEG_TOKEN_ERROR {
		errMsg := p.peekToken.Value
		if errMsg == "" {
			errMsg = "Syntax error detected while parsing block"
		}
		return nil, fmt.Errorf("%s", errMsg)
	}
	p.nextToken()
	if p.peekToken.Type == NPEG_TOKEN_ERROR {
		errMsg := p.peekToken.Value
		if errMsg == "" {
			errMsg = "Syntax error detected while parsing block"
		}
		return nil, fmt.Errorf("%s", errMsg)
	}

	// Collect all tokens until the closing token
	var objects []env.Object

	for {
		// Check for end of block
		if p.currentToken.Type == NPEG_TOKEN_BLOCK_END && blockType == 0 ||
			p.currentToken.Type == NPEG_TOKEN_BBLOCK_END && blockType == 1 ||
			p.currentToken.Type == NPEG_TOKEN_GROUP_END && blockType == 2 ||
			p.currentToken.Type == NPEG_TOKEN_BBLOCK_END && blockType == 3 ||
			p.currentToken.Type == NPEG_TOKEN_GROUP_END && blockType == 4 ||
			p.currentToken.Type == NPEG_TOKEN_BLOCK_END && blockType == 5 ||
			p.currentToken.Type == NPEG_TOKEN_BLOCK_END && blockType == 6 ||
			p.currentToken.Type == NPEG_TOKEN_BBLOCK_END && blockType == 7 ||
			p.currentToken.Type == NPEG_TOKEN_BLOCK_END && blockType == 8 ||
			p.currentToken.Type == NPEG_TOKEN_BBLOCK_END && blockType == 9 {
			break
		}

		// Check for unexpected end of input
		if p.currentToken.Type == NPEG_TOKEN_EOF {
			var blockTypeName string
			var openingDelimiter string
			var closingDelimiter string
			switch blockType {
			case 0:
				blockTypeName = "block"
				openingDelimiter = "{"
				closingDelimiter = "}"
			case 1:
				blockTypeName = "bblock"
				openingDelimiter = "["
				closingDelimiter = "]"
			case 2:
				blockTypeName = "group"
				openingDelimiter = "("
				closingDelimiter = ")"
			case 3:
				blockTypeName = "opbblock"
				openingDelimiter = ".["
				closingDelimiter = "]"
			case 4:
				blockTypeName = "opgroup"
				openingDelimiter = ".("
				closingDelimiter = ")"
			case 5:
				blockTypeName = "opblock"
				openingDelimiter = ".{"
				closingDelimiter = "}"
			case 6:
				blockTypeName = "list"
				openingDelimiter = "L{"
				closingDelimiter = "}"
			case 7:
				blockTypeName = "list-eval"
				openingDelimiter = "L["
				closingDelimiter = "]"
			case 8:
				blockTypeName = "dict"
				openingDelimiter = "D{"
				closingDelimiter = "}"
			case 9:
				blockTypeName = "dict-eval"
				openingDelimiter = "D["
				closingDelimiter = "]"
			}
			return nil, fmt.Errorf("unexpected end of input while parsing %s (opened with '%s' at line %d, column %d). Missing closing delimiter '%s'", blockTypeName, openingDelimiter, blockLine, blockCol, closingDelimiter)
		}

		// fmt.Println("BEFORE CALLING PARSE TOKEN ON PARSER")
		if p.peekToken.Type == NPEG_TOKEN_ERROR {
			// fmt.Println("= PARSE BLOCK ERROR DETECTED IN LOOP====>")
			// fmt.Println(p.l.pos)
			errMsg := p.peekToken.Value
			if errMsg == "" {
				errMsg = "Syntax error detected while parsing block content"
			}
			return nil, fmt.Errorf("%s", errMsg)
		}

		// Capture the position of the token about to be parsed, so nested
		// block parsing doesn't shift the reported location.
		objLine := p.currentToken.Line
		objCol := p.currentToken.Col

		// Parse the current token
		obj, err := p.parseToken()
		if err != nil {
			// fmt.Println("= PARSE BLOCK ERROR DETECTED IN LOOP====>")
			// fmt.Println(p.l.pos)
			return nil, err
		}

		// Passive list L{ } and passive dict D{ } only accept literal values.
		// Report a clear error instead of silently dropping anything else.
		if obj != nil {
			if blockType == 6 && !env.IsCollectionLiteral(obj) {
				p.l.line = objLine
				p.l.col = objCol
				return nil, fmt.Errorf("non-literal value %s in passive list L{ }; only literal values (strings, numbers, nested lists and dicts) are allowed", obj.Inspect(*p.wordIndex))
			}
			if blockType == 8 && len(objects)%2 == 0 && !env.IsDictKey(obj) {
				p.l.line = objLine
				p.l.col = objCol
				return nil, fmt.Errorf("invalid key %s in passive dict D{ }; keys must be strings, tagwords, words, or setwords", obj.Inspect(*p.wordIndex))
			}
			if blockType == 8 && len(objects)%2 == 1 && !env.IsCollectionLiteral(obj) {
				p.l.line = objLine
				p.l.col = objCol
				return nil, fmt.Errorf("non-literal value %s in passive dict D{ }; only literal values (strings, numbers, nested lists and dicts) are allowed", obj.Inspect(*p.wordIndex))
			}
		}

		// Skip comments and location nodes (we no longer add them to blocks)
		if obj != nil {
			objects = append(objects, obj)
		}

		p.nextToken()
		// fmt.Println("==parseBlock END OF LOOP===>")
		// fmt.Println(p.l.pos)

	}

	if blockType == 8 && len(objects)%2 != 0 {
		return nil, fmt.Errorf("passive dict D{ } has a key without a value")
	}

	// Create the block with location information
	ser := env.NewTSeries(objects)
	// For list blocks (type 6), return a List instead of a Block
	if blockType == 6 {
		return env.NewListFromSeries(*ser), nil
	}
	// For dict blocks (type 8), return a Dict instead of a Block
	if blockType == 8 {
		return env.NewDictFromSeries(*ser, p.wordIndex), nil
	}
	return *env.NewBlockWithLocation(*ser, blockType, p.l.scriptPath, blockLine, blockCol), nil
}

// isSymbolicOperatorName reports whether name denotes a Rye symbolic operator.
// Symbolic operators are interned with a leading underscore (e.g. "+" -> "_+"),
// while ordinary word names, including single letters, keep their spelling.
func isSymbolicOperatorName(name string) bool {
	if len(name) == 1 {
		return strings.ContainsRune("+-*/%!?.|<>=&^~", rune(name[0]))
	}
	switch name {
	case "<<", ">>", "<-", "->", "-->", "<--", "=>", "<~", "~>",
		">=", "<=", "<>", "<=>", "//", "..", "++", "--", "==", "!=", "/*", "*/":
		return true
	}
	return false
}

// normalizeCallableOperator applies the same force-modifier and symbolic-operator
// rules to ordinary opwords, dotwords, and pipewords. It returns the interned
// name, the force flag, and whether the base name was capitalized.
func normalizeCallableOperator(word string) (string, int, bool) {
	force := 0
	if len(word) > 1 && strings.HasSuffix(word, "*") {
		force = 1
		word = strings.TrimSuffix(word, "*")
	}
	capitalized := len(word) > 0 && word[0] >= 'A' && word[0] <= 'Z'
	if isSymbolicOperatorName(word) {
		return "_" + word, force, capitalized
	}
	return word, force, capitalized
}

// parseToken parses a single token and returns the corresponding Rye object
func (p *NoPEGParser) parseToken() (env.Object, error) {
	// fmt.Println("PARSE TOKEN ENTER (((()))))")
	switch p.currentToken.Type {
	case NPEG_TOKEN_LOCATION_NODE:
		// Location nodes are no longer used - skip them
		return nil, nil
	case NPEG_TOKEN_BLOCK_START:
		return p.parseBlock(0)
	case NPEG_TOKEN_BBLOCK_START:
		return p.parseBlock(1)
	case NPEG_TOKEN_GROUP_START:
		return p.parseBlock(2)
	case NPEG_TOKEN_OPBBLOCK_START:
		return p.parseBlock(3)
	case NPEG_TOKEN_OPGROUP_START:
		return p.parseBlock(4)
	case NPEG_TOKEN_OPBLOCK_START:
		return p.parseBlock(5)
	case NPEG_TOKEN_LIST_BLOCK_START:
		return p.parseBlock(6)
	case NPEG_TOKEN_LIST_BBLOCK_START:
		return p.parseBlock(7)
	case NPEG_TOKEN_DICT_BLOCK_START:
		return p.parseBlock(8)
	case NPEG_TOKEN_DICT_BBLOCK_START:
		return p.parseBlock(9)
	case NPEG_TOKEN_WORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word)
		return *env.NewWordC(idx, len(word) > 0 && word[0] >= 'A' && word[0] <= 'Z'), nil
	case NPEG_TOKEN_SETWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[:len(word)-1])
		return *env.NewSetword(idx), nil
	case NPEG_TOKEN_LMODWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[2:])
		return *env.NewLModword(idx), nil
	case NPEG_TOKEN_LSETWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[1:])
		return *env.NewLSetword(idx), nil
	case NPEG_TOKEN_MODWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[:len(word)-2])
		return *env.NewModword(idx), nil
	case NPEG_TOKEN_GETWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[1:])
		return *env.NewGetword(idx), nil
	case NPEG_TOKEN_OPWORD:
		// Opwords are symbolic operators like +, -, *, /, >, <, =, etc.
		word := p.currentToken.Value
		if strings.HasPrefix(word, "~") && len(word) > 1 && word != "~>" {
			word = strings.TrimPrefix(word, "~")
		}
		name, force, capitalized := normalizeCallableOperator(word)
		idx := p.wordIndex.IndexWord(name)
		return *env.NewOpwordC(idx, force, capitalized), nil
	case NPEG_TOKEN_DOTWORD:
		// Dotwords are method-style operators like .add, .upper, .concat, .+, .*
		word := p.currentToken.Value[1:] // Strip the leading '.'
		name, force, capitalized := normalizeCallableOperator(word)
		idx := p.wordIndex.IndexWord(name)
		return *env.NewDotwordC(idx, force, capitalized), nil
	case NPEG_TOKEN_PIPEWORD:
		var word string
		if p.currentToken.Value != "|" {
			word = p.currentToken.Value[1:]
		} else {
			word = p.currentToken.Value
		}
		name, force, capitalized := normalizeCallableOperator(word)
		idx := p.wordIndex.IndexWord(name)
		return *env.NewPipewordC(idx, force, capitalized), nil
	case NPEG_TOKEN_ONECHARPIPE:
		word := p.currentToken.Value
		name, force, capitalized := normalizeCallableOperator(word)
		idx := p.wordIndex.IndexWord(name)
		return *env.NewPipewordC(idx, force, capitalized), nil
	case NPEG_TOKEN_TAGWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[1:])
		return *env.NewTagword(idx), nil
	case NPEG_TOKEN_KINDWORD:
		word := p.currentToken.Value
		// word is "~(name)~" or "~(name)". Extract "name" between "~(" and ")".
		inner := word[2:] // skip "~("
		closeIdx := strings.Index(inner, ")")
		if closeIdx < 0 {
			return nil, fmt.Errorf("invalid kindword '%s': missing closing ')'", word)
		}
		idx := p.wordIndex.IndexWord(inner[:closeIdx])
		return *env.NewKindword(idx), nil
	case NPEG_TOKEN_XWORD:
		word := p.currentToken.Value
		content := strings.TrimSpace(word[1 : len(word)-1])
		if content == "" {
			return nil, fmt.Errorf("empty x-word '<>' is not allowed")
		}
		parts := strings.SplitN(content, " ", 2)
		opword := parts[0]
		if len(parts) > 1 {
			return nil, fmt.Errorf("x-word '<%s>' cannot contain arguments; use op-word syntax instead", content)
		}
		force := 0
		if strings.HasSuffix(opword, "*") {
			force = 1
			opword = strings.TrimSuffix(opword, "*")
		}
		idx := p.wordIndex.IndexWord(opword)
		return *env.NewOpword(idx, force), nil
	case NPEG_TOKEN_EXWORD:
		word := p.currentToken.Value
		idx := p.wordIndex.IndexWord(word[2 : len(word)-1])
		return *env.NewEXword(idx), nil
	case NPEG_TOKEN_FLAGWORD:
		word := p.currentToken.Value
		if strings.HasPrefix(word, "--") {
			// Long flag (--verbose)
			flagName := word[2:] // Remove "--"
			idx := p.wordIndex.IndexWord(flagName)
			return *env.NewFlagword(-1, idx), nil
		} else if strings.HasPrefix(word, "-") {
			// Short flag (-v) or combined flag (-v|verbose)
			flagPart := word[1:] // Remove "-"

			// Check for combined format (short|long)
			if strings.Contains(flagPart, "|") {
				parts := strings.SplitN(flagPart, "|", 2)
				shortName := parts[0]
				longName := parts[1]
				shortIdx := p.wordIndex.IndexWord(shortName)
				longIdx := p.wordIndex.IndexWord(longName)
				return *env.NewFlagword(shortIdx, longIdx), nil
			} else {
				// Regular short flag
				idx := p.wordIndex.IndexWord(flagPart)
				return *env.NewFlagword(idx, -1), nil
			}
		}
		// This shouldn't happen due to lexer validation, but handle gracefully
		idx := p.wordIndex.IndexWord(word)
		return *env.NewFlagword(-1, idx), nil
	case NPEG_TOKEN_NUMBER:
		val, err := strconv.ParseInt(p.currentToken.Value, 10, 64)
		if err != nil {
			// Provide more specific error based on the parse error
			if strings.Contains(err.Error(), "value out of range") {
				return nil, fmt.Errorf("number '%s' is out of range. Integer values must be between -9223372036854775808 and 9223372036854775807", p.currentToken.Value)
			}
			return nil, fmt.Errorf("invalid number format '%s': %s. Numbers must be integers like 42, -123, or 0", p.currentToken.Value, err.Error())
		}
		return *env.NewInteger(val), nil
	case NPEG_TOKEN_DECIMAL:
		val, err := strconv.ParseFloat(p.currentToken.Value, 64)
		if err != nil {
			// Provide more specific error based on the parse error
			if strings.Contains(err.Error(), "value out of range") {
				return nil, fmt.Errorf("decimal '%s' is out of range. Decimal values must be within the valid float64 range", p.currentToken.Value)
			}
			return nil, fmt.Errorf("invalid decimal format '%s': %s. Decimals must be numbers with decimal points like 3.14, -0.5, or 123.0", p.currentToken.Value, err.Error())
		}
		return *env.NewDecimal(val), nil
	case NPEG_TOKEN_STRING:
		str := p.currentToken.Value[1 : len(p.currentToken.Value)-1]
		str = unescapeStringContent(str)
		return *env.NewString(str), nil
	case NPEG_TOKEN_URI:
		parts := strings.SplitN(p.currentToken.Value, "://", 2)
		idx := p.wordIndex.IndexWord(parts[0])
		return *env.NewUri(p.wordIndex, *env.NewWord(idx), p.currentToken.Value), nil
	case NPEG_TOKEN_EMAIL:
		return *env.NewEmail(p.currentToken.Value), nil
	case NPEG_TOKEN_FPATH:
		idx := p.wordIndex.IndexWord("file")
		return *env.NewUri(p.wordIndex, *env.NewWord(idx), "file://"+p.currentToken.Value[1:]), nil
	case NPEG_TOKEN_CPATH:
		words, err := p.parseCPathWords(p.currentToken.Value)
		if err != nil {
			return nil, err
		}
		if len(words) >= 2 {
			return *env.NewCPath(0, words), nil
		}
		return nil, fmt.Errorf("invalid context path '%s'. Context paths must have at least 2 parts separated by '/', like 'word/word'. Found %d part(s)", p.currentToken.Value, len(words))
	case NPEG_TOKEN_OPCPATH:
		words, err := p.parseCPathWords(p.currentToken.Value[1:])
		if err != nil {
			return nil, err
		}
		if len(words) >= 2 {
			return *env.NewCPath(1, words), nil
		}
		return nil, fmt.Errorf("invalid op context path '%s'. Op context paths must have at least 2 parts separated by '/', like '+word/word'. Found %d part(s)", p.currentToken.Value, len(words))
	case NPEG_TOKEN_PIPECPATH:
		words, err := p.parseCPathWords(p.currentToken.Value[1:])
		if err != nil {
			return nil, err
		}
		if len(words) >= 2 {
			return *env.NewCPath(2, words), nil
		}
		return nil, fmt.Errorf("invalid pipe context path '%s'. Pipe context paths must have at least 2 parts separated by '/', like '|word/word'. Found %d part(s)", p.currentToken.Value, len(words))
	case NPEG_TOKEN_GETCPATH:
		words, err := p.parseCPathWords(p.currentToken.Value[1:])
		if err != nil {
			return nil, err
		}
		if len(words) >= 2 {
			return *env.NewCPath(3, words), nil
		}
		return nil, fmt.Errorf("invalid get context path '%s'. Get context paths must have at least 2 parts separated by '/', like '?word/word'. Found %d part(s)", p.currentToken.Value, len(words))
	case NPEG_TOKEN_DATAPATH:
		parts := splitDataPathValue(p.currentToken.Value)
		if len(parts) < 2 {
			return nil, fmt.Errorf("invalid data path '%s'. Data paths must have at least 2 parts separated by '.', like 'word.0.\"key\"'. Found %d part(s)", p.currentToken.Value, len(parts))
		}
		segments := make([]env.Object, len(parts))
		for i, part := range parts {
			if part == "" {
				return nil, fmt.Errorf("invalid data path '%s'. Empty segment found between '.' separators.", p.currentToken.Value)
			}
			seg, err := p.parseDataPathSegment(part)
			if err != nil {
				return nil, err
			}
			segments[i] = seg
		}
		return *env.NewDataPath(segments), nil
	case NPEG_TOKEN_COMMA:
		return env.Comma{}, nil
	case NPEG_TOKEN_VOID:
		return env.Void{}, nil
	case NPEG_TOKEN_COMMENT:
		return nil, nil // Skip comments
	case NPEG_TOKEN_NONE:
		// Check if this is a spacing error
		if p.currentToken.Value == "there should be spacing between tokens" {
			return nil, fmt.Errorf("%s", p.currentToken.Value)
		}
		// Skip other unknown tokens
		return nil, nil
	case NPEG_TOKEN_ERROR:
		// Use the descriptive error message from the token, or provide a default
		errMsg := p.currentToken.Value
		if errMsg == "" {
			errMsg = "Syntax error: missing spacing between tokens"
		}
		return nil, fmt.Errorf("%s", errMsg)
	default:
		return nil, fmt.Errorf("unknown token type: %d", p.currentToken.Type)
	}
}

// parseCPathWords splits a context-path token value on '/' into word objects,
// converting '@' segments to '_@' for parent-context navigation. It validates
// that no segment is empty (e.g. "word//word", "word/", "@/word/").
func (p *NoPEGParser) parseCPathWords(value string) ([]env.Word, error) {
	parts := strings.Split(value, "/")
	for i, part := range parts {
		if part == "" {
			return nil, fmt.Errorf("invalid context path '%s'. Empty segment found between '/' separators.", value)
		}
		if part == "@" {
			parts[i] = "_@"
		}
	}
	words := make([]env.Word, len(parts))
	for i, part := range parts {
		idx := p.wordIndex.IndexWord(part)
		words[i] = *env.NewWord(idx)
	}
	return words, nil
}

// parseDataPathSegment converts a single data-path segment (the raw text
// between '.' separators) into its Object representation. The first segment
// is the subject word; later segments are literal accessors (keys/indexes):
//   - word segment   -> Word (literal word key)
//   - integer segment -> Integer (index)
//   - string segment  -> String (string key)
func (p *NoPEGParser) parseDataPathSegment(part string) (env.Object, error) {
	switch {
	case part[0] == '"' || part[0] == '`':
		// String segment
		if len(part) < 2 || part[len(part)-1] != part[0] {
			return nil, fmt.Errorf("invalid string segment '%s' in data path. String segments must be quoted.", part)
		}
		str := part[1 : len(part)-1]
		str = unescapeStringContent(str)
		return *env.NewString(str), nil
	case isDigit(part[0]) || (part[0] == '-' && len(part) > 1 && isDigit(part[1])):
		// Integer segment (index)
		val, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid integer segment '%s' in data path. Indexes must be integers like 0, 42 or -1.", part)
		}
		return *env.NewInteger(val), nil
	case isLetter(part[0]):
		// Word segment (literal word key)
		idx := p.wordIndex.IndexWord(part)
		return *env.NewWord(idx), nil
	default:
		return nil, fmt.Errorf("invalid data path segment '%s'. Segments must be words, integers or strings.", part)
	}
}

// Parse parses the input and returns a Rye block

// Parse parses the input and returns a Rye block
func (p *NoPEGParser) Parse() (env.Object, error) {
	// Initialize tokens
	p.initTokens()

	// Expect a block start
	if p.currentToken.Type != NPEG_TOKEN_BLOCK_START {
		var gotType string
		switch p.currentToken.Type {
		case NPEG_TOKEN_WORD:
			gotType = fmt.Sprintf("word '%s'", p.currentToken.Value)
		case NPEG_TOKEN_NUMBER:
			gotType = fmt.Sprintf("number '%s'", p.currentToken.Value)
		case NPEG_TOKEN_STRING:
			gotType = fmt.Sprintf("string '%s'", p.currentToken.Value)
		case NPEG_TOKEN_EOF:
			gotType = "end of input"
		default:
			gotType = fmt.Sprintf("token type %d", p.currentToken.Type)
		}
		return nil, fmt.Errorf("expected block start '{' at the beginning of input, but got %s", gotType)
	}

	// Parse the block and reject tokens after its closing delimiter.
	block, err := p.parseBlock(0)
	if err != nil {
		return nil, err
	}
	for p.peekToken.Type == NPEG_TOKEN_LOCATION_NODE || p.peekToken.Type == NPEG_TOKEN_COMMENT {
		p.nextToken()
	}
	if p.peekToken.Type != NPEG_TOKEN_EOF {
		if p.peekToken.Type == NPEG_TOKEN_ERROR {
			return nil, fmt.Errorf("%s", p.peekToken.Value)
		}
		return nil, fmt.Errorf("unexpected token '%s' after closing block", p.peekToken.Value)
	}
	return block, nil
}

// formatErrorLocationNoPEG creates a visual representation of the error location
func formatErrorLocationNoPEG(line string, col int) string {
	var bu strings.Builder

	// Add the line with error in bright white
	bu.WriteString("\x1b[1;37m" + line + "\x1b[0m\n")

	// Add pointer to error position with better visibility
	if col > 0 && col <= len(line)+1 {
		// Create a more visible error pointer in bold red
		bu.WriteString("\x1b[1;31m" + strings.Repeat(" ", col-1) + "^\n")
		bu.WriteString(strings.Repeat(" ", col-1) + "|\x1b[0m\n")
	}

	return bu.String()
}

// formatErrorWithContext creates an enhanced error display with surrounding source lines
func formatErrorWithContext(fullInput string, lineNum int, col int, errorMsg string) string {
	lines := strings.Split(fullInput, "\n")
	var bu strings.Builder

	// Header
	bu.WriteString("\x1b[1;31m━━━ Parse Error ━━━\x1b[0m\n\n")

	// Error message
	bu.WriteString(fmt.Sprintf("\x1b[1;37m%s\x1b[0m\n\n", errorMsg))

	// Calculate line range to show (2 lines before and after, if available)
	startLine := lineNum - 2
	if startLine < 1 {
		startLine = 1
	}
	endLine := lineNum + 2
	if endLine > len(lines) {
		endLine = len(lines)
	}

	// Show source context
	bu.WriteString("\x1b[36mSource:\x1b[0m\n")
	for i := startLine; i <= endLine; i++ {
		if i-1 >= len(lines) {
			break
		}
		sourceLine := lines[i-1]

		// Line number with padding
		lineNumStr := fmt.Sprintf("%4d", i)

		if i == lineNum {
			// Error line - highlight it
			bu.WriteString(fmt.Sprintf("\x1b[1;31m%s │ \x1b[0m\x1b[1;37m%s\x1b[0m\n", lineNumStr, sourceLine))

			// Add caret pointing to error column
			if col > 0 && col <= len(sourceLine)+1 {
				padding := strings.Repeat(" ", 5) // For line number column
				caretPadding := strings.Repeat(" ", col-1)
				bu.WriteString(fmt.Sprintf("%s\x1b[1;31m│ %s^\x1b[0m\n", padding, caretPadding))
			}
		} else {
			// Context line - dimmed
			bu.WriteString(fmt.Sprintf("\x1b[2;37m%s │ %s\x1b[0m\n", lineNumStr, sourceLine))
		}
	}

	bu.WriteString("\n")
	return bu.String()
}

// inferErrorContextNoPEG tries to provide helpful context about what might be wrong
func inferErrorContextNoPEG(tok NoPEGToken, err error, line string, col int, fullInput string, lineNum int) string {
	// If the token value already contains a descriptive error message, use it
	if tok.Value != "" && (strings.HasPrefix(tok.Value, "Missing space") ||
		strings.HasPrefix(tok.Value, "Invalid") ||
		strings.Contains(tok.Value, "must be followed by whitespace") ||
		strings.Contains(tok.Value, "must start with")) {
		return tok.Value
	}

	// Otherwise, provide context based on error type
	switch tok.Err {
	case ERR_SPACING_BLK:
		if col > 0 && col <= len(line) {
			prevChar := "?"
			nextChar := "?"
			if col-1 < len(line) {
				prevChar = string(line[col-1])
			}
			if col < len(line) {
				nextChar = string(line[col])
			}
			return fmt.Sprintf("Missing space between '%s' and block delimiter '%s'. Block delimiters ({ } [ ] ( )) must be separated from adjacent tokens by spaces.", prevChar, nextChar)
		}
		return "Missing space around block delimiters. Block delimiters ({ } [ ] ( )) must be separated from adjacent tokens by spaces."
	case ERR_SPACING_OP:
		if col > 0 && col <= len(line) {
			prevChar := "?"
			nextChar := "?"
			if col-1 < len(line) {
				prevChar = string(line[col-1])
			}
			if col < len(line) {
				nextChar = string(line[col])
			}
			return fmt.Sprintf("Missing space between value '%s' and operator '%s'. Operators must be separated from values by spaces.", prevChar, nextChar)
		}
		return "Missing space around operator. Operators must be separated from values by spaces."
	case ERR_SPACING_OTHR:
		if col > 0 && col <= len(line) {
			prevChar := "?"
			nextChar := "?"
			if col-1 < len(line) {
				prevChar = string(line[col-1])
			}
			if col < len(line) {
				nextChar = string(line[col])
			}
			return fmt.Sprintf("Missing space between tokens '%s' and '%s'. All tokens must be separated by whitespace.", prevChar, nextChar)
		}
		return "Missing space between tokens. All tokens must be separated by whitespace."
	}

	// Provide more specific error messages based on the error string
	errMsg := err.Error()
	if strings.Contains(errMsg, "unexpected end of input") {
		return "Unexpected end of input. Check for missing closing delimiters like }, ], or )."
	}
	if strings.Contains(errMsg, "expected block start") {
		return "Expected opening block delimiter '{' at the beginning of the input."
	}
	if strings.Contains(errMsg, "invalid number format") {
		return fmt.Sprintf("Invalid number format in token '%s'. Numbers must be integers like 42, -123, or 0.", tok.Value)
	}
	if strings.Contains(errMsg, "invalid decimal format") {
		return fmt.Sprintf("Invalid decimal format in token '%s'. Decimals must be numbers with decimal points like 3.14, -0.5, or 123.0.", tok.Value)
	}
	if strings.Contains(errMsg, "invalid context path") {
		return fmt.Sprintf("Invalid context path '%s'. Context paths must follow the pattern 'word/word' or 'word/word/word'.", tok.Value)
	}
	if strings.Contains(errMsg, "unknown token type") {
		return "Unrecognized token type at position. Check for invalid characters or malformed syntax."
	}

	// Handle new error types: unrecognized characters and invalid operators
	if strings.Contains(tok.Value, "Unrecognized character") {
		return tok.Value
	}
	if strings.Contains(tok.Value, "Invalid operator") {
		return tok.Value
	}

	// If we have a token value, include it in the error message
	if tok.Value != "" {
		return fmt.Sprintf("Syntax error with token '%s'. %s", tok.Value, errMsg)
	}

	return errMsg
}

/* func inferErrorContextNoPEG_TOREMOVE(line string, col int, fullInput string, lineNum int) string {
	// Check for common syntax errors
	if col > len(line) {
		return "Possible issue: Unexpected end of line. Check for missing closing delimiter."
	}

	// First, check for specific syntax patterns at the error position
	if col > 0 && col <= len(line) {
		// Get the character at the error position
		errorChar := ' '
		if col-1 < len(line) {
			errorChar = rune(line[col-1])
		}

		// Check for operator-related errors
		if errorChar == '+' || errorChar == '-' || errorChar == '*' || errorChar == '/' {
			// Check if operator is at the beginning of an expression or line
			if col == 1 || (col > 1 && (isWhitespaceCh(line[col-2]) || isSpecialChar(line[col-2]))) {
				return "Possible issue: Operator at beginning of expression. Operators must be between values."
			}

			// Check if operator is at the end of an expression
			if col == len(line) || (col < len(line) && (isWhitespaceCh(line[col]) || isSpecialChar(line[col]))) {
				return "Possible issue: Operator at end of expression. Operators must be between values."
			}

			// Check for consecutive operators
			if col < len(line) && (line[col] == '+' || line[col] == '-' || line[col] == '*' || line[col] == '/') {
				return "Possible issue: Invalid consecutive operators. Operators must be separated by values."
			}
		}

		// Check for invalid characters
		if !isLetter(byte(errorChar)) && !isDigit(byte(errorChar)) && !isSpecialChar(byte(errorChar)) && !isWhitespaceCh(byte(errorChar)) {
			return fmt.Sprintf("Possible issue: Invalid character '%c' in input.", errorChar)
		}
	}

	// Check for specific patterns in the entire line
	if strings.Contains(line, "+") && !strings.Contains(line, " + ") {
		return "Possible issue: Invalid syntax. Operators must be between values with spaces."
	}

	if strings.Contains(line, ",") && !strings.Contains(line, " , ") {
		return "Possible issue: Invalid syntax. Commas must be surrounded by spaces."
	}

	if strings.Contains(line, "\"") && strings.Contains(line, "+") &&
		strings.Index(line, "+") > strings.LastIndex(line, "\"") {
		return "Possible issue: Invalid operation with string. Check string concatenation syntax."
	}

	// Check for nested blocks without proper spacing
	if strings.Contains(line, "}") {
		for i := 0; i < len(line)-1; i++ {
			if line[i] == '}' && i+1 < len(line) && !isWhitespaceCh(line[i+1]) && line[i+1] != '}' {
				return "Possible issue: Missing space after nested block. Add spaces between blocks and other elements."
			}
		}
	}

	// Check for unclosed string
	if strings.Count(line, "\"")%2 != 0 {
		return "Possible issue: Unclosed string. Add a closing double quote."
	}

	// Check for mismatched delimiters in the entire line
	if strings.Count(line, "{") != strings.Count(line, "}") {
		// Don't return this as it's often a false positive due to the automatic wrapping
		// return "Possible issue: Mismatched braces in line."
	}

	if strings.Count(line, "[") != strings.Count(line, "]") {
		return "Possible issue: Mismatched brackets in line."
	}

	if strings.Count(line, "(") != strings.Count(line, ")") {
		return "Possible issue: Mismatched parentheses in line."
	}

	// Generic message if we can't infer anything specific
	return "Syntax error at this position. Check for invalid tokens or incorrect operators."
} */

// suggestFixNoPEG provides suggestions for fixing common syntax errors
/* func suggestFixNoPEG(line string, col int, fullInput string, lineNum int) string {
	// Check for specific patterns in the line
	if strings.Contains(line, "+") && !strings.Contains(line, " + ") {
		return "Add spaces between numbers and operators, e.g., '123 + 456'."
	}

	if strings.Contains(line, ",") && !strings.Contains(line, " , ") {
		return "Add spaces around commas, e.g., '123 , 456'."
	}

	if strings.Contains(line, "\"") && strings.Contains(line, "+") &&
		strings.Index(line, "+") > strings.LastIndex(line, "\"") {
		return "For string concatenation, use proper syntax like 'join \"string\" value'."
	}

	// Check for nested blocks without proper spacing
	if strings.Contains(line, "}") {
		for i := 0; i < len(line)-1; i++ {
			if line[i] == '}' && i+1 < len(line) && !isWhitespaceCh(line[i+1]) && line[i+1] != '}' {
				return "Add spaces between nested blocks and other elements, e.g., '{ ... } value' instead of '{ ... }value'."
			}
		}
	}

	// Check for operator at beginning or end of expression
	if col > 0 && col <= len(line) {
		char := line[col-1]
		if char == '+' || char == '-' || char == '*' || char == '/' {
			// At beginning of expression
			if col == 1 || (col > 1 && (isWhitespaceCh(line[col-2]) || isSpecialChar(line[col-2]))) {
				return "Operators must be between values, not at the beginning of an expression."
			}

			// At end of expression
			if col == len(line) || (col < len(line) && (isWhitespaceCh(line[col]) || isSpecialChar(line[col]))) {
				return "Operators must be between values, not at the end of an expression."
			}
		}
	}

	// Check for unclosed string
	if strings.Count(line, "\"")%2 != 0 {
		return "Add a closing double quote (\") to complete the string."
	}

	// Check for mismatched brackets
	if strings.Count(line, "[") != strings.Count(line, "]") {
		openBrackets := strings.Count(line, "[") - strings.Count(line, "]")
		if openBrackets > 0 {
			return "Add " + strings.Repeat("]", openBrackets) + " to close open brackets."
		} else {
			return "Remove extra closing brackets or add matching opening brackets."
		}
	}

	// Check for mismatched parentheses
	if strings.Count(line, "(") != strings.Count(line, ")") {
		openParens := strings.Count(line, "(") - strings.Count(line, ")")
		if openParens > 0 {
			return "Add " + strings.Repeat(")", openParens) + " to close open parentheses."
		} else {
			return "Remove extra closing parentheses or add matching opening parentheses."
		}
	}

	// Check for invalid characters
	if col > 0 && col <= len(line) {
		char := line[col-1]
		if !isLetter(char) && !isDigit(char) && !isSpecialChar(char) && !isWhitespaceCh(char) {
			return fmt.Sprintf("Remove or replace the invalid character '%c'.", char)
		}
	}

	// Generic suggestion
	return "Check your syntax. Ensure operators are between values and expressions are properly formed."
} */

// enhanceErrorMessageNoPEG improves the error message with better context and suggestions
func enhanceErrorMessageNoPEG(tok NoPEGToken, err error, input string, filePath string, parser *NoPEGParser) string {
	// Get line and column from the parser's lexer
	lineNum := parser.l.line
	colNum := parser.l.col

	// The loader wraps the original input as "{ " + originalInput + "\n} " for parsing.
	// Strip this wrapping so the source context shows only the original code.
	displayInput := input
	if strings.HasPrefix(displayInput, "{ ") {
		displayInput = displayInput[2:] // Strip "{ " prefix
		if lineNum == 1 && colNum > 2 {
			colNum -= 2 // Adjust column for removed prefix
		}
	}
	// Strip trailing "\n} " or "\n}" (added by wrapping)
	if strings.HasSuffix(displayInput, "\n} ") {
		displayInput = displayInput[:len(displayInput)-3]
	} else if strings.HasSuffix(displayInput, "\n}") {
		displayInput = displayInput[:len(displayInput)-2]
	}
	// Split into lines for display, and clamp the line number
	// if the error points to the artificial "}" line added by wrapping.
	lines := strings.Split(displayInput, "\n")
	if lineNum > len(lines) {
		lineNum = len(lines)
	}
	if lineNum <= 0 || lineNum > len(lines) {
		return err.Error() // Fallback if line number is invalid
	}

	line := lines[lineNum-1]

	// Build enhanced error message
	var bu strings.Builder

	// Red background banner for syntax errors
	bu.WriteString("\x1b[41m\x1b[30m SYNTAX ERROR \x1b[0m\n\n") // Red background, black text

	// Add error location with colors
	if filePath != "" {
		bu.WriteString(fmt.Sprintf("\x1b[1;34mFile:\x1b[0m %s\n", filePath))
	}
	bu.WriteString(fmt.Sprintf("\x1b[1;34mLocation:\x1b[0m line \x1b[1;33m%d\x1b[0m, column \x1b[1;33m%d\x1b[0m\n\n", lineNum, colNum))

	// Get contextual error message
	errorContext := inferErrorContextNoPEG(tok, err, line, colNum, input, lineNum)
	if errorContext != "" {
		bu.WriteString(fmt.Sprintf("\x1b[1;31mError:\x1b[0m %s\n\n", errorContext))
	} else {
		bu.WriteString(fmt.Sprintf("\x1b[1;31mError:\x1b[0m %s\n\n", err.Error()))
	}

	// Show source context with surrounding lines
	bu.WriteString("\x1b[1;36mSource context:\x1b[0m\n")

	// Calculate line range to show (2 lines before and after, if available)
	startLine := lineNum - 2
	if startLine < 1 {
		startLine = 1
	}
	endLine := lineNum + 2
	if endLine > len(lines) {
		endLine = len(lines)
	}

	// Show source lines
	for i := startLine; i <= endLine; i++ {
		if i-1 >= len(lines) {
			break
		}
		sourceLine := lines[i-1]
		lineNumStr := fmt.Sprintf("%4d", i)

		if i == lineNum {
			// Error line - highlight it
			bu.WriteString(fmt.Sprintf("  \x1b[1;31m%s │\x1b[0m \x1b[1;37m%s\x1b[0m\n", lineNumStr, sourceLine))

			// Add caret pointing to error column
			if colNum > 0 && colNum <= len(sourceLine)+1 {
				padding := strings.Repeat(" ", 9) // Align with "  NNNN │ " prefix (2 + 4 + 2 + 1)
				caretPadding := strings.Repeat(" ", colNum-1)
				bu.WriteString(fmt.Sprintf("%s\x1b[1;31m%s^\x1b[0m\n", padding, caretPadding))
			}
		} else {
			// Context line - dimmed
			bu.WriteString(fmt.Sprintf("  \x1b[2;37m%s │ %s\x1b[0m\n", lineNumStr, sourceLine))
		}
	}

	// Add separator line
	bu.WriteString("\n\x1b[1;31m" + strings.Repeat("─", 60) + "\x1b[0m\n")

	return bu.String()
}

// LoadString loads a string using the non-PEG parser with a program state.
// When code signing is active (or sig is true), the input must carry a valid
// final ;ryesig trailer line. Use LoadStringTrusted only for internal,
// compiler-generated code that is not externally supplied.
func LoadString(input string, sig bool, ps *env.ProgramState) env.Object {
	if err := checkCodeSignatureInput(input, sig, ps); err != nil {
		return *env.NewError(err.Error())
	}
	return LoadStringNEWNoPEGTrusted(input, ps)
}

// LoadStringTrusted loads Rye code without code-signature verification.
// It must only be used for trusted internal code.
func LoadStringTrusted(input string, ps *env.ProgramState) env.Object {
	return LoadStringNEWNoPEGTrusted(input, ps)
}

// LoadStringNoPEG loads a string using the non-PEG parser.
// When code signing is active (or sig is true), the input must carry a valid
// final ;ryesig trailer line.
func LoadStringNoPEG(input string, sig bool) (env.Object, *env.Idxs) {
	if err := checkCodeSignatureInput(input, sig, nil); err != nil {
		InitIndex()
		return *env.NewError(err.Error()), wordIndex
	}
	return LoadStringNoPEGTrusted(input)
}

// LoadStringNoPEGTrusted loads Rye code without code-signature verification.
// It must only be used for trusted internal code.
func LoadStringNoPEGTrusted(input string) (env.Object, *env.Idxs) {
	InitIndex()
	wordIndexMutex.Lock()
	defer wordIndexMutex.Unlock()

	input = removeBangLine(input)

	input = "{ " + input + "\n} " // This newline removes the line comments problem ; ---

	//fmt.Println(input)

	parser := NewParserNoPEG(input, wordIndex)
	if parser == nil {
		return *env.NewError("Failed to create parser"), wordIndex
	}

	val, err := parser.Parse()
	// fmt.Println("parser.l.col")
	// fmt.Println(parser.l.col)
	if err != nil {
		// fmt.Println(err.Error())
		// return *env.NewError(err.Error()), wordIndex
		// Enhanced error handling with better context
		errStr := enhanceErrorMessageNoPEG(parser.peekToken, err, input, "", parser)
		return *env.NewError(errStr), wordIndex
	}

	return val.(env.Block), wordIndex
}

// LoadStringNEWNoPEG loads a string using the non-PEG parser with a program state.
// This version injects LocationNodes during parsing for better error reporting.
// When code signing is active (or sig is true), the input must carry a valid
// final ;ryesig trailer line.
func LoadStringNEWNoPEG(input string, sig bool, ps *env.ProgramState) env.Object {
	if err := checkCodeSignatureInput(input, sig, ps); err != nil {
		return *env.NewError(err.Error())
	}
	return LoadStringNEWNoPEGTrusted(input, ps)
}

// LoadStringNEWNoPEGTrusted is the unchecked parser used for trusted internal code.
func LoadStringNEWNoPEGTrusted(input string, ps *env.ProgramState) env.Object {
	input = removeBangLine(input)
	input = "{ " + input + "\n}"

	wordIndexMutex.Lock()
	wordIndex = ps.Idx

	parser := NewParserNoPEGWithLocationNodes(input, wordIndex, ps.ScriptPath)
	if parser == nil {
		wordIndexMutex.Unlock()
		return *env.NewError("Failed to create parser")
	}

	val, err := parser.Parse()
	if err != nil {
		wordIndexMutex.Unlock()
		var bu strings.Builder
		bu.WriteString("In file " + util.TermBold(ps.ScriptPath) + " at line " + strconv.Itoa(parser.l.line) + "\n")
		errStr := enhanceErrorMessageNoPEG(parser.peekToken, err, input, ps.ScriptPath, parser)
		bu.WriteString(errStr)

		ps.FailureFlag = true
		return *env.NewError(bu.String())
	}

	ps.Idx = wordIndex
	wordIndexMutex.Unlock()

	return val.(env.Block)
}
