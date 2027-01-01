package evaldo

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/refaktor/rye/env"
)

// init initializes the evaldo package by setting up the observer executor callback.
// Called: Automatically by Go runtime during package initialization
// Purpose: Registers EvalBlockInj as the callback for executing observer blocks, avoiding circular import issues
func init() {
	env.ObserverExecutor = EvalBlockInj
}

// NoInspectMode controls whether to exit immediately on error without showing debugging options
var NoInspectMode bool

// ProductionMode suppresses the enhanced/interactive error display and debugging
// options. When set, an unhandled error terminates the process with a non-zero
// exit status instead.
var ProductionMode bool

// OfferDebuggingOptionsHook is a function variable that can be set by the console package
// to provide interactive debugging options. It defaults to a no-op, which is the correct
// behaviour for embedded/WASM/b_norepl builds that never import the console package.
var OfferDebuggingOptionsHook func(es *env.ProgramState, genv *env.Idxs, tag string) = func(es *env.ProgramState, genv *env.Idxs, tag string) {}

// EvalBlock is the main entry point for evaluating a block of code.
// Called from: Throughout the codebase - main evaluation loops, builtins, function calls
// Purpose: Dispatches to the supported dialect-specific evaluator (Rye2 or Eyr)
// HOTCODE: Performance-critical function called frequently during execution
func Eval(ps *env.ProgramState) {
	EvalBlockInj(ps, nil, false)
}

// EvalBlock sets the block as the current series and evaluates it.
// This is the idiomatic entry point for embedders - combining ps.SetBlock
// and Eval into a single call:
//
//	blk := loader.LoadString(src, false, ps)
//	evaldo.EvalBlock(ps, &blk.(env.Block))
func EvalBlock(ps *env.ProgramState, blk *env.Block) {
	ps.SetBlock(blk)
	EvalBlockInj(ps, nil, false)
}

// EvalBlockInj evaluates a block with value injection support across multiple dialects.
// Called from: EvalBlock, EvalExpression_DispatchType (for OPGROUP/OPBLOCK modes), observer execution, builtins
// Purpose: Main multi-dialect block evaluator with optional value injection into the first expression
// HOTCODE: Performance-critical function called frequently during execution
func EvalBlockInj(ps *env.ProgramState, inj env.Object, injnow bool) {
	switch ps.Dialect {
	case env.Rye2Dialect:
		EvalBlockInj_Rye2(ps, inj, injnow)
	case env.EyrDialect:
		ps.EnsureStack() // Hooks, including embedding-provided hooks, receive a usable stack.
		BatteryEyrEvalBlockInsideHook(ps, inj, injnow)
	default:
		panic("Dialect not selected")
		// TODO fail
	}
}

// MaybeAcceptComma handles comma expression guards between block-level expressions.
// Called from: EvalBlockInj, EvalExpression_DispatchType (OPBBLOCK mode)
// Purpose: Checks for and consumes comma separators; re-enables injection if comma found
// HOTPATH: Called frequently during block evaluation
func MaybeAcceptComma(ps *env.ProgramState, inj env.Object, injnow bool) bool {
	obj := ps.Ser.Peek()
	if _, ok := obj.(env.Comma); ok {
		ps.Ser.Next()
		if inj != nil {
			injnow = true
		}
	}
	return injnow
}

// EvalBlockInj_Rye2 evaluates a block of code with optional value injection for Rye2 dialect.
// Called from: EvalBlockInj (multi-dialect dispatcher), CallFunction_CollectArgs, ExecuteDeferredBlocks
// Purpose: Core Rye2 evaluator - loops through expressions, handling injection, commas, and error/failure flags
func EvalBlockInj_Rye2(ps *env.ProgramState, inj env.Object, injnow bool) {
	//fmt.Println("--------------------BLOCK------------------->")
	// fmt.Println(ps.Ser)
	// fmt.Println(ps.BlockFile)
	// fmt.Println(ps.BlockLine)
	// fmt.Println("---------------------------------------------")
	// repeats evaluating expressions to the end of the block
	// nothing is passed between expressions, except through context
	origInj := inj // save the original injection value so commas always re-inject it
	for ps.Ser.Pos() < ps.Ser.Len() {
		// Check MaxOps limit (instruction tally guard).
		// MaxOps == 0 means unlimited (default); any positive value caps total expression evaluations.
		if ps.MaxOps > 0 {
			ps.OpsCount++
			if ps.OpsCount > ps.MaxOps {
				ps.ErrorFlag = true
				ps.Res = env.NewError2(5, "Evaluation limit: exceeded "+strconv.FormatInt(ps.MaxOps, 10)+" max operations. Use `max-ops!` to configure the limit.")
				return
			}
		}
		if ps.CheckDeadline() {
			ps.ErrorFlag = true
			ps.Res = env.NewError2(503, "Execution timeout: exceeded deadline.")
			return
		}
		injnow = EvalExpressionInj(ps, inj, injnow)
		if ps.Injnow {
			if ps.Inj != nil {
				inj = ps.Inj
				injnow = true
			} else {
				inj = nil
				injnow = false
			}
			ps.Inj = nil
			ps.Injnow = false
		}
		// Check for both failure and error flags immediately after expression evaluation
		// When ReturnFlag is set by a returning word (^fix, ^check, ^fail):
		// - Inside a function (CallDepth > 0): always stop the block.
		// - At top level (CallDepth == 0): only stop if the next token is a continuation
		//   token (Pipeword, Dotword, LSetword, Opword) - an orphaned chain left by ^fix.
		//   If the next token starts a fresh independent expression, clear ReturnFlag and
		//   continue so that code after e.g. a "for" loop keeps running.
		if ps.ErrorFlag || ps.ReturnFlag {
			// fmt.Println("EVAL BLOCK INJ")
			// fmt.Println(ps.ErrorFlag, ps.ReturnFlag, ps.CallDepth)
			// At top level (CallDepth == 0), a FailureFlag without ErrorFlag should
			// not be immediately converted to error. Check if a handler token follows
			// (pipeword, dotword, etc.) that could process the failure (e.g. |disarm,
			// |fix, |check). If so, let the loop continue so the handler can act.
			/* if ps.FailureFlag && ps.CallDepth == 0 && !ps.ErrorFlag {
				if ps.Ser.Pos() < ps.Ser.Len() {
					switch ps.Ser.Peek().(type) {
					case env.Pipeword, env.Dotword, env.LSetword, env.Opword:
						// Handler token follows - let the loop continue
					default:
						ps.ErrorFlag = true
						return
					}
				} else {
					ps.ErrorFlag = true
					return
				}
			}*/
			if ps.ErrorFlag {
				return
			}
			if ps.ReturnFlag {
				// A return at the outermost boundary terminates the program, regardless
				// of what token follows. An unhandled failure carried by that return is
				// escalated once so Capture/display can run before termination.
				if ps.CallDepth == 0 && ps.FailureFlag {
					ps.ErrorFlag = true
				}
				return
			}
		}
		// TODO: check this whole function if we really need all internal logic or we can clean it up and get more consistent behaviour
		if tryHandleFailure(ps) {
			ps.ErrorFlag = true
			// MaybeDisplayFailureOrError(ps, ps.Idx, "evalblockinj")
			// fmt.Println("EVALBLOCKINJ RETURNING")
			return
		}
		if ps.FailureFlag { // TODO: should we check for return flag too?
			return
		}
		// Handle comma expression guards.
		// When an original injection value exists (e.g. inside `with`), commas must always
		// re-inject that original value - not a dotword's intermediate result that may have
		// overwritten `inj` via the ps.Inj/ps.Injnow mechanism above.
		if origInj != nil {
			if obj := ps.Ser.Peek(); obj != nil {
				if _, ok := obj.(env.Comma); ok {
					ps.Ser.Next()
					inj = origInj // restore original injection value after comma
					injnow = true
				}
			}
		} else {
			injnow = MaybeAcceptComma(ps, inj, injnow)
		}
	}
}

// EvalBlockInCtxInj evaluates a block in a specific context with value injection.
// Called from: Builtins that need to evaluate code in a different context
// Purpose: Temporarily switches to specified context, evaluates block, then restores original context
func EvalBlockInCtxInj(ps *env.ProgramState, ctx *env.RyeCtx, inj env.Object, injnow bool) {
	ctx2 := ps.Ctx
	ps.Ctx = ctx
	EvalBlockInj(ps, inj, injnow)
	// Note: We restore context even on error to maintain consistent state
	// The error flag will be checked by the caller
	ps.Ctx = ctx2
}

//
// How opwords are processed:
// after an expression is evaluated we would usually just return the result, but now we have to check
// one spot to the right if there is an opword there.
// opword references a function (user or builtin) that takes N number of arguments. First argument
// is provided by the left side of expression (the current value of expression) all other, if there are any are provided
// by expressions to the right, which themselves can use opwords
//
// " 1 + 2 " + is a function taking two args. After 1 is returned it checks and sees an opword + on right. Since it has 2
// args it collects 1 expressions to the right (2) and calls a function.
//
// " 1 + 2 + 3 " this would work on it's own after 1 it would see + opword seek another val from the right, recurse lower
// see 2 check and see another opword accept 3 and call + 2 3 first get 5 and then call + 1 2. But this way
// we would have right to left execution, which looses whole point of opwords where we want to have left to right "stream"
//
// we need to after seeing + collect first expression without including further opwords. Return the expressions as args to
// first opword and calling it + 1 2 then looking if there is another opword on the right, recursing and doing the same.
//
// just quick speculation ... () will also have to work with general evaluator, not just op-words like (add 1 2) it would be best
// if it didn't slow things down, but would just be some limit (on a stack?) of how much further current expression can go.
// ( would add it to stack ) would stop processing another expr and throw error if not all were provided and remove from stack.
//

// EVAL EXPRESSION

// EvalExpression is the consolidated expression evaluator handling both regular and injected evaluation.
// Called from: EvalExpressionInj, EvalExpression_CollectArg, EvalExpressionInjLimited (wrapper functions)
// Purpose: Evaluates left side via DispatchType, then optionally evaluates right side (opwords/pipewords)
func EvalExpression(ps *env.ProgramState, inj env.Object, injnow bool, limited bool, opword bool, dotword bool) bool {
	// fmt.Println("==EvalExpression:1")
	if inj == nil || !injnow {
		if limited {
			switch next := ps.Ser.Peek().(type) {
			case env.Pipeword:
				ps.ErrorFlag = true
				ps.Res = env.NewError("Pipeword used before previous expression completed.")
				return injnow
			case env.CachedBuiltin:
				// CachedBuiltin with Pipeword mode should also be a barrier
				if next.Mode == env.CachedModePipeword {
					ps.ErrorFlag = true
					ps.Res = env.NewError("Pipeword used before previous expression completed.")
					return injnow
				}
			case env.CPath:
				if next.Mode == 2 {
					ps.ErrorFlag = true
					ps.Res = env.NewError("Pipeword used before previous expression completed.")
					return injnow
				}
			}
		}
		// Eval expression that doesn't get value from the left
		EvalExpression_DispatchType(ps)
		if ps.ReturnFlag || ps.ErrorFlag { // W0607
			return injnow
		}
	} else {
		ps.Res = inj
		injnow = false
		if ps.ReturnFlag {
			return injnow
		}
	}
	// look for expression continuation on the right and
	// eval it if it's there
	// opword=true means we're collecting an opword argument; allow dotword chains
	// but do not consume further opwords.
	// fmt.Println("==EvalExpression:2")
	OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, !opword, !dotword)
	return injnow
}

// EvalExpression_CollectArg evaluates an expression without injection (for collecting function arguments).
// Called from: CallFunction_CollectArgs, CallBuiltin_CollectArgs, CallVarBuiltin, EvalWord
// Purpose: Wrapper for EvalExpression used when collecting arguments from code
// Note: dotword=false here - callers that need dotword blocking use EvalExpression directly with dotword=true
func EvalExpression_CollectArg(ps *env.ProgramState, limited bool, opword bool) {
	EvalExpression(ps, nil, false, limited, opword, false)
}

// EvalExpressionInj evaluates an expression with optional value injection.
// Called from: EvalBlockInj, EvalExpression_DispatchType (OPBBLOCK mode), EvalSetword, EvalModword
// Purpose: Wrapper for EvalExpression that allows injecting a value into the expression
func EvalExpressionInj(ps *env.ProgramState, inj env.Object, injnow bool) bool {
	return EvalExpression(ps, inj, injnow, false, false, false)
}

// EvalExpressionInjLimited evaluates an expression with injection in limited mode (stops at setwords/pipewords).
// Called from: Various places where expression evaluation should not consume setwords or pipewords
// Purpose: Limited expression evaluation that prevents consuming certain right-side constructs
func EvalExpressionInjLimited(ps *env.ProgramState, inj env.Object, injnow bool) bool {
	return EvalExpression(ps, inj, injnow, true, false, false)
}

