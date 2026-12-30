// object.go
package env

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Type int

const (
	// Block is a syntax type
	// { ... } or [ ... ]
	// It groups code or data.
	BlockType Type = 1
	// Integer is a syntax type
	// 123
	// It represents a whole number.
	IntegerType Type = 2
	// Word is a syntax type
	// word
	// It represents a symbol or variable.
	WordType Type = 3
	// Setword is a syntax type
	// word:
	// It assigns a value to the word.
	SetwordType Type = 4
	// Opword is a syntax type
	// + - * / > < (symbolic operators)
	// It acts as an infix operator with left-to-right evaluation.
	OpwordType Type = 5
	// Pipeword is a syntax type
	// |word
	// It acts as a pipe operator (takes previous result).
	PipewordType Type = 6
	// Builtin is a constructed type
	// print (the function value)
	// It represents a built-in function.
	BuiltinType Type = 7
	// Function is a constructed type
	// fn { x } { x + 1 }
	// It represents a user function.
	FunctionType Type = 8
	// Error is a constructed type
	// failure "error"
	// It represents an error.
	ErrorType Type = 9
	// Comma is a syntax type
	// ,
	// It is a separator.
	CommaType Type = 10
	// Void is a syntax type
	// _
	// It can never be consumed or returned by a function. It's only used for dialects.
	VoidType Type = 11
	// String is a syntax type
	// "string"
	// It represents text.
	StringType Type = 12
	// Tagword is a syntax type
	// 'word
	// It represents a tag or lit-word.
	TagwordType Type = 13
	// Genword is a syntax type
	// ~word
	// It represents a generic word.
	GenwordType Type = 14
	// Getword is a syntax type
	// ?word
	// It retrieves a value.
	GetwordType Type = 15
	// Argword is a constructed type
	// (internal)
	// It represents a function argument.
	ArgwordType Type = 16
	// Native is a constructed type
	// (internal)
	// It represents a wrapped Go object.
	NativeType Type = 17
	// Uri is a syntax type
	// https://example.com or %file.txt
	// It represents a URI.
	UriType Type = 18
	// LSetword is a syntax type
	// :word
	// It sets the word from the left.
	LSetwordType Type = 19
	// Context is a constructed type
	// context { x: 1 }
	// It represents an environment.
	ContextType Type = 20
	// Dict is a constructed type
	// dict { "key" 1 }
	// It represents a dictionary.
	DictType Type = 21
	// List is a constructed type
	// list { 1 2 3 }
	// It represents a list.
	ListType Type = 22
	// Date is a syntax type
	// 2024-01-01
	// It represents a date.
	DateType Type = 23
	// CPath is a syntax type
	// word/path
	// It represents a context path.
	CPathType Type = 24
	// Xword is a syntax type
	// <word>
	// It represents an XML/HTML-style tag.
	XwordType Type = 25
	// EXword is a syntax type
	// </word>
	// It represents a closing XML/HTML-style tag.
	EXwordType Type = 26
	// Table is a constructed type
	// table { "col" } { 1 }
	// It represents a data table. It is implemented via Table struct in spreadsheet.go.
	TableType Type = 27
	// Email is a syntax type
	// user@host.com
	// It represents an email.
	EmailType Type = 28
	// Kind is a constructed type
	// kind 'person { ... }
	// It represents a type definition.
	KindType Type = 29
	// Kindword is a syntax type
	// ~(Kind)
	// It represents a kind word.
	KindwordType Type = 30
	// Converter is a constructed type
	// converter string integer { ... }
	// It represents a type converter.
	ConverterType Type = 31
	// Time is a constructed type
	// now (result)
	// It represents a time value.
	TimeType Type = 32
	// TableRow is a constructed type
	// (iteration result)
	// It represents a row in a table. It is implemented via TableRow struct in spreadsheet.go.
	TableRowType Type = 33
	// Decimal is a syntax type
	// 3.14
	// It represents a decimal number.
	DecimalType Type = 34
	// Vector is a constructed type
	// vector { 1.0 2.0 }
	// It represents a numeric vector.
	VectorType Type = 35
	// OpCPath is a syntax type
	// .word/path
	// It represents an infix context path. It is implemented via CPath struct.
	OpCPathType Type = 36
	// PipeCPath is a syntax type
	// |word/path
	// It represents a pipe context path. It is implemented via CPath struct.
	PipeCPathType Type = 37
	// Modword is a syntax type
	// word::
	// It represents a module word.
	ModwordType Type = 38
	// LModword is a syntax type
	// ::word
	// It represents a left module word.
	LModwordType Type = 39
	// Boolean is a constructed type
	// true or false
	// It represents a boolean value.
	BooleanType Type = 40
	// VarBuiltin is a constructed type
	// (internal)
	// It represents a variadic built-in function.
	VarBuiltinType Type = 41
	// CurriedCaller is a constructed type
	// (internal)
	// It represents a curried function call.
	CurriedCallerType Type = 42
	// Complex is a constructed type
	// (complex 1 2)
	// It represents a complex number.
	ComplexType Type = 43
	// Markdown is a constructed type
	// md "text"
	// It represents a markdown string.
	MarkdownType Type = 44
	// PersistentContext is a constructed type
	// (internal)
	// It represents a persistent context.
	PersistentContextType Type = 45
	// LocationNode is a constructed type
	// (internal)
	// It represents a location node.
	LocationNodeType Type = 46
	// Flagword is a syntax type
	// -f or --flag
	// It represents a CLI flag.
	FlagwordType Type = 47
	// Secret is a constructed type
	// secret "password"
	// It represents a secret value.
	SecretType Type = 48
	// LazyValue is a constructed type
	// lazy { ... }
	// It represents a lazy (deferred) value.
	LazyValueType Type = 49
	// Dotword is a syntax type
	// .word
	// It acts as a method-style operator that binds tightly to its left subject.
	DotwordType Type = 50
	// Matrix is a constructed type
	// matrix 3 4
	// It represents a 2D matrix of float64 values.
	MatrixType Type = 51
	// CachedBuiltin wraps a Builtin with its original word mode (word/opword/pipeword)
	// Used for pre-resolved builtins in loops to avoid repeated lookups
	CachedBuiltinType Type = 52
	// Bytes is a constructed type
	// bytes { 1 2 3 }
	// It represents a byte array.
	BytesType Type = 53
	// PersistentTable is a constructed type
	// (internal)
	// It represents a persistent table.
	PersistentTableType Type = 54
	// DataPath is a syntax type
	// word.0."key".word
	// It represents a data path. The first segment is a word (the subject),
	// the remaining segments are literal accessors (keys/indexes):
	// words, integers, decimals or strings.
	DataPathType Type = 55
	// Bunch is a constructed type
	// bunch { "a" "b" "c" }
	// It represents an unordered collection of unique values.
	BunchType Type = 56
)

// after adding new type here, also add string to idxs.go

type Object interface {
	Type() Type
	Trace(msg string)
	GetKind() int
	Equal(p Object) bool
	// Print returns a string representation of the Object.
	Print(e Idxs) string
	// Inspect returns a diagnostic string representation of the Object.
	Inspect(e Idxs) string
	// Dump returns a string representation of the Object, intended for serialization.
	Dump(e Idxs) string
}

// NEW 20250129

// string, list, block, spreadsheet, spreadsheetrow
type Collection interface {
	Length() int
	Get(int) Object
	MakeNew([]Object) Object
	// TODO: some way to Iterate or to generalize all iterations? something we could use for all Coolection types for for / map / reduce / ....
}

// dict, context
type Mapping interface {
	Length() int
	Get(Object) Object
	// TODO: some way to Iterate or to generalize all iterations? something we could use for all Coolection types for for / map / reduce / ....
}

// DeepCopier interface for objects that support deep copying
type DeepCopier interface {
	DeepCopy() Object
}

// DeepCopyObject utility function that attempts deep copy if available, falls back to shallow copy
// Preserves pointer types when they exist
func DeepCopyObject(obj Object) Object {
	if deepCopier, ok := obj.(DeepCopier); ok {
		copied := deepCopier.DeepCopy()
		// If the original was a pointer type, ensure the copy is also returned as a pointer
		// This preserves the pointer semantics that the original context had
		return ensureSamePointerType(obj, copied)
	}
	return obj // fallback to shallow copy for simple types
}

// ensureSamePointerType ensures that the copied object maintains the same pointer semantics as the original
func ensureSamePointerType(original, copied Object) Object {
	// Check if original was a pointer type by examining the concrete type
	switch original.(type) {
	case *Block:
		if blockCopy, ok := copied.(Block); ok {
			return &blockCopy
		}
	case *Boolean:
		if boolCopy, ok := copied.(Boolean); ok {
			return &boolCopy
		}
	case *Integer:
		if intCopy, ok := copied.(Integer); ok {
			return &intCopy
		}
	case *String:
		if stringCopy, ok := copied.(String); ok {
			return &stringCopy
		}
	case *Decimal:
		if decCopy, ok := copied.(Decimal); ok {
			return &decCopy
		}
	case *Dict:
		if dictCopy, ok := copied.(Dict); ok {
			return &dictCopy
		}
	case *List:
		if listCopy, ok := copied.(List); ok {
			return &listCopy
		}
	case *Bunch:
		if bunchCopy, ok := copied.(Bunch); ok {
			return &bunchCopy
		}
		// Add other pointer types as needed
	}
	// For non-pointer types or unhandled cases, return as-is
	return copied
}

// CONCRETE TYPES

func NewBoolean(val bool) *Boolean {
	nat := Boolean{val}
	return &nat
}

//
// BOOLEAN
//

type Boolean struct {
	Value bool
}

func (i Boolean) Type() Type {
	return BooleanType
}

func (i Boolean) Inspect(e Idxs) string {
	return "[Boolean: " + i.Print(e) + "]"
}

func (i Boolean) Print(e Idxs) string {
	if i.Value {
		return "true"
	}
	return "false"
}

func (i Boolean) Trace(msg string) {
	fmt.Print(msg + "(boolean): ")
	fmt.Println(i.Value)
}

func (i Boolean) GetKind() int {
	return 0
}

func (i Boolean) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(Boolean).Value
}

func (i Boolean) Dump(e Idxs) string {
	if i.Value {
		return "true"
	}
	return "false"
}

//
// INTEGER
//

type Integer struct {
	Value int64
}

func NewInteger(val int64) *Integer {
	nat := Integer{val}
	return &nat
}

func (i Integer) Type() Type {
	return IntegerType
}

func (i Integer) Inspect(e Idxs) string {
	return "[Integer: " + i.Print(e) + "]"
}

func (i Integer) Print(e Idxs) string {
	return strconv.FormatInt(i.Value, 10)
}

func (i Integer) Trace(msg string) {
	fmt.Print(msg + "(integer): ")
	fmt.Println(i.Value)
}

func (i Integer) GetKind() int {
	return 0
}

func (i Integer) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(Integer).Value
}

func (i Integer) Dump(e Idxs) string {
	return strconv.FormatInt(i.Value, 10)
}

//
// DECIMAL
//

type Decimal struct {
	Value float64 `bson:"value"`
}

func NewDecimal(val float64) *Decimal {
	nat := Decimal{val}
	return &nat
}

func (i Decimal) Type() Type {
	return DecimalType
}

func (i Decimal) Inspect(e Idxs) string {
	return "[Decimal: " + i.Print(e) + "]"
}

