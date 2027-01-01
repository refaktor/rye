package env

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Context represents a unified interface for all context types (RyeCtx, PersistentCtx, etc.)
type Context interface {
	Object // Embed the existing Object interface

	// Core context operations
	Get(word int) (Object, bool)
	GetCurrent(word int) (Object, bool) // Gets only from current context, not parent chain
	Get2(word int) (Object, bool, Context)
	Set(word int, val Object) Object
	Mod(word int, val Object) bool
	Unset(word int, idxs *Idxs) Object
	SetNew(word int, val Object, idxs *Idxs) bool

	// Variable tracking
	MarkAsVariable(word int)
	IsVariable(word int) bool

	// Context hierarchy
	GetParent() Context
	SetParent(parent Context)

	// Context management
	Copy() Context
	Clear()
	GetState() map[int]Object

	// Utility methods
	GetWords(idxs Idxs) Block
	GetWordsAsStrings(idxs Idxs) Block
	Preview(idxs Idxs, filter string) string
	DumpBare(e Idxs) string

	// Context-specific fields (for compatibility)
	GetDoc() string
	SetDoc(doc string)
	GetKindWord() Word
	SetKindWord(kind Word)

	// Type-specific getters
	GetInteger(word string, idxs *Idxs) (Integer, bool)
	GetString(word string, idxs *Idxs) (String, bool)
	GetFunction(word string, idxs *Idxs) (Function, bool)
	GetList(word string, idxs *Idxs) (List, bool)
	GetDict(word string, idxs *Idxs) (Dict, bool)
	GetBlock(word string, idxs *Idxs) (Block, bool)
	GetContext(word string, idxs *Idxs) (Context, bool)

	// Type-specific getters with defaults
	GetIntegerOr(word string, idxs *Idxs, defaultVal int64) int64
	GetStringOr(word string, idxs *Idxs, defaultVal string) string
	GetFunctionOr(word string, idxs *Idxs, defaultVal Function) Function
	GetListOr(word string, idxs *Idxs, defaultVal List) List
	GetDictOr(word string, idxs *Idxs, defaultVal Dict) Dict
	GetBlockOr(word string, idxs *Idxs, defaultVal Block) Block
	GetContextOr(word string, idxs *Idxs, defaultVal Context) Context

	// Conversion methods for backward compatibility
	AsRyeCtx() *RyeCtx
}

/* type Envi interface {
	Get(word int) (Object, bool)
	Set(word int, val Object) Object
} */

// This is experimental env without map for Functions with up to two variables

type EnvR2 struct {
	Var1   Object
	Var2   Object
	parent *RyeCtx
	kind   Word
}

type RyeCtx struct {
	state           map[int]Object
	varFlags        map[int]bool    // Tracks which words are variables
	observers       map[int][]Block // Observers for variable changes: word index -> observer blocks
	hasAnyObservers bool            // Fast-path flag: true if any observers exist in this context
	Parent          *RyeCtx
	Kind            Word
	Doc             string
	locked          bool
	IsClosure       bool // Context has escaped (possibly through a descendant); must not be pooled
}

func NewEnv(par *RyeCtx) *RyeCtx {
	// Ordinary contexts can outlive the call that creates them. Pooled call
	// contexts attach their parent separately and do not take this escape path.
	par.Preserve()
	var e RyeCtx
	e.state = make(map[int]Object)
	e.varFlags = make(map[int]bool)
	e.observers = make(map[int][]Block)
	e.Parent = par
	return &e
}

func NewEnv2(par *RyeCtx, doc string) *RyeCtx {
	par.Preserve()
	var e RyeCtx
	e.state = make(map[int]Object)
	e.varFlags = make(map[int]bool)
	e.observers = make(map[int][]Block)
	e.Parent = par
	e.Doc = doc
	return &e
}

func (e *RyeCtx) isContextOrParent(ctx *RyeCtx) bool {
	if ctx == nil {
		return false
	}
	// Check if ctx is the same as e or if ctx is a child of e
	// This means we check if e is in the parent chain of ctx
	current := ctx
	for current != nil {
		if current == e {
			return true
		}
		current = current.Parent
	}
	return false
}

func (e *RyeCtx) Copy() Context {
	nc := NewEnv(e.Parent)
	cp := make(map[int]Object)
	for k, v := range e.state {
		// move contexts of functions (closures) to this new context
		if fn, ok := v.(Function); ok {
			// fmt.Printf("**** Function found, fn.Ctx=%p, e=%p\n", fn.Ctx, e)
			// fmt.Printf("**** fn.Ctx.Parent=%p, e.Parent=%p\n", fn.Ctx.Parent, e.Parent)
			// Check if the function's context should be updated to the new context
			// This handles cases where the function was created with 'current' or similar
			// We should update the function's context if:
			// 1. It's exactly the same context (fn.Ctx == e)
			// 2. The function's context is the same as the context being copied (they have the same parent)
			// 3. The function's context is a child of the context being copied
			if fn.Ctx == e ||
				e.isContextOrParent(fn.Ctx) ||
				(fn.Ctx != nil &&
					fn.Ctx.Parent != nil &&
					e.Parent != nil &&
					fn.Ctx.Parent == e.Parent &&
					fn.Ctx != e.Parent) {
				//					fmt.Println("CTX IS THE SAME OR RELATED ... COPY")
				fn.Ctx = nc
				if fn.Lexical {
					nc.Preserve()
				}
				cp[k] = fn // store the modified function
			} else {
				// fmt.Println("CTX IS DIFFERENT - NOT COPYING")
				cp[k] = v // store the original function
			}
		} else {
			cp[k] = v
		}
	}
	cpVarFlags := make(map[int]bool)
	for k, v := range e.varFlags {
		cpVarFlags[k] = v
	}
	cpObservers := make(map[int][]Block)
	for k, v := range e.observers {
		// Make a copy of the observer slice
		observersCopy := make([]Block, len(v))
		copy(observersCopy, v)
		cpObservers[k] = observersCopy
	}
	nc.state = cp
	nc.varFlags = cpVarFlags
	nc.observers = cpObservers
	nc.Kind = e.Kind
	nc.locked = e.locked
	nc.IsClosure = e.IsClosure
	return nc
}