// OptionallyEvalExpressionRight evaluates right-side constructs like opwords, pipewords, and setwords.
// Called from: EvalExpression, recursively from itself
// Purpose: Handles operator precedence by evaluating opwords/pipewords/setwords/modwords to the right
// allowOpwords=false: prevents nested opwords from being consumed as arguments (set when collecting opword/dotword args)
// allowDotwords=false: prevents nested dotwords from being consumed as arguments (set when collecting dotword args)
func OptionallyEvalExpressionRight(nextObj env.Object, ps *env.ProgramState, limited bool, allowOpwords bool, allowDotwords bool) {
	// fmt.Println("--OptionallyEvalExpressionRight:1")
	if nextObj == nil || ps.ReturnFlag || ps.ErrorFlag { // W0607
		return
	}
	// exit quickly for most common value types - any type that DispatchType
	// would set as ps.Res without further processing (i.e. pure data, not operators)
	objType := nextObj.Type()
	if objType == env.StringType ||
		objType == env.IntegerType ||
		objType == env.DecimalType ||
		objType == env.BlockType ||
		objType == env.WordType ||
		objType == env.VoidType ||
		objType == env.UriType ||
		objType == env.EmailType {
		return
	}
	switch opword := nextObj.(type) {
	case env.CachedBuiltin:
		// Handle cached builtins based on their original mode
		// Only Opword/Pipeword/Dotword modes are continuations - Word mode starts a new expression
		switch opword.Mode {
		case env.CachedModeWord:
			// Regular word cached builtin - NOT a continuation, starts a new expression
			return
		case env.CachedModeOpword:
			if !allowOpwords {
				return
			}
			ps.Ser.Next()
			// Opword - use ps.Res as left value, pass Force flag as pipeSecond
			CallBuiltin_CollectArgs(opword.Builtin, ps, ps.Res, false, opword.Force > 0, nil, true, false)
		case env.CachedModePipeword:
			if limited {
				return
			}
			ps.Ser.Next()
			// Pipeword - behavior depends on Force flag
			// Force=0: piped value becomes arg0 directly (pipeSecond=false)
			// Force>0: evaluate first arg, piped value becomes arg1 (pipeSecond=true)
			leftVal := ps.Res
			pipeSecond := opword.Force > 0
			var firstVal env.Object
			if pipeSecond && !ps.Ser.AtLast() {
				EvalExpression_CollectArg(ps, true, false)
				if ps.ReturnFlag || ps.ErrorFlag { // W0607
					return
				}
				firstVal = ps.Res
			}
			CallBuiltin_CollectArgs(opword.Builtin, ps, leftVal, false, pipeSecond, firstVal, false, false)
		case env.CachedModeDotword:
			if !allowDotwords {
				return
			}
			ps.Ser.Next()
			// Dotword - use ps.Res as left value, Force flag determines pipeSecond
			CallBuiltin_CollectArgs(opword.Builtin, ps, ps.Res, false, opword.Force > 0, nil, true, true)
		default:
			return
		}
		if ps.ReturnFlag || ps.ErrorFlag { // W0607
			return
		}
		OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
		return
	case env.Opword:
		if !allowOpwords {
			return
		}
		ps.Ser.Next()
		// fmt.Println("---Opword:1")
		EvalWord(ps, opword.ToWord(), ps.Res, false, opword.Force > 0, true, false)
		// fmt.Println("---Opword:2")
		// fmt.Println(ps.Res)
		OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
		return
	case env.Dotword:
		// Dotwords are method-style operators (.add, .upper, etc.)
		// allowDotwords=false blocks nested dotword chaining (symmetric to allowOpwords for opwords)
		if !allowDotwords {
			return
		}
		ps.Ser.Next()
		// Pass dotword=true so argument collection blocks further dotwords (symmetric to opword blocking opwords)
		EvalWord(ps, opword.ToWord(), ps.Res, false, opword.Force > 0, true, true)
		if ps.ReturnFlag || ps.ErrorFlag { // W0607
			return
		}
		// Continue dotword chain if another dotword follows (at same level, allowDotwords unchanged).
		if _, ok := ps.Ser.Peek().(env.Dotword); ok {
			OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
			return
		}
		if !allowOpwords {
			return
		}
		switch next := ps.Ser.Peek().(type) {
		case env.Opword, env.Pipeword, env.LSetword, env.LModword:
			OptionallyEvalExpressionRight(next, ps, limited, allowOpwords, allowDotwords)
			return
		case env.CachedBuiltin:
			if next.Mode == env.CachedModeOpword || next.Mode == env.CachedModePipeword || next.Mode == env.CachedModeDotword {
				OptionallyEvalExpressionRight(next, ps, limited, allowOpwords, allowDotwords)
				return
			}
		case env.CPath:
			OptionallyEvalExpressionRight(next, ps, limited, allowOpwords, allowDotwords)
			return
		}
		// Terminate current expression after dotword and inject the result
		// into the next expression in the block.
		ps.Inj = ps.Res
		ps.Injnow = true
		return
	case env.Pipeword:
		if limited {
			return
		}
		ps.Ser.Next()
		EvalWord(ps, opword.ToWord(), ps.Res, false, opword.Force > 0, false, false)
		if ps.ReturnFlag {
			return //... not sure if we need this
		}
		OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
		return
	case env.LSetword:
		if limited {
			return
		}
		// We added this check for failure flag and othe flags, and escalated (in case of failure)
		// FIX 1023
		if ps.FailureFlag || ps.ErrorFlag || ps.ReturnFlag {
			ps.ErrorFlag = true
			return
		}
		idx := opword.Index
		if ps.AllowMod {
			ok := ps.Ctx.Mod(idx, ps.Res)
			if !ok {
				ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is a constant, use `var` to make it a variable")
				ps.FailureFlag = true
				ps.ErrorFlag = true
				return
			}
		} else {
			ok := ps.Ctx.SetNew(idx, ps.Res, ps.Idx)
			if !ok {
				ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is a constant, use `var` to make it a variable")
				ps.FailureFlag = true
				ps.ErrorFlag = true
				return
			}
		}
		ps.Ser.Next()
		OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
		return
	case env.LModword:
		if limited {
			return
		}
		// FIX 1023: Check for failure/error/return flags before modifying
		if ps.FailureFlag || ps.ErrorFlag || ps.ReturnFlag {
			ps.ErrorFlag = true
			return
		}
		idx := opword.Index

		// Get old value for observer notification
		oldValue, exists := ps.Ctx.GetCurrent(idx)

		result, existingType := ps.Ctx.ModWithInfo(idx, ps.Res)
		switch result {
		case env.ModOK:
			// Trigger observers if the variable was successfully modified
			if exists && ps.Ctx.IsVariable(idx) {
				// Only trigger if the value actually changed
				if oldValue == nil || !oldValue.Equal(ps.Res) {
					TriggerObservers(ps, ps.Ctx, idx, oldValue, ps.Res)
				}
			}
		case env.ModErrConstant:
			ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is a constant, use `var` to make it a variable.")
			ps.FailureFlag = true
			ps.ErrorFlag = true
			return
		case env.ModErrTypeMismatch:
			ps.Res = env.NewError("Cannot change type of `" + ps.Idx.GetWord(idx) + "` from `" + ps.Idx.GetWord(int(existingType)) + "` to `" + ps.Idx.GetWord(int(ps.Res.Type())) + "`.")
			ps.FailureFlag = true
			ps.ErrorFlag = true
			return
		}
		ps.Ser.Next()
		OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
		return
	case env.CPath:
		if opword.Mode == 1 {
			ps.Ser.Next()
			EvalWord(ps, opword, ps.Res, false, false, false, false)
			// when calling cpath
			OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
			return
		} else if opword.Mode == 2 {
			if limited {
				return
			}
			ps.Ser.Next()
			EvalWord(ps, opword, ps.Res, false, false, false, false) // TODO .. check opword force
			if ps.ReturnFlag {
				return //... not sure if we need this
			}
			OptionallyEvalExpressionRight(ps.Ser.Peek(), ps, limited, allowOpwords, allowDotwords)
			return
		}
	}
	return
}

// EvalExpression_DispatchType is the core type dispatcher that evaluates individual Rye values.
// Called from: EvalExpression, EvalWord, EvalGenword
// Purpose: Main type switch - handles all Rye value types and dispatches to appropriate handlers
// Note: This is the heart of the evaluator - if Rye were fully Polish notation, this would be most of it
// It handles the case when there is no value on the left, so we are starting a fresh expression
func EvalExpression_DispatchType(ps *env.ProgramState) {
	// Pop next element from block (block has an internal cursor)

	object := ps.Ser.Pop()
	if object == nil {
		ps.ErrorFlag = true
		ps.Res = env.NewError("Missing value: reached end of block while reading an argument")
		return
	}

	objType := object.Type()

	if objType == env.StringType ||
		objType == env.IntegerType ||
		objType == env.DecimalType ||
		objType == env.VoidType ||
		objType == env.UriType ||
		objType == env.EmailType {
		ps.Res = object
		return
	}
	switch object.Type() {
	case env.BlockType:
		block := object.(env.Block)
		// mode 0 just return block (pasive block) {}
		if block.Mode == 0 {
			ps.Res = object
			// mode 1 is evals mode block, do the same as evals function does []
		} else if block.Mode == 1 {
			evalValsModeBlock(ps, block)
			// mode 2 is do mode block, same as do function does ()
		} else if block.Mode == 2 {
			ser := ps.Ser
			ps.Ser = block.Series
			Eval(ps)
			if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
				ps.Ser = ser
				return
			}
			ps.Ser = ser
			// return ps.Res
			// .[] vals\with mode block
		} else if block.Mode == 3 {
			// OPBBLOCK - behaves like vals\with with a block argument
			// For now, inject nil - this might need to be the previous result or context value
			evalValsWithModeBlock(ps, block)
			// .() with mode block
		} else if block.Mode == 4 {
			// OPGROUP - behaves like with function
			ser := ps.Ser
			ps.Ser = block.Series
			injVal := ps.Res // Use current result as injection value
			EvalBlockInj(ps, injVal, true)
			if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
				ps.Ser = ser
				return
			}
			ps.Ser = ser
			// return ps.Res
			// .{} fn1 mode block
		} else if block.Mode == 5 {
			// OPBLOCK - behaves like fn1 function call
			// Create a function with one anonymous argument and call it with current result
			spec := []env.Object{*env.NewWord(1)}
			fn := env.NewFunctionC(*env.NewBlock(*env.NewTSeries(spec)), block, ps.Ctx, false, false, "")
			fn.Lexical = true
			ps.Res = *fn
			// injVal := ps.Res // Use current result as argument
			// CallFunctionWithArgs(fn, ps, nil, injVal)
			// return ps.Res
			// L{} list constructor
		} else if block.Mode == 7 {
			// LIST_BBLOCK L[ ] - evaluates expressions and creates a List
			ser := ps.Ser
			ps.Ser = block.Series
			res := make([]any, 0)
			for ps.Ser.Pos() < ps.Ser.Len() {
				EvalExpression_CollectArg(ps, false, false)
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ser = ser
					return
				}
				if !env.IsCollectionLiteral(ps.Res) {
					ps.ErrorFlag = true
					ps.Res = env.NewError(fmt.Sprintf("non-literal value %s in evaluated list L[ ]; only literal values (strings, numbers, nested lists and dicts) are allowed", ps.Res.Inspect(*ps.Idx)))
					ps.Ser = ser
					return
				}
				res = append(res, ps.Res)
				MaybeAcceptComma(ps, nil, false)
			}
			ps.Ser = ser
			ps.Res = *env.NewList(res)
			// D{} dict constructor
		} else if block.Mode == 9 {
			// DICT_BBLOCK D[ ] - evaluates expressions and creates a Dict
			ser := ps.Ser
			ps.Ser = block.Series
			res := make([]env.Object, 0)
			for ps.Ser.Pos() < ps.Ser.Len() {
				EvalExpression_CollectArg(ps, false, false)
				if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
					ps.Ser = ser
					return
				}
				res = append(res, ps.Res)
				MaybeAcceptComma(ps, nil, false)
			}
			ps.Ser = ser
			dict, err := env.NewDictFromSeriesChecked(*env.NewTSeries(res), ps.Idx)
			if err != nil {
				ps.ErrorFlag = true
				ps.Res = env.NewError(err.Error())
				return
			}
			ps.Res = dict
		}
	// specific word types 'tagword is the lit-word
	case env.TagwordType:
		ps.Res = *env.NewWord(object.(env.Tagword).Index)
		return
	case env.WordType:
		EvalWord(ps, object.(env.Word), nil, false, false, false, false)
		return
	case env.CPathType:
		cpath := object.(env.CPath)
		if cpath.Mode == 1 || cpath.Mode == 2 {
			// OpCPath (.word/path) and PipeCPath (|word/path) are in-stream tokens:
			// they require a value on the left and cannot start an expression.
			ps.ErrorFlag = true
			ps.Res = env.NewError("In-stream token, but not in stream")
			return
		}
		EvalWord(ps, object, nil, false, false, false, false)
		return
	case env.DataPathType:
		EvalDataPath(ps, object.(env.DataPath))
		return
	// case env.FunctionType: // works just for regular words ... as function
	// 	CallFunction(object.(env.Function), ps, nil, false, nil)
	case env.GenwordType:
		EvalGenword(ps, object.(env.Genword), nil, false)
		return
	case env.SetwordType:
		EvalSetword(ps, object.(env.Setword))
		return
	case env.ModwordType:
		EvalModword(ps, object.(env.Modword))
		return
	case env.GetwordType:
		EvalGetword(ps, object.(env.Getword), nil, false)
		return
	case env.DotwordType:
		// A dotword appearing at the start of an expression has no left-hand value - error.
		// Valid use is always after a value (via OptionallyEvalExpressionRight), e.g. `1 .add 2`.
		ps.ErrorFlag = true
		ps.Res = env.NewError("Dotword `." + ps.Idx.GetWord(object.(env.Dotword).Index) + "` requires a value on the left.")
		return
	case env.OpwordType:
		// An opword appearing at the start of an expression has no left-hand value - error.
		ps.ErrorFlag = true
		ps.Res = env.NewError("Opword `" + ps.Idx.GetWord(object.(env.Opword).Index) + "` requires a value on the left.")
		return
	case env.PipewordType:
		// A pipeword appearing at the start of an expression has no left-hand value - error.
		ps.ErrorFlag = true
		ps.Res = env.NewError("Pipeword `|" + ps.Idx.GetWord(object.(env.Pipeword).Index) + "` requires a value on the left.")
		return
	// this functions works when there is no left value, so these should cause an error (20260224)
	// case env.LSetwordType, env.LModwordType, env.OpCPathType, env.PipeCPathType:
	//	ps.Res = *env.NewError("In-stream token, but not in stream (ER1294)")
	//	return
	// these are cached (inserted into block values so we can avoid the repeated lookup)
	case env.BuiltinType:
		CallBuiltin_CollectArgs(object.(env.Builtin), ps, nil, false, false, nil, false, false)
		return
	case env.CachedBuiltinType:
		// CachedBuiltin wraps a Builtin with its original word mode
		cached := object.(env.CachedBuiltin)
		switch cached.Mode {
		case env.CachedModeWord:
			// Regular word - no left value
			CallBuiltin_CollectArgs(cached.Builtin, ps, nil, false, false, nil, false, false)
		case env.CachedModeOpword:
			// Opword at start of expression is an error (no left value)
			ps.ErrorFlag = true
			ps.Res = env.NewError("Cached opword requires a value on the left.")
		case env.CachedModePipeword:
			// Pipeword at start of expression is an error (no left value)
			ps.ErrorFlag = true
			ps.Res = env.NewError("Cached pipeword requires a value on the left.")
		case env.CachedModeDotword:
			// Dotword at start of expression is an error (no left value)
			ps.ErrorFlag = true
			ps.Res = env.NewError("Cached dotword requires a value on the left.")
		}
		return
	case env.VarBuiltinType:
		CallVarBuiltin(object.(env.VarBuiltin), ps, nil, false, false, nil, false, false) // TODO .. POTENTIAL BUG, OPWORD STATE IS NOT STORED WHEN EMBEDED
		return
	case env.CurriedCallerType:
		CallCurriedCaller(object.(env.CurriedCaller), ps, nil, false, false, nil, false, false) // TODO .. POTENTIAL BUG, OPWORD STATE IS NOT STORED WHEN EMBEDED
		return
	case env.CommaType:
		ps.ErrorFlag = true
		ps.Res = env.NewError("Comma inside an expression. Commas can only appear between top-level expressions.")
		return
	case env.ErrorType:
		ps.ErrorFlag = true
		ps.Res = env.NewError("Error value in code block.")
		return
	default:
		ps.Res = object
		return
		// fmt.Println(object.Inspect(*ps.Idx))
		// ps.ErrorFlag = true
		// ps.Res = env.NewError("Unknown rye value in block")
		// return
	}
}