// FormatDecimal renders a decimal with up to six fractional digits, trimmed
// trailing zeroes, and at least one decimal digit so 3.0 prints as 3.0 not 3 to
// distinguish it from integer value
func FormatDecimal(value float64) string {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return strconv.FormatFloat(value, 'g', -1, 64)
	}
	if value == 0 {
		return "0.0"
	}
	s := strconv.FormatFloat(value, 'f', 6, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(s, "0")
		if strings.HasSuffix(s, ".") {
			s += "0"
		}
	}
	if s == "0.0" || s == "-0.0" {
		return strconv.FormatFloat(value, 'f', -1, 64)
	}
	return s
}

func (i Decimal) Print(e Idxs) string {
	return FormatDecimal(i.Value)
}

func (i Decimal) Trace(msg string) {
	fmt.Print(msg + "(Decimal): ")
	fmt.Println(i.Value)
}

func (i Decimal) GetKind() int {
	return 0
}

func (i Decimal) Equal(o Object) bool {
	if i.Type() != o.Type() {
		// fmt.Println(i.Type())
		// fmt.Println(o.Type())
		// fmt.Println("TYPES")
		return false
	}
	// fmt.Println(i.Value)
	// fmt.Println(o.(Decimal).Value)
	const epsilon = 0.0000000000001 // math.SmallestNonzeroFloat64
	if math.Abs(i.Value-o.(Decimal).Value) <= (epsilon) {
		return true
	} else {
		return false
	}
}

func (i Decimal) Dump(e Idxs) string {
	return strconv.FormatFloat(i.Value, 'f', -1, 64)
}

//
// COMPLEX
//

type Complex struct {
	Value complex128 `bson:"value"`
}

func NewComplex(val complex128) *Complex {
	nat := Complex{val}
	return &nat
}

// Create a complex number from real and imaginary parts
func NewComplexFromParts(real, imag float64) *Complex {
	return NewComplex(complex(real, imag))
}

func (i Complex) Type() Type {
	return ComplexType
}

func (i Complex) Inspect(e Idxs) string {
	return "[Complex: " + i.Print(e) + "]"
}

func (i Complex) Print(e Idxs) string {
	real := real(i.Value)
	imag := imag(i.Value)

	// Format the real part
	realStr := strconv.FormatFloat(real, 'f', 6, 64)

	// Format the imaginary part with sign
	var imagStr string
	if imag >= 0 {
		imagStr = "+" + strconv.FormatFloat(imag, 'f', 6, 64)
	} else {
		imagStr = strconv.FormatFloat(imag, 'f', 6, 64)
	}

	return realStr + imagStr + "i"
}

func (i Complex) Trace(msg string) {
	fmt.Print(msg + "(Complex): ")
	fmt.Println(i.Value)
}

func (i Complex) GetKind() int {
	return 0
}

func (i Complex) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}

	// Compare real and imaginary parts with epsilon for floating point comparison
	const epsilon = 0.0000000000001
	real1, imag1 := real(i.Value), imag(i.Value)
	real2, imag2 := real(o.(Complex).Value), imag(o.(Complex).Value)

	realEqual := math.Abs(real1-real2) <= epsilon
	imagEqual := math.Abs(imag1-imag2) <= epsilon

	return realEqual && imagEqual
}

func (i Complex) Dump(e Idxs) string {
	real := real(i.Value)
	imag := imag(i.Value)

	var b strings.Builder
	b.WriteString("complex { ")
	b.WriteString(strconv.FormatFloat(real, 'f', -1, 64))
	b.WriteString(" ")
	b.WriteString(strconv.FormatFloat(imag, 'f', -1, 64))
	b.WriteString(" }")

	return b.String()
}

//
// MARKDOWN
//

type Markdown struct {
	Value string `bson:"value"`
}

func NewMarkdown(val string) *Markdown {
	md := Markdown{val}
	return &md
}

func (i Markdown) Type() Type {
	return MarkdownType
}

func (i Markdown) Inspect(e Idxs) string {
	return "[Markdown: " + strconv.Itoa(len(i.Value)) + " chars]"
}

func (i Markdown) Print(e Idxs) string {
	return i.Value
}

func (i Markdown) Trace(msg string) {
	fmt.Print(msg + "(markdown): ")
	fmt.Println(len(i.Value), "characters")
}

func (i Markdown) GetKind() int {
	return 0
}

func (i Markdown) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(Markdown).Value
}

func (i Markdown) Dump(e Idxs) string {
	return fmt.Sprintf("markdown \"%s\"", i.Value)
}

//
// STRING
//

type String struct {
	Value string `bson:"value"`
}

func NewString(val string) *String {
	nat := String{val}
	return &nat
}

func (i String) Type() Type {
	return StringType
}

func (i String) Inspect(e Idxs) string {
	return "[String: " + i.Print(e) + "]"
}

func (i String) Print(e Idxs) string {
	return i.Value
}

func (i String) Trace(msg string) {
	fmt.Print(msg + "(string): ")
	fmt.Println(i.Value)
}

func (i String) GetKind() int {
	return 0
}

func (i String) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(String).Value
}

func (i String) Dump(e Idxs) string {
	return fmt.Sprintf("\"%s\"", i.Value)
}

func (o String) Length() int {
	return utf8.RuneCountInString(o.Value)
}

func (o String) Get(i int) Object {
	if i < 0 {
		return *NewString("") // Return empty string for out of bounds
	}
	for _, r := range o.Value {
		if i == 0 {
			return *NewString(string(r))
		}
		i--
	}
	return *NewString("") // Return empty string for out of bounds
}

func (o String) MakeNew(data []Object) Object {
	return *NewBlock(*NewTSeries(data))
}

//
// DATE
//

type Date struct {
	Value time.Time
}

func (i Date) Type() Type {
	return DateType
}

func NewDate(val time.Time) *Date {
	nat := Date{val}
	return &nat
}

func (i Date) Inspect(e Idxs) string {
	return "[Date: " + i.Print(e) + "]"
}

func (i Date) Print(e Idxs) string {
	return i.Value.Format(time.RFC822Z)
}

func (i Date) Trace(msg string) {
	fmt.Print(msg + "(date): ")
	fmt.Println(i.Value.Format(time.RFC822Z))
}

func (i Date) GetKind() int {
	return 0
}

func (i Date) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(Date).Value
}

func (i Date) Dump(e Idxs) string {
	return i.Value.Format(time.DateOnly)
}

//
// URI
//

type Uri struct {
	Scheme Word
	Path   string
	Kind   Word
}

func NewUri1(index *Idxs, path string) *Uri {
	scheme2 := strings.Split(path, "://")
	if len(scheme2) < 2 {
		// Handle case where "://" is not in the path
		scheme := "file" // Default to file scheme
		idxSch := index.IndexWord(scheme)
		kind := scheme + "-uri"
		idxKind := index.IndexWord(kind)
		return &Uri{Word{idxSch, false}, path, Word{idxKind, false}}
	}

	scheme := scheme2[0]
	idxSch := index.IndexWord(scheme)
	kind := scheme + "-uri"
	idxKind := index.IndexWord(kind)
	return &Uri{Word{idxSch, false}, scheme2[1], Word{idxKind, false}}
}

func NewFileUri(index *Idxs, path string) *Uri {
	scheme := "file" // + "-uri" // TODO -- this is just temporary .. so we test it further, make proper once at that level
	idxSch := index.IndexWord(scheme)
	kind := scheme + "-uri"
	idxKind := index.IndexWord(kind)
	nat := Uri{Word{idxSch, false}, path, Word{idxKind, false}}
	return &nat
}

func NewUri(index *Idxs, scheme Word, path string) *Uri {
	kindstr := index.GetWord(scheme.Index) + "-uri"
	idx := index.IndexWord(kindstr)

	// Check if path contains "://" and extract the actual path part if it does
	scheme2 := strings.Split(path, "://")
	var path2 string
	if len(scheme2) > 1 {
		path2 = scheme2[1]
	} else {
		path2 = path
	}

	return &Uri{scheme, path2, Word{idx, false}}
}

func (i Uri) GetPath() string {
	return i.Path
}

func (i Uri) GetFullUri(e Idxs) string {
	return e.GetWord(i.Scheme.Index) + "://" + i.Path
}

func (i Uri) GetProtocol() Word {
	return i.Scheme
}

func (i Uri) Type() Type {
	return UriType
}

func (i Uri) Inspect(e Idxs) string {
	return "[" + i.Print(e) + "]"
}

func (i Uri) Print(e Idxs) string {
	if i.Kind.Print(e) == "file-uri" {
		return "%" + i.Path
	}
	return i.Kind.Print(e) + ": " + i.Path
}

func (i Uri) Trace(msg string) {
	fmt.Print(msg + "(uri): ")
	fmt.Println(i.Path)
}

func (i Uri) GetKind() int {
	return i.Kind.Index
}

func (i Uri) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oUri := o.(Uri)
	return i.Path == oUri.Path && i.Scheme.Equal(oUri.Scheme) && i.Kind.Equal(oUri.Kind)
}

func (i Uri) Dump(e Idxs) string {
	if i.Scheme.Print(e) == "file" {
		return i.GetPath()
	}
	return e.GetWord(i.Scheme.Index) + "://" + i.GetPath()
}

//
// EMAIL
//

type Email struct {
	Address string
}

func NewEmail(address string) *Email {
	nat := Email{address}
	return &nat
}

func (i Email) Type() Type {
	return EmailType
}

func (i Email) Inspect(e Idxs) string {
	return "[Email: " + i.Print(e) + "]"
}

func (i Email) Print(e Idxs) string {
	return i.Address
}

func (i Email) Trace(msg string) {
	fmt.Print(msg + "(email): ")
	fmt.Println(i.Address)
}

func (i Email) GetKind() int {
	return 0
}

func (i Email) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Address == o.(Email).Address
}

func (i Email) Dump(e Idxs) string {
	return i.Address
}

//
// BLOCK
//

type Block struct {
	Series   TSeries `bson:"series"`
	Mode     int     `bson:"mode"`
	FileName string  `bson:"filename"`
	Line     int     `bson:"line"`
	Column   int     `bson:"column"`
}

func NewBlock(series TSeries) *Block {
	o := Block{series, 0, "", 0, 0}
	return &o
}

func NewBlock2(series TSeries, m int) *Block {
	o := Block{series, m, "", 0, 0}
	return &o
}

func NewBlockWithLocation(series TSeries, m int, filename string, line int, column int) *Block {
	o := Block{series, m, filename, line, column}
	return &o
}

func (i Block) Type() Type {
	return BlockType
}

func (b Block) Inspect(e Idxs) string {
	var r strings.Builder
	r.WriteString("[Block: ")
	for i := 0; i < b.Series.Len(); i += 1 {
		if b.Series.Get(i) != nil {
			if b.Series.GetPos() == i {
				r.WriteString("^")
			}
			r.WriteString(b.Series.Get(i).Inspect(e))
			// add a space only between items, not after the last
			if i < b.Series.Len()-1 {
				r.WriteString(" ")
			}
		}
	}
	r.WriteString("]")
	return r.String()
}

func (b Block) Print(e Idxs) string {
	var r strings.Builder
	for i := 0; i < b.Series.Len(); i += 1 {
		if b.Series.Get(i) != nil {
			r.WriteString(b.Series.Get(i).Print(e))
			// add a space only between items, not after the last
			if i < b.Series.Len()-1 {
				r.WriteString(" ")
			}
		} else {
			r.WriteString("[NIL]")
			if i < b.Series.Len()-1 {
				r.WriteString(" ")
			}
		}
	}
	return r.String()
}

func (i Block) Trace(msg string) {
	fmt.Print(msg + " (block): ")
	fmt.Println(i.Series)
}

func (i Block) GetKind() int {
	return 0
}