// DeepCopy creates a deep copy of the RyeCtx using deep copying for all objects
func (e *RyeCtx) DeepCopy() Context {
	nc := NewEnv(e.Parent)
	cp := make(map[int]Object)
	for k, v := range e.state {
		// Use deep copying for all objects
		cp[k] = DeepCopyObject(v)
	}
	cpVarFlags := make(map[int]bool)
	for k, v := range e.varFlags {
		cpVarFlags[k] = v
	}
	cpObservers := make(map[int][]Block)
	for k, v := range e.observers {
		// Make a copy of the observer slice with deep copied blocks
		observersCopy := make([]Block, len(v))
		for i, block := range v {
			observersCopy[i] = DeepCopyObject(block).(Block)
		}
		cpObservers[k] = observersCopy
	}
	nc.state = cp
	nc.varFlags = cpVarFlags
	nc.observers = cpObservers
	nc.Kind = e.Kind
	nc.locked = e.locked
	nc.IsClosure = e.IsClosure
	return nc
}

func (e *RyeCtx) Clear() {
	clear(e.state)
}

// Preserve prevents recycling of a context and all reachable ancestors.
// Parents can change even after capture, so revisit already preserved contexts.
// The visited set also makes this safe for cyclic context graphs. This is an
// escape path, not part of ordinary call acquisition or release.
// As with context mutation, callers must provide execution-local ownership.
func (e *RyeCtx) Preserve() {
	// Mark along the fast pointer's entire path. If it catches the slow
	// pointer it has already visited every ancestor in the cycle.
	slow := e
	for e != nil {
		e.IsClosure = true
		e = e.Parent
		if e == nil {
			return
		}
		e.IsClosure = true
		e = e.Parent
		slow = slow.Parent
		if e == slow {
			return
		}
	}
}

// ResetForPool releases references and metadata while retaining map storage.
// It must only be called for an exclusively owned, non-escaped call context.
// Clear deliberately retains its existing public semantics.
func (e *RyeCtx) ResetForPool() {
	clear(e.state)
	clear(e.varFlags)
	clear(e.observers)
	e.hasAnyObservers = false
	e.Parent = nil
	e.Kind = Word{}
	e.Doc = ""
	e.locked = false
	e.IsClosure = false
}

func (e *RyeCtx) GetState() map[int]Object {
	return e.state
}

func (e *RyeCtx) Print(idxs Idxs) string {
	var bu strings.Builder
	totalWords := len(e.state)
	bu.WriteString(fmt.Sprintf("[Context (%s) \"%s\": %d words - ", e.Kind.Print(idxs), e.Doc, totalWords))

	// Collect keys and sort them for consistent output
	keys := make([]int, 0, len(e.state))
	for k := range e.state {
		keys = append(keys, k)
	}
	sort.Ints(keys)

	// Print only first 8 words
	count := 0
	maxWords := 8
	for _, k := range keys {
		if count >= maxWords {
			break
		}
		// v := e.state[k]
		bu.WriteString(idxs.GetWord(k) + ", ")
		//ctx, ok := v.(*RyeCtx)
		// if ok || &ctx == &e {
		//	bu.WriteString(" [self reference] ")
		// } else {
		//	bu.WriteString(v.Inspect(idxs) + " ")
		// }
		count++
	}

	if totalWords > maxWords {
		bu.WriteString("...")
	}
	bu.WriteString("]")
	return bu.String()
}

const reset = "\x1b[0m"
const reset2 = "\033[39;49m"

const color_word = "\x1b[38;5;45m"
const color_word2 = "\033[38;5;214m"
const color_num2 = "\033[38;5;202m"
const color_string2 = "\033[38;5;148m"
const color_comment = "\033[38;5;247m"

func (e *RyeCtx) Preview(idxs Idxs, filter string) string {
	var bu strings.Builder
	var ks string
	if e.GetKind() > 0 {
		ks = " (" + e.Kind.Print(idxs) + ") "
	}
	bu.WriteString("Context" + ks + ":")
	if e.Doc > "" {
		bu.WriteString("\n\r\"" + e.Doc + "\"")
	}
	arr := make([]string, 0)
	i := 0
	for k, v := range e.state {
		str1 := idxs.GetWord(k)
		if strings.Contains(str1, filter) {
			var color string
			switch idxs.GetWord(int(v.Type())) {
			case "builtin":
				color = color_word2
			case "context":
				color = color_num2
			case "function":
				color = color_word
			default:
				color = color_string2
			}
			var strVal string
			ctx, ok := v.(*RyeCtx)
			if ok && ctx == e {
				strVal = " [self reference]"
			} else {
				strVal = v.Inspect(idxs)
			}
			arr = append(arr, str1+" "+reset+color_comment+strVal+reset+"|||"+color) // idxs.GetWord(v.GetKind()
			// bu.WriteString(" " + idxs.GetWord(k) + ": " + v.Inspect(idxs) + "\n")
			i += 1
		}
	}
	sort.Strings(arr)
	for aa := range arr {
		line := arr[aa]
		pars := strings.Split(line, "|||")
		bu.WriteString("\n\r " + pars[1] + pars[0])
	}
	return bu.String()
}