// findWordValue retrieves the value associated with a word or context path.
// Called from: EvalWord internally (now replaced by findWordValueWithFailureInfo in most places)
// Purpose: Looks up words in context hierarchy or traverses context paths to find values
//
// Returns:
//   - bool: whether the word was found
//   - Object: the resolved value
//   - *RyeCtx: the context where the value was found. For regular words (Word, Opword, Dotword,
//     Pipeword) looked up via ps.Ctx.Get(), this is nil - the lookup traverses the context
//     chain and the result does not carry a specific context origin. For CPath words, the
//     traversed context is returned. Callers MUST handle nil ctx (all current callers do).
func findWordValue(ps *env.ProgramState, word1 env.Object) (bool, env.Object, *env.RyeCtx) {
	// Delegate to the failure-info variant so context paths (including dict
	// traversal) behave identically everywhere, instead of returning a
	// placeholder string like the old dict case did.
	found, object, ctx, _ := findWordValueWithFailureInfo(ps, word1)
	return found, object, ctx
}

// findWordValueWithFailureInfo is an extended version of findWordValue that includes failure diagnostics.
// Called from: EvalWord
// Purpose: Like findWordValue but returns detailed info about which word failed in a context path
//
// Returns:
//   - bool: whether the word was found
//   - Object: the resolved value
//   - *RyeCtx: the context where the value was found (nil for regular words - see findWordValue docs)
//   - string: failure diagnostics when not found
func findWordValueWithFailureInfo(ps *env.ProgramState, word1 env.Object) (bool, env.Object, *env.RyeCtx, string) {
	switch word := word1.(type) {
	case env.Word:
		object, found := ps.Ctx.Get(word.Index)
		if !found {
			return found, object, nil, ps.Idx.GetWord(word.Index)
		}
		return found, object, nil, ""
	case env.Opword:
		object, found := ps.Ctx.Get(word.Index)
		if !found {
			return found, object, nil, ps.Idx.GetWord(word.Index)
		}
		return found, object, nil, ""
	case env.Dotword:
		object, found := ps.Ctx.Get(word.Index)
		if !found {
			return found, object, nil, ps.Idx.GetWord(word.Index)
		}
		return found, object, nil, ""
	case env.Pipeword:
		object, found := ps.Ctx.Get(word.Index)
		if !found {
			return found, object, nil, ps.Idx.GetWord(word.Index)
		}
		return found, object, nil, ""
	case env.CPath:
		currCtx := ps.Ctx
		i := 1
	pathLoop:
		for {
			currWord := word.GetWordNumber(i)

			// Check if word is "_@" (parent context navigation).
			// Compare indexes; the word's name is only needed for error messages.
			if ps.Idx.IsParentNav(currWord.Index) {
				// Go to parent context
				if currCtx.Parent != nil {
					currCtx = currCtx.Parent
					i += 1
					if len(word.Words) > i-1 {
						continue
					}
					// If no more path parts, return the parent context itself.
					currCtx.Preserve()
					return true, currCtx, currCtx, ""
				}
				return false, nil, currCtx, "@ (no parent context)"
			}

			object, found := currCtx.Get(currWord.Index)
			if !found {
				wordName := ps.Idx.GetWord(currWord.Index)
				// Word not found - report which word and in which context
				if i == 1 {
					return false, object, currCtx, wordName
				} else {
					// Build context name from previous parts of the path
					var ctxName strings.Builder
					for j := 1; j < i; j++ {
						if j > 1 {
							ctxName.WriteString("/")
						}
						ctxName.WriteString(ps.Idx.GetWord(word.GetWordNumber(j).Index))
					}
					return false, object, currCtx, wordName + " (in context " + ctxName.String() + ")"
				}
			}
			if found && len(word.Words) > i {
				switch swObj := object.(type) {
				case *env.RyeCtx:
					currCtx = swObj
					i += 1
					continue
				case env.Dict:
					// Handle dict path traversal
					currDict := swObj
					for len(word.Words) > i {
						i += 1
						keyWord := word.GetWordNumber(i)
						keyStr := ps.Idx.GetWord(keyWord.Index)
						// Look up in dict
						if val, ok := currDict.Data[keyStr]; ok {
							object = env.ToRyeValue(val)
							// If more path segments, check what we got
							if len(word.Words) > i {
								switch nextObj := object.(type) {
								case env.Dict:
									currDict = nextObj
									continue
								case *env.Dict:
									currDict = *nextObj
									continue
								case *env.RyeCtx:
									currCtx = nextObj
									i += 1
									continue pathLoop
								default:
									return false, nil, currCtx, keyStr + " is not a dict or context"
								}
							}
						} else {
							return false, nil, currCtx, keyStr + " not found in dict"
						}
					}
					return true, object, currCtx, ""
				case *env.Dict:
					// Handle dict path traversal (pointer variant)
					currDict := *swObj
					for len(word.Words) > i {
						i += 1
						keyWord := word.GetWordNumber(i)
						keyStr := ps.Idx.GetWord(keyWord.Index)
						if val, ok := currDict.Data[keyStr]; ok {
							object = env.ToRyeValue(val)
							if len(word.Words) > i {
								switch nextObj := object.(type) {
								case env.Dict:
									currDict = nextObj
									continue
								case *env.Dict:
									currDict = *nextObj
									continue
								case *env.RyeCtx:
									currCtx = nextObj
									i += 1
									continue pathLoop
								default:
									return false, nil, currCtx, keyStr + " is not a dict or context"
								}
							}
						} else {
							return false, nil, currCtx, keyStr + " not found in dict"
						}
					}
					return true, object, currCtx, ""
				default:
					// Bug fix: non-traversable object (not a context or dict) with more
					// path segments remaining - this is an error, not a silent call.
					return false, nil, currCtx, ps.Idx.GetWord(currWord.Index) + " is not a context or dict"
				}
			}
			return found, object, currCtx, ""
		}
	default:
		return false, nil, nil, "unknown word type"
	}
}

// EVALUATOR FUNCTIONS FOR SPECIFIC VALUE TYPES

// EvalWord evaluates a word by looking up its value and potentially dispatching to generic words.
// Called from: EvalExpression_DispatchType, OptionallyEvalExpressionRight, EvalObject
// Purpose: Main word evaluator - looks up in context, tries generic words if not found, handles getcpath mode
//
//	when there is a left value
func EvalWord(ps *env.ProgramState, word env.Object, leftVal env.Object, toLeft bool, pipeSecond bool, opword bool, dotword bool) {
	// Special handling for getcpath (mode 3) - behave like get-word
	if cpath, ok := word.(env.CPath); ok && cpath.Mode == 3 {
		found, object, _, failureInfo := findWordValueWithFailureInfo(ps, word)
		if found {
			// For getcpath, just return the value without calling it (like get-word behavior)
			ps.Res = object
			return
		} else {
			ps.ErrorFlag = true
			err := env.NewError2(5, fmt.Sprintf("lookup failed for context path %s: %s", cpath.Dump(*ps.Idx), failureInfo))
			err.CodeBlock = ps.Ser
			ps.Res = err
			return
		}
	}

	// LOCAL FIRST -- try finding a word locally
	var firstVal env.Object
	var argCollectionError env.Object // holds the error from a failed arg collection (for capitalized generic words)
	var genericKind int               // kind used for generic dispatch (hoisted so the error branch can inspect it)
	found, object, session, failureInfo := findWordValueWithFailureInfo(ps, word)
	pos := ps.Ser.GetPos()
	if !found {
		// Determine whether this word is capitalized (i.e. a generic-dispatch word).
		// We extract it once here so both branches (fast-fail and generic) can use it.
		capitalized := false
		var rword env.Word
		switch w := word.(type) {
		case env.Word:
			rword = w
			capitalized = w.Capitalized
		case env.Dotword:
			rword = w.ToWord()
			capitalized = w.Capitalized
		case env.Opword:
			rword = w.ToWord()
			capitalized = w.Capitalized
		case env.Pipeword:
			rword = w.ToWord()
			capitalized = w.Capitalized
		}

		if !capitalized {
			// Lowercase dotwords normally live in context. If that lookup failed,
			// allow a registered lowercase generic method as a fallback. This keeps
			// capitalized Rye-style methods working while supporting the lowercase
			// TUI method spelling used by the TUI examples/docs.
			if dotword && leftVal != nil && !ps.FailureFlag && ps.Ctx.Kind.Index != -1 {
				kind := leftVal.GetKind()
				if kind != 0 {
					if object, ok := ps.Gen.Get(kind, rword.Index); ok {
						EvalObject(ps, object, leftVal, toLeft, session, pipeSecond, firstVal, opword, dotword)
						return
					}
				}
			}

			// Non-capitalized words only live in context and its parents - no generic lookup.
			// Fail immediately without consuming any tokens from the stream.
			ps.ErrorFlag = true
			if !ps.FailureFlag {
				ps.Ser.SetPos(pos)
				message := "Word not found: `" + failureInfo + "`."
				if path, ok := word.(env.CPath); ok {
					message = fmt.Sprintf("lookup failed for context path %s: %s", path.Dump(*ps.Idx), failureInfo)
				}
				err := env.NewError2(5, message)
				err.CodeBlock = ps.Ser
				ps.Res = err
			}
			return
		}

		// Capitalized word - generic dispatch path.
		// If a failure is already pending, escalate to error and stop before
		// attempting generic dispatch. This prevents masking the original failure
		// (e.g., from a failing builtin) with a misleading generic-method error.
		if ps.FailureFlag {
			ps.ErrorFlag = true
			ps.Ser.SetPos(pos)
			return
		}
		// Collect the first argument so we can determine its Kind.
		kind := &genericKind
		argCollectionFailed := false
		if leftVal != nil {
			*kind = leftVal.GetKind()
		} else if !pipeSecond {
			if !ps.Ser.AtLast() {
				// Use EvalExpression_CollectArg (not EvalExpression_DispatchType) so that
				// opwords/dotwords to the right of the first argument are consumed as part
				// of that argument - consistent with how locally-bound words collect args.
				// E.g. "Read %file ++ ".txt"" must evaluate "%file ++ ".txt"" → %file.txt
				// first, then call Read on that URI. Previously, EvalExpression_DispatchType
				// only grabbed the bare next atom (%file), giving generic words wrong priority.
				EvalExpression_CollectArg(ps, true, false)
				if ps.ReturnFlag || ps.ErrorFlag { // W0607
					// Don't return yet - fall through to "Word not found" error.
					// This handles cases like "undefined_word |Print" where pipeword barrier
					// would otherwise mask the real error.
					argCollectionFailed = true
					argCollectionError = ps.Res // preserve the real error (e.g. "urix not found")
					ps.ErrorFlag = false
				} else {
					leftVal = ps.Res
					*kind = leftVal.GetKind()
				}
			}
		}
		if pipeSecond && !argCollectionFailed {
			if !ps.Ser.AtLast() {
				EvalExpression_CollectArg(ps, true, false)
				if ps.ReturnFlag || ps.ErrorFlag { // W0607
					argCollectionFailed = true
					argCollectionError = ps.Res // preserve the real error
					ps.ErrorFlag = false
				} else {
					firstVal = ps.Res
					*kind = firstVal.GetKind()
				}
			}
		}

		if leftVal != nil && ps.Ctx.Kind.Index != -1 && !argCollectionFailed { // don't use generic words if context kind is -1 --- TODO temporary solution to isolates, think about it more
			object, found = ps.Gen.Get(*kind, rword.Index)
		}
	}

	// fmt.Println("----EvalObject:0")
	// If found initially or via methods namespace
	if found {
		// Eval the value (object) word was bound to.
		// session may be nil for regular words (not context paths) - EvalObject handles nil ctx.
		EvalObject(ps, object, leftVal, toLeft, session, pipeSecond, firstVal, opword, dotword) //ww0128a *
		return
		// word is not found
	} else {
		ps.ErrorFlag = true
		if !ps.FailureFlag {
			ps.Ser.SetPos(pos)
			// If arg collection failed, the real error is about the argument (e.g. "urix"),
			// not about the generic word (e.g. "Get"). Propagate the arg's error directly.
			if argCollectionError != nil {
				if errObj, ok := argCollectionError.(env.Error); ok {
					errObj.CodeBlock = ps.Ser
					ps.Res = errObj
				} else {
					ps.Res = argCollectionError
				}
			} else if leftVal != nil && genericKind == 0 {
				// The first argument was collected successfully but its Kind is not determined
				// (it is a Uri, Context, Native, Dict, List, or Error without a named Kind set).
				// Generic dispatch looks up methods by Kind, so without a Kind there is nothing
				// to find - reporting "word not found: `Get`" would be misleading here.
				argType := ps.Idx.GetWord(int(leftVal.Type()))
				err := env.NewError2(5, "Generic method `"+failureInfo+"`: first argument of type `"+argType+"` has no Kind determined. Methods dispatch on kinds.")
				err.CodeBlock = ps.Ser
				ps.Res = err
			} else if leftVal != nil && genericKind != 0 {
				// The first argument has a named Kind, but the generic word is not defined
				// under that Kind's namespace. This means the word exists as a concept
				// (e.g. Get) but there is no implementation registered for this Kind.
				kindName := ps.Idx.GetWord(genericKind)
				err := env.NewError2(5, "Generic method `"+failureInfo+"` is not defined for Kind `"+kindName+"`. Use .lg and .kind? to get more info.")
				err.CodeBlock = ps.Ser
				ps.Res = err
			} else {
				err := env.NewError2(5, "Word not found: `"+failureInfo+"`.")
				err.CodeBlock = ps.Ser
				ps.Res = err
			}
		}
		return
	}
}