func (i Block) Equal(o Object) bool {
	// Handle *Block (ref) - dereference and compare by value
	if oBlockPtr, ok := o.(*Block); ok {
		return i.Equal(*oBlockPtr)
	}
	if i.Type() != o.Type() {
		return false
	}
	oBlock := o.(Block)
	if i.Series.Len() != oBlock.Series.Len() {
		return false
	}
	if i.Mode != oBlock.Mode {
		return false
	}
	for j := 0; j < i.Series.Len(); j += 1 {
		if !i.Series.Get(j).Equal(oBlock.Series.Get(j)) {
			return false
		}
	}
	return true
}

func (i Block) Dump(e Idxs) string {
	var bu strings.Builder
	switch i.Mode {
	case 0:
		bu.WriteString("{ ")
	case 1:
		bu.WriteString("[ ")
	case 2:
		bu.WriteString("( ")
	}
	for _, obj := range i.Series.GetAll() {
		if obj != nil {
			bu.WriteString(obj.Dump(e))
			bu.WriteString(" ")
		} else {
			bu.WriteString("'nil ")
		}
	}
	switch i.Mode {
	case 0:
		bu.WriteString("}")
	case 1:
		bu.WriteString("]")
	case 2:
		bu.WriteString(")")
	}
	return bu.String()
}

func (o Block) Length() int {
	return o.Series.Len()
}

func (o Block) Get(i int) Object {
	if i >= 0 && i < len(o.Series.S) {
		return o.Series.S[i]
	}
	return *NewVoid() // Return void for out of bounds
}

func (o Block) MakeNew(data []Object) Object {
	return *NewBlock(*NewTSeries(data))
}

// DeepCopy creates a deep copy of the Block
func (b Block) DeepCopy() Object {
	// Deep copy the series data
	newObjects := make([]Object, b.Series.Len())
	for i := 0; i < b.Series.Len(); i++ {
		obj := b.Series.Get(i)
		if obj != nil {
			newObjects[i] = DeepCopyObject(obj)
		}
	}
	newSeries := *NewTSeries(newObjects)
	return *NewBlockWithLocation(newSeries, b.Mode, b.FileName, b.Line, b.Column)
}

//
// WORD
//

type Word struct {
	Index       int
	Capitalized bool
}

func NewWord(val int) *Word {
	nat := Word{val, false}
	return &nat
}

func NewWordC(val int, capitalized bool) *Word {
	nat := Word{val, capitalized}
	return &nat
}

func (i Word) Type() Type {
	return WordType
}

func (i Word) Inspect(e Idxs) string {
	return "[Word: " + i.Print(e) + "]"
}

func (i Word) Print(e Idxs) string {
	return e.GetWord(i.Index)
}

func (i Word) Trace(msg string) {
	fmt.Print(msg + " (word): ")
	fmt.Println(i.Index)
}

func (i Word) GetKind() int {
	return 0
}

func (i Word) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Word).Index
}

func (i Word) Dump(e Idxs) string {
	return e.GetWord(i.Index)
}

//
// SETWORD
//

type Setword struct {
	Index int
}

func NewSetword(index int) *Setword {
	nat := Setword{index}
	return &nat
}

func (i Setword) Type() Type {
	return SetwordType
}

func (i Setword) Inspect(e Idxs) string {
	return "[Setword: " + e.GetWord(i.Index) + "]"
}

func (b Setword) Print(e Idxs) string {
	return e.GetWord(b.Index) + ":"
}

func (i Setword) Trace(msg string) {
	fmt.Print(msg + "(setword): ")
	fmt.Println(i.Index)
}

func (i Setword) GetKind() int {
	return 0
}

func (i Setword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Setword).Index
}

func (i Setword) Dump(e Idxs) string {
	return e.GetWord(i.Index) + ":"
}

//
// LSETWORD
//

type LSetword struct {
	Index int
}

func NewLSetword(index int) *LSetword {
	nat := LSetword{index}
	return &nat
}

func (i LSetword) Type() Type {
	return LSetwordType
}

func (i LSetword) Inspect(e Idxs) string {
	return "[LSetword: " + e.GetWord(i.Index) + "]"
}

func (b LSetword) Print(e Idxs) string {
	return ":" + e.GetWord(b.Index)
}

func (i LSetword) Trace(msg string) {
	fmt.Print(msg + "(lsetword): ")
	fmt.Println(i.Index)
}

func (i LSetword) GetKind() int {
	return 0
}

func (i LSetword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(LSetword).Index
}

func (i LSetword) Dump(e Idxs) string {
	return ":" + e.GetWord(i.Index)
}

//
// MODWORD
//

type Modword struct {
	Index int
}

func NewModword(index int) *Modword {
	nat := Modword{index}
	return &nat
}

func (i Modword) Type() Type {
	return ModwordType
}

func (i Modword) Inspect(e Idxs) string {
	return "[Modword: " + e.GetWord(i.Index) + "]"
}

func (b Modword) Print(e Idxs) string {
	return e.GetWord(b.Index) + "::"
}

func (i Modword) Trace(msg string) {
	fmt.Print(msg + "(Modword): ")
	fmt.Println(i.Index)
}

func (i Modword) GetKind() int {
	return 0
}

func (i Modword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Modword).Index
}

func (i Modword) Dump(e Idxs) string {
	return e.GetWord(i.Index) + "::"
}

//
// LMODWORD
//

type LModword struct {
	Index int
}

func NewLModword(index int) *LModword {
	nat := LModword{index}
	return &nat
}

func (i LModword) Type() Type {
	return LModwordType
}

func (i LModword) Inspect(e Idxs) string {
	return "[LModword: " + e.GetWord(i.Index) + "]"
}

func (b LModword) Print(e Idxs) string {
	return "::" + e.GetWord(b.Index)
}

func (i LModword) Trace(msg string) {
	fmt.Print(msg + "(lModword): ")
	fmt.Println(i.Index)
}

func (i LModword) GetKind() int {
	return 0
}

func (i LModword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(LModword).Index
}

func (i LModword) Dump(e Idxs) string {
	return ":" + e.GetWord(i.Index)
}

//
// OPWORD
//

type Opword struct {
	Index       int
	Force       int
	Capitalized bool
}

func NewOpword(index, force int) *Opword {
	nat := Opword{index, force, false}
	return &nat
}

func NewOpwordC(index, force int, capitalized bool) *Opword {
	nat := Opword{index, force, capitalized}
	return &nat
}

func (i Opword) Type() Type {
	return OpwordType
}

func (i Opword) Inspect(e Idxs) string {
	return "[Opword: " + e.GetWord(i.Index) + "]"
}

func (b Opword) Print(e Idxs) string {
	return e.GetWord(b.Index)
}

func (i Opword) Trace(msg string) {
	fmt.Print(msg + " (opword): ")
	fmt.Println(i.Index)
}

func (i Opword) ToWord() Word {
	return Word{i.Index, i.Capitalized}
}

func (i Opword) GetKind() int {
	return 0
}

func (i Opword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oOpword := o.(Opword)
	return i.Index == oOpword.Index && i.Force == oOpword.Force
}

func (i Opword) Dump(e Idxs) string {
	var ssecond string
	if i.Force == 1 {
		ssecond = "*"
	}
	return strings.TrimPrefix(e.GetWord(i.Index), "_") + ssecond
}

//
// DOTWORD
//

type Dotword struct {
	Index       int
	Force       int
	Capitalized bool
}

func NewDotword(index, force int) *Dotword {
	nat := Dotword{index, force, false}
	return &nat
}

func NewDotwordC(index, force int, capitalized bool) *Dotword {
	nat := Dotword{index, force, capitalized}
	return &nat
}

func (i Dotword) Type() Type {
	return DotwordType
}

func (i Dotword) Inspect(e Idxs) string {
	return "[Dotword: " + e.GetWord(i.Index) + "]"
}

func (b Dotword) Print(e Idxs) string {
	return "." + e.GetWord(b.Index)
}

func (i Dotword) Trace(msg string) {
	fmt.Print(msg + " (dotword): ")
	fmt.Println(i.Index)
}

func (i Dotword) ToWord() Word {
	return Word{i.Index, i.Capitalized}
}

func (i Dotword) GetKind() int {
	return 0
}

func (i Dotword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oDotword := o.(Dotword)
	return i.Index == oDotword.Index && i.Force == oDotword.Force
}

func (i Dotword) Dump(e Idxs) string {
	var ssecond string
	if i.Force == 1 {
		ssecond = "*"
	}
	return "." + e.GetWord(i.Index) + ssecond
}

//
// PIPEWORD
//

type Pipeword struct {
	Index       int
	Force       int
	Capitalized bool
}

func NewPipeword(index, force int) *Pipeword {
	nat := Pipeword{index, force, false}
	return &nat
}

func NewPipewordC(index, force int, capitalized bool) *Pipeword {
	nat := Pipeword{index, force, capitalized}
	return &nat
}

func (i Pipeword) Type() Type {
	return PipewordType
}

func (i Pipeword) Inspect(e Idxs) string {
	return "[Pipeword: " + e.GetWord(i.Index) + "]"
}

func (b Pipeword) Print(e Idxs) string {
	return "|" + e.GetWord(b.Index)
}

func (i Pipeword) Trace(msg string) {
	fmt.Print(msg + " (pipeword): ")
	fmt.Println(i.Index)
}

func (i Pipeword) ToWord() Word {
	return Word{i.Index, i.Capitalized}
}

func (i Pipeword) GetKind() int {
	return 0
}

func (i Pipeword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oPipeword := o.(Pipeword)
	return i.Index == oPipeword.Index && i.Force == oPipeword.Force
}

func (i Pipeword) Dump(e Idxs) string {
	var ssecond string
	if i.Force == 1 {
		ssecond = "*"
	}
	return "|" + e.GetWord(i.Index) + ssecond
}

//
// TAGWORD
//

type Tagword struct {
	Index int
}

func NewTagword(index int) *Tagword {
	nat := Tagword{index}
	return &nat
}

func (i Tagword) Type() Type {
	return TagwordType
}

func (i Tagword) Inspect(e Idxs) string {
	return "[Tagword: " + e.GetWord(i.Index) + "]"
}

func (b Tagword) Print(e Idxs) string {
	return "'" + e.GetWord(b.Index)
}

func (i Tagword) Trace(msg string) {
	fmt.Print(msg + " (tagword): ")
	fmt.Println(i.Index)
}

func (i Tagword) ToWord() Word {
	return Word{i.Index, false}
}

func (i Tagword) GetKind() int {
	return 0
}

func (i Tagword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Tagword).Index
}

func (i Tagword) Dump(e Idxs) string {
	return "'" + e.GetWord(i.Index)
}

//
// XWORD
//

type Xword struct {
	Index int
	Args  string
}

func NewXword(index int, args string) *Xword {
	nat := Xword{index, args}
	return &nat
}

func (i Xword) Type() Type {
	return XwordType
}

// + strconv.FormatInt(int64(i.Index), 10) +
func (i Xword) Inspect(e Idxs) string {
	return "[Xword: " + e.GetWord(i.Index) + "]"
}

func (b Xword) Print(e Idxs) string {
	spc := ""
	if len(b.Args) > 0 {
		spc = " "
	}
	return "<" + e.GetWord(b.Index) + spc + b.Args + ">"
}

func (i Xword) Trace(msg string) {
	fmt.Print(msg + " (Xword): ")
	fmt.Println(i.Index)
}

func (i Xword) ToWord() Word {
	return *NewWord(i.Index)
}

func (i Xword) GetKind() int {
	return 0
}