// TODO -- unify these previews
func (e *RyeCtx) PreviewByType(idxs Idxs, typeFilter string) string {
	var bu strings.Builder
	var ks string
	if e.GetKind() > 0 {
		ks = " (" + e.Kind.Print(idxs) + ") "
	}
	bu.WriteString("Context" + ks + " (filtered by type: " + typeFilter + "):")
	if e.Doc > "" {
		bu.WriteString("\n\r\"" + e.Doc + "\"")
	}
	arr := make([]string, 0)
	i := 0
	for k, v := range e.state {
		objectType := idxs.GetWord(int(v.Type()))
		if objectType == typeFilter {
			str1 := idxs.GetWord(k)
			var color string
			switch objectType {
			case "builtin":
				color = color_word2
			case "context":
				color = color_num2
			case "function":
				color = color_word
			default:
				color = color_string2
			}
			var strVal string
			ctx, ok := v.(*RyeCtx)
			if ok && ctx == e {
				strVal = " [self reference]"
			} else {
				strVal = v.Inspect(idxs)
			}
			arr = append(arr, str1+" "+reset+color_comment+strVal+reset+"|||"+color)
			i += 1
		}
	}
	sort.Strings(arr)
	for aa := range arr {
		line := arr[aa]
		pars := strings.Split(line, "|||")
		bu.WriteString("\n\r " + pars[1] + pars[0])
	}
	return bu.String()
}

func (e *RyeCtx) PreviewByRegex(idxs Idxs, regexFilter interface{ MatchString(string) bool }) string {
	var bu strings.Builder
	var ks string
	if e.GetKind() > 0 {
		ks = " (" + e.Kind.Print(idxs) + ") "
	}
	bu.WriteString("Context" + ks + " (filtered by regex):")
	if e.Doc > "" {
		bu.WriteString("\n\r\"" + e.Doc + "\"")
	}
	arr := make([]string, 0)
	i := 0
	for k, v := range e.state {
		str1 := idxs.GetWord(k)
		if regexFilter.MatchString(str1) {
			var color string
			switch idxs.GetWord(int(v.Type())) {
			case "builtin":
				color = color_word2
			case "context":
				color = color_num2
			case "function":
				color = color_word
			default:
				color = color_string2
			}
			var strVal string
			ctx, ok := v.(*RyeCtx)
			if ok && ctx == e {
				strVal = " [self reference]"
			} else {
				strVal = v.Inspect(idxs)
			}
			arr = append(arr, str1+" "+reset+color_comment+strVal+reset+"|||"+color)
			i += 1
		}
	}
	sort.Strings(arr)
	for aa := range arr {
		line := arr[aa]
		pars := strings.Split(line, "|||")
		bu.WriteString("\n\r " + pars[1] + pars[0])
	}
	return bu.String()
}

// Type returns the type of the Integer.
func (i *RyeCtx) Type() Type {
	return ContextType
}

// Inspect returns a string representation of the Integer.
func (i *RyeCtx) Inspect(e Idxs) string {
	return i.Print(e)
}

func (i *RyeCtx) Trace(msg string) {
	fmt.Print(msg + "(env): ")
	//fmt.Println(i.Value)
}

func (i *RyeCtx) GetKind() int {
	return i.Kind.Index
}

func (e *RyeCtx) GetWordsAsStrings(idxs Idxs) Block {
	objs := make([]Object, len(e.state))
	idx := 0
	for k := range e.state {
		objs[idx] = *NewString(idxs.GetWord(k))
		idx += 1
	}
	return *NewBlock(*NewTSeries(objs))
}

func (e *RyeCtx) GetWords(idxs Idxs) Block {
	objs := make([]Object, len(e.state))
	idx := 0
	for k := range e.state {
		objs[idx] = *NewWord(k)
		idx += 1
	}
	return *NewBlock(*NewTSeries(objs))
}

func (i *RyeCtx) Equal(o Object) bool {
	if i.Type() != o.Type() {
		return false
	}
	oCtx, ok2 := o.(*RyeCtx)
	if !ok2 {
		return false
	}
	oCtx = oCtx
	if len(i.state) != len(oCtx.state) {
		return false
	}
	for k, v := range i.state {
		if !v.Equal(oCtx.state[k]) {
			return false
		}
	}
	if i.Parent != oCtx.Parent {
		return false
	}
	if i.Kind != oCtx.Kind {
		return false
	}
	if i.locked != oCtx.locked {
		return false
	}
	return true
}

func (i *RyeCtx) Dump(e Idxs) string {
	var bu strings.Builder
	bu.WriteString("context {\n")
	//bu.WriteString(fmt.Sprintf("doc \"%s\"\n", i.Doc))
	bu.WriteString(i.DumpBare(e))
	bu.WriteString("}")
	return bu.String()
}