// EvalGenword evaluates a generic word (explicitly declared generic).
// Called from: EvalExpression_DispatchType
// Purpose: Handles words explicitly marked as generic - evaluates next expression and dispatches on its type
func EvalGenword(ps *env.ProgramState, word env.Genword, leftVal env.Object, toLeft bool) {
	// If a failure is already pending, escalate to error and stop before dispatching
	if ps.FailureFlag {
		ps.ErrorFlag = true
		return
	}
	EvalExpression_DispatchType(ps)

	if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
		return
	}

	var arg0 = ps.Res
	arg0Kind := arg0.GetKind()
	object, found := ps.Gen.Get(arg0Kind, word.Index)
	if found {
		EvalObject(ps, object, arg0, toLeft, nil, false, nil, false, false) //ww0128a *
		return
	} else {
		ps.ErrorFlag = true
		wordName := word.Print(*ps.Idx)
		if arg0Kind == 0 {
			argType := ps.Idx.GetWord(int(arg0.Type()))
			ps.Res = env.NewError2(5, "Generic method `"+wordName+"`: first argument of type `"+argType+"` has no Kind determined. Methods dispatch on kinds.")
		} else {
			kindName := ps.Idx.GetWord(arg0Kind)
			ps.Res = env.NewError2(5, "Generic method `"+wordName+"` is not defined for Kind `"+kindName+"`. Use .lg and .kind? to get more info.")
		}
		return
	}
}

// EvalGetword evaluates a get-word (prefixed with ?) which retrieves a value without calling it.
// Called from: EvalExpression_DispatchType
// Purpose: Returns the raw value associated with a word without evaluating it (like quoting)
func EvalGetword(ps *env.ProgramState, word env.Getword, leftVal env.Object, toLeft bool) {
	object, found := ps.Ctx.Get(word.Index)
	if found {
		ps.Res = object
		return
	} else {
		ps.ErrorFlag = true
		ps.Res = env.NewError("Word not found: `" + word.Print(*ps.Idx) + "`.")
		return
	}
}

// EvalDataPath evaluates a data path value (word.0."key".word).
// Called from: EvalExpression_DispatchType
// Purpose: The first segment is the subject word, which is looked up in the
// current context (like a word). The remaining segments are literal accessors
// (keys/indexes) used to retrieve nested values from blocks, lists, dicts,
// contexts, tables, etc. It mirrors the `->` (get) extraction semantics with
// 0-based indexing.
func EvalDataPath(ps *env.ProgramState, dp env.DataPath) {
	if len(dp.Path) == 0 {
		ps.ErrorFlag = true
		ps.Res = env.NewError("Empty data path.")
		return
	}

	// The subject is always a word (the data-path lexer guarantees this).
	subject, ok := dp.Path[0].(env.Word)
	if !ok {
		ps.ErrorFlag = true
		ps.Res = env.NewError("Data path subject must be a word.")
		return
	}

	// Look up the subject word in the context (do not call it if it's a function).
	object, found := ps.Ctx.Get(subject.Index)
	if !found {
		ps.ErrorFlag = true
		ps.Res = annotateDataPathError(ps, env.NewError2(5, "Word not found: `"+ps.Idx.GetWord(subject.Index)+"`."), dp, 1)
		return
	}

	// Walk the remaining literal accessors, retrieving nested values.
	current := object
	for i, accessor := range dp.Path[1:] {
		current = getFrom(ps, current, accessor, false)
		if ps.FailureFlag {
			// Convert the failure into a hard error, like cpath traversal failures.
			ps.FailureFlag = false
			ps.ErrorFlag = true
			ps.Res = annotateDataPathError(ps, current, dp, i+2)
			return
		}
	}

	ps.Res = current
}

// annotateDataPathError copies an error so shared errors are not modified. Segment
// numbers are 1-based and include the subject. Keep status, cause and values intact.
func annotateDataPathError(ps *env.ProgramState, result env.Object, path env.DataPath, segment int) env.Object {
	var err env.Error
	switch value := result.(type) {
	case env.Error:
		err = value
	case *env.Error:
		err = *value
	default:
		return result
	}
	err.Message = fmt.Sprintf("data path %s, segment %d (%s): %s", path.Print(*ps.Idx), segment, path.Path[segment-1].Print(*ps.Idx), err.Message)
	err.CodeBlock = ps.Ser
	if _, pointer := result.(*env.Error); pointer {
		return &err
	}
	return err
}

// EvalObject evaluates a Rye object, particularly handling callable types (builtins, functions).
// Called from: EvalWord, EvalGenword
// Purpose: Evaluates found objects - dispatches builtins/functions/cpaths to their callers, returns other types
func EvalObject(ps *env.ProgramState, object env.Object, leftVal env.Object, toLeft bool, ctx *env.RyeCtx, pipeSecond bool, firstVal env.Object, opword bool, dotword bool) {
	switch object.Type() {
	case env.BuiltinType:
		bu := object.(env.Builtin)
		if checkForFailureWithBuiltin(bu, ps, 333) {
			return
		}
		CallBuiltin_CollectArgs(bu, ps, leftVal, toLeft, pipeSecond, firstVal, opword, dotword)
		return
	case env.FunctionType:
		fn := object.(env.Function)
		// User functions refuse a live failure exactly like builtins without AcceptFailure.
		// Without this check, a failure produced by argument evaluation would be silently
		// discarded (stored as a plain error value in fnCtx) instead of being elevated to
		// an error and stopping evaluation.
		if ps.FailureFlag {
			ps.ErrorFlag = true
			return
		}
		// ctx may be nil when the function was resolved via a regular word lookup
		// (not a context path). CallFunction_CollectArgs handles nil ctx correctly -
		// it falls through to the default parent-chain behaviour.
		CallFunction_CollectArgs(fn, ps, leftVal, toLeft, ctx, pipeSecond, firstVal, opword, dotword)
		return
	case env.VarBuiltinType:
		bu := object.(env.VarBuiltin)
		if checkForFailureWithVarBuiltin(bu, ps, 333) {
			return
		}
		CallVarBuiltin(bu, ps, leftVal, toLeft, pipeSecond, firstVal, opword, dotword)
		return
	case env.CurriedCallerType:
		cc := object.(env.CurriedCaller)
		CallCurriedCaller(cc, ps, leftVal, toLeft, pipeSecond, firstVal, opword, dotword)
		return
	default:
		ps.Res = object
	}
}

// EvalSetword evaluates a set-word (word:) which sets a new word in the context.
// Called from: EvalExpression_DispatchType
// Purpose: Evaluates the expression to the right and binds the result to a word (creating new binding)
func EvalSetword(ps *env.ProgramState, word env.Setword) {
	// es1 := EvalExpression(es)
	EvalExpressionInj(ps, nil, false)
	if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
		return
	}
	idx := word.Index
	if ps.AllowMod {
		ok := ps.Ctx.Mod(idx, ps.Res)
		if !ok {
			ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is a constant, use `var` to make it a variable.")
			ps.FailureFlag = true
			ps.ErrorFlag = true
		}
	} else {
		ok := ps.Ctx.SetNew(idx, ps.Res, ps.Idx)
		if !ok {
			if !ps.Ctx.IsVariable(idx) {
				ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is already set and constant, you can't change it.")
			} else {
				ps.Res = env.NewError("`" + ps.Idx.GetWord(idx) + "` is already set, use modword `::` to modify it.")
			}
			ps.FailureFlag = true
			ps.ErrorFlag = true
		}
	}
}

// EvalModword evaluates a mod-word (word::) which modifies an existing word in the context.
// Called from: EvalExpression_DispatchType
// Purpose: Evaluates the expression to the right and modifies an existing word's value, triggers observers
func EvalModword(ps *env.ProgramState, word env.Modword) {
	// es1 := EvalExpression(es)
	EvalExpressionInj(ps, nil, false)
	if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
		return
	}
	idx := word.Index

	// Fast path: use global flag to skip observer handling entirely when no observers exist
	// This is O(1) instead of walking the context chain
	if !env.GlobalHasObservers {
		// No observers anywhere - just modify the value directly
		result, existingType := ps.Ctx.ModWithInfo(idx, ps.Res)
		switch result {
		case env.ModOK:
			// Success, nothing more to do
		case env.ModErrConstant:
			ps.Res = env.NewError("Cannot modify constant `" + ps.Idx.GetWord(idx) + "`. Use `var` to declare it as a variable before modifying it.")
			ps.FailureFlag = true
			ps.ErrorFlag = true
		case env.ModErrTypeMismatch:
			ps.Res = env.NewError("Cannot change type of variable `" + ps.Idx.GetWord(idx) + "` from `" + ps.Idx.GetWord(int(existingType)) + "` to `" + ps.Idx.GetWord(int(ps.Res.Type())) + "`.")
			ps.FailureFlag = true
			ps.ErrorFlag = true
		}
		return
	}

	// Slow path: observers exist, need to handle them
	oldValue, exists := ps.Ctx.GetCurrent(idx)

	result, existingType := ps.Ctx.ModWithInfo(idx, ps.Res)
	switch result {
	case env.ModOK:
		// Trigger observers if the variable was successfully modified
		if exists && ps.Ctx.IsVariable(idx) {
			// Only trigger if the value actually changed
			if oldValue == nil || !oldValue.Equal(ps.Res) {
				TriggerObservers(ps, ps.Ctx, idx, oldValue, ps.Res)
			}
		}
	case env.ModErrConstant:
		ps.Res = env.NewError("Cannot modify constant `" + ps.Idx.GetWord(idx) + "`. Use `var` to declare it as a variable before modifying it.")
		ps.FailureFlag = true
		ps.ErrorFlag = true
	case env.ModErrTypeMismatch:
		ps.Res = env.NewError("Cannot change type of variable `" + ps.Idx.GetWord(idx) + "` from `" + ps.Idx.GetWord(int(existingType)) + "` to `" + ps.Idx.GetWord(int(ps.Res.Type())) + "`.")
		ps.FailureFlag = true
		ps.ErrorFlag = true
	}
}

//
// CALLING FUNCTIONS
//

// CallFunctionWithArgs is a consolidated function caller that dispatches based on argument count.
// Called from: Various builtins that need to call user functions
// Purpose: Dispatcher that routes to specialized function callers based on number of arguments (0,1,2,4,N)
// Note: Context creation is handled by the subfunctions, not here
func CallFunctionWithArgs(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx, args ...env.Object) {
	switch len(args) {
	case 0:
		CallFunctionArgsN(fn, ps, ctx)
		return
	case 1:
		CallFunctionArgs1(fn, ps, args[0], ctx)
		return
	case 2:
		CallFunctionArgs2(fn, ps, args[0], args[1], ctx)
		return
	case 4:
		CallFunctionArgs4(fn, ps, args[0], args[1], args[2], args[3], ctx)
		return
	default:
		CallFunctionArgsN(fn, ps, ctx, args...)
		return
	}
}

// maxFunctionArgs caps the number of parameters a function may declare. This bounds
// argument-slot allocations derived from function specs during calls.
const maxFunctionArgs = 1 << 16

// envPool is a sync.Pool for reusing RyeCtx objects during function calls to reduce allocations
var envPool = sync.Pool{
	New: func() interface{} {
		return env.NewEnv(nil)
	},
}

// validateFunctionSpec protects argument binding from malformed embedded functions.
func validateFunctionSpec(fn *env.Function, ps *env.ProgramState) bool {
	if fn.Argsn < 0 || fn.Argsn > fn.Spec.Series.Len() {
		ps.Res = MakeBuiltinError(ps, "Invalid function parameter count.", "function")
		return false
	}
	if fn.Argsn > maxFunctionArgs {
		ps.Res = MakeBuiltinError(ps, "Too many function parameters: "+strconv.Itoa(fn.Argsn)+" exceeds maximum of "+strconv.Itoa(maxFunctionArgs)+".", "function")
		return false
	}
	for i := 0; i < fn.Argsn; i++ {
		if _, ok := fn.Spec.Series.Get(i).(env.Word); !ok {
			ps.Res = MakeBuiltinError(ps, "Function parameters must be words.", "function")
			return false
		}
	}
	return true
}