func (i Xword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Xword).Index
}

func (i Xword) Dump(e Idxs) string {
	return "<" + e.GetWord(i.Index) + ">"
}

//
// EXWORD
//

type EXword struct {
	Index int
}

func NewEXword(index int) *EXword {
	nat := EXword{index}
	return &nat
}

func (i EXword) Type() Type {
	return EXwordType
}

func (i EXword) Inspect(e Idxs) string {
	return "[EXword: " + e.GetWord(i.Index) + "]"
}

func (b EXword) Print(e Idxs) string {
	return "</" + e.GetWord(b.Index) + ">"
}

func (i EXword) Trace(msg string) {
	fmt.Print(msg + " (EXword): ")
	fmt.Println(i.Index)
}

func (i EXword) ToWord() Word {
	return Word{i.Index, false}
}

func (i EXword) GetKind() int {
	return 0
}

func (i EXword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(EXword).Index
}

func (i EXword) Dump(e Idxs) string {
	return "</" + e.GetWord(i.Index) + ">"
}

//
// KINDWORD
//

type Kindword struct {
	Index int
}

func NewKindword(index int) *Kindword {
	nat := Kindword{index}
	return &nat
}

func (i Kindword) Type() Type {
	return KindwordType
}

func (i Kindword) Inspect(e Idxs) string {
	return "[Kindword: " + e.GetWord(i.Index) + "]"
}

func (b Kindword) Print(e Idxs) string {
	return e.GetWord(b.Index)
}

func (i Kindword) Trace(msg string) {
	fmt.Print(msg + " (Kidnword): ")
	fmt.Println(i.Index)
}

func (i Kindword) ToWord() Word {
	return Word{i.Index, false}
}

func (i Kindword) GetKind() int {
	return 0
}

func (i Kindword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Kindword).Index
}

func (i Kindword) Dump(e Idxs) string {
	return "~(" + e.GetWord(i.Index) + ")"
}

//
// GETWORD
//

type Getword struct {
	Index int
}

func NewGetword(index int) *Getword {
	nat := Getword{index}
	return &nat
}

func (i Getword) Type() Type {
	return GetwordType
}

func (i Getword) Inspect(e Idxs) string {
	return "[Getword: " + e.GetWord(i.Index) + "]"
}

func (b Getword) Print(e Idxs) string {
	return "?" + e.GetWord(b.Index)
}

func (i Getword) Trace(msg string) {
	fmt.Print(msg + " (getword): ")
	fmt.Println(i.Index)
}

func (i Getword) ToWord() Word {
	return Word{i.Index, false}
}

func (i Getword) GetKind() int {
	return 0
}

func (i Getword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Getword).Index
}

func (i Getword) Dump(e Idxs) string {
	return "?" + e.GetWord(i.Index)
}

//
// GENWORD
//

type Genword struct {
	Index int
}

func NewGenword(index int) *Genword {
	nat := Genword{index}
	return &nat
}

func (i Genword) Type() Type {
	return GenwordType
}

func (i Genword) Inspect(e Idxs) string {
	return "[Genword: " + e.GetWord(i.Index) + "]"
}

func (b Genword) Print(e Idxs) string {
	return e.GetWord(b.Index)
}

func (i Genword) Trace(msg string) {
	fmt.Print(msg + " (genword): ")
	fmt.Println(i.Index)
}

func (i Genword) ToWord() Word {
	return Word{i.Index, false}
}

func (i Genword) GetKind() int {
	return 0
}

func (i Genword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Index == o.(Genword).Index
}

func (i Genword) Dump(e Idxs) string {
	// TODO not sure if this is correct
	return "~" + e.GetWord(i.Index)
}

//
// COMMA
//

type Comma struct{}

func (i Comma) Type() Type {
	return CommaType
}

func (i Comma) Inspect(e Idxs) string {
	return "[Comma]"
}

func (b Comma) Print(e Idxs) string {
	return ","
}

func (i Comma) Trace(msg string) {
	fmt.Print(msg + " (comma)")
}

func (i Comma) GetKind() int {
	return 0
}

func (i Comma) Equal(o Object) bool {
	return i.Type() == o.Type()
}

func (i Comma) Dump(e Idxs) string {
	return ","
}

//
// VOID
//

type Void struct{}

func NewVoid() *Void {
	o := Void{}
	return &o
}

func (i Void) Type() Type {
	return VoidType
}

func (i Void) Inspect(e Idxs) string {
	return "[Void]"
}

func (b Void) Print(e Idxs) string {
	return "_"
}

func (i Void) Trace(msg string) {
	fmt.Print(msg + " (void)")
}

func (i Void) GetKind() int {
	return 0
}

func (i Void) Equal(o Object) bool {
	return i.Type() == o.Type()
}

func (i Void) Dump(e Idxs) string {
	return "_"
}

//
// FUNCTION
//

// FunctionContract normalizes positional arguments (index >= 0) or the result
// (index -1). Validation failures set FailureFlag and return the error value.
type FunctionContract interface {
	Normalize(*ProgramState, int, Object) Object
}

type Function struct {
	Contract FunctionContract
	Argsn    int
	Spec     Block
	Body     Block
	Ctx      *RyeCtx // Definition context for lexical functions; nil for dynamic functions
	Pure     bool
	Doc      string
	InCtx    bool
	Dynamic  bool // Explicit caller-parent scoping (fn\dyn)
	Lexical  bool // Captured scope must not be rebound by context-path calls
}

func NewFunction(spec Block, body Block, pure bool) *Function {
	o := Function{Argsn: spec.Series.Len(), Spec: spec, Body: body, Pure: pure}
	return &o
}

func NewFunctionC(spec Block, body Block, ctx *RyeCtx, pure bool, inCtx bool, doc string) *Function {
	ctx.Preserve()
	var argn int
	if doc > "" {
		argn = spec.Series.Len() - 1
	} else {
		argn = spec.Series.Len()
	}
	o := Function{Argsn: argn, Spec: spec, Body: body, Ctx: ctx, Pure: pure, Doc: doc, InCtx: inCtx}
	return &o
}

func NewFunctionDoc(spec Block, body Block, pure bool, doc string) *Function {
	var argn int
	if doc > "" {
		argn = spec.Series.Len() - 1
	} else {
		argn = spec.Series.Len()
	}
	o := Function{Argsn: argn, Spec: spec, Body: body, Pure: pure, Doc: doc}
	return &o
}

func (i Function) Type() Type {
	return FunctionType
}

func (i Function) Inspect(e Idxs) string {
	// LONG DISPLAY OF FUNCTION NODES return "[Function: " + i.Spec.Inspect(e) + ", " + i.Body.Inspect(e) + "]"
	var pure string
	if i.Pure {
		pure = "Pure "
	}
	docs := ""
	if len(i.Doc) > 0 {
		docs = ": " + i.Doc
	}
	return "[" + pure + "Function(" + strconv.FormatInt(int64(i.Argsn), 10) + ")" + docs + "]"
}

func (i Function) Print(e Idxs) string {
	var pure string
	if i.Pure {
		pure = "Pure "
	}
	return "[" + pure + "Function(" + strconv.FormatInt(int64(i.Argsn), 10) + ")]"
}

func (i Function) Trace(msg string) {
	fmt.Print(msg + " (function): ")
	fmt.Println(i.Spec)
}

func (i Function) GetKind() int {
	return 0
}

func (i Function) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oFunction := o.(Function)
	if i.Argsn != oFunction.Argsn {
		return false
	}
	if !i.Spec.Equal(oFunction.Spec) {
		return false
	}
	if !i.Body.Equal(oFunction.Body) {
		return false
	}
	if i.Pure != oFunction.Pure || i.InCtx != oFunction.InCtx || i.Dynamic != oFunction.Dynamic || i.Lexical != oFunction.Lexical {
		return false
	}
	return true
}

func (i Function) Dump(e Idxs) string {
	var b strings.Builder
	if i.Dynamic {
		b.WriteString("fn\\dyn { ")
	} else {
		b.WriteString("fn { ")
	}
	for _, obj := range i.Spec.Series.GetAll() {
		if obj != nil {
			b.WriteString(obj.Dump(e))
			b.WriteString(" ")
		} else {
			b.WriteString("'nil ")
		}
	}
	b.WriteString("} { ")
	for _, obj := range i.Body.Series.GetAll() {
		if obj != nil {
			b.WriteString(obj.Dump(e))
			b.WriteString(" ")
		} else {
			b.WriteString("'nil ")
		}
	}
	b.WriteString("}")

	return b.String()
}

//
// BUILTIN FUNCTION
//

// BuiltinFunction represents a function signature of builtin functions.
// ///type BuiltinFunction func(ps *ProgramState, args ...Object) Object
type BuiltinFunction func(ps *ProgramState, arg0 Object, arg1 Object, arg2 Object, arg3 Object, arg4 Object) Object

// Builtin represents a builtin function.
// TODO: Builtin is just temporary ... we need to make something else, that holds natives and user functions. Interface should be the same ...
// would it be better (faster) to have concrete type probably.
type Builtin struct {
	Fn            BuiltinFunction
	Argsn         int
	AcceptFailure bool
	Pure          bool
	Effect        EffectKind
	Doc           string
}

func NewBuiltin(fn BuiltinFunction, argsn int, acceptFailure bool, pure bool, doc string) *Builtin {
	bl := Builtin{Fn: fn, Argsn: argsn, AcceptFailure: acceptFailure, Pure: pure, Doc: doc}
	return &bl
}

func (b Builtin) Type() Type {
	return BuiltinType
}

func (b Builtin) Inspect(e Idxs) string {
	return "[" + b.Print(e) + "]"
}

func (b Builtin) Print(e Idxs) string {
	var pure string
	if b.Pure {
		pure = "Pure "
	}
	return pure + "Builtin(" + strconv.Itoa(b.Argsn) + "): " + b.Doc
}

func (i Builtin) Trace(msg string) {
	fmt.Print(msg + " (builtin): ")
	fmt.Println(i.Argsn)
}

func (i Builtin) GetKind() int {
	return 0
}

func (i Builtin) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oBuiltin := o.(Builtin)
	if i.Argsn != oBuiltin.Argsn {
		return false
	}
	if i.AcceptFailure != oBuiltin.AcceptFailure {
		return false
	}
	if i.Pure != oBuiltin.Pure {
		return false
	}
	if i.Effect != oBuiltin.Effect {
		return false
	}
	return true
}

func (i Builtin) Dump(e Idxs) string {
	// Serializing builtins is not supported
	return ""
}

//
// CACHED BUILTIN - Wraps a Builtin with its original word mode for optimized lookups
//

// CachedBuiltinMode indicates the original word type
const (
	CachedModeWord     = 0 // Regular word (prefix)
	CachedModeOpword   = 1 // Opword (infix like +)
	CachedModePipeword = 2 // Pipeword (pipe like |fn)
	CachedModeDotword  = 3 // Dotword (method-like .fn)
)

// CachedBuiltin wraps a resolved Builtin with its original word semantics.
// Used in loops to avoid repeated context lookups while preserving
// infix/pipe/dot behavior.
type CachedBuiltin struct {
	Builtin Builtin
	Mode    int // CachedModeWord, CachedModeOpword, etc.
	Force   int // For Opword/Pipeword: the Force flag from original word
}

func NewCachedBuiltin(builtin Builtin, mode int, force int) *CachedBuiltin {
	return &CachedBuiltin{builtin, mode, force}
}

func (b CachedBuiltin) Type() Type {
	return CachedBuiltinType
}

