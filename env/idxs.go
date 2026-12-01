package env

import (
	"fmt"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Idxs is a bidirectional mapping between words (strings) and their integer indices.
// This structure is thread-safe and can be shared across multiple ProgramState instances
// for multi-session scenarios (e.g., HTTP REPL with sessions).
type Idxs struct {
	words1 []string
	words2 map[string]int
	mu     sync.RWMutex // Protects concurrent access for multi-session use
	// parentNav caches the index of "_@" (context path parent navigation) so
	// the evaluator can test for it without a string lookup. 0 = not indexed yet.
	parentNav atomic.Int64 // We store index of parentNaw word, so we can quickly look it up by the index
	// because we need to look it up a lot
}

// IsParentNav reports whether index i is the "_@" parent-navigation word.
func (e *Idxs) IsParentNav(i int) bool {
	p := e.parentNav.Load()
	return p != 0 && int64(i) == p
}

// NativeTypes maps Type values to their display names. Index 0 is unused because
// the first Type (BlockType) starts at 1.
var NativeTypes = [...]string{
	"Invalid",
	"Block",
	"Integer",
	"Word",
	"Setword",
	"Opword",
	"Pipeword",
	"Builtin",
	"Function",
	"Error",
	"Comma",
	"Void",
	"String",
	"Tagword",
	"Genword",
	"Getword",
	"Argword",
	"Native",
	"Uri",
	"LSetword",
	"Context",
	"Dict",
	"List",
	"Date",
	"CPath",
	"Xword",
	"EXword",
	"Table",
	"Email",
	"Kind",
	"Kindword",
	"Converter",
	"Time",
	"TableRowType",
	"Decimal",
	"Vector",
	"OpCPath",
	"PipeCPath",
	"Modword",
	"LModword",
	"Boolean",
	"VarBuiltin",
	"CurriedCaller",
	"Complex",
	"Markdown",
	"PersistentCtx",
	"LocationNode",
	"Flagword",
	"Secret",
	"LazyValue",
	"Dotword",
	"Matrix",
	"CachedBuiltin",
	"Bytes",
	"PersistentTable",
	"DataPath",
	"Bunch",
}

// IndexWord returns the index of a word, creating a new index if it doesn't exist.
// This method is thread-safe for concurrent use across multiple sessions.
func (e *Idxs) IndexWord(w string) int {
	// First try with read lock (fast path for existing words)
	e.mu.RLock()
	idx, ok := e.words2[w]
	e.mu.RUnlock()
	if ok {
		return idx
	}

	// Word not found, need write lock to add it
	e.mu.Lock()
	defer e.mu.Unlock()

	// Double-check after acquiring write lock (another goroutine might have added it)
	idx, ok = e.words2[w]
	if ok {
		return idx
	}

	e.words1 = append(e.words1, w)
	e.words2[w] = len(e.words1) - 1
	if w == "_@" {
		e.parentNav.Store(int64(len(e.words1) - 1))
	}
	return len(e.words1) - 1
}

// GetIndex returns the index of a word if it exists.
// This method is thread-safe for concurrent use across multiple sessions.
func (e *Idxs) GetIndex(w string) (int, bool) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	idx, ok := e.words2[w]
	if ok {
		return idx, true
	}
	return 0, false
}

// GetWord returns the word at the given index.
// This method is thread-safe for concurrent use across multiple sessions.
func (e *Idxs) GetWord(i int) string {
	if i < 0 {
		return "isolate!" // TODO -- behaviour aroung isolates ... so that it prevents generic function lookup
	}
	e.mu.RLock()
	w := e.words1[i]
	e.mu.RUnlock()
	return w
}

// Print outputs all words in the index.
func (e *Idxs) Print() {
	e.mu.RLock()
	defer e.mu.RUnlock()
	fmt.Print("<IDXS: ")
	for i := range e.words1 {
		fmt.Print(strconv.FormatInt(int64(i), 10) + ": " + e.words1[i] + " ")
	}
	fmt.Println(">")
}

// GetWordCount returns the number of words in the index.
// This method is thread-safe for concurrent use across multiple sessions.
func (e *Idxs) GetWordCount() int {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return len(e.words1)
}

// TypeByName resolves a Rye type name (case-insensitive) to its Type value.
// It includes a few convenience aliases used by `empty`.
func TypeByName(name string) (Type, bool) {
	switch strings.ToLower(name) {
	case "binary":
		return BytesType, true
	case "bool":
		return BooleanType, true
	case "int":
		return IntegerType, true
	}
	for typ := 1; typ < len(NativeTypes); typ++ {
		if strings.EqualFold(NativeTypes[typ], name) {
			return Type(typ), true
		}
	}
	return 0, false
}

func NewIdxs() *Idxs {
	var e Idxs
	e.words1 = []string{""}
	e.words2 = make(map[string]int)

	/*
		BlockType    Type = 1
		IntegerType  Type = 2
		WordType     Type = 3
		SetwordType  Type = 4
		OpwordType   Type = 5
		PipewordType Type = 6
		BuiltinType  Type = 7
		FunctionType Type = 8
		ErrorType    Type = 9
		CommaType    Type = 10
		VoidType     Type = 11
		StringType   Type = 12
		TagwordType  Type = 13
	*/

	// register words for builtin kinds, which the value objects should return on GetKind()

	// Index 0 is reserved for "" in words1; Type 0 is not a Rye type.
	// Skipping it keeps each type name at its Type enum index (type? casts
	// the Type value directly to a Word index).
	for typ, value := range NativeTypes {
		if typ == 0 {
			continue
		}
		e.IndexWord(strings.ToLower(value))
	}
	return &e
}