// DumpBare returns the string representation of the context without wraping it in context { ... }
func (i *RyeCtx) DumpBare(e Idxs) string {
	var bu strings.Builder
	for j := 0; j < e.GetWordCount(); j++ {
		if val, ok := i.state[j]; ok {
			if val.Type() != BuiltinType {
				bu.WriteString(fmt.Sprintf("%s: %s\n", e.GetWord(j), val.Dump(e)))
			}
		}
	}
	return bu.String()
}

/*func (e *Env) Get(word int) (*Object, bool) {
	obj, exists := e.state[word]
	// recursively look at outer Environments ...
	// only specific functions should do this and ounly for function values ... but there is only global env maybe
	// this is simple environment setup, but we will for the sake of safety and speed change this probably
	// maybe some caching here ... or we could inject functions directly into locked series like some idea was to avoid variable lookup
	if !exists && e.parent != nil {
		par := *e.parent
		obj1, exists1 := par.Get(word)
		if exists1 {
			obj = *obj1
			exists = exists1
		}
	}
	return &obj, exists
}*/

func (e *RyeCtx) GetCurrent(word int) (Object, bool) {
	obj, exists := e.state[word]
	return obj, exists
}

func (e *RyeCtx) Get(word int) (Object, bool) {
	// Fast path: check current context first
	if obj, exists := e.state[word]; exists {
		return obj, true
	}
	// Walk parent chain without recursion (avoids stack frames and struct copies)
	for ctx := e.Parent; ctx != nil; ctx = ctx.Parent {
		if obj, exists := ctx.state[word]; exists {
			return obj, true
		}
	}
	return nil, false
}

func (e *RyeCtx) Get2(word int) (Object, bool, Context) {
	// Fast path: check current context first
	if obj, exists := e.state[word]; exists {
		return obj, true, e
	}
	// Walk parent chain without recursion
	for ctx := e.Parent; ctx != nil; ctx = ctx.Parent {
		if obj, exists := ctx.state[word]; exists {
			return obj, true, ctx
		}
	}
	return nil, false, e
}

func (e *RyeCtx) Set(word int, val Object) Object {
	if _, exists := e.state[word]; exists {
		return *NewError("Can't set already set word, try using modword!")
	} else {
		e.state[word] = val
		delete(e.varFlags, word)
		return val
	}
}

// BindParameter installs a constant local, replacing any old binding (fn\inside).
// A fresh call context has no variable flags to remove.
func (e *RyeCtx) BindParameter(word int, val Object) {
	e.state[word] = val
	if len(e.varFlags) != 0 {
		delete(e.varFlags, word)
	}
}

// SetVar sets a word in the context, marking it as a variable (mutable with word::).
// Unlike Set, it allows overwriting existing values.
func (e *RyeCtx) SetVar(word int, val Object) Object {
	e.state[word] = val
	e.varFlags[word] = true
	return val
}

func (e *RyeCtx) Unset(word int, idxs *Idxs) Object {
	if _, exists := e.state[word]; !exists {
		return *NewError("Can't unset non-existing word " + idxs.GetWord(word) + " in this context")
	} else {
		delete(e.state, word)
		delete(e.varFlags, word)
		return NewInteger(1)
	}
}

func (e *RyeCtx) SetNew(word int, val Object, idxs *Idxs) bool {
	if _, exists := e.state[word]; exists {
		return false
	} else {
		e.state[word] = val
		delete(e.varFlags, word)
		return true
	}
}

// Mark a word as a variable
func (e *RyeCtx) MarkAsVariable(word int) {
	e.varFlags[word] = true
}

// Check if a word is a variable
func (e *RyeCtx) IsVariable(word int) bool {
	// A local binding shadows the parent's mutability as well as its value.
	if _, exists := e.state[word]; exists {
		return e.varFlags[word]
	}
	// Fast path: check current context first
	if isVar, exists := e.varFlags[word]; exists && isVar {
		return true
	}
	// Walk parent chain without recursion
	for ctx := e.Parent; ctx != nil; ctx = ctx.Parent {
		if _, exists := ctx.state[word]; exists {
			return ctx.varFlags[word]
		}
	}
	// Not a variable in this context or any parent
	return false
}

// ModResult represents the result of a Mod operation
type ModResult int

const (
	ModOK              ModResult = 0 // Modification succeeded
	ModErrConstant     ModResult = 1 // Word is a constant, cannot be modified
	ModErrTypeMismatch ModResult = 2 // Type mismatch between existing and new value
)

func (e *RyeCtx) Mod(word int, val Object) bool {
	result, _ := e.ModWithInfo(word, val)
	return result == ModOK
}

// emptyTypeOf returns the declared type of a typed empty failure value.
func emptyTypeOf(val Object) (Type, bool) {
	switch v := val.(type) {
	case Error:
		if v.Status == ErrorStatusEmpty {
			return v.EmptyType, true
		}
	case *Error:
		if v != nil && v.Status == ErrorStatusEmpty {
			return v.EmptyType, true
		}
	}
	return 0, false
}

// effectiveType is the type a value contributes to variable constancy.
// A typed empty contributes its declared underlying type; all other values
// contribute their ordinary Type().
func effectiveType(val Object) Type {
	if typ, ok := emptyTypeOf(val); ok {
		return typ
	}
	return val.Type()
}

// EffectiveType returns the type a value contributes to variable constancy.
func EffectiveType(val Object) Type { return effectiveType(val) }

func assignmentTypesCompatible(existing Object, next Object) bool {
	return effectiveType(existing) == effectiveType(next)
}