func (b CachedBuiltin) Inspect(e Idxs) string {
	modes := []string{"word", "opword", "pipeword", "dotword"}
	return "[CachedBuiltin(" + modes[b.Mode] + "): " + b.Builtin.Doc + "]"
}

func (b CachedBuiltin) Print(e Idxs) string {
	return b.Builtin.Print(e)
}

func (b CachedBuiltin) Trace(msg string) {
	fmt.Print(msg + " (cached-builtin): ")
	fmt.Println(b.Builtin.Argsn)
}

func (b CachedBuiltin) GetKind() int {
	return 0
}

func (b CachedBuiltin) Equal(o Object) bool {
	if b.Type() != o.Type() {
		return false
	}
	other := o.(CachedBuiltin)
	return b.Mode == other.Mode && b.Builtin.Equal(other.Builtin)
}

func (b CachedBuiltin) Dump(e Idxs) string {
	return ""
}

//
// ERROR
//

type Error struct {
	Kind        Word
	Status      int
	Message     string
	Parent      *Error
	Values      map[string]Object
	EmptyType   Type // underlying type for Status == ErrorStatusEmpty
	CodeContext *RyeCtx
	CodeBlock   TSeries
}

// ErrorStatusEmpty marks a typed empty placeholder. It behaves like an Error
// value but a variable holding it may later be changed to the stored type.
const ErrorStatusEmpty = 100001

func NewEmptyError(typ Type) *Error {
	return &Error{
		Status:    ErrorStatusEmpty,
		Message:   "empty " + strings.ToLower(NativeTypes[typ]),
		EmptyType: typ,
	}
}

func (i Error) IsEmpty() bool {
	return i.Status == ErrorStatusEmpty
}

func (i Error) Type() Type {
	return ErrorType
}

func (i Error) Inspect(e Idxs) string {
	return "[" + i.Print(e) + "]"
}

func (i Error) Print(e Idxs) string {
	return i.Print2(e, 1, false)
}

func (i Error) Print2(e Idxs, depth int, humane bool) string {
	spec := ""
	if !humane {
		if i.Status != 0 {
			spec = strconv.Itoa(i.Status)
		}
		if i.Kind.Index != 0 {
			if spec != "" {
				spec = spec + "|"
			}
			spec = spec + e.GetWord(i.Kind.Index)
		}
		if i.Status != 0 || i.Kind.Index != 0 {
			spec = "(" + spec + ")"
		}
	}

	prefix := "Error"
	if humane {
		prefix = "Error hapened"
		if e.GetWord(i.Kind.Index) == "warning" {
			prefix = "Warning"
		} else if e.GetWord(i.Kind.Index) == "note" {
			prefix = "Note"
		} else {
			prefix = "Error"
		}
	}
	var b strings.Builder
	b.WriteString(prefix + spec + ": " + i.Message + " ")
	if i.Parent != nil {
		b.WriteString("\n")
		for i := 0; i < depth; i++ {
			b.WriteString("  ")
		}
		b.WriteString(i.Parent.Print2(e, depth+1, humane))
	}
	for k, v := range i.Values {
		switch ob := v.(type) {
		case Object:
			b.WriteString("\n\t" + k + ": " + ob.Inspect(e) + " ")
		default:
			b.WriteString("\n\t" + k + ": " + fmt.Sprint(ob) + " ")
		}
	}

	b.WriteString("")
	return b.String()
}

func NewError1(status int) *Error {
	var e Error
	e.Status = status
	return &e
}

func NewError2(status int, message string) *Error {
	var e Error
	e.Message = message
	e.Status = status
	return &e
}

func NewError(message string) *Error {
	var e Error
	e.Message = message
	return &e
}

func NewError4(status int, message string, error *Error, values map[string]Object) *Error {
	var e Error
	e.Status = status
	e.Message = message
	e.Parent = error
	e.Values = values
	return &e
}

func NewError5(kind Word, status int, message string, error *Error, values map[string]Object) *Error {
	var e Error
	e.Kind = kind
	e.Status = status
	e.Message = message
	e.Parent = error
	e.Values = values
	return &e
}

func (i Error) Trace(msg string) {
	fmt.Print(msg + "(error): ")
	fmt.Println(i.Message)
}

func (i Error) GetKind() int {
	return i.Kind.Index
}

func (i Error) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oError := o.(*Error)
	if i.Status != oError.Status {
		return false
	}
	if i.Message != oError.Message {
		return false
	}
	if (i.Parent == nil) != (oError.Parent == nil) {
		return false
	}
	if i.Parent != nil && oError.Parent != nil {
		if !i.Parent.Equal(oError.Parent) {
			return false
		}
	}
	if len(i.Values) != len(oError.Values) {
		return false
	}
	for k, v := range i.Values {
		if !v.Equal(oError.Values[k]) {
			return false
		}
	}
	return true
}

func (i Error) Dump(e Idxs) string {
	if i.Parent == nil {
		return fmt.Sprintf("failure { %d \"%s\" }", i.Status, i.Message)
	} else {
		return fmt.Sprintf("wrap\\failure { %d \"%s\" } %s", i.Status, i.Message, i.Parent.Dump(e))
	}
}

//
// ARGWORD
//

type Argword struct {
	Name Word
	Kind Word
}

func NewArgword(name Word, kind Word) *Argword {
	nat := Argword{name, kind}
	return &nat
}

func (i Argword) Type() Type {
	return ArgwordType
}

func (i Argword) Inspect(e Idxs) string {
	return "[Argword: " + i.Name.Inspect(e) + ":" + i.Kind.Inspect(e) + "]"
}

func (b Argword) Print(e Idxs) string {
	return b.Name.Print(e)
}

func (i Argword) Trace(msg string) {
	fmt.Print(msg + " (argword): ")
}

func (i Argword) GetKind() int {
	return 0
}

func (i Argword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oArgword := o.(Argword)
	return i.Name.Equal(oArgword.Name) && i.Kind.Equal(oArgword.Kind)
}

func (i Argword) Dump(e Idxs) string {
	// TODO not sure if this is correct
	return fmt.Sprintf("{ %s : %s }", i.Name.Dump(e), i.Kind.Dump(e))
}

//
// CPATH
//

type CPath struct {
	Mode  int    // 0 Cpath, 1 OpCpath , 2 PipeCPath
	Words []Word // context path segments, supports any number of levels
}

func (i CPath) Type() Type {
	return CPathType
}

func (i CPath) Inspect(e Idxs) string {
	var b strings.Builder
	b.WriteString("[CPath: ")
	for j, w := range i.Words {
		if j > 0 {
			b.WriteString("/")
		}
		b.WriteString(w.Inspect(e))
	}
	b.WriteString("]")
	return b.String()
}

func (o CPath) GetWordNumber(i int) Word {
	if i >= 1 && i <= len(o.Words) {
		return o.Words[i-1]
	}
	return Word{0, false}
}

func (b CPath) Print(e Idxs) string {
	if len(b.Words) > 0 {
		return b.Words[0].Print(e)
	}
	return ""
}

func (i CPath) Trace(msg string) {
	fmt.Print(msg + " (cpath): ")
}

func (i CPath) GetKind() int {
	return 0
}

func NewCPath(mode int, words []Word) *CPath {
	var cp CPath
	cp.Mode = mode
	cp.Words = words
	return &cp
}

func (i CPath) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oCPath := o.(CPath)
	if len(i.Words) != len(oCPath.Words) {
		return false
	}
	for j, w := range i.Words {
		if !w.Equal(oCPath.Words[j]) {
			return false
		}
	}
	return true
}

func (i CPath) Dump(e Idxs) string {
	var b strings.Builder
	for j, w := range i.Words {
		if j > 0 {
			b.WriteString("/")
		}
		b.WriteString(w.Dump(e))
	}
	return b.String()
}

//
// DATAPATH
//

// DataPath represents a data path value (word.0."key".word).
// The first segment (Path[0]) is the subject word which gets evaluated
// normally. The remaining segments are literal accessors (keys/indexes)
// used to retrieve nested values from blocks, lists, dicts, etc.
type DataPath struct {
	Path []Object // first is the subject word, the rest are literal keys/indexes
}

func (i DataPath) Type() Type {
	return DataPathType
}

func (i DataPath) Inspect(e Idxs) string {
	var b strings.Builder
	b.WriteString("[DataPath: ")
	for j, seg := range i.Path {
		if j > 0 {
			b.WriteString(".")
		}
		b.WriteString(seg.Inspect(e))
	}
	b.WriteString("]")
	return b.String()
}

func (o DataPath) GetSegmentNumber(i int) Object {
	if i >= 1 && i <= len(o.Path) {
		return o.Path[i-1]
	}
	return nil
}

func (o DataPath) GetSubject() Object {
	if len(o.Path) > 0 {
		return o.Path[0]
	}
	return nil
}

func (o DataPath) GetAccessors() []Object {
	if len(o.Path) > 1 {
		return o.Path[1:]
	}
	return []Object{}
}

func (b DataPath) Print(e Idxs) string {
	if len(b.Path) > 0 {
		return b.Path[0].Print(e)
	}
	return ""
}

func (i DataPath) Trace(msg string) {
	fmt.Print(msg + " (datapath): ")
}

func (i DataPath) GetKind() int {
	return 0
}

func NewDataPath(path []Object) *DataPath {
	var dp DataPath
	dp.Path = path
	return &dp
}

func (i DataPath) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oDP := o.(DataPath)
	if len(i.Path) != len(oDP.Path) {
		return false
	}
	for j, seg := range i.Path {
		if !seg.Equal(oDP.Path[j]) {
			return false
		}
	}
	return true
}

func (i DataPath) Dump(e Idxs) string {
	var b strings.Builder
	for j, seg := range i.Path {
		if j > 0 {
			b.WriteString(".")
		}
		b.WriteString(seg.Dump(e))
	}
	return b.String()
}

//
// BYTES
//

type Bytes struct {
	Value []byte `bson:"value"`
}

func NewBytes(val []byte) *Bytes {
	bytes := Bytes{val}
	return &bytes
}

func (i Bytes) Type() Type {
	return BytesType
}

func (i Bytes) Inspect(e Idxs) string {
	return "[Bytes: " + strconv.Itoa(len(i.Value)) + " bytes]"
}

func (i Bytes) Print(e Idxs) string {
	return fmt.Sprintf("bytes<%d>", len(i.Value))
}

func (i Bytes) Trace(msg string) {
	fmt.Print(msg + "(bytes): ")
	fmt.Println(len(i.Value), "bytes")
}

func (i Bytes) GetKind() int {
	return 0
}

func (i Bytes) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oBytes := o.(Bytes)
	if len(i.Value) != len(oBytes.Value) {
		return false
	}
	for j := 0; j < len(i.Value); j++ {
		if i.Value[j] != oBytes.Value[j] {
			return false
		}
	}
	return true
}

func (i Bytes) Dump(e Idxs) string {
	var b strings.Builder
	b.WriteString("bytes { ")
	for j, val := range i.Value {
		if j > 0 {
			b.WriteString(" ")
		}
		b.WriteString(strconv.Itoa(int(val)))
	}
	b.WriteString(" }")
	return b.String()
}

func (o Bytes) Length() int {
	return len(o.Value)
}

func (o Bytes) Get(i int) Object {
	if i >= 0 && i < len(o.Value) {
		return *NewInteger(int64(o.Value[i]))
	}
	return *NewInteger(0) // Return 0 for out of bounds
}

func (o Bytes) MakeNew(data []Object) Object {
	bytes := make([]byte, len(data))
	for i, obj := range data {
		if intObj, ok := obj.(Integer); ok {
			bytes[i] = byte(intObj.Value)
		}
		// For non-integer objects, default to 0
	}
	return *NewBytes(bytes)
}