// CallFunction_CollectArgs calls a function by collecting arguments from the code stream.
// Called from: EvalObject
// Purpose: Main function caller in evaluator - collects args from code, sets up context, executes function body
func CallFunction_CollectArgs(fn env.Function, ps *env.ProgramState, arg0_ env.Object, toLeft bool, ctx *env.RyeCtx, pipeSecond bool, firstVal env.Object, opword bool, dotword bool) {
	if !validateFunctionSpec(&fn, ps) {
		return
	}
	if fn.Argsn > maxFunctionArgs {
		ps.Res = MakeBuiltinError(ps, "Too many function parameters: "+strconv.Itoa(fn.Argsn)+" exceeds maximum of "+strconv.Itoa(maxFunctionArgs)+".", "function")
		return
	}
	// Track call depth for top-level vs function detection
	ps.CallDepth++
	// Check maximum call depth (stack overflow / recursion guard).
	// MaxCallDepth == 0 means unlimited (default); any positive value caps recursion.
	if ps.MaxCallDepth > 0 && ps.CallDepth > ps.MaxCallDepth {
		attemptedDepth := ps.CallDepth
		ps.CallDepth--
		ps.ErrorFlag = true
		ps.Res = env.NewError2(5, "Stack overflow: call depth "+strconv.Itoa(attemptedDepth)+" exceeded maximum of "+strconv.Itoa(ps.MaxCallDepth)+". Use `max-call-depth!` to configure the limit.")
		return
	}
	// One defer for all cleanup: with several defers and many return paths Go
	// cannot open-code them, and every call then pays for runtime.deferreturn.
	// Cleanup runs in the same order as the former three separate defers.
	var fnCtx *env.RyeCtx
	var fnCtxFromPool bool
	var callerDefers []env.Block
	defersSwapped := false
	callerArgs, callerArgCtx := ps.Args, ps.ArgCtx
	var savedBuf [8]int
	var savedArgs []int
	defer func() {
		copy(callerArgs, savedArgs)
		ps.Args, ps.ArgCtx = callerArgs, callerArgCtx
		if defersSwapped {
			ps.DeferBlocks = callerDefers
		}
		if fnCtx != nil {
			returnContextToPool(fnCtx, fnCtxFromPool)
		}
		ps.CallDepth--
	}()

	// Note: dotword is accepted for signature symmetry with EvalObject but is
	// not used. User function arg collection always uses opword=false,
	// dotword=false so middle arguments keep right-to-left grouping.
	_ = dotword

	// Determine arg0 based on pipeSecond flag (same logic as CallBuiltin_CollectArgs)
	var arg0 env.Object
	if arg0_ != nil && !pipeSecond {
		arg0 = arg0_
	} else if firstVal != nil && pipeSecond {
		arg0 = firstVal
	} else if pipeSecond && fn.Argsn > 0 {
		// When pipeSecond is true but firstVal is nil (non-generic word),
		// evaluate the next expression to get arg0
		if missingCallArgument(ps, 1, &fn) {
			return
		}
		EvalExpression_CollectArg(ps, true, opword)
		if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
			return
		}
		arg0 = ps.Res
	}

	env0 := ps.Ctx
	// Released by the defer above on argument errors as well as normal exits, after body cleanup.
	fnCtx, fnCtxFromPool = determineContext(&fn, ps, ctx)

	ii := 0
	// Do not bind parameters until every argument has evaluated successfully.
	// In particular, fn\inside uses fnCtx itself, so an aborted call must not
	// overwrite words in the target context before its body has started.
	// Avoid a heap slice for the common case of a few arguments.
	var argBuf [8]env.Object
	var argValues []env.Object
	if fn.Argsn <= len(argBuf) {
		argValues = argBuf[:fn.Argsn]
	} else {
		argValues = make([]env.Object, fn.Argsn)
	}
	if arg0 != nil {
		if fn.Argsn > 0 {
			argValues[ii] = arg0
			ii = 1
		}
	}

	// Handle arg1 when pipeSecond is true (same logic as CallBuiltin_CollectArgs)
	// When pipeSecond is true and arg0_ is provided, arg0_ should become arg1 (the second argument)
	if arg0_ != nil && pipeSecond && fn.Argsn > 1 && ii == 1 {
		if fn.Spec.Series.Len() > 1 {
			argValues[1] = arg0_
			ii = 2 // Skip collecting the second argument from code stream
		}
	}

	// Arguments execute in the caller's scope, including its deferred-block list.
	// collect arguments
	for i := ii; i < fn.Argsn; i += 1 {
		if missingCallArgument(ps, i+1, &fn) {
			return
		}
		// Collect args without restricting further operators (opword=false, dotword=false).
		EvalExpression(ps, nil, false, true, false, false)
		if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
			return
		}
		// The createcurriedcaller is now created explicitly with partial builtin function
		argValues[i] = ps.Res
		if i == 0 {
			arg0 = ps.Res
		}
	}
	if fn.Contract != nil {
		for i, v := range argValues {
			argValues[i] = fn.Contract.Normalize(ps, i, v)
			if ps.FailureFlag || ps.ErrorFlag {
				ps.Res = argValues[i]
				return
			}
		}
		if len(argValues) > 0 {
			arg0 = argValues[0]
		}
	}
	// Install the body's parameter indexes only after argument evaluation.
	if fn.Argsn > cap(callerArgs) {
		ps.Args = make([]int, fn.Argsn)
	} else {
		savedArgs = append(savedBuf[:0], callerArgs[:min(len(callerArgs), fn.Argsn)]...)
		// Do not let a nested wider call overwrite the caller's hidden slots.
		ps.Args = callerArgs[:fn.Argsn:fn.Argsn]
	}
	ps.ArgCtx = fnCtx
	for i := 0; i < fn.Argsn; i++ {
		index := fn.Spec.Series.Get(i).(env.Word).Index
		ps.Args[i] = index
		fnCtx.BindParameter(index, argValues[i])
	}
	// Only the function body owns this cleanup scope. Nested calls get their own.
	callerDefers = ps.DeferBlocks
	defersSwapped = true
	ps.DeferBlocks = nil
	ser0 := ps.Ser // only after we process the arguments and get new position
	ps.Ser = fn.Body.Series
	ps.Ser.SetPos(0)
	blockFile := ps.BlockFile
	blockLine := ps.BlockLine

	ps.BlockFile = fn.Body.FileName
	ps.BlockLine = fn.Body.Line

	// *******
	env0 = ps.Ctx // store reference to current env in local
	ps.Ctx = fnCtx

	//	if ctx != nil {
	//		result = EvalBlockInCtx(es, ctx)
	//	} else {
	if arg0 != nil {
		EvalBlockInj(ps, arg0, true)
	} else {
		Eval(ps)
	}
	// Handle failure based on ReturnFlag and position:
	// - If ReturnFlag is set (via ^fail or return), always propagate failure to caller
	// - If failure is from the last expression of the function body, treat it as a return value
	// - Otherwise, convert non-returned failures to error
	if ps.FailureFlag && !ps.ReturnFlag && !ps.ErrorFlag {
		// Check if we're at the end of the function body (last expression completed)
		if ps.Ser.Pos() >= ps.Ser.Len() {
			// Last expression failed - treat this as an implicit return of the failure
			// Do NOT convert to error, let it propagate to caller
		} else {
			// Mid-function failure without explicit return - convert to error
			ps.ErrorFlag = true
		}
	}
	// Run cleanup with locals still active and before releasing the context.
	ExecuteDeferredBlocks(ps)
	MaybeDisplayFailureOrError(ps, ps.Idx, "func. call arg collection")
	if ps.ErrorFlag || ps.FailureFlag {
		ps.Ctx = env0
		ps.Ser = ser0
		ps.BlockFile = blockFile
		ps.BlockLine = blockLine
		ps.ReturnFlag = false // Clear ReturnFlag so caller can handle failure with fix, check, etc.
		return
	}

	//	}
	// MaybeDisplayFailureOrError(result, result.Idx, "call function")
	if ps.ForcedResult != nil {
		ps.Res = ps.ForcedResult
		ps.ForcedResult = nil
	}
	ps.Ctx = env0
	ps.Ser = ser0
	ps.BlockFile = blockFile
	ps.BlockLine = blockLine
	ps.ReturnFlag = false

	if fn.Contract != nil {
		ps.Res = fn.Contract.Normalize(ps, -1, ps.Res)
	}

	/*         for (var i=0;i<h.length;i+=1) {
	    var e = this.evalExpr(block,pos,state,depth+1);
	    pos = e[1];
	    state = e[2];
	    var idx = this.indexWord(h[i][1]);
	    lctx[idx] = e[0];
	}
	// evaluate code block of function
	r = this.evalBlock(b,0,lctx,depth+1);
	return [r.length>4?r:r[0],pos,state,depth];
	*/
}

// newFunctionCallState initializes only the facilities needed by an explicit-
// argument child call. Unlike NewProgramStateOLD it does not allocate contexts
// or a generic registry that would immediately be replaced. Keep the existing
// call semantics: only the fields below are inherited; flags, results, paths,
// navigation and deferred cleanup belong to the child, not to the caller.
// Eyr block entry points lazily allocate an independent stack if the body
// switches dialects; ordinary Rye calls do not need that allocation.
func newFunctionCallState(fn env.Function, parent *env.ProgramState, ctx *env.RyeCtx) *env.ProgramState {
	return initFunctionCallState(&env.ProgramState{}, fn, parent, ctx)
}

// initFunctionCallState (re)initializes child as a fresh call state. A child
// may be reused for consecutive, non-overlapping calls (see LoopCaller); every
// field not listed below is reset to its zero value.
func initFunctionCallState(child *env.ProgramState, fn env.Function, parent *env.ProgramState, ctx *env.RyeCtx) *env.ProgramState {
	args := child.Args
	args = args[:cap(args)]
	if len(args) < 6 {
		args = make([]int, 6)
	}
	*child = env.ProgramState{
		TaskScope:      parent.TaskScope,
		Ser:            fn.Body.Series,
		Ctx:            ctx,
		PCtx:           parent.PCtx,
		Idx:            parent.Idx,
		Args:           args,
		Gen:            parent.Gen,
		Dialect:        parent.Dialect,
		ScriptPath:     parent.ScriptPath,
		WorkingPath:    parent.WorkingPath,
		AllowMod:       parent.AllowMod,
		LiveObj:        parent.LiveObj,
		Embedded:       parent.Embedded,
		EmbeddedFS:     parent.EmbeddedFS,
		EffectMode:     parent.EffectMode,
		GetHistoryLast: parent.GetHistoryLast,
		DeferBlocks:    make([]env.Block, 0),
		ContextStack:   make([]*env.RyeCtx, 0),
		BlockFile:      fn.Body.FileName,
		BlockLine:      fn.Body.Line,
		CallDepth:      parent.CallDepth + 1,
		MaxCallDepth:   parent.MaxCallDepth,
		MaxOps:         parent.MaxOps,
		OpsCount:       parent.OpsCount,
		Deadline:       parent.Deadline,
	}
	child.Ser.SetPos(0)
	return child
}

// setupFunctionCall creates a child ProgramState for function execution, determines
// the appropriate context (via DetermineContext), performs the depth-guard check, and
// returns a cleanup function that the caller MUST defer.  The cleanup returns the
// context to the pool and propagates OpsCount back to the
// parent ProgramState.
// Returns (psX, cleanup, true) on success; (nil, nil, false) when a guard check fails.
func setupFunctionCall(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx, argCount int, reuse *env.ProgramState) (*env.ProgramState, callCleanup, bool) {
	if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
		return nil, callCleanup{}, false
	}
	// Explicit-argument calls require exact arity and never consume caller tokens.
	if !validateFunctionSpec(&fn, ps) {
		return nil, callCleanup{}, false
	}
	if argCount != fn.Argsn {
		ps.Res = MakeBuiltinError(ps, fmt.Sprintf("Expected %d arguments, got %d.", fn.Argsn, argCount), "function")
		return nil, callCleanup{}, false
	}
	if fn.Argsn > maxFunctionArgs {
		ps.Res = MakeBuiltinError(ps, "Too many function parameters: "+strconv.Itoa(fn.Argsn)+" exceeds maximum of "+strconv.Itoa(maxFunctionArgs)+".", "function")
		return nil, callCleanup{}, false
	}
	fnCtx, fromPool := determineContext(&fn, ps, ctx)

	var psX *env.ProgramState
	if reuse != nil {
		psX = initFunctionCallState(reuse, fn, ps, fnCtx)
	} else {
		psX = newFunctionCallState(fn, ps, fnCtx)
	}

	// Check depth guard before running
	if psX.MaxCallDepth > 0 && psX.CallDepth > psX.MaxCallDepth {
		returnContextToPool(fnCtx, fromPool)
		ps.ErrorFlag = true
		ps.Res = env.NewError2(5, "Stack overflow: call depth "+strconv.Itoa(psX.CallDepth)+" exceeded maximum of "+strconv.Itoa(psX.MaxCallDepth)+". Use `max-call-depth!` to configure the limit.")
		return nil, callCleanup{}, false
	}

	if fn.Argsn > len(psX.Args) {
		psX.Args = make([]int, fn.Argsn)
	}
	psX.ArgCtx = fnCtx
	psX.Args = psX.Args[:fn.Argsn]
	for i := 0; i < fn.Argsn; i++ {
		psX.Args[i] = fn.Spec.Series.Get(i).(env.Word).Index
	}
	return psX, callCleanup{ps: ps, psX: psX, fnCtx: fnCtx, fromPool: fromPool}, true
}

// callCleanup returns the context to the pool and propagates OpsCount back to
// the parent ProgramState. A plain value (not a closure) so it needs no heap
// allocation per call.
type callCleanup struct {
	ps, psX  *env.ProgramState
	fnCtx    *env.RyeCtx
	fromPool bool
}

func (c callCleanup) run() {
	returnContextToPool(c.fnCtx, c.fromPool)
	// Propagate ops count back so the parent sees work done in sub-calls
	c.ps.OpsCount = c.psX.OpsCount
}

// finalizeFunctionCall handles post-execution result propagation for a function call.
// It checks for error/failure flags, runs MaybeDisplayFailureOrError, handles
// ForcedResult, and resets ReturnFlag.  The cleanup function (from setupFunctionCall)
// runs automatically via the caller's defer after this returns.
func finalizeFunctionCall(ps *env.ProgramState, psX *env.ProgramState, tag string) {
	// Cleanup may fail; run it before copying the result and flags to the caller.
	ExecuteDeferredBlocks(psX)
	ps.ReturnFlag = false
	if psX.ErrorFlag || psX.FailureFlag {
		ps.Res = psX.Res
		ps.ErrorFlag = psX.ErrorFlag
		ps.FailureFlag = psX.FailureFlag
		return
	}
	MaybeDisplayFailureOrError(psX, psX.Idx, tag)
	if psX.ForcedResult != nil {
		ps.Res = psX.ForcedResult
		psX.ForcedResult = nil
	} else {
		ps.Res = psX.Res
	}
	ps.ReturnFlag = false
}

// CallFunctionArgs1 calls a function with exactly 1 argument provided.
// Called from: CallFunctionWithArgs, builtins needing to call 1-arg functions
// Purpose: Optimized path for 1-argument function calls from builtins
func CallFunctionArgs1(fn env.Function, ps *env.ProgramState, arg0 env.Object, ctx *env.RyeCtx) {
	if fn.Contract != nil {
		callContractArgs(fn, ps, ctx, nil, arg0)
		return
	}
	psX, cleanup, ok := setupFunctionCall(fn, ps, ctx, 1, nil)
	if !ok {
		return
	}
	defer cleanup.run()

	psX.Ctx.BindParameter(psX.Args[0], arg0)
	EvalBlockInj(psX, arg0, true)
	finalizeFunctionCall(ps, psX, "func. call first arg")
}