// ModWithInfo modifies a word and returns detailed information about the result.
// Returns (ModResult, existingType) where existingType is the type of the existing value if there's a mismatch.
func (e *RyeCtx) ModWithInfo(word int, val Object) (ModResult, Type) {
	if existingVal, exists := e.state[word]; exists {
		// Word exists, check if it's a variable
		if !e.varFlags[word] {
			// Cannot modify constants
			return ModErrConstant, 0
		}
		// Typed empty values keep their declared type until a value is assigned.
		// Ordinary variables are dynamically typed and may change type currently , but
		// the idea is that types will need to be retained #TODO
		if existingType, typedEmpty := emptyTypeOf(existingVal); typedEmpty {
			if effectiveType(val) != existingType {
				return ModErrTypeMismatch, existingType
			}
		}
	} else {
		// Word doesn't exist, create it as a variable
		e.MarkAsVariable(word)
	}
	e.state[word] = val
	return ModOK, 0
}

// GetParent returns the parent context
func (e *RyeCtx) GetParent() Context {
	if e.Parent == nil {
		return nil
	}
	return e.Parent
}

// SetParent sets the parent context
func (e *RyeCtx) SetParent(parent Context) {
	if parent == nil {
		e.Parent = nil
	} else {
		// Type assert to *RyeCtx since that's what we're currently using
		if ryeCtx, ok := parent.(*RyeCtx); ok {
			e.Parent = ryeCtx
		}
	}
}

// GetDoc returns the documentation string
func (e *RyeCtx) GetDoc() string {
	return e.Doc
}

// SetDoc sets the documentation string
func (e *RyeCtx) SetDoc(doc string) {
	e.Doc = doc
}

// GetKindWord returns the Kind as a Word
func (e *RyeCtx) GetKindWord() Word {
	return e.Kind
}

// SetKindWord sets the Kind
func (e *RyeCtx) SetKindWord(kind Word) {
	e.Kind = kind
}

// AsRyeCtx returns the context as a *RyeCtx for backward compatibility
func (e *RyeCtx) AsRyeCtx() *RyeCtx {
	return e
}

// Type-specific getters

func (e *RyeCtx) GetInteger(word string, idxs *Idxs) (Integer, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return Integer{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return Integer{}, false
	}
	if integer, ok := obj.(Integer); ok {
		return integer, true
	}
	return Integer{}, false
}

func (e *RyeCtx) GetString(word string, idxs *Idxs) (String, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return String{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return String{}, false
	}
	if str, ok := obj.(String); ok {
		return str, true
	}
	return String{}, false
}

func (e *RyeCtx) GetFunction(word string, idxs *Idxs) (Function, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return Function{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return Function{}, false
	}
	if fn, ok := obj.(Function); ok {
		return fn, true
	}
	return Function{}, false
}

func (e *RyeCtx) GetList(word string, idxs *Idxs) (List, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return List{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return List{}, false
	}
	if list, ok := obj.(List); ok {
		return list, true
	}
	return List{}, false
}

func (e *RyeCtx) GetDict(word string, idxs *Idxs) (Dict, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return Dict{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return Dict{}, false
	}
	if dict, ok := obj.(Dict); ok {
		return dict, true
	}
	return Dict{}, false
}

func (e *RyeCtx) GetBlock(word string, idxs *Idxs) (Block, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return Block{}, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return Block{}, false
	}
	if block, ok := obj.(Block); ok {
		return block, true
	}
	return Block{}, false
}

func (e *RyeCtx) GetContext(word string, idxs *Idxs) (Context, bool) {
	wordIndex, found := idxs.GetIndex(word)
	if !found {
		return nil, false
	}
	obj, exists := e.Get(wordIndex)
	if !exists {
		return nil, false
	}
	if ctx, ok := obj.(Context); ok {
		return ctx, true
	}
	// Also handle *RyeCtx which implements Context
	if ryeCtx, ok := obj.(*RyeCtx); ok {
		return ryeCtx, true
	}
	return nil, false
}

// Type-specific getters with defaults

func (e *RyeCtx) GetIntegerOr(word string, idxs *Idxs, defaultVal int64) int64 {
	if integer, ok := e.GetInteger(word, idxs); ok {
		return integer.Value
	}
	return defaultVal
}

func (e *RyeCtx) GetStringOr(word string, idxs *Idxs, defaultVal string) string {
	if str, ok := e.GetString(word, idxs); ok {
		return str.Value
	}
	return defaultVal
}

func (e *RyeCtx) GetFunctionOr(word string, idxs *Idxs, defaultVal Function) Function {
	if fn, ok := e.GetFunction(word, idxs); ok {
		return fn
	}
	return defaultVal
}

func (e *RyeCtx) GetListOr(word string, idxs *Idxs, defaultVal List) List {
	if list, ok := e.GetList(word, idxs); ok {
		return list
	}
	return defaultVal
}

func (e *RyeCtx) GetDictOr(word string, idxs *Idxs, defaultVal Dict) Dict {
	if dict, ok := e.GetDict(word, idxs); ok {
		return dict
	}
	return defaultVal
}

func (e *RyeCtx) GetBlockOr(word string, idxs *Idxs, defaultVal Block) Block {
	if block, ok := e.GetBlock(word, idxs); ok {
		return block
	}
	return defaultVal
}

func (e *RyeCtx) GetContextOr(word string, idxs *Idxs, defaultVal Context) Context {
	if ctx, ok := e.GetContext(word, idxs); ok {
		return ctx
	}
	return defaultVal
}

// Observer management methods for context-level observers

