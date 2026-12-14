package evaldo

import (
	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/util"
)

var builtins_boolean = map[string]*env.Builtin{
	//
	// ##### Boolean #####  "Functions that work with true and false values."
	//
	// Tests:
	// equal { true } true
	// equal { true |type? } 'boolean
	// Args:
	// * none
	// Returns:
	// * boolean true value
	"true": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns a boolean true value.",
		Pure:   true,
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewBoolean(true)
		},
	},

	// Tests:
	// equal { false } false
	// equal { false |type? } 'boolean
	// Args:
	// * none
	// Returns:
	// * boolean false value
	"false": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns a boolean false value.",
		Pure:   true,
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewBoolean(false)
		},
	},

	// Tests:
	// equal { not true } false
	// equal { not false } true
	// error { not 0 }
	// error { not 5 }
	// Args:
	// * value: Boolean value to be negated
	// Returns:
	// * boolean false if the input is true, true if the input is false
	"not": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Performs logical negation on boolean values only.",
		Pure:   true,
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch b := arg0.(type) {
			case env.Boolean:
				return *env.NewBoolean(!b.Value)
			default:
				return MakeArgError(env1, 1, []env.Type{env.BooleanType}, "not")
			}
		},
	},

	// Tests:
	// equal { true .and true } true
	// equal { false .and true } false
	// equal { true .and false } false
	// equal { false .and false } false
	// equal { bytes { 255 240 } |and bytes { 240 15 } |first } 240
	// equal { bytes { 255 240 } |and bytes { 240 15 } |last } 0
	// error { bytes { 255 } |and bytes { 240 15 } }
	// error { true .and 5 }
	// error { 5 .and true }
	// error { "string" .and true }
	// Args:
	// * value1: First value (boolean or bytes)
	// * value2: Second value (boolean or bytes)
	// Returns:
	// * boolean result of logical AND if both inputs are booleans, or element-wise bitwise AND of two equal-length bytes values
	"and": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Performs a logical AND operation between two boolean values, or an element-wise bitwise AND operation between two equal-length bytes values.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Boolean:
				switch s2 := arg1.(type) {
				case env.Boolean:
					return *env.NewBoolean(s1.Value && s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BooleanType}, "and")
				}
			case env.Bytes:
				switch s2 := arg1.(type) {
				case env.Bytes:
					if len(s1.Value) != len(s2.Value) {
						return MakeBuiltinError(ps, "Bytes values must have equal length for bitwise AND.", "and")
					}
					result := make([]byte, len(s1.Value))
					for i := range s1.Value {
						result[i] = s1.Value[i] & s2.Value[i]
					}
					return *env.NewBytes(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BytesType}, "and")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BooleanType, env.BytesType}, "and")
			}
		},
	},

	// Tests:
	// equal { true .or true } true
	// equal { false .or true } true
	// equal { true .or false } true
	// equal { false .or false } false
	// equal { bytes { 255 240 } |or bytes { 240 15 } |first } 255
	// equal { bytes { 255 240 } |or bytes { 240 15 } |last } 255
	// error { bytes { 255 } |or bytes { 240 15 } }
	// error { true .or 5 }
	// error { 5 .or true }
	// error { "string" .or true }
	// Args:
	// * value1: First value (boolean or bytes)
	// * value2: Second value (boolean or bytes)
	// Returns:
	// * boolean result of logical OR if both inputs are booleans, or element-wise bitwise OR of two equal-length bytes values
	"or": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Performs a logical OR operation between two boolean values, or an element-wise bitwise OR operation between two equal-length bytes values.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Boolean:
				switch s2 := arg1.(type) {
				case env.Boolean:
					return *env.NewBoolean(s1.Value || s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BooleanType}, "or")
				}
			case env.Bytes:
				switch s2 := arg1.(type) {
				case env.Bytes:
					if len(s1.Value) != len(s2.Value) {
						return MakeBuiltinError(ps, "Bytes values must have equal length for bitwise OR.", "or")
					}
					result := make([]byte, len(s1.Value))
					for i := range s1.Value {
						result[i] = s1.Value[i] | s2.Value[i]
					}
					return *env.NewBytes(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BytesType}, "or")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BooleanType, env.BytesType}, "or")
			}
		},
	},

	// Tests:
	// equal { true .xor true } false
	// equal { false .xor true } true
	// equal { true .xor false } true
	// equal { false .xor false } false
	// equal { bytes { 255 240 } |xor bytes { 240 15 } |first } 15
	// equal { bytes { 255 240 } |xor bytes { 240 15 } |last } 255
	// error { bytes { 255 } |xor bytes { 240 15 } }
	// error { true .xor 5 }
	// error { 5 .xor true }
	// error { "string" .xor true }
	// Args:
	// * value1: First value (boolean or bytes)
	// * value2: Second value (boolean or bytes)
	// Returns:
	// * boolean result of logical XOR if both inputs are booleans, or element-wise bitwise XOR of two equal-length bytes values
	"xor": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Performs a logical XOR (exclusive OR) operation between two boolean values, or an element-wise bitwise XOR operation between two equal-length bytes values.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Boolean:
				switch s2 := arg1.(type) {
				case env.Boolean:
					return *env.NewBoolean(s1.Value != s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BooleanType}, "xor")
				}
			case env.Bytes:
				switch s2 := arg1.(type) {
				case env.Bytes:
					if len(s1.Value) != len(s2.Value) {
						return MakeBuiltinError(ps, "Bytes values must have equal length for bitwise XOR.", "xor")
					}
					result := make([]byte, len(s1.Value))
					for i := range s1.Value {
						result[i] = s1.Value[i] ^ s2.Value[i]
					}
					return *env.NewBytes(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BytesType}, "xor")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BooleanType, env.BytesType}, "xor")
			}
		},
	},

	// Tests:
	// equal { all { 1 2 3 } } 3
	// equal { all { 1 0 3 } } 3
	// equal { all { 1 false 3 } } false
	// equal { all { true true true } } true
	// ; equal { all { } } ? ; empty block behavior
	// error { all "not-a-block" }
	// Args:
	// * block: Block of expressions to evaluate
	// Returns:
	// * the last value if all expressions are truthy, otherwise the first falsy value encountered
	"all": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Evaluates all expressions in a block and returns the last value if all are truthy, or the first falsy value encountered.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ps.Ser = bloc.Series
				for ps.Ser.Pos() < ps.Ser.Len() {
					EvalExpression_CollectArg(ps, false, false)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag || !util.IsTruthy(ps.Res) {
						break
					}
					MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				return ps.Res
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "all")
			}
		},
	},

	// Tests:
	// equal { any { 1 2 3 } } 1
	// equal { any { 0 1 3 } } 0
	// equal { any { false false 3 } } 3
	// equal { any { false false false } } false
	// ; equal { any { } } ? ; empty block behavior
	// error { any "not-a-block" }
	// Args:
	// * block: Block of expressions to evaluate
	// Returns:
	// * the first truthy value encountered, or the last value if none are truthy
	"any": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Evaluates expressions in a block until a truthy value is found and returns it, or returns the last value if none are truthy.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				ps.Ser = bloc.Series
				for ps.Ser.Pos() < ps.Ser.Len() {
					EvalExpression_CollectArg(ps, false, false)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag || util.IsTruthy(ps.Res) {
						break
					}
					MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				return ps.Res
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "any")
			}
		},
	},

	// Tests:
	// equal { any\with 10 { + 10 , * 10 } } 20
	// equal { any\with 0 { + 10 , * 10 } } 10
	// equal { any\with 5 { - 10 , + 10 } } -5
	// equal { any\with false { .not , .string } } true
	// equal { any\with "abc" { .length? , .string } } 3
	// equal { any\with 7 ?is-odd } true
	// equal { any\with 8 ?is-odd } false
	// equal { any\with 10 fn { x } { is-even x } } true
	// error { any\with 5 "not-a-block" }
	// Args:
	// * value: Value to be used as input to each expression in the block (or single callable)
	// * predicate: Block of expressions, or a function/builtin, to evaluate with the provided value injected
	// Returns:
	// * the first truthy result of applying an expression to the value, or the last result if none are truthy
	"any\\with": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Evaluates expressions in a block with the provided value injected, returning the first truthy result or the last result if none are truthy. Commas between expressions are supported. A single function or builtin is called once and its result returned.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg1.(type) {
			case env.Block:
				ser := ps.Ser
				ps.Ser = bloc.Series
				var lastResult env.Object
				for ps.Ser.Pos() < ps.Ser.Len() {
					// Evaluate a single expression with injection; let evaluator manage token consumption
					EvalExpressionInj(ps, arg0, true)

					// If error or failure, return immediately (mirrors any/all behavior)
					if ps.ErrorFlag || ps.FailureFlag {
						ps.Ser = ser
						return ps.Res
					}

					lastResult = ps.Res

					if util.IsTruthy(ps.Res) {
						break
					}

					// Consume optional comma between expressions
					MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				if lastResult != nil {
					return lastResult
				}
				return arg0
			case env.Function, env.Builtin, env.CachedBuiltin:
				// A single callable is invoked once and its result returned.
				return callCallable1(ps, arg1, arg0, nil)
			default:
				return MakeArgError(ps, 2, []env.Type{env.BlockType, env.FunctionType, env.BuiltinType}, "any\\with")
			}
		},
	},
}