// CallFunctionArgs2 calls a function with exactly 2 arguments provided.
// Called from: CallFunctionWithArgs, builtins needing to call 2-arg functions
// Purpose: Optimized path for 2-argument function calls from builtins
func CallFunctionArgs2(fn env.Function, ps *env.ProgramState, arg0 env.Object, arg1 env.Object, ctx *env.RyeCtx) {
	if fn.Contract != nil {
		callContractArgs(fn, ps, ctx, nil, arg0, arg1)
		return
	}
	psX, cleanup, ok := setupFunctionCall(fn, ps, ctx, 2, nil)
	if !ok {
		return
	}
	defer cleanup.run()

	psX.Ctx.BindParameter(psX.Args[0], arg0)
	psX.Ctx.BindParameter(psX.Args[1], arg1)
	EvalBlockInj(psX, arg0, true)
	finalizeFunctionCall(ps, psX, "func. call second arg.")
}

// CallFunctionArgs4 calls a function with exactly 4 arguments provided.
// Called from: CallFunctionWithArgs, builtins needing to call 4-arg functions
// Purpose: Optimized path for 4-argument function calls from builtins
func CallFunctionArgs4(fn env.Function, ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, ctx *env.RyeCtx) {
	if fn.Contract != nil {
		callContractArgs(fn, ps, ctx, nil, arg0, arg1, arg2, arg3)
		return
	}
	psX, cleanup, ok := setupFunctionCall(fn, ps, ctx, 4, nil)
	if !ok {
		return
	}
	defer cleanup.run()

	psX.Ctx.BindParameter(psX.Args[0], arg0)
	psX.Ctx.BindParameter(psX.Args[1], arg1)
	psX.Ctx.BindParameter(psX.Args[2], arg2)
	psX.Ctx.BindParameter(psX.Args[3], arg3)
	EvalBlockInj(psX, arg0, true)
	finalizeFunctionCall(ps, psX, "func. call fourth arg.")
}

// CallFunctionArgsN calls a function with a variable number of arguments (N arguments).
// Called from: CallFunctionWithArgs, CallCurriedCaller, builtins with variable args
// Purpose: Generic function caller for any number of arguments provided as a slice
func CallFunctionArgsN(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx, args ...env.Object) {
	if fn.Contract != nil {
		callContractArgs(fn, ps, ctx, nil, args...)
		return
	}
	psX, cleanup, ok := setupFunctionCall(fn, ps, ctx, len(args), nil)
	if !ok {
		return
	}
	defer cleanup.run()

	for i := 0; i < fn.Argsn; i++ {
		psX.Ctx.BindParameter(psX.Args[i], args[i])
	}
	if len(args) > 0 {
		EvalBlockInj(psX, args[0], true)
	} else {
		Eval(psX)
	}
	finalizeFunctionCall(ps, psX, "func. call N args")
}

// LoopCaller calls functions repeatedly from one builtin loop (map, filter,
// fold, for, ...) and reuses a single child ProgramState for all of them
// instead of allocating a fresh ~500 byte state per call. Semantics equal
// CallFunctionArgsN. A LoopCaller must not be shared between goroutines and
// calls through it must not overlap (each finishes before the next starts).
type LoopCaller struct {
	psX *env.ProgramState
}

func (lc *LoopCaller) Call(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx, args ...env.Object) {
	if lc.psX == nil {
		lc.psX = &env.ProgramState{}
	}
	if fn.Contract != nil {
		callContractArgs(fn, ps, ctx, lc.psX, args...)
		return
	}
	psX, cleanup, ok := setupFunctionCall(fn, ps, ctx, len(args), lc.psX)
	if !ok {
		return
	}
	defer cleanup.run()

	for i := 0; i < fn.Argsn; i++ {
		psX.Ctx.BindParameter(psX.Args[i], args[i])
	}
	if len(args) > 0 {
		EvalBlockInj(psX, args[0], true)
	} else {
		Eval(psX)
	}
	finalizeFunctionCall(ps, psX, "func. call N args")
}

// DetermineContext determines the appropriate context for a function call.
// Called from: CallFunctionWithArgs, CallFunctionArgs1, CallFunctionArgs2, CallFunctionArgs4, CallFunctionArgsN
// Purpose: Sets up function execution context based on pure/impure, defined context, and parent context
// Returns: The context and an ownership flag. An owned context must be released
// exactly once through returnContextToPool, which checks whether it escaped.
func DetermineContext(fn env.Function, ps *env.ProgramState, ctx *env.RyeCtx) (*env.RyeCtx, bool) {
	return determineContext(&fn, ps, ctx)
}

func determineContext(fn *env.Function, ps *env.ProgramState, ctx *env.RyeCtx) (*env.RyeCtx, bool) {
	parent := ps.Ctx
	if fn.Pure {
		parent = ps.PCtx
	} else if fn.Ctx != nil && !fn.Dynamic {
		// Also protect contexts supplied by embedded Function literals.
		if !fn.Ctx.IsClosure {
			fn.Ctx.Preserve()
		}
		if fn.InCtx {
			return fn.Ctx, false
		}
		// A captured context belongs to the function, not to the path used to
		// reach it. Reparenting it here would change subsequent direct calls and
		// other functions sharing that context. Context paths remain the parent
		// for functions without a captured context (below).
		parent = fn.Ctx
	} else if ctx != nil {
		parent = ctx
	}
	return acquireCallContext(parent), true
}

// acquireCallContext borrows an exclusively owned, reset context. Parent is a
// temporary link: unlike NewEnv(parent), this does not preserve the caller.
func acquireCallContext(parent *env.RyeCtx) *env.RyeCtx {
	ctx := envPool.Get().(*env.RyeCtx)
	ctx.Parent = parent
	return ctx
}

// returnContextToPool returns a context to the pool if it's safe to do so.
// Called from: CallFunctionArgs1, CallFunctionArgs2, CallFunctionArgs4, CallFunctionArgsN
// Purpose: Centralizes release after body execution and deferred cleanup. Reset
// before pooling so idle contexts retain neither caller chains nor local values.
// Escaped contexts remain intact and are managed by Go's garbage collector.
func returnContextToPool(fnCtx *env.RyeCtx, fromPool bool) {
	if fromPool && !fnCtx.IsClosure {
		fnCtx.ResetForPool()
		envPool.Put(fnCtx)
	}
}

// CallCurriedCallerArgsN calls a curried caller with N provided arguments (not collected from code stream).
// Called from: builtins that need to call curried callers with specific arguments (e.g., HTTP handlers)
// Purpose: Fills curried caller's nil slots with provided arguments and executes the underlying function/builtin
func CallCurriedCallerArgsN(cc env.CurriedCaller, ps *env.ProgramState, args ...env.Object) {
	// Initialize arguments with curried values if available
	argSlots := []env.Object{cc.Cur0, cc.Cur1, cc.Cur2, cc.Cur3, cc.Cur4}

	// Fill nil slots with provided arguments
	argIdx := 0
	for i := 0; i < 5 && argIdx < len(args); i++ {
		if argSlots[i] == nil {
			argSlots[i] = args[argIdx]
			argIdx++
		}
	}

	// Call the appropriate function based on caller type
	if cc.CallerType == 0 { // Builtin
		bi := *cc.Builtin
		ps.Res = bi.Fn(ps, argSlots[0], argSlots[1], argSlots[2], argSlots[3], argSlots[4])
	} else { // Function
		fn := *cc.Function
		// Collect only non-nil arguments for the function call
		fnArgs := make([]env.Object, 0, fn.Argsn)
		for i := 0; i < fn.Argsn && i < 5; i++ {
			fnArgs = append(fnArgs, argSlots[i])
		}
		CallFunctionArgsN(fn, ps, nil, fnArgs...)
	}
}

// fillNextNilSlot stores val in the first nil slot among arg0–arg4 and increments collected.
// Used by CallCurriedCaller to avoid duplicating the 5-way if-else chain.
func fillNextNilSlot(arg0, arg1, arg2, arg3, arg4 *env.Object, val env.Object, collected *int) {
	if *arg0 == nil {
		*arg0 = val
	} else if *arg1 == nil {
		*arg1 = val
	} else if *arg2 == nil {
		*arg2 = val
	} else if *arg3 == nil {
		*arg3 = val
	} else if *arg4 == nil {
		*arg4 = val
	} else {
		return // all slots filled
	}
	*collected++
}

// CallCurriedCaller handles calling a curried caller (partially applied function or builtin).
// Called from: EvalExpression_DispatchType, EvalObject
// Purpose: Executes curried callers by filling in remaining arguments and calling the underlying builtin/function
func CallCurriedCaller(cc env.CurriedCaller, ps *env.ProgramState, arg0_ env.Object, toLeft bool, pipeSecond bool, firstVal env.Object, opword bool, dotword bool) {
	// Initialize arguments with curried values if available
	var arg0 env.Object = cc.Cur0
	var arg1 env.Object = cc.Cur1
	var arg2 env.Object = cc.Cur2
	var arg3 env.Object = cc.Cur3
	var arg4 env.Object = cc.Cur4

	// Use cc.Argsn - the number of UNFILLED arguments that need to be collected
	// NOT the total arguments from the underlying function/builtin
	argsToCollect := cc.Argsn

	// Use a closure that captures dotword so nested dotwords are blocked when called from a dotword context
	evalExprFn := func(ps *env.ProgramState, limited bool, opword bool) {
		EvalExpression(ps, nil, false, limited, opword, dotword)
	}

	// Track how many arguments we've collected
	collected := 0

	// Handle the left value from op-word or pipe-word
	// This should fill the FIRST unfilled (nil) slot
	if argsToCollect > 0 {
		if arg0_ != nil && !pipeSecond {
			// Op-word: left value fills first nil slot
			fillNextNilSlot(&arg0, &arg1, &arg2, &arg3, &arg4, arg0_, &collected)
		} else if firstVal != nil && pipeSecond {
			// Pipe-second: firstVal fills first nil slot
			fillNextNilSlot(&arg0, &arg1, &arg2, &arg3, &arg4, firstVal, &collected)
		}

		// Handle pipeSecond: arg0_ goes to second nil slot
		if arg0_ != nil && pipeSecond && collected < argsToCollect {
			fillNextNilSlot(&arg0, &arg1, &arg2, &arg3, &arg4, arg0_, &collected)
		}
	}

	// Collect remaining unfilled arguments from code stream
	for collected < argsToCollect {
		if ps.Ser.AtLast() {
			for i, arg := range [5]env.Object{arg0, arg1, arg2, arg3, arg4} {
				if arg == nil {
					missingCallArgument(ps, i+1, cc.Function)
					return
				}
			}
		}
		evalExprFn(ps, true, opword)
		if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
			return
		}
		fillNextNilSlot(&arg0, &arg1, &arg2, &arg3, &arg4, ps.Res, &collected)
	}

	// Call the appropriate function based on caller type
	if cc.CallerType == 0 { // Builtin
		bi := *cc.Builtin
		ps.Res = bi.Fn(ps, arg0, arg1, arg2, arg3, arg4)
	} else { // Function
		fn := *cc.Function
		// Functions take exactly fn.Argsn arguments. Do not forward all five
		// CurriedCaller slots: CallFunctionArgsN validates the argument count,
		// so passing unused nil slots makes a 2-argument function look like it
		// was called with 5 arguments.
		args := []env.Object{arg0, arg1, arg2, arg3, arg4}
		fnArgs := make([]env.Object, fn.Argsn)
		for i := range fnArgs {
			if i < len(args) {
				fnArgs[i] = args[i]
			}
		}
		CallFunctionArgsN(fn, ps, nil, fnArgs...)
	}
}

// missingCallArgument reports only an exhausted argument stream. Errors raised
// while evaluating an available expression must retain their original cause.
func missingCallArgument(ps *env.ProgramState, position int, fn *env.Function) bool {
	if !ps.Ser.AtLast() {
		return false
	}
	return reportMissingCallArgument(ps, position, fn)
}

// Keep error formatting off the successful argument-collection path so the
// bounds check in missingCallArgument can inline at each call site.
func reportMissingCallArgument(ps *env.ProgramState, position int, fn *env.Function) bool {
	message := "missing argument " + strconv.Itoa(position)
	if fn != nil {
		message = "function is " + message
		if position > 0 && position <= fn.Spec.Series.Len() {
			if parameter, ok := fn.Spec.Series.Get(position - 1).(env.Word); ok {
				message += " ('" + ps.Idx.GetWord(parameter.Index) + "')"
			}
		}
	}
	err := env.NewError(message)
	err.CodeBlock = ps.Ser
	ps.Res = err
	ps.ErrorFlag = true
	return true
}

// CALLING BUILTINS