// DeepCopy creates a deep copy of the Bytes object
func (b Bytes) DeepCopy() Object {
	newBytes := make([]byte, len(b.Value))
	copy(newBytes, b.Value)
	return *NewBytes(newBytes)
}

//
// NATIVE
//

type Native struct {
	Value any
	Kind  Word
}

func NewNative(index *Idxs, val any, kind string) *Native {
	idx := index.IndexWord(kind)
	nat := Native{val, Word{idx, false}}
	return &nat
}

func (i Native) Type() Type {
	return NativeType
}

func (i Native) Inspect(e Idxs) string {
	return "[" + i.Print(e) + "]"
}

func (i Native) Print(e Idxs) string {
	return "Native of kind " + i.Kind.Print(e) + ""
}

func (i Native) Trace(msg string) {
	fmt.Print(msg + "(native): ")
	//fmt.Println(i.Value)
}

func (i Native) GetKind() int {
	return i.Kind.Index
}

func (i Native) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oNative := o.(Native)
	if !i.Kind.Equal(oNative.Kind) {
		return false
	}
	if iValObj, ok := i.Value.(Object); ok {
		if oValObj, ok := oNative.Value.(Object); ok {
			return iValObj.Equal(oValObj)
		}
	}
	// Use reflect.DeepEqual to safely compare values that may not be directly comparable
	// (e.g., slices like []TableRow)
	return reflect.DeepEqual(i.Value, oNative.Value)
}

func (i Native) Dump(e Idxs) string {
	// Serializing natives is not supported
	return ""
}

//
// DICT
//

// Dict -- nonindexed and unboxed map ... for example for params from request etc, so we don't neet to idex keys and it doesn't need boxed values
// I think it should have option of having Kind too ...
type Dict struct {
	Data map[string]any
	Kind Word
}

func NewDict(data map[string]any) *Dict {
	return &Dict{data, Word{0, false}}
}

func MergeTwoDicts(base Dict, toAdd Dict) Dict {
	data := make(map[string]any)
	for k, v := range base.Data {
		data[k] = v
	}
	for k, v := range toAdd.Data {
		data[k] = v
	}
	return Dict{data, Word{0, false}}
}

func MergeDictAndBlock(base Dict, updatesBlock TSeries, idx *Idxs) Dict {
	data := make(map[string]any)
	for k, v := range base.Data {
		data[k] = v
	}

	for updatesBlock.Pos() < updatesBlock.Len() {
		key := updatesBlock.Pop()
		val := updatesBlock.Pop()
		// v001 -- only process the typical case of string val
		switch k := key.(type) {
		case String:
			data[k.Value] = val
		case Tagword:
			data[idx.GetWord(k.Index)] = val
		case Word:
			data[idx.GetWord(k.Index)] = val
		case Setword:
			data[idx.GetWord(k.Index)] = val
		}
	}
	return Dict{data, Word{0, false}}

}

func NewDictFromSeries(block TSeries, idx *Idxs) Dict {
	data := make(map[string]any)
	for block.Pos() < block.Len() {
		key := block.Pop()
		val := block.Pop()
		// v001 -- only process the typical case of string val
		switch k := key.(type) {
		case String:
			data[k.Value] = val
		case Tagword:
			data[idx.GetWord(k.Index)] = val
		case Word:
			data[idx.GetWord(k.Index)] = val
		case Setword:
			data[idx.GetWord(k.Index)] = val
		}
	}
	return Dict{data, Word{0, false}}
}

// IsDictKey reports whether the object is a valid passive-dict (D{ }) key:
// strings, tagwords, words and setwords.
func IsDictKey(obj Object) bool {
	switch obj.(type) {
	case String, Tagword, Word, Setword:
		return true
	}
	return false
}

// NewDictFromSeriesChecked is like NewDictFromSeries but returns an error for
// invalid keys or non-literal values instead of silently dropping them.
func NewDictFromSeriesChecked(block TSeries, idx *Idxs) (Dict, error) {
	data := make(map[string]any)
	for block.Pos() < block.Len() {
		pos := block.Pos()
		key := block.Pop()
		val := block.Pop()
		var keyStr string
		switch k := key.(type) {
		case String:
			keyStr = k.Value
		case Tagword:
			keyStr = idx.GetWord(k.Index)
		case Word:
			keyStr = idx.GetWord(k.Index)
		case Setword:
			keyStr = idx.GetWord(k.Index)
		default:
			return Dict{}, fmt.Errorf("invalid key %s at position %d; keys must be strings, tagwords, words, or setwords", key.Inspect(*idx), pos)
		}
		if val != nil && !IsCollectionLiteral(val) {
			return Dict{}, fmt.Errorf("non-literal value %s at position %d; only literal values (strings, numbers, tagwords, nested lists, blocks and dicts) are allowed", val.Inspect(*idx), pos+1)
		}
		data[keyStr] = val
	}
	return Dict{data, Word{0, false}}, nil
}

func (i Dict) Type() Type {
	return DictType
}

func (i Dict) Inspect(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("[Dict (" + i.Kind.Print(idxs) + "): ")
	for k, v := range i.Data {
		switch ob := v.(type) {
		case Object:
			bu.WriteString(k + ": " + ob.Inspect(idxs) + " ")
		default:
			bu.WriteString(k + ": " + fmt.Sprint(ob) + " ")
		}
	}
	bu.WriteString("]")
	return bu.String()
}

func (i Dict) Print(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("[\n")
	for k, v := range i.Data {
		switch ob := v.(type) {
		case Object:
			bu.WriteString(" " + k + ": " + ob.Print(idxs) + "\n")
		default:
			bu.WriteString(" " + k + ": " + fmt.Sprint(ob) + "\n")
		}
	}
	bu.WriteString("]")
	return bu.String()
}

func (i Dict) Trace(msg string) {
	fmt.Print(msg + "(Dict): ")
}

func (i Dict) GetKind() int {
	return i.Kind.Index
}

func (i Dict) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oDict := o.(Dict)
	if !i.Kind.Equal(oDict.Kind) {
		return false
	}
	if len(i.Data) != len(oDict.Data) {
		return false
	}
	for k, v := range i.Data {
		if vObj, ok := v.(Object); ok {
			if oObj, ok := oDict.Data[k].(Object); ok {
				if !vObj.Equal(oObj) {
					return false
				}
			}
		} else {
			if v != oDict.Data[k] {
				return false
			}
		}
	}
	return true
}

func (i Dict) Dump(e Idxs) string {
	var bu strings.Builder
	bu.WriteString("dict { ")
	for k, v := range i.Data {
		switch obj := v.(type) {
		case Object:
			bu.WriteString(fmt.Sprintf("%s %s ", k, obj.Dump(e)))
		default:
			bu.WriteString(fmt.Sprintf("%s \"WARN: serlization of %s is not yet supported\"", k, obj))
		}
	}
	bu.WriteString("}")
	return bu.String()
}

// DeepCopy creates a deep copy of the Dict
func (d Dict) DeepCopy() Object {
	newData := make(map[string]any)
	for k, v := range d.Data {
		if obj, ok := v.(Object); ok {
			// Deep copy Object values
			newData[k] = DeepCopyObject(obj)
		} else {
			// For non-Object values, we still need to handle references
			// This is a simplified approach - in a full implementation,
			// you'd need to handle all possible reference types
			switch val := v.(type) {
			case map[string]any:
				// Deep copy nested maps
				nestedDict := NewDict(val)
				newData[k] = nestedDict.DeepCopy().(Dict).Data
			case []any:
				// Deep copy slices
				newSlice := make([]any, len(val))
				copy(newSlice, val)
				newData[k] = newSlice
			default:
				// For primitive types, direct assignment is fine
				newData[k] = v
			}
		}
	}
	return Dict{newData, d.Kind}
}

//
// LIST
//

// List -- nonindexed and unboxed list (block)
type List struct {
	Data []any
	Kind Word
}

func NewList(data []any) *List {
	return &List{data, Word{0, false}}
}

func RyeToRaw(res Object, idx *Idxs) any { // TODO -- MOVE TO UTIL ... provide reverse named symmetrically
	// fmt.Printf("Type: %T", res)
	switch v := res.(type) {
	case nil:
		return "null"
	case String:
		return v.Value
	case Integer:
		return v.Value
		// return strconv.Itoa(int(v.Value))
	case Decimal:
		return v.Value
		// return strconv.Itoa(int(v.Value))
	case Boolean:
		return v.Value
	case Word:
		return "word"
	case Block:
		return v
	case List:
		return v
	case *List:
		return *v
	case Uri: // Open question: what should list do with values that don't have raw equivalents
		return idx.GetWord(v.Scheme.Index) + v.Path
	default:
		return "not handled 2"
		// TODO-FIXME
	}
}

func NewListFromSeries(block TSeries) List {
	data := make([]any, block.Len())
	for block.Pos() < block.Len() {
		i := block.Pos()
		k1 := block.Pop() // TODO -- USE RyeToRaw
		switch k := k1.(type) {
		case String:
			data[i] = k.Value
		case Integer:
			data[i] = k.Value
		case Decimal:
			data[i] = k.Value
		case Boolean:
			data[i] = k.Value
		case Tagword:
			data[i] = k
		case List:
			data[i] = k
		case Block:
			data[i] = k
		case Dict:
			data[i] = k
		}
	}
	return *NewList(data)
}

// IsCollectionLiteral reports whether the object is a literal value that can be
// stored in a passive or evaluated list/dict: scalars plus nested lists, blocks and dicts.
func IsCollectionLiteral(obj Object) bool {
	switch obj.(type) {
	case String, Integer, Decimal, Boolean, Tagword, List, Block, Dict:
		return true
	}
	return false
}

// NewListFromSeriesChecked is like NewListFromSeries but returns an error for
// non-literal values instead of silently dropping them (leaving nil entries).
func NewListFromSeriesChecked(block TSeries, idx *Idxs) (List, error) {
	data := make([]any, block.Len())
	for block.Pos() < block.Len() {
		i := block.Pos()
		k1 := block.Pop() // TODO -- USE RyeToRaw
		switch k := k1.(type) {
		case String:
			data[i] = k.Value
		case Integer:
			data[i] = k.Value
		case Decimal:
			data[i] = k.Value
		case Boolean:
			data[i] = k.Value
		case Tagword:
			data[i] = k
		case List:
			data[i] = k
		case Block:
			data[i] = k
		case Dict:
			data[i] = k
		default:
			return List{}, fmt.Errorf("non-literal value %s at position %d; only literal values (strings, numbers, tagwords, nested lists, blocks and dicts) are allowed", k1.Inspect(*idx), i)
		}
	}
	return *NewList(data), nil
}

func NewBlockFromList(list List) TSeries {
	data := make([]Object, len(list.Data))
	for i, v := range list.Data {
		switch k := v.(type) {
		case string:
			data[i] = *NewString(k)
		case int64:
			data[i] = *NewInteger(k)
		case float64:
			data[i] = *NewDecimal(k)
		case bool:
			data[i] = *NewBoolean(k)
		case List:
			data[i] = k
		case Dict:
			data[i] = k
		}
	}
	return *NewTSeries(data)
}

func (i List) Type() Type {
	return ListType
}