// AddObserver registers an observer block for a specific word in this context
func (e *RyeCtx) AddObserver(wordIndex int, observerBlock Block) {
	e.observers[wordIndex] = append(e.observers[wordIndex], observerBlock)
	e.hasAnyObservers = true  // Set context-level fast-path flag
	GlobalHasObservers = true // Set global fast-path flag
}

// HasObservers checks if there are any observers for a word in this context
func (e *RyeCtx) HasObservers(wordIndex int) bool {
	observers, exists := e.observers[wordIndex]
	return exists && len(observers) > 0
}

// HasAnyObserversInChain checks if this context or any parent has any observers at all
// This is a fast-path check to skip observer processing entirely when none exist
func (e *RyeCtx) HasAnyObserversInChain() bool {
	ctx := e
	for ctx != nil {
		if ctx.hasAnyObservers {
			return true
		}
		ctx = ctx.Parent
	}
	return false
}

// GetObservers returns a copy of observers for a word in this context
func (e *RyeCtx) GetObservers(wordIndex int) []Block {
	observers, exists := e.observers[wordIndex]
	if !exists || len(observers) == 0 {
		return nil
	}
	// Return a copy to avoid race conditions
	result := make([]Block, len(observers))
	copy(result, observers)
	return result
}

// RemoveObserver removes a specific observer from this context (for potential future use)
func (e *RyeCtx) RemoveObserver(wordIndex int, observerBlock Block) {
	observers, exists := e.observers[wordIndex]
	if !exists {
		return
	}

	// Remove the observer from the list
	for i, obs := range observers {
		if obs.Equal(observerBlock) {
			// Remove by swapping with last element and truncating
			observers[i] = observers[len(observers)-1]
			e.observers[wordIndex] = observers[:len(observers)-1]
			break
		}
	}

	// Clean up empty slices
	if len(e.observers[wordIndex]) == 0 {
		delete(e.observers, wordIndex)
	}
}

// LocationNode represents a source location marker in the code
// These nodes are inserted during parsing and ignored during evaluation
// They're only used for error reporting to find the nearest source location
type LocationNode struct {
	Filename   string
	Line       int
	Column     int
	SourceLine string // The actual line of source code for better error display
}

// Implement Object interface for LocationNode
func (ln LocationNode) Type() Type { return LocationNodeType }
func (ln LocationNode) Inspect(idxs Idxs) string {
	return fmt.Sprintf("LocationNode{%s:%d:%d}", ln.Filename, ln.Line, ln.Column)
}
func (ln LocationNode) Print(idxs Idxs) string {
	return ln.Inspect(idxs)
}
func (ln LocationNode) Trace(msg string) {
	fmt.Printf("%s LocationNode: %s:%d:%d\n", msg, ln.Filename, ln.Line, ln.Column)
}
func (ln LocationNode) GetKind() int { return 0 }
func (ln LocationNode) Equal(o Object) bool {
	if other, ok := o.(LocationNode); ok {
		return ln.Filename == other.Filename && ln.Line == other.Line && ln.Column == other.Column
	}
	return false
}
func (ln LocationNode) Dump(idxs Idxs) string {
	return ln.Inspect(idxs)
}

// String returns a formatted representation of the location
func (ln LocationNode) String() string {
	if ln.Filename == "" {
		return fmt.Sprintf("line %d, column %d", ln.Line, ln.Column)
	}
	return fmt.Sprintf("%s:%d:%d", ln.Filename, ln.Line, ln.Column)
}

// NewLocationNode creates a new LocationNode
func NewLocationNode(filename string, line, column int, sourceLine string) *LocationNode {
	return &LocationNode{
		Filename:   filename,
		Line:       line,
		Column:     column,
		SourceLine: sourceLine,
	}
}

// EffectMode holds the process-wide declared-effects mode for this program state.
// It is intentionally separate from user context words such as `scenario` or
// `intents`: binding a word in a script must not change how effects run.
type EffectMode struct {
	BlockDepth int // nesting inside a declared effect's provider, validator, or body

	DryRun  bool      // skip output effects and log what would run
	Ask     bool      // prompt for input-effect values after the provider runs
	Confirm bool      // prompt before each output effect
	Log     io.Writer // where human-facing effect messages go (defaults to stderr)

	AuditFile      string          // optional file for timestamped effect audit lines
	RecordPath     string          // destination for a recording (used at exit)
	Replay         *EffectTape     // when set, inputs come from the tape and outputs are skipped
	ReplayFallback bool            // replay: run the provider when an input is missing
	Record         *EffectRecorder // when set, record inputs and executed outputs

	Inputs          int // input-effect calls
	OutputsSkipped  int // outputs skipped by dry-run, confirm, or replay
	OutputsExecuted int // outputs actually run
	OutputsFailed   int // outputs that ran and produced a failure/error
}

// TaskScope tracks task completion without coupling env to the evaluator.
// RegisterTask must be called before launching work; its callback completes it.
type TaskScope interface {
	RegisterTask() func(Object, bool)
}