// CallBuiltin_CollectArgs calls a builtin by collecting up to 5 arguments from the code stream.
// Called from: EvalExpression_DispatchType, EvalObject
// Purpose: Main builtin caller - collects arguments, handles failure flags, calls builtin function
func CallBuiltin_CollectArgs(bi env.Builtin, ps *env.ProgramState, arg0_ env.Object, toLeft bool, pipeSecond bool, firstVal env.Object, opword bool, dotword bool) {
	////args := make([]env.Object, bi.Argsn)
	/*pospos := ps.Ser.GetPos()
	for i := 0; i < bi.Argsn; i += 1 {
		EvalExpression(ps)
		args[i] = ps.Res
	}
	ps.Ser.SetPos(pospos)*/

	// let's try to make it without array allocation and without variadic arguments that also maybe actualizes splice
	var arg0 env.Object
	var arg1 env.Object
	var arg2 env.Object
	var arg3 env.Object
	var arg4 env.Object

	// Removed experiment with currying since Cur fields were removed from Builtin type
	// end of experiment

	// Use a closure that captures dotword so nested dotwords are blocked when called from a dotword context
	evalExprFn := func(ps *env.ProgramState, limited bool, opword bool) {
		EvalExpression(ps, nil, false, limited, opword, dotword)
	}

	//fmt.Println("*** BUILTIN ***")

	if arg0_ != nil && !pipeSecond {
		//fmt.Println("ARG0 = LEFT")
		arg0 = arg0_
		//if !toLeft {
		//fmt.Println("L TO R *** ")
		//evalExprFn = EvalExpression_
		// }
	} else if firstVal != nil && pipeSecond {
		arg0 = firstVal
	} else if bi.Argsn > 0 {
		//fmt.Println(" ARG 1 ")
		//fmt.Println(ps.Ser.GetPos())
		if missingCallArgument(ps, 1, nil) {
			return
		}
		evalExprFn(ps, true, opword)
		if checkForFailureWithBuiltin(bi, ps, 0) {
			return
		}
		if ps.ErrorFlag || ps.ReturnFlag {
			return
		}
		// The CallCurriedCaller is now created explicitly with partial builtin function
		arg0 = ps.Res
	}

	// For builtins that accept failures (check, ^check, ensure, fix, ...), a
	// pending failure is still flagged while the remaining arguments are
	// collected. Temporarily clear it so a computed error message (e.g.
	// `( "a" ++ "b" )`) evaluates cleanly instead of being truncated when the
	// pending failure escalates nested opwords. Restored before calling Fn.
	var restoreFailureFlag bool
	if bi.AcceptFailure && ps.FailureFlag {
		restoreFailureFlag = true
		ps.FailureFlag = false
	}

	if arg0_ != nil && pipeSecond {
		arg1 = arg0_
	} else if bi.Argsn > 1 {
		if missingCallArgument(ps, 2, nil) {
			return
		}
		evalExprFn(ps, true, opword) // <---- THESE DETERMINE IF IT CONSUMES WHOLE EXPRESSION OR NOT IN CASE OF PIPEWORDS .. HM*... MAYBE WOULD COULD HAVE A WORD MODIFIER?? a: 2 |add 5 a:: 2 |add 5 print* --TODO

		if checkForFailureWithBuiltin(bi, ps, 1) {
			return
		}
		if ps.ReturnFlag || ps.ErrorFlag {
			return
		}
		//fmt.Println(ps.Res)
		// The CallCurriedCaller is now created explicitly with partial builtin function
		arg1 = ps.Res
	}
	if bi.Argsn > 2 {
		if missingCallArgument(ps, 3, nil) {
			return
		}
		evalExprFn(ps, true, opword)

		if checkForFailureWithBuiltin(bi, ps, 2) {
			return
		}
		if ps.ReturnFlag || ps.ErrorFlag {
			return
		}
		// The CallCurriedCaller is now created explicitly with partial builtin function
		arg2 = ps.Res
	}
	if bi.Argsn > 3 {
		if missingCallArgument(ps, 4, nil) {
			return
		}
		evalExprFn(ps, true, opword)

		if checkForFailureWithBuiltin(bi, ps, 3) {
			return
		}
		if ps.ReturnFlag || ps.ErrorFlag {
			return
		}
		// The CallCurriedCaller is now created explicitly with partial builtin function
		arg3 = ps.Res
	}
	if bi.Argsn > 4 {
		if missingCallArgument(ps, 5, nil) {
			return
		}
		evalExprFn(ps, true, opword)

		if checkForFailureWithBuiltin(bi, ps, 4) {
			return
		}
		if ps.ReturnFlag || ps.ErrorFlag {
			return
		}
		// The CallCurriedCaller is now created explicitly with partial builtin function
		arg4 = ps.Res
	}
	/*
		variadic version
		for i := 0; i < bi.Argsn; i += 1 {
			EvalExpression(ps)
			args[i] = ps.Res
		}
		ps.Res = bi.Fn(ps, args...)
	*/
	// Restore the pending failure flag before invoking the builtin so its Fn
	// can still detect that arg0 was a failure.
	if restoreFailureFlag {
		ps.FailureFlag = true
	}

	ps.Res = bi.Fn(ps, arg0, arg1, arg2, arg3, arg4)
	if ps.Res == nil {
		ps.Res = env.NewError4(0, "Builtin returned a invalid value (nil)", nil, nil)
		ps.ErrorFlag = true
	}
}

// CallVarBuiltin calls a variadic builtin by collecting all required arguments into a slice.
// Called from: EvalExpression_DispatchType, EvalObject
// Purpose: Handles builtins with variable number of arguments, collecting them into a slice
func CallVarBuiltin(bi env.VarBuiltin, ps *env.ProgramState, arg0_ env.Object, toLeft bool, pipeSecond bool, firstVal env.Object, opword bool, dotword bool) {

	args := make([]env.Object, bi.Argsn)
	ii := 0

	if bi.Argsn > 0 {
		if arg0_ != nil && !pipeSecond {
			args[ii] = arg0_
			ii++
		} else if firstVal != nil && pipeSecond {
			args[ii] = firstVal
			ii++
		} else if bi.Argsn > 0 {
			if missingCallArgument(ps, 1, nil) {
				return
			}
			EvalExpression(ps, nil, false, true, opword, dotword)
			if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
				return
			}

			args[ii] = ps.Res
			ii++
		}

		if arg0_ != nil && pipeSecond {
			args[ii] = arg0_
			ii++
		} else if bi.Argsn > 1 {
			if missingCallArgument(ps, 2, nil) {
				return
			}
			EvalExpression(ps, nil, false, true, opword, dotword)
			if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
				return
			}

			args[ii] = ps.Res
			ii++
		}
		//variadic version
		for i := 2; i < bi.Argsn; i += 1 {
			if missingCallArgument(ps, i+1, nil) {
				return
			}
			EvalExpression(ps, nil, false, true, opword, dotword)
			if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
				return
			}

			args[ii] = ps.Res
			ii++

		}
	}

	ps.Res = bi.Fn(ps, args...)
	if ps.Res == nil {
		ps.Res = env.NewError4(0, "Builtin returned a invalid value (nil)", nil, nil)
		ps.ErrorFlag = true
	}

}

// DirectlyCallBuiltin directly calls a builtin with provided arguments (no collection from code).
// Called from: Builtins that need to call other builtins directly
// Purpose: Direct builtin invocation helper for inter-builtin calls
func DirectlyCallBuiltin(ps *env.ProgramState, bi env.Builtin, a0 env.Object, a1 env.Object) env.Object {
	// Since Cur fields were removed from Builtin type, we just use the provided arguments
	var arg2 env.Object
	var arg3 env.Object
	var arg4 env.Object
	if bi.Fn == nil {
		ps.ErrorFlag = true
		return env.NewError4(0, "Builtin function is nil - builtin was registered without an implementation.", nil, nil)
	}
	res := bi.Fn(ps, a0, a1, arg2, arg3, arg4)
	if res == nil {
		ps.ErrorFlag = true
		return env.NewError4(0, "Builtin returned a invalid value (nil)", nil, nil)
	}
	return res
}

// DISPLAYING FAILURE OR ERRROR

// findNearestLocationNode searches for the nearest LocationNode for error reporting.
// Called from: Error display functions
// Purpose: Finds source location information by searching backward then forward from error position
func findNearestLocationNode(ps *env.ProgramState) *env.LocationNode {
	pos := ps.Ser.GetPos()

	// Search backwards from current position
	for i := pos - 1; i >= 0; i-- {
		obj := ps.Ser.Get(i)
		if obj != nil && obj.Type() == env.LocationNodeType {
			if locNode, ok := obj.(env.LocationNode); ok {
				return &locNode
			}
		}
	}

	// Search forward if nothing found backwards
	for i := pos; i < ps.Ser.Len(); i++ {
		obj := ps.Ser.Get(i)
		if obj != nil && obj.Type() == env.LocationNodeType {
			if locNode, ok := obj.(env.LocationNode); ok {
				return &locNode
			}
		}
	}

	return nil
}

// FormatBacktickQuotes processes an error message and highlights text within backticks
// with a special background color for terminal display.
// Called from: DisplayEnhancedError
// Purpose: Converts `word` to highlighted word for better error readability
func FormatBacktickQuotes(message string) string {
	// Magenta background, white text for quoted words
	result := &strings.Builder{}
	inQuote := false
	for i := 0; i < len(message); i++ {
		if message[i] == '`' {
			if inQuote {
				// Closing backtick - add reset and restore bold red
				result.WriteString("\x1b[0m\x1b[31m")
				inQuote = false
			} else {
				// Opening backtick - add magenta background, white text
				result.WriteString("\x1b[40m\x1b[31m")
				inQuote = true
			}
		} else {
			result.WriteByte(message[i])
		}
	}
	return result.String()
}

// DisplayEnhancedError displays a formatted error with source location and block context.
// Called from: MaybeDisplayFailureOrError2
// Purpose: Main error display - shows red banner, error message, block location, and <here> marker
func DisplayEnhancedError(es *env.ProgramState, genv *env.Idxs, tag string, topLevel bool) {
	// Only display if SkipFlag is not set (prevents duplicate error display)
	if !es.SkipFlag {
		// Red background banner for runtime errors
		fmt.Print("\x1b[41m\x1b[30m RUNTIME ERROR:\x1b[0m " + tag + "\n\n") // Magenta background, black text

		// Bold red for error message, with backtick-quoted text highlighted
		fmt.Print("\x1b[31m") // Bold red
		errorMsg := es.Res.Print(*genv)
		fmt.Println(FormatBacktickQuotes(errorMsg))
		fmt.Print("\x1b[0m") // Reset

		// Get location information from the current block
		displayBlockWithErrorPosition(es, genv)
		fmt.Print("\n") // Reset
	}
}

// displayBlockWithErrorPosition shows the current block with a <here> marker at the error position.
// Called from: DisplayEnhancedError
// Purpose: Displays block content with visual indicator showing exactly where the error occurred
func displayBlockWithErrorPosition(es *env.ProgramState, genv *env.Idxs) {
	// Check if the error has a CodeBlock with the exact error location that differs from current series
	if err, ok := es.Res.(*env.Error); ok && err.CodeBlock.Len() > 0 {
		// Only show CodeBlock if it's different from es.Ser (different position or different block)
		codeBlockPos := err.CodeBlock.Pos() - 1
		if codeBlockPos < 0 {
			codeBlockPos = 0
		}
		serPos := es.Ser.Pos() - 1
		if serPos < 0 {
			serPos = 0
		}

		// Check if CodeBlock is different from es.Ser
		isDifferent := err.CodeBlock.Len() != es.Ser.Len() || codeBlockPos != serPos
		if !isDifferent && err.CodeBlock.Len() > 0 && es.Ser.Len() > 0 {
			// Compare first element to see if it's the same block
			// Use .Equal() instead of != because some Object types (e.g. CPath, Dict, Block)
			// contain slices/maps and are not directly comparable with ==/!= in Go
			a, b := err.CodeBlock.S[0], es.Ser.S[0]
			if a == nil || b == nil {
				isDifferent = a != b
			} else {
				isDifferent = !a.Equal(b)
			}
		}

		if isDifferent {
			// Show the error's CodeBlock first (this is where the error actually occurred)
			fmt.Print("\x1b[36mBlock starting at \x1b[34m")
			if es.BlockFile != "" {
				fmt.Printf("%s:%d", es.BlockFile, es.BlockLine)
			} else {
				fmt.Printf("line %d", es.BlockLine)
			}
			fmt.Print("\x1b[0m\n")
			fmt.Print("\x1b[37m  ")

			blockStr := buildBlockStringWithMarker(err.CodeBlock.S, codeBlockPos, genv)
			fmt.Print(blockStr)
			fmt.Print("\x1b[0m\n")
		}
	}

	// Show the current series context (call site)
	fmt.Print("\x1b[36mBlock starting at \x1b[34m")
	if es.BlockFile != "" {
		fmt.Printf("%s:%d", es.BlockFile, es.BlockLine)
	} else {
		fmt.Printf("line %d", es.BlockLine)
	}
	fmt.Print("\x1b[0m\n")

	fmt.Print("\x1b[37m  ")

	// Get current position in the block
	errorPos := es.Ser.Pos() - 1
	if errorPos < 0 {
		errorPos = 0
	}

	// Build the block representation with <here> marker
	blockStr := buildBlockStringWithMarker(es.Ser.S, errorPos, genv)
	fmt.Print(blockStr)
	fmt.Print("\x1b[0m\n")
}

// truncatedDump returns a truncated string representation of an object.
// For blocks, it shows the first few and last few tokens with ... in between.
// For other objects, it returns the normal dump but truncated if too long.
// Called from: buildBlockStringWithMarker
// Purpose: Prevents large nested blocks from flooding the error display
func truncatedDump(obj env.Object, genv *env.Idxs, maxLen int) string {
	if obj == nil {
		return ""
	}

	// Handle blocks specially - show beginning and end
	if block, ok := obj.(env.Block); ok {
		series := block.Series.S
		if len(series) <= 3 {
			// Very small block, show it all
			return obj.Dump(*genv)
		}

		// Block with more items - show first and last tokens with gray ellipsis.
		var bu strings.Builder
		// Determine block opener based on mode (must match Block.Dump).
		switch block.Mode {
		case 1:
			bu.WriteString("[ ")
		case 2:
			bu.WriteString("( ")
		default:
			bu.WriteString("{ ")
		}

		// First token
		if len(series) > 0 && series[0] != nil {
			bu.WriteString(truncatedDump(series[0], genv, 20))
			bu.WriteString(" ")
		}

		// Gray ellipsis
		bu.WriteString("\x1b[90m...\x1b[0m\x1b[37m ")

		// Last token (skip if it's the same as the first)
		if last := series[len(series)-1]; last != nil && len(series) > 1 {
			bu.WriteString(truncatedDump(last, genv, 20))
			bu.WriteString(" ")
		}

		// Close bracket
		switch block.Mode {
		case 1:
			bu.WriteString("]")
		case 2:
			bu.WriteString(")")
		default:
			bu.WriteString("}")
		}
		return bu.String()
	}

	// For non-block objects, get the dump and truncate if needed
	dump := obj.Dump(*genv)
	if len(dump) > maxLen {
		return dump[:maxLen-3] + "\x1b[90m...\x1b[0m\x1b[37m"
	}
	return dump
}

// buildBlockStringWithMarker creates a string representation of a block with <here> marker at error position.
// Called from: displayBlockWithErrorPosition
// Purpose: Builds block display string showing 8 nodes before/after error with <here> marker and ellipses
func buildBlockStringWithMarker(currSer []env.Object, errorPos int, genv *env.Idxs) string {
	var result strings.Builder
	result.WriteString("{ ")

	// Calculate the range to display: 3 nodes before and 3 nodes after
	startPos := errorPos - 3
	endPos := errorPos + 3

	// Adjust boundaries to stay within the block
	if startPos < 0 {
		startPos = 0
	}
	if endPos >= len(currSer) {
		endPos = len(currSer) - 1
	}

	// Show ellipsis if we're not starting from the beginning
	if startPos > 0 {
		result.WriteString("... ")
	}

	// Display the selected range
	for i := startPos; i <= endPos && i < len(currSer); i++ {
		if i == errorPos {
			result.WriteString("\x1b[1;31m<here>\x1b[0m\x1b[37m ")
		}

		obj := currSer[i]
		if obj != nil {
			// Use truncatedDump to limit the size of nested blocks
			result.WriteString(truncatedDump(obj, genv, 50))
			result.WriteString(" ")
		}
	}

	// If error position is at the end and within our display range
	if errorPos >= len(currSer) && errorPos <= endPos {
		result.WriteString("\x1b[1;31m<here>\x1b[0m ")
	}

	// Show ellipsis if we're not ending at the end of the block
	if endPos < len(currSer)-1 {
		result.WriteString("... ")
	}

	result.WriteString("}")
	return result.String()
}