func (i List) Inspect(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("[List (" + i.Kind.Print(idxs) + "): ")
	for _, v := range i.Data {
		switch ob := v.(type) {
		case map[string]any:
			vv := NewDict(ob)
			bu.WriteString(" " + vv.Inspect(idxs) + " ")
		case Object:
			bu.WriteString(" " + ob.Inspect(idxs) + " ")
		default:
			bu.WriteString(" " + fmt.Sprint(ob) + " ")
		}
	}
	bu.WriteString("]")
	return bu.String()
}

func (i List) Print(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("L[")
	for _, v := range i.Data {
		switch ob := v.(type) {
		case map[string]any:
			vv := NewDict(ob)
			bu.WriteString(" " + vv.Print(idxs) + " ")
		case Object:
			bu.WriteString(" " + ob.Print(idxs) + " ")
		default:
			bu.WriteString(" " + fmt.Sprint(ob) + " ")
		}
	}
	bu.WriteString("]")
	return bu.String()
}

func (i List) Trace(msg string) {
	fmt.Print(msg + "(List): ")
}

func (i List) GetKind() int {
	return i.Kind.Index
}

func (i List) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oList := o.(List)
	if !i.Kind.Equal(oList.Kind) {
		return false
	}
	if len(i.Data) != len(oList.Data) {
		return false
	}
	for i, v := range i.Data {
		if vObj, ok := v.(Object); ok {
			if oObj, ok := oList.Data[i].(Object); ok {
				if !vObj.Equal(oObj) {
					return false
				}
			}
		} else {
			if v != oList.Data[i] {
				return false
			}
		}
	}
	return true
}

func (i List) Dump(e Idxs) string {
	var b strings.Builder
	b.WriteString("list { ")
	for _, v := range i.Data {
		b.WriteString(ToRyeValue(v).Dump(e) + " ")
	}
	b.WriteString("}")
	return b.String()
}

func (o List) Length() int {
	return len(o.Data)
}

func (o List) Get(i int) Object {
	if i >= 0 && i < len(o.Data) {
		return ToRyeValue(o.Data[i])
	}
	return *NewVoid() // Return void for out of bounds
}

func (o List) MakeNew(data []Object) Object {
	data2 := make([]any, len(data))
	for i, obj := range data {
		data2[i] = obj // Implicit conversion to interface{}
	}
	l := NewList(data2)
	l.Kind = o.Kind
	return *l
}

// DeepCopy creates a deep copy of the List
func (l List) DeepCopy() Object {
	newData := make([]any, len(l.Data))
	for i, v := range l.Data {
		if obj, ok := v.(Object); ok {
			// Deep copy Object values
			newData[i] = DeepCopyObject(obj)
		} else {
			// For non-Object values, handle references
			switch val := v.(type) {
			case map[string]any:
				// Deep copy nested maps
				nestedDict := NewDict(val)
				newData[i] = nestedDict.DeepCopy().(Dict).Data
			case []any:
				// Deep copy nested slices by recursively creating a List
				nestedList := NewList(val)
				newData[i] = nestedList.DeepCopy().(List).Data
			default:
				// For primitive types, direct assignment is fine
				newData[i] = v
			}
		}
	}
	return *NewList(newData)
}

//
// SET
//

// Bunch is an unordered collection of unique values. Values are normalised to
// strings for storage, so strings and words with the same spelling are treated
// as the same element. Blocks, lists and dicts are not valid bunch elements.
type Bunch struct {
	Data map[string]struct{}
}

func NewBunch(data map[string]struct{}) *Bunch {
	if data == nil {
		data = make(map[string]struct{})
	}
	return &Bunch{data}
}

func NewBunchFromStrings(values []string) *Bunch {
	data := make(map[string]struct{}, len(values))
	for _, value := range values {
		data[value] = struct{}{}
	}
	return &Bunch{data}
}

// BunchKey converts a scalar Rye value into the canonical string key used by Bunch.
// Strings and word-like values share the same namespace; numbers and booleans
// are converted to their textual form.
func BunchKey(obj Object, idx *Idxs) (string, bool) {
	switch v := obj.(type) {
	case String:
		return v.Value, true
	case Word:
		return idx.GetWord(v.Index), true
	case Tagword:
		return idx.GetWord(v.Index), true
	case Setword:
		return idx.GetWord(v.Index), true
	case Integer:
		return strconv.FormatInt(v.Value, 10), true
	case Decimal:
		return strconv.FormatFloat(v.Value, 'g', -1, 64), true
	case Boolean:
		return strconv.FormatBool(v.Value), true
	}
	return "", false
}

func NewBunchFromSeriesChecked(block TSeries, idx *Idxs) (Bunch, error) {
	data := make(map[string]struct{})
	for block.Pos() < block.Len() {
		pos := block.Pos()
		elem := block.Pop()
		key, ok := BunchKey(elem, idx)
		if !ok {
			return Bunch{}, fmt.Errorf("invalid bunch element %s at position %d; elements must be strings, words, numbers, or booleans", elem.Inspect(*idx), pos)
		}
		data[key] = struct{}{}
	}
	return Bunch{data}, nil
}

func NewBunchFromValuesChecked(values []Object, idx *Idxs) (Bunch, error) {
	data := make(map[string]struct{}, len(values))
	for pos, elem := range values {
		key, ok := BunchKey(elem, idx)
		if !ok {
			return Bunch{}, fmt.Errorf("invalid bunch element %s at position %d; elements must be strings, words, numbers, or booleans", elem.Inspect(*idx), pos)
		}
		data[key] = struct{}{}
	}
	return Bunch{data}, nil
}

func (i Bunch) Type() Type {
	return BunchType
}

func (i Bunch) SortedKeys() []string {
	keys := make([]string, 0, len(i.Data))
	for key := range i.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func (i Bunch) Inspect(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("[Bunch: ")
	for _, key := range i.SortedKeys() {
		bu.WriteString(strconv.Quote(key) + " ")
	}
	bu.WriteString("]")
	return bu.String()
}

func (i Bunch) Print(idxs Idxs) string {
	var bu strings.Builder
	bu.WriteString("Bunch[ ")
	for _, key := range i.SortedKeys() {
		bu.WriteString(strconv.Quote(key) + " ")
	}
	bu.WriteString("]")
	return bu.String()
}

func (i Bunch) Trace(msg string) {
	fmt.Print(msg + "(Bunch): ")
	fmt.Println(len(i.Data))
}

func (i Bunch) GetKind() int {
	return int(BunchType)
}

func (i Bunch) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	var oBunch Bunch
	switch v := o.(type) {
	case Bunch:
		oBunch = v
	case *Bunch:
		oBunch = *v
	default:
		return false
	}
	if len(i.Data) != len(oBunch.Data) {
		return false
	}
	for key := range i.Data {
		if _, ok := oBunch.Data[key]; !ok {
			return false
		}
	}
	return true
}

func (i Bunch) Dump(e Idxs) string {
	var bu strings.Builder
	bu.WriteString("bunch { ")
	for _, key := range i.SortedKeys() {
		bu.WriteString(strconv.Quote(key) + " ")
	}
	bu.WriteString("}")
	return bu.String()
}

func (i Bunch) DeepCopy() Object {
	data := make(map[string]struct{}, len(i.Data))
	for key := range i.Data {
		data[key] = struct{}{}
	}
	return Bunch{data}
}

func (i Bunch) Length() int {
	return len(i.Data)
}

func (i Bunch) Contains(key string) bool {
	_, ok := i.Data[key]
	return ok
}

func (i Bunch) Add(key string) bool {
	if _, ok := i.Data[key]; ok {
		return false
	}
	i.Data[key] = struct{}{}
	return true
}

func (i Bunch) Remove(key string) bool {
	if _, ok := i.Data[key]; !ok {
		return false
	}
	delete(i.Data, key)
	return true
}

func (i Bunch) Union(other Bunch) Bunch {
	data := make(map[string]struct{}, len(i.Data)+len(other.Data))
	for key := range i.Data {
		data[key] = struct{}{}
	}
	for key := range other.Data {
		data[key] = struct{}{}
	}
	return Bunch{data}
}

func (i Bunch) Intersection(other Bunch) Bunch {
	data := make(map[string]struct{})
	for key := range i.Data {
		if _, ok := other.Data[key]; ok {
			data[key] = struct{}{}
		}
	}
	return Bunch{data}
}

func (i Bunch) Difference(other Bunch) Bunch {
	data := make(map[string]struct{})
	for key := range i.Data {
		if _, ok := other.Data[key]; !ok {
			data[key] = struct{}{}
		}
	}
	return Bunch{data}
}

func (i Bunch) ToBlock() Block {
	keys := i.SortedKeys()
	values := make([]Object, len(keys))
	for n, key := range keys {
		values[n] = *NewString(key)
	}
	return *NewBlock(*NewTSeries(values))
}

//
// KIND
//

type Kind struct {
	Kind       Word
	Spec       Block
	Converters map[int]Block
}

func NewKind(kind Word, spec Block) *Kind {
	var o Kind // o := Kind{kind, spec}
	o.Kind = kind
	o.Spec = spec
	o.Converters = make(map[int]Block)
	return &o
}

func (i Kind) Type() Type {
	return KindType
}

func (i Kind) Inspect(e Idxs) string {
	// LONG DISPLAY OF FUNCTION NODES return "[Function: " + i.Spec.Inspect(e) + ", " + i.Body.Inspect(e) + "]"
	return "[Kind(" + i.Kind.Print(e) + "): " + i.Spec.Inspect(e) + "]"
}

func (i Kind) Print(e Idxs) string {
	return "Kind: " + i.Spec.Inspect(e)
}

func (i Kind) Trace(msg string) {
	fmt.Print(msg + " (Kind): ")
	fmt.Println(i.Spec)
}

func (i Kind) GetKind() int {
	return int(KindType)
}

func (i Kind) SetConverter(from int, spec Block) {
	i.Converters[from] = spec
}

func (i Kind) HasConverter(from int) bool {
	if _, ok := i.Converters[from]; ok {
		return true
	} else {
		return false
	}
}

func (i Kind) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oKind := o.(Kind)
	if !i.Kind.Equal(oKind.Kind) {
		return false
	}
	if !i.Spec.Equal(oKind.Spec) {
		return false
	}
	if len(i.Converters) != len(oKind.Converters) {
		return false
	}
	for k, v := range i.Converters {
		if !v.Equal(oKind.Converters[k]) {
			return false
		}
	}
	return true
}

func (i Kind) Dump(e Idxs) string {
	return fmt.Sprintf("kind %s %s", i.Kind.Dump(e), i.Spec.Dump(e))
}

//
// CONVERTER
//

type Converter struct {
	From Word
	To   Word
	Spec Block
}

func NewConverter(from Word, to Word, spec Block) *Converter {
	o := Converter{from, to, spec}
	return &o
}

func (i Converter) Type() Type {
	return ConverterType
}

func (i Converter) Inspect(e Idxs) string {
	// LONG DISPLAY OF FUNCTION NODES return "[Function: " + i.Spec.Inspect(e) + ", " + i.Body.Inspect(e) + "]"
	return "[" + i.Print(e) + "]"
}

func (i Converter) Print(e Idxs) string {
	return "Converter(" + i.From.Print(e) + "->" + i.To.Print(e) + "): " + i.Spec.Inspect(e)
}

func (i Converter) Trace(msg string) {
	fmt.Print(msg + " (Converter): ")
	fmt.Println(i.Spec)
}

func (i Converter) GetKind() int {
	return int(ConverterType)
}

func (i Converter) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oConverter := o.(Converter)
	if !i.From.Equal(oConverter.From) {
		return false
	}
	if !i.To.Equal(oConverter.To) {
		return false
	}
	if !i.Spec.Equal(oConverter.Spec) {
		return false
	}
	return true
}