type ProgramState struct {
	TaskScope TaskScope // inherited by calls and spawned descendants

	Ser           TSeries // current block of code
	Res           Object  // result of expression
	Ctx           *RyeCtx // Env object ()
	PCtx          *RyeCtx // Env object () -- pure countext
	Idx           *Idxs   // Idx object (index of words)
	Args          []int   // names of current arguments (indexes of names)
	ArgCtx        *RyeCtx // frame owning Args; nil outside a function body
	Gen           *Gen    // map[int]map[int]Object  // list of Generic kinds / code
	Inj           Object  // Injected first value in a block evaluation
	Injnow        bool
	ReturnFlag    bool
	ErrorFlag     bool
	FailureFlag   bool
	InterruptFlag bool // Flag set when signal interruption is requested (Ctrl+C, Ctrl+Z)
	ForcedResult  Object
	SkipFlag      bool
	InErrHandler  bool
	ScriptPath    string // holds the path to the script that is being imported (doed) currently
	WorkingPath   string // holds the path to CWD (can be changed in program with specific functions)
	AllowMod      bool
	LiveObj       *LiveEnv
	Dialect       DoDialect
	Stack         *EyrStack
	ProcessArgs   []string // Optional application argv; nil uses process/runner arguments.
	Embedded      bool
	EmbeddedFS    *interface{} // embed.FS for embedded script files (interface to avoid import cycle)
	DeferBlocks   []Block      // blocks to be executed when function exits or program terminates
	CaptureBlock  *Block       // block to be executed with injected error if an error bubbles to the top
	EffectMode    EffectMode   // declared-effects mode (dry-run, ask, confirm)
	ContextStack  []*RyeCtx    // stack of previous contexts for ccb navigation
	// LastFailedCPathInfo map[string]interface{} // stores information about the last failed context path
	BlockFile      string
	BlockLine      int
	CallDepth      int                  // 0 = top-level script, incremented on each function call
	MaxCallDepth   int                  // 0 = unlimited; if > 0 function calls exceeding this depth return an error
	MaxOps         int64                // 0 = unlimited; if > 0 expression evaluations exceeding this count return an error
	OpsCount       int64                // number of expression evaluations performed so far
	Deadline       int64                // UnixNano execution deadline; 0 = unlimited, -1 = already expired
	DeadlineTick   uint32               // counter so time.Now() is sampled every 256 checks
	GetHistoryLast func(n int) []string // function to get last N history lines from REPL
}

type DoDialect int

const (
	Rye2Dialect DoDialect = 1
	EyrDialect  DoDialect = 2
)

func NewProgramStateOLD(ser TSeries, idx *Idxs) *ProgramState {
	ps := ProgramState{
		Ser:           ser,
		Res:           nil,
		Ctx:           NewEnv(nil),
		PCtx:          NewEnv(nil),
		Idx:           idx,
		Args:          make([]int, 6),
		Gen:           NewGen(),
		Inj:           nil,
		Injnow:        false,
		ReturnFlag:    false,
		ErrorFlag:     false,
		FailureFlag:   false,
		InterruptFlag: false,
		ForcedResult:  nil,
		SkipFlag:      false,
		InErrHandler:  false,
		ScriptPath:    "",
		WorkingPath:   "",
		AllowMod:      false,
		LiveObj:       nil,
		Dialect:       Rye2Dialect,
		Stack:         NewEyrStack(),
		Embedded:      false,
		DeferBlocks:   make([]Block, 0),
		ContextStack:  make([]*RyeCtx, 0),
		BlockFile:     "",
		BlockLine:     -1,
	}
	return &ps
}

func NewProgramState() *ProgramState {
	ps := ProgramState{
		Ser:           *NewTSeries(make([]Object, 0)),
		Res:           nil,
		Ctx:           NewEnv(nil),
		PCtx:          NewEnv(nil),
		Idx:           NewIdxs(),
		Args:          make([]int, 6),
		Gen:           NewGen(),
		Inj:           nil,
		Injnow:        false,
		ReturnFlag:    false,
		ErrorFlag:     false,
		FailureFlag:   false,
		InterruptFlag: false,
		ForcedResult:  nil,
		SkipFlag:      false,
		InErrHandler:  false,
		ScriptPath:    "",
		WorkingPath:   "",
		AllowMod:      false,
		LiveObj:       NewLiveEnv(),
		Dialect:       Rye2Dialect,
		Stack:         NewEyrStack(),
		Embedded:      false,
		DeferBlocks:   make([]Block, 0),
		ContextStack:  make([]*RyeCtx, 0),
		BlockFile:     "",
		BlockLine:     -1,
	}
	return &ps
}

func (ps *ProgramState) Dump() string {
	return ps.Ctx.DumpBare(*ps.Idx)
}

// EnsureStack initializes an execution state's Eyr stack on first use without
// discarding values on re-entry. Explicit-argument Rye calls start without one.
// Eyr block entry points must call this before using stack operations.
func (ps *ProgramState) EnsureStack() {
	if ps.Stack == nil {
		ps.Stack = NewEyrStack()
	}
}

func (ps *ProgramState) ResetStack() {
	ps.Stack = NewEyrStack()
}

// PushContext adds current context to the context stack
func (ps *ProgramState) PushContext(ctx *RyeCtx) {
	ctx.Preserve()
	ps.ContextStack = append(ps.ContextStack, ctx)
}

// PopContext removes and returns the most recent context from the stack
func (ps *ProgramState) PopContext() (*RyeCtx, bool) {
	if len(ps.ContextStack) == 0 {
		return nil, false
	}
	// Pop from end (LIFO - Last In, First Out)
	idx := len(ps.ContextStack) - 1
	ctx := ps.ContextStack[idx]
	ps.ContextStack = ps.ContextStack[:idx]
	return ctx, true
}

// ContextStackSize returns the number of contexts in the stack
func (ps *ProgramState) ContextStackSize() int {
	return len(ps.ContextStack)
}