// MaybeDisplayFailureOrError displays errors/failures if error flag is set (wrapper).
// Called from: Throughout the codebase after evaluation operations
// Purpose: Wrapper that calls MaybeDisplayFailureOrError2 with default parameters
func MaybeDisplayFailureOrError(es *env.ProgramState, genv *env.Idxs, tag string) {
	MaybeDisplayFailureOrError2(es, genv, tag, false, false)
}

// FULL FAILURE ERROR BEHAVIOUR v3
// - 1 / 0 starts as a failure
// - if evaluator is to continue, use this value, or otherwise: elevate to Erorr (show and stop eval)
// - if evaluator is at the end of script. elevation to Err also (show and stop)
// - if inside a function and the failure is to be retuned - return, but on accept must be handled or Err
// - if failure at the end of the line of console, show failure, but give chance to handle it in next line

// Whenre does evaluation happen
// - checkForFailureWithBuiltin
// - checkForFailireWithVarBuiltin
// - CallFunction_CollectArgs
// - tryHandlFailure
// Q: Which one happens in our do { do { 1 / 0 } }?

// WOWOWO

// MaybeDisplayFailureOrError2 displays errors/failures and optionally offers debugging options.
// Called from: MaybeDisplayFailureOrError, main REPL/file execution code
// Purpose: Main error display coordinator - shows enhanced errors and offers debugging in file mode
func MaybeDisplayFailureOrError2(es *env.ProgramState, genv *env.Idxs, tag string, topLevel bool, fileMode bool) {
	// fmt.Println(es.InErrHandler, es.ErrorFlag, es.FailureFlag, topLevel)
	// WOWOWOWO
	if !es.InErrHandler && es.ErrorFlag {
		// If a Capture block is registered, run it with the error injected.
		// If the block itself completes without error, suppress the normal error display.
		if es.CaptureBlock != nil {
			captureBlock := es.CaptureBlock
			es.CaptureBlock = nil // consume the capture block so it only fires once

			capturedErr := es.Res // the error value to inject

			// Reset error state so the capture block evaluates cleanly. The pending
			// return signal belongs to the abandoned program and must not cut the
			// capture handler short after its first expression.
			es.ErrorFlag = false
			es.FailureFlag = false
			es.ReturnFlag = false

			// Save and restore the code-position series around the capture block
			originalSer := es.Ser
			es.Ser = captureBlock.Series
			EvalBlockInj(es, capturedErr, true)
			es.Ser = originalSer

			// If the capture block itself errored, fall through to normal display
			if !es.ErrorFlag {
				if topLevel {
					es.SkipFlag = false
				}
				return
			}
			// Capture block itself produced an error - restore captured error as Res
			// and fall through to normal error display below
		}

		// Production mode: fail fast with a non-zero status instead of showing
		// the enhanced error display and interactive debugging options.
		if ProductionMode {
			os.Exit(1)
		}

		// Use the enhanced error reporting with source location
		DisplayEnhancedError(es, genv, tag, topLevel)

		es.SkipFlag = true

		// Offer debugging options to the user (via hook - set by console package to avoid circular import)
		if fileMode {
			OfferDebuggingOptionsHook(es, genv, tag)
		}

		es.SkipFlag = true
	}
	if topLevel {
		es.SkipFlag = false
	}

}

// MaybeDisplayFailureOrErrorWASM displays errors/failures in WASM environment using custom print function.
// Called from: WASM build code (main_wasm.go)
// Purpose: WASM-specific error display that uses provided print function instead of fmt.Println
func MaybeDisplayFailureOrErrorWASM(es *env.ProgramState, genv *env.Idxs, printfn func(string), tag string) {
	if !es.InErrHandler && es.ErrorFlag {
		// Red background banner for runtime errors (same as native)
		if !es.SkipFlag {
			printfn("\x1b[41m\x1b[30m RUNTIME ERROR:\x1b[0m " + tag)

			// Bold red for error message, with backtick-quoted text highlighted
			errorMsg := es.Res.Print(*genv)
			printfn("\x1b[31m" + FormatBacktickQuotes(errorMsg) + "\x1b[0m")

			// Display block location info (same as native)
			displayBlockWithErrorPositionWASM(es, genv, printfn)
		}
		es.SkipFlag = true
	}
}

// displayBlockWithErrorPositionWASM shows the current block with a <here> marker at the error position for WASM.
// Called from: MaybeDisplayFailureOrErrorWASM
// Purpose: WASM version of displayBlockWithErrorPosition using printfn instead of fmt.Print
func displayBlockWithErrorPositionWASM(es *env.ProgramState, genv *env.Idxs, printfn func(string)) {
	// Cyan for location information (not bold, matching terminal version)
	var locationStr string
	if es.BlockFile != "" {
		locationStr = fmt.Sprintf("\x1b[36mBlock starting at \x1b[34m%s:%d\x1b[0m", es.BlockFile, es.BlockLine)
	} else {
		locationStr = fmt.Sprintf("\x1b[36mBlock starting at \x1b[34mline %d\x1b[0m", es.BlockLine)
	}
	printfn(locationStr)

	// Get current position in the block
	errorPos := es.Ser.Pos() - 1
	if errorPos < 0 {
		errorPos = 0
	}

	// Build the block representation with <here> marker
	blockStr := buildBlockStringWithMarker(es.Ser.S, errorPos, genv)
	printfn("\x1b[37m  " + blockStr + "\x1b[0m")
}

//  CHECKING VARIOUS FLAGS

// Replace individual flag checking functions with calls to checkFlags
// checkForFailureWithBuiltin checks if a failure should stop builtin execution.
// Called from: CallBuiltin_CollectArgs (between argument collection)
// Purpose: Converts failure to error if builtin doesn't accept failures
func checkForFailureWithBuiltin(bi env.Builtin, ps *env.ProgramState, n int) bool {
	if ps.FailureFlag && !bi.AcceptFailure {
		// fmt.Println("**Err Elevate BUI**")
		ps.ErrorFlag = true
		return true
	}
	return false
}

// checkForFailureWithVarBuiltin checks if a failure should stop variadic builtin execution.
// Called from: CallVarBuiltin, EvalObject
// Purpose: Converts failure to error if variadic builtin doesn't accept failures
func checkForFailureWithVarBuiltin(bi env.VarBuiltin, ps *env.ProgramState, n int) bool {
	if ps.FailureFlag && !bi.AcceptFailure {
		// fmt.Println("**Err Elevate VarBUI**")
		ps.ErrorFlag = true
		return true
	}
	return false
}

// trace is an empty trace function placeholder used by other files in the evaldo package.
func trace(s string) {}

// tryHandleFailure attempts to handle a failure by calling context error handlers.
// Called from: EvalBlockInj
// Purpose: Checks for failure flag and tries to invoke error-handler word from context.
// At top-level (CallDepth == 0), an unhandled failure (including returned ones) becomes
// an error only if no handler token (pipeword, dotword, etc.) follows in the series.
// Inside functions, returned failures propagate up; non-returned failures become errors.
func tryHandleFailure(ps *env.ProgramState) bool {
	if ps.FailureFlag && !ps.InErrHandler {
		/* We don't have context level error handler right now
		 if checkContextErrorHandler(ps) {
			fmt.Println("**Err tryHandleFailure: F**")
			return false // Successfully handled
		}*/

		// At top-level (CallDepth == 0), only convert failure to error if there is
		// no handler token (pipeword, dotword, etc.) next in the series that could
		// process the failure. Handlers like |disarm, |fix, |check have AcceptFailure
		// and need the failure to reach them.
		if ps.CallDepth == 0 {
			if false && ps.Ser.Pos() < ps.Ser.Len() {
				switch ps.Ser.Peek().(type) {
				case env.Pipeword, env.Dotword, env.LSetword, env.Opword:
					return false // Handler may process the failure
				}
			}
			return true // No handler available - convert to error
		}

		// Inside a function: check if failure should be converted to error or propagated
		if !ps.ReturnFlag {
			// Check if we're at the end of the function body (last expression failed)
			// If so, treat it as an implicit return and let it propagate
			if ps.Ser.Pos() >= ps.Ser.Len() {
				return false // Let failure propagate to caller (implicit return)
			} else {
				return true // Non-returned failure - convert to error
			}
		}

		// ReturnFlag is set - let the failure propagate up to caller
		// fmt.Println("**Err tryHandleFailure inside func (with return): F - propagating**")
		return false
	}
	return false // No failure
}

// TriggerObservers triggers all observers watching a variable that has changed.
// Called from: EvalModword, OptionallyEvalExpressionRight (LModword case)
// Purpose: Notifies observers when a variable's value changes, executing their observer blocks
func TriggerObservers(ps *env.ProgramState, ctx *env.RyeCtx, wordIndex int, oldValue, newValue env.Object) {
	// Use the new context-level observer system
	env.TriggerObserversInChain(ps, ctx, wordIndex, oldValue, newValue)
}

// ExecuteDeferredBlocks executes all deferred blocks in LIFO order (last in, first out).
// Called before restoring/releasing a function's context and before finalizing its result.
// Successful cleanup preserves the result. An existing body error/failure wins;
// otherwise the first cleanup error/failure wins. Remaining cleanup still runs.
// Returns from cleanup are local to that block and do not replace the body return.
func ExecuteDeferredBlocks(ps *env.ProgramState) {
	if len(ps.DeferBlocks) == 0 {
		return
	}

	originalSer, originalCtx := ps.Ser, ps.Ctx
	originalFile, originalLine := ps.BlockFile, ps.BlockLine
	originalInj, originalInjnow := ps.Inj, ps.Injnow
	result, forcedResult := ps.Res, ps.ForcedResult
	failure, hardError, returning := ps.FailureFlag, ps.ErrorFlag, ps.ReturnFlag

	// Pop before evaluating: a nested call must not re-enter this block, and a
	// defer registered by cleanup itself should run before older pending blocks.
	for len(ps.DeferBlocks) > 0 {
		last := len(ps.DeferBlocks) - 1
		block := ps.DeferBlocks[last]
		ps.DeferBlocks = ps.DeferBlocks[:last]
		ps.Ctx = originalCtx
		ps.Res, ps.ForcedResult = nil, nil
		ps.FailureFlag, ps.ErrorFlag, ps.ReturnFlag = false, false, false
		ps.Inj, ps.Injnow = nil, false
		ps.Ser = block.Series
		ps.Ser.SetPos(0)
		ps.BlockFile, ps.BlockLine = block.FileName, block.Line
		Eval(ps)
		if !failure && !hardError && (ps.FailureFlag || ps.ErrorFlag) {
			result = ps.Res
			forcedResult = nil
			failure, hardError = ps.FailureFlag, ps.ErrorFlag
		}
	}

	ps.Ser, ps.Ctx = originalSer, originalCtx
	ps.BlockFile, ps.BlockLine = originalFile, originalLine
	ps.Inj, ps.Injnow = originalInj, originalInjnow
	ps.Res, ps.ForcedResult = result, forcedResult
	ps.FailureFlag, ps.ErrorFlag, ps.ReturnFlag = failure, hardError, returning
}

// checkContextErrorHandler checks for and executes an error-handler word in the context.
// Called from: tryHandleFailure
// Purpose: Looks up and executes error-handler block from context to handle failures
func checkContextErrorHandler(ps *env.ProgramState) bool {
	// check if there is error-handler word defined in context (or parent).
	erh, w_exists := ps.Idx.GetIndex("error-handler")
	if !w_exists {
		return false
	}
	handler, exists := ps.Ctx.Get(erh)
	// if it is get the block
	if !exists {
		return false
	}
	// ps.FailureFlag = false
	ps.InErrHandler = true
	switch bloc := handler.(type) {
	case env.Block:
		ser := ps.Ser
		ps.Ser = bloc.Series
		EvalBlockInj(ps, ps.Res, true)
		ps.Ser = ser
		// If error handler itself had an error, log it but don't fail silently
		// The original error is still in ps.Res
		if ps.ErrorFlag {
			// Error in error handler - this is a serious issue
			// The original error remains, but we note that handler failed
			// Could potentially set a flag or create a compound error
		}
	}
	ps.InErrHandler = false
	return true
}

// evalValsModeBlock evaluates a [ ] block into a new block of values.
// Kept out of EvalExpression_DispatchType so that its defer does not force
// the hot dispatcher onto Go's slow (non open-coded) defer path.
func evalValsModeBlock(ps *env.ProgramState, block env.Block) {
	ser := ps.Ser
	defer func() { ps.Ser = ser }()
	ps.Ser = block.Series
	res := make([]env.Object, 0, ps.Ser.Len())
	for ps.Ser.Pos() < ps.Ser.Len() {
		EvalExpression_CollectArg(ps, false, false)
		if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
			return
		}
		res = append(res, ps.Res)
		MaybeAcceptComma(ps, nil, false)
	}
	ps.Res = *env.NewBlock(*env.NewTSeries(res))
}

// evalValsWithModeBlock evaluates a .[ ] block (vals\with) injecting ps.Res.
func evalValsWithModeBlock(ps *env.ProgramState, block env.Block) {
	ser := ps.Ser
	defer func() { ps.Ser = ser }()
	ps.Ser = block.Series
	res := make([]env.Object, 0, ps.Ser.Len())
	injnow := true
	injVal := ps.Res // Use current result as injection value
	for ps.Ser.Pos() < ps.Ser.Len() {
		injnow = EvalExpressionInj(ps, injVal, injnow)
		if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
			return
		}
		res = append(res, ps.Res)
		injnow = MaybeAcceptComma(ps, injVal, injnow)
	}
	ps.Res = *env.NewBlock(*env.NewTSeries(res))
}
