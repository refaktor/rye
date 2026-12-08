package evaldo

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"github.com/refaktor/rye/env"

	"github.com/refaktor/rye/util"
)

var builtins_types = map[string]*env.Builtin{

	//
	// ##### Types and Kinds ##### "Inspecting and converting Rye values, types, and kinds."
	//
	// Tests:
	// equal { integer "1234" } 1234
	// equal { integer 45.67 } 45
	// ; equal { integer "123.4" } 123
	// ; equal { integer "123.6" } 123
	// ; equal { integer "123.4" } 123
	// error { integer "abc" }
	// Args:
	// * value: String or decimal value to convert to an integer
	// Returns:
	// * An integer value
	"integer": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to change a Rye value (like string) to integer.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.String:
				iValue, err := strconv.Atoi(addr.Value)
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "integer")
				}
				return *env.NewInteger(int64(iValue))
			case env.Decimal:
				return *env.NewInteger(int64(addr.Value))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "integer", arg0)
			}
		},
	},

	// Tests:
	// equal { decimal "123.4" } 123.4
	// error { decimal "abc" }
	// Args:
	// * value: String value to convert to a decimal
	// Returns:
	// * A decimal value
	"decimal": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to change a Rye value (like string) to decimal.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch addr := arg0.(type) {
			case env.String:
				floatVal, err := strconv.ParseFloat(addr.Value, 64)

				if err != nil {
					// Handle the error if the conversion fails (e.g., invalid format)
					return MakeBuiltinError(ps, err.Error(), "decimal")
				}
				return *env.NewDecimal(floatVal)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "decimal", arg0)
			}
		},
	},

	// Tests:
	// equal { string 'test } "test"
	// equal { string 123 } "123"
	// equal { string 123.4 } "123.4"
	// equal { string "test" } `"test"`
	// equal { string true } "true"
	// Args:
	// * value: Any Rye value to convert to a string
	// Returns:
	// * A string representation of the value
	"string": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to turn a Rye value to string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// Errors have a dedicated human-readable renderer that includes the
			// full cause chain. Dump would instead produce failure construction code.
			switch e := arg0.(type) {
			case env.Error:
				return *env.NewString(e.Print(*ps.Idx))
			case *env.Error:
				return *env.NewString(e.Print(*ps.Idx))
			}
			// Prefer Dump() to avoid display prefixes like leading "%" for file-uri
			return *env.NewString(arg0.Dump(*ps.Idx))
		},
	},

	// Tests:
	// equal { bytes 0 |length? } 0
	// equal { bytes 5 |length? } 5
	// equal { bytes 5 |first } 0
	// equal { bytes "ff" |first } 255
	// equal { bytes { 104 101 108 108 111 } |length? } 5
	// error { bytes "zz" }
	// error { bytes { 300 } }
	// error { bytes { "x" } }
	// Args:
	// * value: Integer (number of zero bytes), hex-encoded String, or Block of integers 0..255
	// Returns:
	// * A Bytes value
	"bytes": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a Bytes value. Accepts an integer (creates that many zero bytes), a hex-encoded string, or a block of integers in range 0..255.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch val := arg0.(type) {
			case env.Integer:
				if val.Value < 0 {
					return MakeBuiltinError(ps, "byte count must be non-negative", "bytes")
				}
				return *env.NewBytes(make([]byte, val.Value))
			case env.String:
				decoded, err := hex.DecodeString(val.Value)
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "bytes")
				}
				return *env.NewBytes(decoded)
			case env.Block:
				data := make([]byte, val.Series.Len())
				for i, obj := range val.Series.S {
					switch n := obj.(type) {
					case env.Integer:
						if n.Value < 0 || n.Value > 255 {
							return MakeBuiltinError(ps, fmt.Sprintf("byte value %d out of range 0..255 at position %d", n.Value, i), "bytes")
						}
						data[i] = byte(n.Value)
					default:
						return MakeArgError2(ps, 1, []env.Type{env.IntegerType}, "bytes", obj)
					}
				}
				return *env.NewBytes(data)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.IntegerType, env.StringType, env.BlockType}, "bytes", arg0)
			}
		},
	},

	// Tests:
	// equal   { uri "https://example.com" } https://example.com
	// ; error { uri "not-uri" }
	// Args:
	// * value: String to convert to a URI.
	//
	// Returns:
	// * URI value.
	"uri": { // ** TODO-FIXME: return possible failures
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to change Rye value to an URI.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch val := arg0.(type) {
			case env.String:
				return *env.NewUri1(ps.Idx, val.Value) // TODO turn to switch
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "uri", arg0)
			}

		},
	},

	// Tests:
	// equal   { file "example.txt" } %example.txt
	// equal { file 123 } %123
	// Args:
	// * value: String or Integer to convert to a file URI.
	//
	// Returns:
	// * file URI value.
	"file": { // **  TODO-FIXME: return possible failures
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to change Rye value to a file.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch val := arg0.(type) {
			case env.Integer:
				return *env.NewFileUri(ps.Idx, strconv.Itoa(int(val.Value))) // TODO turn to switch
			case env.String:
				return *env.NewFileUri(ps.Idx, val.Value) // TODO turn to switch
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "file", arg0)
			}
		},
	},

	// Tests:
	// equal { char 42 } "*"
	// error { char "*" }
	// Args:
	// * value: Integer representing an ASCII code point
	// Returns:
	// * A string containing the character corresponding to the ASCII code
	"char": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to turn a Rye value (like integer) to ascii character.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch value := arg0.(type) {
			case env.Integer:
				return *env.NewString(string(rune(value.Value)))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.IntegerType}, "char", arg0)
			}
		},
	},

	// Tests:
	// equal { ascii "*" } 42
	// equal { ascii "A" } 65
	// error { ascii "ab" }
	// error { ascii 42 }
	// Args:
	// * value: String containing a single character
	// Returns:
	// * An integer representing the ASCII code of the character
	"ascii": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to turn a single character string to its ASCII code integer.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch value := arg0.(type) {
			case env.String:
				if len(value.Value) == 1 {
					return *env.NewInteger(int64(value.Value[0]))
				} else {
					return MakeBuiltinError(ps, "String must contain exactly one character", "ascii")
				}
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "ascii", arg0)
			}
		},
	},

	// Tests:
	// equal { list [ 1 2 3 ] |block |type? } 'block
	// equal  { list [ 1 2 3 ] |block |first } 1
	// equal { vector [ 1 2 3 ] |block } { 1.0 2.0 3.0 }
	// equal { table { 'a 'b } { 1 2 3 4 } |-> 0 |block } { 1 2 }
	// Args:
	// * value: List, Vector, or TableRow to convert to a block
	// Returns:
	// * A block containing the same elements as the input
	"block": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Turns a List, Vector, or TableRow to a Block",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch val := arg0.(type) {
			case env.List:
				return env.List2Block(ps, val)
			case env.Bunch:
				return val.ToBlock()
			case *env.Bunch:
				return val.ToBlock()
			case env.Vector:
				items := make([]env.Object, len(val.Value))
				for i, v := range val.Value {
					items[i] = *env.NewDecimal(v)
				}
				return *env.NewBlock(*env.NewTSeries(items))
			case env.TableRow:
				items := make([]env.Object, len(val.Values))
				for i, v := range val.Values {
					items[i] = env.ToRyeValue(v)
				}
				return *env.NewBlock(*env.NewTSeries(items))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.ListType, env.BunchType, env.VectorType, env.TableRowType}, "block", arg0)
			}
		},
	},

	// Tests:
	// equal { word "test" } 'test
	// error { word 123 }
	// Args:
	// * value: String or word-like value to convert to a word
	// Returns:
	// * A word with the same name as the input value
	"word": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Tries to change a Rye value to a word with same name.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				idx := ps.Idx.IndexWord(str.Value)
				return *env.NewWord(idx)
			case env.Word:
				return *env.NewWord(str.Index)
			case env.Opword:
				return *env.NewWord(str.Index)
			case env.Pipeword:
				return *env.NewWord(str.Index)
			case env.Xword:
				return *env.NewWord(str.Index)
			case env.EXword:
				return *env.NewWord(str.Index)
			case env.Tagword:
				return *env.NewWord(str.Index)
			case env.Setword:
				return *env.NewWord(str.Index)
			case env.LSetword:
				return *env.NewWord(str.Index)
			case env.Getword:
				return *env.NewWord(str.Index)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType, env.WordType, env.OpwordType, env.PipewordType, env.XwordType, env.EXwordType}, "word", arg0)
			}
		},
	},

	// Tests:
	// equal   { is-string "test" } true
	// equal   { is-string 'test } false
	// equal   { is-string 123 } false
	// Args:
	// * value: Any Rye value to test
	// Returns:
	// * Boolean true if the value is a string, false otherwise
	"is-string": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns true if value is a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Type() == env.StringType {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal   { is-integer 123 } true
	// equal   { is-integer 123.4 } false
	// equal   { is-integer "123" } false
	// Args:
	// * value: Any Rye value to test
	// Returns:
	// * Boolean true if the value is an integer, false otherwise
	"is-integer": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns true if value is an integer.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Type() == env.IntegerType {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal   { is-decimal 123.4 } true
	// equal   { is-decimal 123 } false
	// equal   { is-decimal "123.4" } false
	// Args:
	// * value: Any Rye value to test
	// Returns:
	// * Boolean true if the value is a decimal, false otherwise
	"is-decimal": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns true if value is a decimal.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Type() == env.DecimalType {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal   { is-number 123 } true
	// equal   { is-number 123.4 } true
	// equal   { is-number "123" } false
	// Args:
	// * value: Any Rye value to test
	// Returns:
	// * Boolean true if the value is a number (integer or decimal), false otherwise
	"is-number": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns true if value is a number (integer or decimal).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Type() == env.IntegerType || arg0.Type() == env.DecimalType {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal   { type? "test" } 'string
	// equal   { type? 123.4 } 'decimal
	// Args:
	// * value: Any Rye value to check the type of
	// Returns:
	// * A word representing the type of the value
	"type?": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the type of Rye value as a word.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewWord(int(arg0.Type()))
		},
	},

	// Tests:
	// equal   { kind? %file } 'file-uri
	// Args:
	// * value: Any Rye value to check the kind of
	// Returns:
	// * A word representing the kind of the value
	"kind?": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the kind of Rye value as a word.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewWord(int(arg0.GetKind()))
		},
	},

	// Tests:
	// equal   { types? { "test" 123 } } { string integer }
	// Args:
	// * collection: A block, table, or table row containing values to check types of
	// Returns:
	// * A block of words representing the types of each value in the collection
	"types?": { // TODO
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the types of Rye values in a block or table row as a block of words.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch list := arg0.(type) {
			case env.Block:
				l := list.Series.Len()
				newl := make([]env.Object, l)
				for i := 0; i < l; i++ {
					newl[i] = *env.NewWord(int(list.Series.S[i].Type()))
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			case env.Table:
				l := len(list.Rows[0].Values)
				newl := make([]env.Object, l)
				for i := 0; i < l; i++ {
					newl[i] = *env.NewWord(int(env.ToRyeValue(list.Rows[0].Values[i]).Type()))
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			case env.TableRow:
				l := len(list.Values)
				newl := make([]env.Object, l)
				for i := 0; i < l; i++ {
					newl[i] = *env.NewWord(int(env.ToRyeValue(list.Values[i]).Type()))
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.TableType, env.TableRowType}, "types?")
			}
		},
	},

	// Tests:
	// equal { dump 123 } "123"
	// equal { dump "string" } `"string"`
	// equal { does { 1 } |dump } "fn { } { 1 }"
	// Args:
	// * value: Any Rye value to dump as code
	// Returns:
	// * A string containing the Rye code representation of the value
	"dump": { // *** currently a concept in testing ... for getting a code of a function, maybe same would be needed for context?
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns (dumps) Rye code representing the object.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewString(arg0.Dump(*ps.Idx))
		},
	},

	// Tests:
	// equal  { mold 123 } "123"
	// equal  { mold { 123 } } "{ 123 }"
	// Args:
	// * value: Any Rye value to convert to a string representation
	// Returns:
	// * A string containing the representation of the value
	"mold": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Turn value to it's string representation.",
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// fmt.Println()
			return *env.NewString(arg0.Dump(*env1.Idx))
		},
	},

	// Tests:
	// equal  { mold\nowrap 123 } "123"
	// equal  { mold\nowrap { 123 } } "123"
	// equal  { mold\nowrap { 123 234 } } "123 234"
	// Args:
	// * value: Any Rye value to convert to a string representation
	// Returns:
	// * A string containing the representation of the value without block wrapping
	"mold\\nowrap": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Turn value to it's string representation. Doesn't wrap the blocks",
		Fn: func(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// fmt.Println(arg0)
			str := arg0.Dump(*env1.Idx)
			if len(str) > 0 {
				if str[0] == '{' || str[0] == '[' {
					str = str[1 : len(str)-1]
				}
			}
			str = strings.ReplaceAll(str, "._", "")  // temporary solution for special op-words
			str = strings.ReplaceAll(str, "|_", "|") // temporary solution for special op-words
			return *env.NewString(strings.Trim(str, " "))
		},
	},

	// Tests:
	// equal   { person: kind 'person { name: required string age: optional 0 integer } assure-kind dict { "name" "John" "age" 30 } person |type? } 'context
	// Args:
	// * value: Dict to convert to a specific kind
	// * kind: Kind to convert the value to
	// Returns:
	// * A new context of the specified kind
	"assure-kind": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Assuring kind.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spec := arg1.(type) {
			case env.Kind:
				switch dict := arg0.(type) {
				case env.Dict:
					obj := BatteryValidateHook(ps, dict, spec.Spec)
					fmt.Println(obj)
					switch obj1 := obj.(type) {
					case env.Dict:
						ctx := util.Dict2Context(ps, obj1)
						ctx.Kind = spec.Kind
						return ctx
					default:
						// return MakeBuiltinError(ps, "Object type is not Dict.", "assure-kind")
						ps.ErrorFlag = true
						return obj1
						//ps.ReturnFlag = true;
					}
				default:
					return MakeArgError(ps, 1, []env.Type{env.DictType}, "assure-kind")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.KindType}, "assure-kind")
			}
		},
	},

	// FUNCTIONALITY AROUND GENERIC METHODS
	// Tests:
	// equal   { method 'integer 'add fn { a b } { a + b } |type? } 'function
	// Args:
	// * kind: Word representing the kind for which to register the function
	// * method: Word representing the method name
	// * function: Function to register for the kind and method
	// Returns:
	// * The registered function
	// method <integer> <add> fn [ a b ] [ a + b ] // tagwords are temporary here
	"method": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Registers a method (generic function).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Word:
				switch s2 := arg1.(type) {
				case env.Word:
					switch s3 := arg2.(type) {
					case env.Object:
						registerGeneric(ps, s1.Index, s2.Index, s3)
						return s3
					}
				}
			}
			ps.ErrorFlag = true
			return env.NewError("Wrong args when creating generic function")
		},
	},

	// Tests:
	// equal   { kind 'person { name: "" age: 0 } |type? } 'kind
	// Args:
	// * name: Word that will be the name of the kind
	// * spec: Block containing the specification for the kind
	// Returns:
	// * A new kind object
	"kind": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates new kind.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Word:
				switch spec := arg1.(type) {
				case env.Block:
					return *env.NewKind(s1, spec)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "kind")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "kind")
			}
		},
	},

	// Tests:
	// equal { secret "password" |type? } 'secret
	// equal { secret "password" |reveal } "password"
	// error { secret 123 }
	// Args:
	// * value: String value to convert to a secret
	// Returns:
	// * A secret value that hides the string from casual inspection
	"secret": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a secret from a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				return *env.NewSecret(str.Value)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "secret", arg0)
			}
		},
	},

	// Tests:
	// equal { secret "password" |reveal } "password"
	// equal { secret "test123" |reveal } "test123"
	// error { reveal "not-a-secret" }
	// Args:
	// * secret: Secret value to reveal
	// Returns:
	// * The string value contained in the secret
	"reveal": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Reveals the secret value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s := arg0.(type) {
			case env.Secret:
				return *env.NewString(s.Value)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.SecretType}, "reveal", arg0)
			}
		},
	},

	// Tests:
	// equal { lazy { 1 + 2 } |type? } 'lazyvalue
	// equal { _! lazy { 1 + 2 } } 3
	// equal { l: lazy { 1 + 2 } , _! l , _! l } 3
	// Args:
	// * block: Block to evaluate lazily
	// Returns:
	// * LazyValue object that evaluates its block when forced
	"lazy": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a lazy value from a block. The block will only be evaluated when forced with _!.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				return env.NewLazyValue(block, ps.Ctx)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType}, "lazy", arg0)
			}
		},
	},

	// Tests:
	// equal { _! lazy { 1 + 2 } } 3
	// equal { l: lazy { 1 + 2 } , _! l , _! l } 3
	// Args:
	// * value: LazyValue to force
	// Returns:
	// * the evaluated and cached result
	"_!": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Forces evaluation of a lazy value. If frozen evaluates the block and caches the result. If already thawed returns cached result.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch lv := arg0.(type) {
			case *env.LazyValue:
				switch lv.State {
				case 0: // Frozen - evaluate the block
					ser := ps.Ser
					ps.Ser = lv.Block.Series
					ps.Ser.Reset()
					EvalBlockInCtxInj(ps, lv.Ctx, nil, false)
					ps.Ser = ser
					if ps.ErrorFlag {
						lv.State = 2
						lv.Result = ps.Res
						return AsError(ps)
					}
					lv.State = 1
					lv.Result = ps.Res
					return lv.Result
				case 1: // Thawed - return cached result
					return lv.Result
				case 2: // Error
					return lv.Result
				default:
					return MakeBuiltinError(ps, "Unknown lazy value state.", "_!")
				}
			default:
				return MakeArgError2(ps, 1, []env.Type{env.LazyValueType}, "_!", arg0)
			}
		},
	},

	// Args:
	// * value: Dict or context to convert
	// * kind: Kind object describing the target kind
	// Returns:
	// * converted context of the requested kind, or an error
	"_>>": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Converts first argument to a specific kind.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spec := arg1.(type) {
			case env.Kind:
				switch dict := arg0.(type) {
				case env.Dict:
					obj := BatteryValidateHook(ps, dict, spec.Spec)
					switch obj1 := obj.(type) {
					case env.Dict:
						ctx := util.Dict2Context(ps, obj1)
						ctx.Kind = spec.Kind
						return ctx
					default:
						return obj
					}
				case *env.RyeCtx:
					if spec.HasConverter(dict.Kind.Index) {
						obj := BatteryConvertHook(ps, dict, spec.Converters[dict.Kind.Index])
						switch ctx := obj.(type) {
						case *env.RyeCtx:
							ctx.Kind = spec.Kind
							return ctx
						default:
							return MakeBuiltinError(ps, "Conversion value isn't Dict.", "_>>")
						}
					}
					return MakeBuiltinError(ps, "Conversion value isn't Dict.", "_>>")
				default:
					return MakeArgError2(ps, 1, []env.Type{env.DictType, env.KindType}, "_>>", arg0)
				}
			default:
				return MakeArgError2(ps, 2, []env.Type{env.KindType}, "_>>", arg1)
			}
		},
	},
}

// init registers compatibility aliases used throughout older Rye examples/docs.
func init() {
	aliases := map[string]string{
		"to-string":  "string",
		"to-integer": "integer",
		"to-decimal": "decimal",
		"to-char":    "char",
	}
	for alias, target := range aliases {
		if builtin, ok := builtins_types[target]; ok {
			builtins_types[alias] = builtin
		}
	}
}