func (i Converter) Dump(e Idxs) string {
	// Serializing converters is not supported
	return ""
}

//
// TIME
//

type Time struct {
	Value time.Time
}

func NewTime(val time.Time) *Time {
	nat := Time{val}
	return &nat
}

func (i Time) Type() Type {
	return TimeType
}

func (i Time) Inspect(e Idxs) string {
	return "[Time: " + i.Print(e) + "]"
}

func (i Time) Print(e Idxs) string {
	return i.Value.Format("2006-01-02 15:04:05")
}

func (i Time) Trace(msg string) {
	fmt.Print(msg + "(time): ")
	fmt.Println(i.Value)
}

func (i Time) GetKind() int {
	return int(TimeType)
}

func (i Time) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value.Equal(o.(Time).Value)
}

func (i Time) Dump(e Idxs) string {
	return i.Value.Format("2006-01-02T15:04:05")
}

//
// MATRIX
//

// Matrix represents a 2D matrix of float64 values (row-major storage)
// Element at (i,j) is stored at Data[i*Cols + j]
type Matrix struct {
	Data []float64
	Rows int
	Cols int
	Kind Word
}

// NewMatrix creates a new zero-initialized matrix with the given dimensions
func NewMatrix(rows, cols int) *Matrix {
	return &Matrix{
		Data: make([]float64, rows*cols),
		Rows: rows,
		Cols: cols,
		Kind: Word{0, false},
	}
}

// NewMatrixWithData creates a new matrix with the given data (row-major order)
func NewMatrixWithData(rows, cols int, data []float64) *Matrix {
	if len(data) != rows*cols {
		return nil
	}
	return &Matrix{
		Data: data,
		Rows: rows,
		Cols: cols,
		Kind: Word{0, false},
	}
}

// Get returns element at row i, column j (0-indexed)
func (m Matrix) Get(i, j int) float64 {
	return m.Data[i*m.Cols+j]
}

// Set sets element at row i, column j (0-indexed)
func (m *Matrix) Set(i, j int, val float64) {
	m.Data[i*m.Cols+j] = val
}

func (m Matrix) Type() Type {
	return MatrixType
}

func (m Matrix) Inspect(e Idxs) string {
	return fmt.Sprintf("[Matrix: %dx%d]", m.Rows, m.Cols)
}

func (m Matrix) Print(e Idxs) string {
	return fmt.Sprintf("M[%dx%d]", m.Rows, m.Cols)
}

func (m Matrix) Trace(msg string) {
	fmt.Printf("%s(Matrix): %dx%d\n", msg, m.Rows, m.Cols)
}

func (m Matrix) GetKind() int {
	return int(MatrixType)
}

func (m Matrix) Equal(o Object) bool {
	if m.Type() != o.Type() {
		return false
	}
	other := o.(Matrix)
	if m.Rows != other.Rows || m.Cols != other.Cols {
		return false
	}
	for i := range m.Data {
		if m.Data[i] != other.Data[i] {
			return false
		}
	}
	return true
}

func (m Matrix) Dump(e Idxs) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("matrix %d %d { ", m.Rows, m.Cols))
	for _, v := range m.Data {
		b.WriteString(fmt.Sprintf("%f ", v))
	}
	b.WriteString("}")
	return b.String()
}

//
// VARBUILTIN FUNCTION
//

// VarBuiltinFunction represents a function signature of variadic builtin functions.
type VarBuiltinFunction func(ps *ProgramState, args ...Object) Object

// VarBuiltin represents a builtin function with variadic arguments.
type VarBuiltin struct {
	Fn            VarBuiltinFunction
	Argsn         int
	AcceptFailure bool
	Pure          bool
	Effect        EffectKind
	Doc           string
}

func NewVarBuiltin(fn VarBuiltinFunction, argsn int, acceptFailure bool, pure bool, doc string) *VarBuiltin {
	bl := VarBuiltin{Fn: fn, Argsn: argsn, AcceptFailure: acceptFailure, Pure: pure, Doc: doc}
	return &bl
}

func (b VarBuiltin) Type() Type {
	return VarBuiltinType
}

func (b VarBuiltin) Inspect(e Idxs) string {
	return "[" + b.Print(e) + "]"
}

func (b VarBuiltin) Print(e Idxs) string {
	var pure string
	if b.Pure {
		pure = "Pure "
	}
	return pure + "Varbuiltin(" + strconv.Itoa(b.Argsn) + "): " + b.Doc
}

func (i VarBuiltin) Trace(msg string) {
	fmt.Print(msg + " (varbuiltin): ")
	fmt.Println(i.Argsn)
}

func (i VarBuiltin) GetKind() int {
	return int(VarBuiltinType)
}

func (i VarBuiltin) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oVarBuiltin := o.(VarBuiltin)
	if i.Argsn != oVarBuiltin.Argsn {
		return false
	}
	if i.AcceptFailure != oVarBuiltin.AcceptFailure {
		return false
	}
	if i.Pure != oVarBuiltin.Pure {
		return false
	}
	if i.Effect != oVarBuiltin.Effect {
		return false
	}
	return true
}

func (i VarBuiltin) Dump(e Idxs) string {
	// Serializing builtins is not supported
	return ""
}

//
// FLAGWORD
//

type Flagword struct {
	ShortIndex int // Index for short flag name (e.g., "v" for -v), -1 if none
	LongIndex  int // Index for long flag name (e.g., "verbose" for --verbose), -1 if none
}

func NewFlagword(shortIndex, longIndex int) *Flagword {
	nat := Flagword{shortIndex, longIndex}
	return &nat
}

func NewFlagwordShort(shortIndex int) *Flagword {
	nat := Flagword{shortIndex, -1}
	return &nat
}

func NewFlagwordLong(longIndex int) *Flagword {
	nat := Flagword{-1, longIndex}
	return &nat
}

func (i Flagword) Type() Type {
	return FlagwordType
}

func (i Flagword) Inspect(e Idxs) string {
	var shortName, longName string
	if i.ShortIndex >= 0 {
		shortName = e.GetWord(i.ShortIndex)
	}
	if i.LongIndex >= 0 {
		longName = e.GetWord(i.LongIndex)
	}

	if i.ShortIndex >= 0 && i.LongIndex >= 0 {
		return "[Flagword: -" + shortName + "/--" + longName + "]"
	} else if i.ShortIndex >= 0 {
		return "[Flagword: -" + shortName + "]"
	} else if i.LongIndex >= 0 {
		return "[Flagword: --" + longName + "]"
	}
	return "[Flagword: invalid]"
}

func (i Flagword) Print(e Idxs) string {
	var shortName, longName string
	if i.ShortIndex >= 0 {
		shortName = e.GetWord(i.ShortIndex)
	}
	if i.LongIndex >= 0 {
		longName = e.GetWord(i.LongIndex)
	}

	if i.ShortIndex >= 0 && i.LongIndex >= 0 {
		return "-" + shortName + "/--" + longName
	} else if i.ShortIndex >= 0 {
		return "-" + shortName
	} else if i.LongIndex >= 0 {
		return "--" + longName
	}
	return "invalid-flag"
}

func (i Flagword) Trace(msg string) {
	fmt.Print(msg + " (flagword): ")
	fmt.Printf("short=%d, long=%d\n", i.ShortIndex, i.LongIndex)
}

func (i Flagword) GetKind() int {
	return int(FlagwordType)
}

func (i Flagword) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	fw := o.(Flagword)

	// Flags are equal if:
	// 1. They have matching short names OR
	// 2. They have matching long names

	shortMatch := (i.ShortIndex >= 0 && fw.ShortIndex >= 0 && i.ShortIndex == fw.ShortIndex)
	longMatch := (i.LongIndex >= 0 && fw.LongIndex >= 0 && i.LongIndex == fw.LongIndex)

	return shortMatch || longMatch
}

func (i Flagword) Dump(e Idxs) string {
	var shortName, longName string
	if i.ShortIndex >= 0 {
		shortName = e.GetWord(i.ShortIndex)
	}
	if i.LongIndex >= 0 {
		longName = e.GetWord(i.LongIndex)
	}

	if i.ShortIndex >= 0 && i.LongIndex >= 0 {
		return "-" + shortName + "/--" + longName
	} else if i.ShortIndex >= 0 {
		return "-" + shortName
	} else if i.LongIndex >= 0 {
		return "--" + longName
	}
	return "invalid-flag"
}

func (i Flagword) GetShortName(e Idxs) string {
	if i.ShortIndex >= 0 {
		return e.GetWord(i.ShortIndex)
	}
	return ""
}

func (i Flagword) GetLongName(e Idxs) string {
	if i.LongIndex >= 0 {
		return e.GetWord(i.LongIndex)
	}
	return ""
}

func (i Flagword) HasShort() bool {
	return i.ShortIndex >= 0
}

func (i Flagword) HasLong() bool {
	return i.LongIndex >= 0
}

//
// SECRET
//

type Secret struct {
	Value string `bson:"value"`
}

func NewSecret(val string) *Secret {
	nat := Secret{val}
	return &nat
}

func (i Secret) Type() Type {
	return SecretType
}

func (i Secret) Inspect(e Idxs) string {
	return "[Secret: ********]"
}

func (i Secret) Print(e Idxs) string {
	return "********"
}

func (i Secret) Trace(msg string) {
	fmt.Print(msg + "(secret): ")
	fmt.Println("********")
}

func (i Secret) GetKind() int {
	return int(SecretType)
}

func (i Secret) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	return i.Value == o.(Secret).Value
}

func (i Secret) Dump(e Idxs) string {
	return "secret \"********\""
}

//
// LAZYVALUE
//

// LazyValue represents a lazy (deferred) value that wraps a block of code.
// The block is only evaluated when forced with the _! builtin.
// State: 0 = Frozen (unevaluated), 1 = Thawed (evaluated and cached), 2 = Error
type LazyValue struct {
	Block  Block
	Ctx    *RyeCtx
	Result Object // The cached active value
	State  int    // 0: Frozen, 1: Thawed, 2: Error
}

func NewLazyValue(block Block, ctx *RyeCtx) *LazyValue {
	ctx.Preserve()
	return &LazyValue{Block: block, Ctx: ctx, Result: nil, State: 0}
}

func (i *LazyValue) Type() Type {
	return LazyValueType
}

func (i *LazyValue) Inspect(e Idxs) string {
	switch i.State {
	case 0:
		return "[LazyValue: frozen]"
	case 1:
		return "[LazyValue: thawed " + i.Result.Inspect(e) + "]"
	case 2:
		return "[LazyValue: error]"
	default:
		return "[LazyValue: unknown]"
	}
}

func (i *LazyValue) Print(e Idxs) string {
	switch i.State {
	case 0:
		return "[LazyValue: frozen]"
	case 1:
		return i.Result.Print(e)
	case 2:
		return "[LazyValue: error]"
	default:
		return "[LazyValue: unknown]"
	}
}

func (i *LazyValue) Trace(msg string) {
	fmt.Print(msg + "(lazyvalue): ")
	fmt.Println("state:", i.State)
}

func (i *LazyValue) GetKind() int {
	return int(LazyValueType)
}

func (i *LazyValue) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oLazy, ok := o.(*LazyValue)
	if !ok {
		return false
	}
	if i.State != oLazy.State {
		return false
	}
	if !i.Block.Equal(oLazy.Block) {
		return false
	}
	if i.State == 1 && oLazy.State == 1 {
		return i.Result.Equal(oLazy.Result)
	}
	return true
}

func (i *LazyValue) Dump(e Idxs) string {
	return "lazy " + i.Block.Dump(e)
}
