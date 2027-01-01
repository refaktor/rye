package evaldo

import (
	"fmt"
	"runtime"
	"time"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/util"
	// JM 20230825	"github.com/refaktor/rye/term"
)

var builtins_contexts = map[string]*env.Builtin{

	//
	// ##### Contexts ##### "Context related functions"
	//
	// Tests:
	// equal { c: raw-context { x: 123 } c/x } 123
	// equal { y: 123 try { c: raw-context { x: y } } |type? } 'error ; word not found y
	// equal { try { c: raw-context { x: inc 10 } } |type? } 'error ; word not found inc
	// Args:
	// * block: Block of expressions to evaluate in a new isolated context
	// Returns:
	// * context object with the values defined in the block
	"raw-context": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Creates a completely isolated context with no parent, where only built-in functions are available.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ctx := ps.Ctx
				ps.Ser = bloc.Series
				ps.Ctx = env.NewEnv(nil) // make new context with no parent
				Eval(ps)
				MaybeDisplayFailureOrError(ps, ps.Idx, "raw-context")
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res
				}
				rctx := ps.Ctx
				ps.Ctx = ctx
				ps.Ser = ser
				return rctx // return the resulting context (pointer)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "raw-context")
			}
		},
	},

	// Tests:
	// equal { c: isolate { x: 123 } c/x } 123
	// equal { y: 123 c: isolate { x: y } c/x } 123
	// equal { c: isolate { x: inc 10 } c/x } 11
	// ; equal { y: 99 c: isolate { x: does { y } } try { c/x } |type? } 'error
	// ; equal { y: 99 c: isolate { t: ?try x: does { t { y } } } c/x |type? } 'error
	// Args:
	// * block: Block of expressions to evaluate in a temporary context
	// Returns:
	// * context object with the values defined in the block, but isolated from parent contexts
	"isolate": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Creates a context that can access the parent context during creation, but becomes isolated afterward.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ctx := ps.Ctx
				ps.Ser = bloc.Series
				ps.Ctx = env.NewEnv(ps.Ctx) // make new context with no parent
				Eval(ps)
				MaybeDisplayFailureOrError(ps, ps.Idx, "isolate")
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res
				}
				rctx := ps.Ctx
				rctx.Parent = nil
				rctx.Kind = *env.NewWord(-1)
				ps.Ctx = ctx
				ps.Ser = ser
				return rctx // return the resulting context (pointer)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "isolate")
			}
		},
	},

	// Tests:
	// equal { c: context { x: 123 } c/x } 123
	// equal { y: 123 c: context { x: y } c/x } 123
	// equal { c: context { x: inc 10 } c/x } 11
	// equal { y: 123 c: context { x: does { y } } c/x } 123
	// equal { c: context { a: 1 b: 2 } c/a + c/b } 3
	// equal { c: context dict { "a" 1 "b" 2 } c/a + c/b } 3
	// equal { c: context first table { 'a 'b } { 1 2 } c/a + c/b } 3
	// Args:
	// * arg: Block of expressions to evaluate, or Dict or TableRow to convert to context
	// Returns:
	// * context object with the values defined in the block/dict/table row and access to parent context
	"context": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Creates a new context from a block (evaluated), dict, or table row (converted).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ctx := ps.Ctx
				ps.Ser = bloc.Series
				ps.Ctx = env.NewEnv(ps.Ctx) // make new context with no parent
				Eval(ps)
				MaybeDisplayFailureOrError(ps, ps.Idx, "context")
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res
				}
				rctx := ps.Ctx
				ps.Ctx = ctx
				ps.Ser = ser
				return rctx // return the resulting context (pointer)
			case env.Dict:
				return util.Dict2Context(ps, bloc)
			case env.TableRow:
				return util.Dict2Context(ps, bloc.ToDict())
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.DictType, env.TableRowType}, "context")
			}
		},
	},

	// Tests:
	// equal { c: context\pure { x: 123 } c/x } 123
	// ; error { y: 123 c: context\pure { x: y } } ; y not accessible in pure context
	// equal { c: context\pure { x: _+ 10 5 } c/x } 15
	// Args:
	// * block: Block of expressions to evaluate in a new pure context
	// Returns:
	// * context object with the values defined in the block, using Pure Context as parent
	"context\\pure": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Creates a new context using Pure Context (PCtx) as parent, preventing access to regular context changes.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ctx := ps.Ctx
				ps.Ser = bloc.Series
				ps.Ctx = env.NewEnv(ps.PCtx) // make new context with PCtx as parent instead of regular Ctx
				Eval(ps)
				MaybeDisplayFailureOrError(ps, ps.Idx, "context\\pure")
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res
				}
				rctx := ps.Ctx
				ps.Ctx = ctx
				ps.Ser = ser
				return rctx // return the resulting context (pointer)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "context\\pure")
			}
		},
	},

	// Tests:
	// equal { private { x: 123 } } 123
	// equal { y: 123 private { x: y } } 123
	// equal { private { x: inc 10 } } 11
	// equal { y: 123 private { does { y } } :f f } 123
	// Args:
	// * block: Block of expressions to evaluate in a private context
	// Returns:
	// * the last value from evaluating the block (not the context itself)
	"private": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Creates a temporary private context for evaluating expressions, returning the last value instead of the context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ctx := ps.Ctx
				ps.Ser = bloc.Series
				ps.Ctx = env.NewEnv(ps.Ctx) // make new context with no parent
				Eval(ps)
				MaybeDisplayFailureOrError(ps, ps.Idx, "private")
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res
				}
				// rctx := ps.Ctx
				ps.Ctx = ctx
				ps.Ser = ser
				return ps.Res // return the resulting context
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "private")
			}
		},
	},

	// Tests:
	// equal { private\ "what are we doing here" { x: 234 1000 + x } } 1234
	// Args:
	// * doc: String containing documentation for the context
	// * block: Block of expressions to evaluate in a private context
	// Returns:
	// * the last value from evaluating the block (not the context itself)
	"private\\": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Creates a documented private context for evaluating expressions, returning the last value instead of the context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch doc := arg0.(type) {
			case env.String:
				switch bloc := arg1.(type) {
				case env.Block:
					ser := ps.Ser
					ctx := ps.Ctx
					ps.Ser = bloc.Series
					ps.Ctx = env.NewEnv2(ps.Ctx, doc.Value) // make new context with no parent
					Eval(ps)
					MaybeDisplayFailureOrError(ps, ps.Idx, "private\\")
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						ps.Ctx = ctx
						ps.Ser = ser
						return ps.Res
					}
					// rctx := ps.Ctx
					ps.Ctx = ctx
					ps.Ser = ser
					return ps.Res // return the resulting context
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "private\\")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "private\\")
			}
		},
	},

	// Tests:
	// equal { ct: context { p: 123 } cn: extends ct { r: p + 234 } cn/r } 357
	// ; error { ct: context { p: 123 } cn: extends ct { r: p + 234 } cn/r }
	// Args:
	// * parent: Context object to extend
	// * block: Block of expressions to evaluate in the new context
	// Returns:
	// * new context object that inherits from the parent context
	"extends": { // ** add one with exclamation mark, which it as it is now extends/changes the source context too .. in place
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Creates a new context that inherits from a specified parent context.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch ctx0 := arg0.(type) {
			case *env.RyeCtx:
				switch bloc := arg1.(type) {
				case env.Block:
					ser := ps.Ser
					ctx := ps.Ctx
					ps.Ser = bloc.Series
					// ps.Ctx = ctx0.Copy() // make new context with no parent
					ps.Ctx = env.NewEnv(ctx0) // make new context with no parent
					Eval(ps)
					MaybeDisplayFailureOrError(ps, ps.Idx, "extends")
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						ps.Ctx = ctx
						ps.Ser = ser
						return ps.Res
					}
					rctx := ps.Ctx
					ps.Ctx = ctx
					ps.Ser = ser
					return rctx // return the resulting context (pointer)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "extends")
				}
			default:
				ps.ErrorFlag = true
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "extends")
			}
		},
	},

	// Tests:
	// equal { c: context { y: 123 } cc: bind! context { z: does { y + 234 } } c , cc/z } 357
	// Args:
	// * child: Context object to be bound
	// * parent: Context object to bind to as parent
	// Returns:
	// * the modified child context with its parent set to the specified parent context
	"bind!": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Binds a context as a parent context to first context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch swCtx1 := arg0.(type) {
			case *env.RyeCtx:
				switch swCtx2 := arg1.(type) {
				case *env.RyeCtx:
					swCtx2.Preserve()
					swCtx1.Parent = swCtx2
					return swCtx1
				default:
					return MakeArgError(ps, 2, []env.Type{env.ContextType}, "bind!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "bind!")
			}
		},
	},

	// Tests:
	// equal { c: context { x: 123 } p: context { y: 456 } cc: bind c p cc/x } 123
	// equal { c: context { x: 123 } p: context { y: 456 } cc: bind c p cc/y } 456
	// equal { c: context { x:: 123 } p: context { y:: 456 } cc: bind c p do\inside c { x:: 999 } cc/x } 123 ; clone unchanged
	// equal { c: context { x:: 123 } p: context { y:: 456 } cc: bind c p do\inside c { x:: 999 } c/x } 999 ; original modified
	// Args:
	// * child: Context object to clone and bind
	// * parent: Context object to bind to as parent
	// Returns:
	// * a cloned child context with its parent set to the specified parent context
	"bind": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a clone of the first context and binds the second context as its parent.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch swCtx1 := arg0.(type) {
			case *env.RyeCtx:
				switch swCtx2 := arg1.(type) {
				case *env.RyeCtx:
					clonedCtx := swCtx1.Copy()
					if cloned2, ok := clonedCtx.(*env.RyeCtx); ok {
						swCtx2.Preserve()
						cloned2.Parent = swCtx2
						return cloned2
					}
					return MakeBuiltinError(ps, "Couldn't clone a context", "bind")
				default:
					return MakeArgError(ps, 2, []env.Type{env.ContextType}, "bind")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "bind")
			}
		},
	},

	// Tests:
	// equal { c: context { x: 123 } cc: anchor c cc/x } 123
	// equal { c: context { x:: 123 } cc: anchor c do\inside c { x:: 999 } cc/x } 123 ; clone unchanged
	// equal { c: context { x:: 123 } cc: anchor c do\inside c { x:: 999 } c/x } 999 ; original modified
	// Args:
	// * ctx: Context object to clone and anchor to current context
	// Returns:
	// * a cloned context with current context set as parent
	"anchor": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a clone of a context and sets current context as its parent.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch swCtx1 := arg0.(type) {
			case *env.RyeCtx:
				clonedCtx := swCtx1.Copy()
				if cloned2, ok := clonedCtx.(*env.RyeCtx); ok {
					ps.Ctx.Preserve()
					cloned2.Parent = ps.Ctx
					return cloned2
				}
				return MakeBuiltinError(ps, "Couldn't clone a context", "anchor")
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "anchor")
			}
		},
	},

	// Tests:
	// equal { c: context { x: 123 } anchor! c c/x } 123
	// equal { c: context { x:: 123 } anchor! c do\inside c { x:: 999 } c/x } 999 ; original modified
	// Args:
	// * ctx: Context object to anchor to current context
	// Returns:
	// * the modified context with current context set as parent
	"anchor!": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Sets current context as parent of the given context (modifies the context in place).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch swCtx1 := arg0.(type) {
			case *env.RyeCtx:
				ps.Ctx.Preserve()
				swCtx1.Parent = ps.Ctx
				return swCtx1
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "anchor!")
			}
		},
	},

	// Tests:
	// equal { c: context { y: 123 } cc: bind! context { x: 234 z: does { x } } c , unbind cc cc/z } 234
	// error { c: context { y: 123 } cc: bind! context { z: does { y } } c , dd: unbind cc dd/z }
	// Args:
	// * ctx: Context object to unbind from its parent
	// Returns:
	// * the modified context with no parent
	"unbind": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Removes the parent relationship from a context, making it a standalone context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch swCtx1 := arg0.(type) {
			case *env.RyeCtx:
				swCtx1.Parent = nil
				return swCtx1
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "unbind!")
			}
		},
	},

	// Tests:
	// equal { x: 123 whereis 'x |first } 0
	// equal { x: 123 c: context { y: 456 } do\in c { whereis 'x } |first } 0
	// equal { x: 123 c: context { y: 456 } do\in c { whereis 'y } |first } 1
	// Args:
	// * word: Word to look up in current or parent contexts
	// Returns:
	// * block with [ depth context ] where depth is the number of parent hops (0 = current context) and context is where the word was found
	"whereis": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Searches for a word in current context and its parents, returns block with [ depth context ] where word was found.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch word := arg0.(type) {
			case env.Word:
				// Search through context hierarchy
				depth := 0
				ctx := ps.Ctx
				for ctx != nil {
					// Check if word exists in current context (not parent chain)
					if _, exists := ctx.GetCurrent(word.Index); exists {
						// Found it - return block with depth and context
						objs := make([]env.Object, 2)
						objs[0] = *env.NewInteger(int64(depth))
						objs[1] = ctx
						return *env.NewBlock(*env.NewTSeries(objs))
					}
					// Move to parent
					ctx = ctx.Parent
					depth++
				}
				// Word not found
				return MakeBuiltinError(ps, fmt.Sprintf("Word '%s' not found in context or any parent", ps.Idx.GetWord(word.Index)), "whereis")
			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "whereis")
			}
		},
	},

	// Tests:
	// equal { x: 123 get 'x } 123
	// equal { f: does { 101 } get 'f |type? } 'function
	// equal { c: context { y: 456 } do\in c { get 'y } } 456
	// Args:
	// * word: Word to look up in current or parent contexts
	// Returns:
	// * the value bound to the word (including functions without calling them)
	"get": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the value of a word from current or parent contexts without calling it (similar to get-word ?word).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch word := arg0.(type) {
			case env.Word:
				object, found := ps.Ctx.Get(word.Index)
				if found {
					return object
				}
				return MakeBuiltinError(ps, fmt.Sprintf("Word '%s' not found in context", ps.Idx.GetWord(word.Index)), "get")
			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "get")
			}
		},
	},

	// Tests:
	// equal { c: context { var 'x 9999 , incr: fn\inside { } current { x:: inc x } } c/incr c/x } 10000
	// Args:
	// * none
	// Returns:
	// * the current context object
	"current": { // **
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns current context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ps.Ctx.Preserve()
			return ps.Ctx
		},
	},

	// Tests:
	// equal { c: context { } do\inside c { parent |type? } } 'context
	// Args:
	// * none
	// Returns:
	// * the parent context object, or an error when there is no parent
	"parent": { // **
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns parent context of the current context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if ps.Ctx.Parent == nil {
				return MakeBuiltinError(ps, "No parent context available.", "parent")
			}
			ps.Ctx.Parent.Preserve()
			return ps.Ctx.Parent
		},
	},

	// Tests:
	// equal { var 'y 99 c: context { incr: fn\inside { } parent? { y:: inc y } } c/incr y } 100
	// Args:
	// * none
	// Returns:
	// * the parent context object, or an error when there is no parent
	"parent?": { // **
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns parent context of the current context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ps.Ctx.Parent.Preserve()
			return ps.Ctx.Parent
		},
	},

	// Tests:
	// equal { ct: context { p: 123 } parent\of ct |= current } true
	// Args:
	// * context: Context whose parent should be returned.
	//
	// Returns:
	// * the parent Context.
	"parent\\of": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns parent context of the current context.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch c := arg0.(type) {
			case *env.RyeCtx:
				c.Parent.Preserve()
				return c.Parent
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "parent?")
			}
		},
	},

	// Example: lc
	// Args:
	// * none
	// Returns:
	// * current context after printing the list of words to stdout
	"lc": {
		Effect: env.EffOutput,
		Argsn:  0,
		Doc:    "Lists words in current context",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			fmt.Println(ps.Ctx.Preview(*ps.Idx, ""))
			ps.Ctx.Preserve()
			return ps.Ctx
		},
	},

	// Tests:
	// equal { x: 123 lc\data |type? } 'block
	// Args:
	// * none
	// Returns:
	// * block of words defined in the current context
	"lc\\data": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns words in current context as a block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return ps.Ctx.GetWords(*ps.Idx)
		},
	},

	// Tests:
	// equal { c: context { x: 123 } lc\data\ c |type? } 'block
	// Args:
	// * ctx: Context to list words from
	// Returns:
	// * block of words defined in the specified context
	"lc\\data\\": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns words in specified context as a block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch c := arg0.(type) {
			case *env.RyeCtx:
				return c.GetWords(*ps.Idx)
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "lc\\data\\")
			}
		},
	},

	// Example: lcp
	// Args:
	// * none
	// Returns:
	// * current context after printing the parent context's words to stdout
	"lcp": {
		Effect: env.EffOutput,
		Argsn:  0,
		Doc:    "Lists words in parent context",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ps.Ctx.Preserve()
			if ps.Ctx.Parent != nil {
				fmt.Println(ps.Ctx.Parent.Preview(*ps.Idx, ""))
			} else {
				fmt.Println("No parent")
			}
			return ps.Ctx
		},
	},

	// Example: lc\ "print"
	// Example: lc\ 'function
	// Args:
	// * filter: String to filter by name, Word ('function, 'builtin, 'context) to filter by type, or regex Native
	// Returns:
	// * current context after printing filtered words to stdout
	"lc\\": {
		Effect: env.EffOutput,
		Argsn:  1,
		Doc:    "Lists words in current context with string filter, by type (word: 'function, 'builtin, 'context), or regex filter (native of kind 'regex)",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ps.Ctx.Preserve()
			switch s1 := arg0.(type) {
			case env.String:
				fmt.Println(ps.Ctx.Preview(*ps.Idx, s1.Value))
				return ps.Ctx
			case *env.RyeCtx:
				fmt.Println(s1.Preview(*ps.Idx, ""))
				return ps.Ctx
			case env.Word:
				// Handle type-based filtering
				typeName := ps.Idx.GetWord(s1.Index)
				if typeName == "function" || typeName == "builtin" || typeName == "context" {
					fmt.Println(ps.Ctx.PreviewByType(*ps.Idx, typeName))
					return ps.Ctx
				} else {
					return MakeBuiltinError(ps, fmt.Sprintf("Invalid type filter '%s'. Use 'function, 'builtin, or 'context", typeName), "lc\\")
				}
			case env.Native:
				// Handle regex filtering for Native of kind regex
				kindName := ps.Idx.GetWord(s1.Kind.Index)
				if kindName == "regex" {
					// Cast the Native value to regex and use it for filtering
					if regexVal, ok := s1.Value.(interface{ MatchString(string) bool }); ok {
						fmt.Println(ps.Ctx.PreviewByRegex(*ps.Idx, regexVal))
						return ps.Ctx
					} else {
						return MakeBuiltinError(ps, "Native regex does not support MatchString method", "lc\\")
					}
				} else {
					return MakeBuiltinError(ps, fmt.Sprintf("Native filter only supports 'regex kind, got '%s'", kindName), "lc\\")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.WordType, env.NativeType}, "lc\\")
			}
		},
	},

	// Example: lcp\ "print"
	// Args:
	// * filter: String to filter word names
	// Returns:
	// * current context after printing filtered parent context words to stdout
	"lcp\\": {
		Effect: env.EffOutput,
		Argsn:  1,
		Doc:    "Lists words in parent context with string filter",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ps.Ctx.Preserve()
			switch s1 := arg0.(type) {
			case env.String:
				if ps.Ctx.Parent != nil {
					fmt.Println(ps.Ctx.Parent.Preview(*ps.Idx, s1.Value))
				} else {
					fmt.Println("No parent")
				}
				return ps.Ctx
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "lcp\\")
			}
		},
	},

	// Example: cc my-context
	// Args:
	// * ctx: Context to change to
	// Returns:
	// * the new current context
	"cc": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Change to context (pushes current context to stack for ccb)",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case *env.RyeCtx:
				// Push current context to stack before changing
				ps.PushContext(ps.Ctx)
				ps.Ctx = s1
				return ps.Ctx
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "cc")
			}
		},
	},

	// Example: ccp
	// Args:
	// * none
	// Returns:
	// * the parent context (now current)
	"ccp": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Change to parent context (pushes current context to stack for ccb)",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if ps.Ctx.Parent == nil {
				return MakeBuiltinError(ps, "No parent context available.", "ccp")
			}
			// Push current context to stack before changing to parent
			ps.PushContext(ps.Ctx)
			ps.Ctx = ps.Ctx.Parent
			return ps.Ctx
		},
	},

	// Example: ccb
	// Args:
	// * none
	// Returns:
	// * the previous context (now current)
	"ccb": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Change context back (pops from context stack)",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			prevCtx, ok := ps.PopContext()
			if !ok {
				return MakeBuiltinError(ps, "No previous context in stack to return to.", "ccb")
			}
			ps.Ctx = prevCtx
			return ps.Ctx
		},
	},

	// Example: mkcc 'my-sub-context
	// Args:
	// * word: Word to name the new context
	// Returns:
	// * the new context (now current)
	"mkcc": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Make context with current as parent and change to it (pushes current context to stack for ccb).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch word := arg0.(type) {
			case env.Word:
				newctx := env.NewEnv(ps.Ctx)
				ret := ps.Ctx.Set(word.Index, newctx)
				s, ok := ret.(env.Error)
				if ok {
					return s
				}
				// Push current context to stack before changing to new context
				ps.PushContext(ps.Ctx)
				ps.Ctx = newctx // make new context with current par
				return ps.Ctx
			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "mkcc")
			}
		},
	},

	// Tests:
	// equal { cc-stack-size >= 0 } true
	// Example: cc-stack-size
	// Args:
	// * none
	// Returns:
	// * Integer with the current size of the context navigation stack
	"cc-stack-size": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns the current size of the context navigation stack.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(int64(ps.ContextStackSize()))
		},
	},

	// Tests:
	// equal { cc-clear-stack >= 0 } true
	// Example: cc-clear-stack
	// Args:
	// * none
	// Returns:
	// * Integer with the previous size of the stack before clearing
	"cc-clear-stack": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Clears the context navigation stack (removes all stored previous contexts).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			oldSize := ps.ContextStackSize()
			ps.ContextStack = make([]*env.RyeCtx, 0)
			return *env.NewInteger(int64(oldSize))
		},
	},

	// Tests:
	// equal { c: context { x: 123 y: 456 } cc: clone c cc/x } 123
	// equal { c: context { x: 123 y: 456 } cc: clone c cc/y } 456
	// equal { c: context { x:: 123 } cc: clone c do\inside cc { x:: 999 } c/x  } 123 ; original unchanged
	// equal { c: context { x:: 123 } cc: clone c do\inside cc { x:: 999 } cc/x } 999 ; clone modified
	// Args:
	// * ctx: Context object to clone
	// Returns:
	// * a new context object that is a copy of the original context
	"clone": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a copy of a context with the same state and parent relationship.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch ctx := arg0.(type) {
			case *env.RyeCtx:
				clonedCtx := ctx.Copy()
				if ryeCtx, ok := clonedCtx.(*env.RyeCtx); ok {
					return ryeCtx
				}
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone")
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone")
			}
		},
	},

	// Tests:
	// equal { c: context { x: 123 } cc: clone\ c { y: x + 100 } cc/y } 223
	// ; error { c: context { x:: 123 } cc: clone\ c { y:: x + 100 } c/y } 'error ; y not in original context
	// equal { c: context { x:: 123 } cc: clone\ c { x:: 999 } c/x } 123 ; original unchanged
	// equal { c: context { x:: 123 } cc: clone\ c { x:: 999 } cc/x } 999 ; clone modified
	// Args:
	// * ctx: Context object to clone
	// * block: Block of expressions to evaluate in the cloned context
	// Returns:
	// * the cloned context with the block evaluated inside it
	"clone\\": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Creates a copy of a context and evaluates a block of code inside the clone.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch ctx := arg0.(type) {
			case *env.RyeCtx:
				switch bloc := arg1.(type) {
				case env.Block:
					ser := ps.Ser
					origCtx := ps.Ctx
					clonedCtx := ctx.Copy()
					if ryeCtx, ok := clonedCtx.(*env.RyeCtx); ok {
						ps.Ser = bloc.Series
						ps.Ctx = ryeCtx
						Eval(ps)
						MaybeDisplayFailureOrError(ps, ps.Idx, "clone\\")
						if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
							ps.Ctx = origCtx
							ps.Ser = ser
							return ps.Res
						}
						rctx := ps.Ctx
						ps.Ctx = origCtx
						ps.Ser = ser
						return rctx // return the resulting cloned context (pointer)
					}
					return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone\\")
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "clone\\")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone\\")
			}
		},
	},

	// Tests:
	// equal { c: context { x: [ 1 2 3 ] } cc: clone\deep c cc/x } [ 1 2 3 ]
	// equal { c: context { x: [ 1 2 3 ] } cc: clone\deep c do\in cc { change\nth! ref x 1 999 } c/x -> 0 } 1 ; original unchanged
	// equal { c: context { x: [ 1 2 3 ] } cc: clone\deep c do\in cc { change\nth! ref x 1 999 } cc/x -> 0 } 999 ; deep clone modified
	// Args:
	// * ctx: Context object to deep clone
	// Returns:
	// * a new context object that is a deep copy of the original context (including nested objects)
	"clone\\deep": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a deep copy of a context with the same state and parent relationship, recursively copying all nested objects.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch ctx := arg0.(type) {
			case *env.RyeCtx:
				clonedCtx := ctx.DeepCopy()
				if ryeCtx, ok := clonedCtx.(*env.RyeCtx); ok {
					return ryeCtx
				}
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone\\deep")
			default:
				return MakeArgError(ps, 1, []env.Type{env.ContextType}, "clone\\deep")
			}
		},
	},

	// ===== Execution Guard Introspection =====

	// Tests:
	// equal { var 'd0 call-depth? , f: fn { } { call-depth? } , f - d0 } 1
	// Args:
	// (none)
	// Returns:
	// * current function call depth as integer (0 = top-level, 1 = inside one function, etc.)
	"call-depth?": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns the current function call depth as an integer (0 = top-level, 1 = inside one function call, etc.).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(int64(ps.CallDepth))
		},
	},

	// Tests:
	// equal { max-call-depth! 10 , max-call-depth! 0 } 10
	// Args:
	// * limit: integer - new maximum call depth (0 = unlimited)
	// Returns:
	// * the previous MaxCallDepth value (0 = was unlimited)
	"max-call-depth!": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Sets the maximum allowed function call depth (recursion limit). Use 0 for unlimited (default). Returns the previous limit. Calls that exceed this depth raise a stack-overflow error.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch limit := arg0.(type) {
			case env.Integer:
				old := ps.MaxCallDepth
				ps.MaxCallDepth = int(limit.Value)
				return *env.NewInteger(int64(old))
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "max-call-depth!")
			}
		},
	},

	// Tests:
	// equal { max-call-depth? } 0
	// equal { max-call-depth! 50 max-call-depth? } 50
	// Args:
	// (none)
	// Returns:
	// * current MaxCallDepth limit as integer (0 = unlimited)
	"max-call-depth?": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns the current maximum call depth limit as an integer (0 = unlimited).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(int64(ps.MaxCallDepth))
		},
	},

	// Tests:
	// equal { max-ops! 100 , do { 1 2 3 } , var 'c ops-done? , reset-ops , c > 0 } true
	// Args:
	// (none)
	// Returns:
	// * number of expression evaluations counted since the last reset; 0 when MaxOps is unlimited
	"ops-done?": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns the number of expression evaluations counted since the last reset. The counter only advances while a MaxOps limit is enabled, so it is 0 by default.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(ps.OpsCount)
		},
	},

	// Tests:
	// equal { max-ops! 100000 , max-ops! 0 } 100000
	// Args:
	// * limit: integer - new maximum number of expression evaluations (0 = unlimited)
	// Returns:
	// * the previous MaxOps value (0 = was unlimited)
	"max-ops!": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Sets the maximum number of expression evaluations allowed. Use 0 for unlimited (default). Returns the previous limit. Exceeding the limit raises an evaluation-limit error.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch limit := arg0.(type) {
			case env.Integer:
				old := ps.MaxOps
				ps.MaxOps = limit.Value
				return *env.NewInteger(old)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "max-ops!")
			}
		},
	},

	// Tests:
	// equal { max-ops? } 0
	// equal { max-ops! 50000 max-ops? } 50000
	// Args:
	// (none)
	// Returns:
	// * current MaxOps limit as integer (0 = unlimited)
	"max-ops?": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns the current maximum ops limit as an integer (0 = unlimited).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewInteger(ps.MaxOps)
		},
	},

	// Tests:
	// equal { max-ops! 100 reset-ops max-ops? } 0
	// Args:
	// (none)
	// Returns:
	// * the OpsCount value before reset
	"reset-ops": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Resets the OpsCount counter to zero and clears the MaxOps limit. Returns the OpsCount value before reset. Useful for re-arming the budget inside a fresh computation phase.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			old := ps.OpsCount
			ps.OpsCount = 0
			ps.MaxOps = 0
			return *env.NewInteger(old)
		},
	},

	"with-deadline": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Evaluates a Block with a wall-clock execution deadline in milliseconds (<= 0 = unlimited), capturing errors like try and restoring the previous deadline on exit.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			ms, ok := arg0.(env.Integer)
			if !ok {
				ps.ErrorFlag = true
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "with-deadline")
			}
			bloc, ok := arg1.(env.Block)
			if !ok {
				ps.ErrorFlag = true
				return MakeArgError(ps, 2, []env.Type{env.BlockType}, "with-deadline")
			}
			oldDeadline := ps.Deadline
			oldTick := ps.DeadlineTick
			if ms.Value > 0 {
				newDeadline := time.Now().UnixNano() + ms.Value*int64(time.Millisecond)
				if oldDeadline <= 0 || newDeadline < oldDeadline {
					ps.Deadline = newDeadline
					ps.DeadlineTick = 0
				}
			}
			ser := ps.Ser
			ps.Ser = bloc.Series
			oldInErr := ps.InErrHandler
			ps.InErrHandler = true
			Eval(ps)
			ps.InErrHandler = oldInErr
			ps.Deadline = oldDeadline
			ps.DeadlineTick = oldTick
			ps.ReturnFlag = false
			ps.ErrorFlag = false
			ps.FailureFlag = false
			ps.Ser = ser
			return ps.Res
		},
	},

	"optimize-block!": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Pre-resolves builtin word references in a Block into CachedBuiltin objects (call once at compile time before sharing across goroutines).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				resolveBuiltinsInBlock(ps, &bloc)
				return bloc
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "optimize-block!")
			}
		},
	},

	"runtime-stats?": {
		Effect: env.EffInput,
		Argsn:  0,
		Doc:    "Returns a Dict of Go runtime stats: goroutines, alloc-bytes, heap-inuse, sys-bytes, num-gc.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var ms runtime.MemStats
			runtime.ReadMemStats(&ms)
			d := make(map[string]any, 5)
			d["goroutines"] = *env.NewInteger(int64(runtime.NumGoroutine()))
			d["alloc-bytes"] = *env.NewInteger(int64(ms.Alloc))
			d["heap-inuse"] = *env.NewInteger(int64(ms.HeapInuse))
			d["sys-bytes"] = *env.NewInteger(int64(ms.Sys))
			d["num-gc"] = *env.NewInteger(int64(ms.NumGC))
			return *env.NewDict(d)
		},
	},

	// Tests:
	// equal { c: context { x: 100 } , 123 |enter c { + x } } 223
	// equal { pipes: context { echo: { .print } into-file: { .print } } 123 |enter pipes { .echo .into-file %data.txt } } %data.txt
	// Args:
	// * value: Value to inject into the block (like with)
	// * context: Context to use as parent context during execution (like do\in)
	// * block: Block of code to execute with both the injected value and specified parent context
	// Returns:
	// * result of executing the block with both the injected value and modified parent context
	"enter": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Combines with and do\\in: takes a value to inject, a context as parent, and a block to evaluate with both.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			value := arg0 // First argument: value to inject (like with)

			switch ctx := arg1.(type) { // Second argument: context (like do\in)
			case *env.RyeCtx:
				switch bloc := arg2.(type) { // Third argument: block to execute
				case env.Block:
					ser := ps.Ser
					ps.Ser = bloc.Series

					// First, set up the parent context like do\in does
					tempCtx := ctx
					for {
						// If it's parent is the same as current context is
						// we set it's parent to our parent, skip our context
						if tempCtx.Parent == ps.Ctx {
							tempCtx.Parent = ps.Ctx.Parent
							break
						}
						if tempCtx.Parent != nil {
							tempCtx = tempCtx.Parent
						} else {
							break
						}
					}

					// Save current parent context
					temp := ps.Ctx.Parent
					// Set argument context as parent
					ps.Ctx.Parent = ctx

					// Now evaluate the block with value injection like with does
					EvalBlockInj(ps, value, true)

					MaybeDisplayFailureOrError(ps, ps.Idx, "enter")

					// Restore original parent context
					ps.Ctx.Parent = temp
					ps.Ser = ser
					return ps.Res

				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType}, "enter")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.ContextType}, "enter")
			}
		},
	},
}