func AddToProgramState(ps *ProgramState, ser TSeries, idx *Idxs) *ProgramState {
	ps.Ser = ser
	// ps.Res = nil
	ps.Idx = idx
	//ps.Env
	return ps
}

// SetBlock sets the series to evaluate from a parsed Block, keeping ps.Idx
// unchanged. This is the idiomatic single-argument alternative to
// AddToProgramState(ps, blk.Series, ps.Idx) for embedding use:
//
//	blk := loader.LoadString(src, false, ps)
//	ps.SetBlock(&blk.(env.Block))
//	evaldo.Eval(ps)
func (ps *ProgramState) SetBlock(blk *Block) {
	ps.Ser = blk.Series
	if blk.FileName != "" {
		ps.BlockFile = blk.FileName
		ps.BlockLine = blk.Line
	}
}

func AddToProgramStateNEWWithLocation(ps *ProgramState, block *Block, idx *Idxs) *ProgramState {
	ps.Ser = block.Series
	// ps.Res = nil
	ps.Idx = idx
	ps.BlockFile = block.FileName
	ps.BlockLine = block.Line
	//ps.Env
	return ps
}

func SetValue(ps *ProgramState, word string, val Object) {
	idx, found := ps.Idx.GetIndex(word)
	if found {
		ps.Ctx.SetNew(idx, val, ps.Idx)
		switch valf := val.(type) {
		case Function:
			if valf.Pure {
				ps.PCtx.SetNew(idx, val, ps.Idx)
			}
		}
	}
}

// RegisterBuiltin registers a custom builtin function in one call.
// It combines ps.Idx.IndexWord, env.NewBuiltin, and ps.Ctx.Set so embedders
// don't need to write three lines of boilerplate per function.
//
// Example:
//
//	ps.RegisterBuiltin("get-env", 2, "get-env key default -- returns env var or default",
//	    func(ps *env.ProgramState, a0, a1, a2, a3, a4 env.Object) env.Object {
//	        if v := os.Getenv(a0.(env.String).Value); v != "" {
//	            return *env.NewString(v)
//	        }
//	        if a1 != nil { return a1 }
//	        return *env.NewString("")
//	    })
func (ps *ProgramState) RegisterBuiltin(name string, numArgs int, doc string, fn func(*ProgramState, Object, Object, Object, Object, Object) Object) {
	idx := ps.Idx.IndexWord(name)
	ps.Ctx.Set(idx, *NewBuiltin(fn, numArgs, false, false, doc))
}

// GetValue looks up a word by name in the program state, checks that it
// exists and has the expected type, and returns the object and a boolean.
// This eliminates the double-lookup boilerplate common when reading config
// values after evaluating a block:
//
//	val, ok := ps.GetValue("port", env.StringType)
//	if ok { port = val.(env.String).Value }
func (ps *ProgramState) GetValue(word string, typ Type) (Object, bool) {
	i, found := ps.Idx.GetIndex(word)
	if !found {
		return nil, false
	}
	v, exists := ps.Ctx.Get(i)
	if !exists || v.Type() != typ {
		return nil, false
	}
	return v, true
}

const STACK_SIZE int = 1000

type EyrStack struct {
	D []Object
	I int
}

func NewEyrStack() *EyrStack {
	st := EyrStack{}
	st.D = make([]Object, STACK_SIZE)
	st.I = 0
	return &st
}

// IsEmpty checks if our stack is empty.
func (s *EyrStack) IsEmpty() bool {
	return s.I == 0
}

// Push adds a new number to the stack
func (s *EyrStack) Push(es *ProgramState, x Object) {
	//// *s = append(*s, x)
	if s.I+1 >= STACK_SIZE {
		es.ErrorFlag = true
		es.Res = NewError("stack overflow (maxed)")
		return
	}
	s.D[s.I] = x
	s.I++
	// appending takes a lot of time .. pushing values ...
}

// Pop removes and returns the top element of stack.
func (s *EyrStack) Pop(es *ProgramState) Object {
	if s.IsEmpty() {
		es.ErrorFlag = true
		es.Res = NewError("stack underflow (empty)")
		return es.Res
	}
	s.I--
	x := s.D[s.I]
	return x
}

// Pop removes and returns the top element of stack.
func (s *EyrStack) Peek(es *ProgramState, offset int) Object {
	if s.IsEmpty() {
		es.ErrorFlag = true
		es.Res = NewError("stack underflow (empty 2)")
		return es.Res
	}
	if s.I-offset < 0 {
		es.ErrorFlag = true
		es.Res = NewError("stack underflow (offset)")
		return es.Res
	}
	x := s.D[s.I-1-offset]
	return x
}

// CheckDeadline returns true if the ProgramState execution deadline has been exceeded.
// When Deadline == 0 (default), this is a single branch. When active, time.Now() is
// sampled every 256 checks to keep overhead negligible; once expired, Deadline is set
// to -1 so subsequent checks trip immediately without calling time.Now()
// This is used for karantan server, but can be helpful also for other "production" setups
// when we have to be very defensive about what is going on.
func (ps *ProgramState) CheckDeadline() bool {
	if ps.Deadline == 0 {
		return false
	}
	if ps.Deadline < 0 {
		return true
	}
	ps.DeadlineTick++
	if (ps.DeadlineTick & 255) == 0 {
		if time.Now().UnixNano() > ps.Deadline {
			ps.Deadline = -1
			return true
		}
	}
	return false
}
