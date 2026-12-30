package evaldo

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"net/url"
	"regexp"

	"github.com/refaktor/rye/env"

	// JM 20230825	"github.com/refaktor/rye/term"
	"strconv"
	"strings"

	"github.com/refaktor/rye/util"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

func asRegexp(obj env.Object) (*regexp.Regexp, bool) {
	native, ok := obj.(env.Native)
	if !ok {
		return nil, false
	}
	re, ok := native.Value.(*regexp.Regexp)
	return re, ok
}

func trimLeftRegex(s string, re *regexp.Regexp) string {
	end := 0
	for _, loc := range re.FindAllStringIndex(s, -1) {
		if loc[0] != end || loc[1] == loc[0] {
			break
		}
		end = loc[1]
	}
	return s[end:]
}

func trimRightRegex(s string, re *regexp.Regexp) string {
	end := len(s)
	locs := re.FindAllStringIndex(s, -1)
	for i := len(locs) - 1; i >= 0; i-- {
		loc := locs[i]
		if loc[0] == loc[1] {
			continue
		}
		if loc[1] != end {
			break
		}
		end = loc[0]
	}
	return s[:end]
}

func trimRegex(s string, re *regexp.Regexp) string {
	return trimRightRegex(trimLeftRegex(s, re), re)
}

// containsIn implements membership in either argument order. contains uses
// collection-first order, while is-in uses value-first order.
func containsIn(ps *env.ProgramState, collection env.Object, value env.Object, collectionArg, valueArg int, name string) env.Object {
	switch s1 := collection.(type) {
	case env.String:
		switch s2 := value.(type) {
		case env.String:
			return *env.NewBoolean(strings.Contains(s1.Value, s2.Value))
		default:
			return MakeArgError(ps, valueArg, []env.Type{env.StringType}, name)
		}
	case env.Block:
		switch value := value.(type) {
		case env.Object:
			return *env.NewBoolean(util.ContainsVal(ps, s1.Series.S, value))
		default:
			return MakeArgError(ps, valueArg, []env.Type{}, name)
		}
	case env.List:
		switch v := value.(type) {
		case env.Integer:
			for i := 0; i < len(s1.Data); i++ {
				if s1.Data[i] == v.Value {
					return *env.NewBoolean(true)
				}
			}
			return *env.NewBoolean(false)
		default:
			return MakeArgError(ps, valueArg, []env.Type{env.IntegerType}, name)
		}
	case env.Bunch:
		key, ok := env.BunchKey(value, ps.Idx)
		if !ok {
			return MakeArgError(ps, valueArg, []env.Type{env.StringType, env.WordType, env.TagwordType, env.IntegerType, env.DecimalType, env.BooleanType}, name)
		}
		return *env.NewBoolean(s1.Contains(key))
	case *env.Bunch:
		key, ok := env.BunchKey(value, ps.Idx)
		if !ok {
			return MakeArgError(ps, valueArg, []env.Type{env.StringType, env.WordType, env.TagwordType, env.IntegerType, env.DecimalType, env.BooleanType}, name)
		}
		return *env.NewBoolean(s1.Contains(key))
	default:
		return MakeArgError(ps, collectionArg, []env.Type{env.StringType, env.BlockType, env.ListType, env.BunchType}, name)
	}
}

var builtins_string = map[string]*env.Builtin{

	//
	// ##### Strings ##### "Creating, inspecting, transforming, and splitting strings."
	//
	// Tests:
	// equal { newline } "\n"
	// Args:
	// * none
	// Returns:
	// * a string containing a single newline character
	"newline": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns a string containing a single newline character.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewString("\n")
		},
	},

	// Tests:
	// equal { tab } "\t"
	// Args:
	// * none
	// Returns:
	// * a string containing a single tab character
	"tab": {
		Effect: env.EffNone,
		Argsn:  0,
		Doc:    "Returns a string containing a single tab character.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewString("\t")
		},
	},

	// Tests:
	// equal { "123" .ln } "123\n"
	// equal { "hello" .ln } "hello\n"
	// Args:
	// * string: String to append a newline to
	// Returns:
	// * a new string with a newline character appended
	"ln": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Appends a newline character to the end of a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewString(s1.Value + "\n")
			default:
				return MakeArgError2(ps, 1, []env.Type{env.StringType}, "ln", arg0)
			}
		},
	},

	// Tests:
	// equal { trim " ASDF " } "ASDF"
	// equal { trim "   ASDF   " } "ASDF"
	// equal { trim "\t\nASDF\r\n" } "ASDF"
	// Args:
	// * string: String to trim
	// Returns:
	// * a new string with leading and trailing whitespace removed
	"trim": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Removes all leading and trailing whitespace characters from a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewString(strings.TrimSpace(s1.Value))
			case env.Secret:
				return *env.NewSecret(strings.TrimSpace(s1.Value))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "trim")
			}
		},
	},

	// Tests:
	// equal { trim\ "__ASDF__" "_" } "ASDF"
	// equal { trim\ "##Hello##" "#" } "Hello"
	// equal { trim\ "---hello---" regex "-+" } "hello"
	// equal { trim\ "111hello222" regex "[0-9]+" } "hello"
	// equal { trim\ "---hello---" regex "-" } "hello"
	// equal { trim\ "hello" regex "[0-9]+" } "hello"
	// equal { trim\ "   hello   " regex " +" } "hello"
	// Args:
	// * string: String to trim
	// * cutset: String containing the characters to trim, or a compiled regex Native
	// Returns:
	// * a new string with specified characters removed from both ends
	"trim\\": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Removes all leading and trailing occurrences of the specified characters or regular expression from a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strings.Trim(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewString(trimRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\")
				}
			case env.Secret:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewSecret(strings.Trim(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewSecret(trimRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "trim\\")
			}
		},
	},

	// Tests:
	// equal { trim\right "__ASDF__" "_" } "__ASDF"
	// equal { trim\right "  ASDF  " " " } "  ASDF"
	// equal { trim\right "Hello!!!" "!" } "Hello"
	// equal { trim\right "hello---" regex "-+" } "hello"
	// equal { trim\right "hello---" regex "-" } "hello"
	// equal { trim\right "hello---world" regex "-+" } "hello---world"
	// Args:
	// * string: String to trim
	// * cutset: String containing the characters to trim, or a compiled regex Native
	// Returns:
	// * a new string with specified characters removed from the right end
	"trim\\right": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Removes all trailing occurrences of the specified characters or regular expression from a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strings.TrimRight(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewString(trimRightRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\right")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\right")
				}
			case env.Secret:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewSecret(strings.TrimRight(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewSecret(trimRightRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\right")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\right")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "trim\\right")
			}
		},
	},
	// Tests:
	// equal { trim\left "___ASDF__" "_" } "ASDF__"
	// equal { trim\left "  ASDF  " " " } "ASDF  "
	// equal { trim\left "###Hello" "#" } "Hello"
	// equal { trim\left "---hello" regex "-+" } "hello"
	// equal { trim\left "---hello" regex "-" } "hello"
	// equal { trim\left "hello---" regex "-+" } "hello---"
	// Args:
	// * string: String to trim
	// * cutset: String containing the characters to trim, or a compiled regex Native
	// Returns:
	// * a new string with specified characters removed from the left end
	"trim\\left": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Removes all leading occurrences of the specified characters or regular expression from a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strings.TrimLeft(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewString(trimLeftRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\left")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\left")
				}
			case env.Secret:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewSecret(strings.TrimLeft(s1.Value, s2.Value))
				case env.Native:
					if re, ok := asRegexp(s2); ok {
						return *env.NewSecret(trimLeftRegex(s1.Value, re))
					}
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\left")
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "trim\\left")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "trim\\left")
			}
		},
	},
	// Tests:
	// equal { replace "...xo..." "xo" "LoL" } "...LoL..."
	// equal { replace "...xoxo..." "xo" "LoL" } "...LoLLoL..."
	// equal { replace "hello world" "world" "everyone" } "hello everyone"
	// equal { replace "remove--dashes" "-" "" } "removedashes"
	// equal { replace "x123y x456y" regex "[0-9]+" "N" } "xNy xNy"
	// equal { replace "a1b2" regex "([a-z])([0-9])" "$2$1" } "1a2b"
	// equal { replace "abc123def" regex "[0-9]+" "-" } "abc-def"
	// equal { replace "aaa" regex "a" "b" } "bbb"
	// Args:
	// * string: Original string
	// * old: Substring to replace, or a compiled regex Native
	// * new: Replacement string (regex replacements support $1 capture references)
	// Returns:
	// * a new string with all occurrences of old replaced by new
	"replace": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Replaces all occurrences of a substring or regular expression with another string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					switch s3 := arg2.(type) {
					case env.String:
						return *env.NewString(strings.ReplaceAll(s1.Value, s2.Value, s3.Value))
					default:
						return MakeArgError(ps, 3, []env.Type{env.StringType}, "replace")
					}
				case env.Native:
					re, ok := asRegexp(s2)
					if !ok {
						return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "replace")
					}
					switch s3 := arg2.(type) {
					case env.String:
						return *env.NewString(re.ReplaceAllString(s1.Value, s3.Value))
					default:
						return MakeArgError(ps, 3, []env.Type{env.StringType}, "replace")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "replace")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "replace")
			}
		},
	},
	// Todo: this could be a general slice function that also works with blocks and
	// Tests:
	// equal { substring "xoxo..." 0 4 } "xoxo"
	// equal { substring "...xoxo..." 3 7 } "xoxo"
	// equal { substring "hello world" 6 11 } "world"
	// Args:
	// * string: String to extract from
	// * start: Starting position (0-based, inclusive)
	// * end: Ending position (0-based, exclusive)
	// Returns:
	// * a new string containing the specified substring
	"substring": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Extracts a portion of a string or secret between zero-based character positions (start inclusive, end exclusive).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.Integer:
					switch s3 := arg2.(type) {
					case env.Integer:
						runes := []rune(s1.Value)
						if s2.Value < 0 || s3.Value < s2.Value || s3.Value > int64(len(runes)) {
							return MakeBuiltinError(ps, "Invalid substring range.", "substring")
						}
						return *env.NewString(string(runes[s2.Value:s3.Value]))
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType}, "substring")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "substring")
				}
			case env.Secret:
				switch s2 := arg1.(type) {
				case env.Integer:
					switch s3 := arg2.(type) {
					case env.Integer:
						runes := []rune(s1.Value)
						if s2.Value < 0 || s3.Value < s2.Value || s3.Value > int64(len(runes)) {
							return MakeBuiltinError(ps, "Invalid substring range.", "substring")
						}
						return *env.NewSecret(string(runes[s2.Value:s3.Value]))
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType}, "substring")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "substring")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "substring")
			}
		},
	},
	// Tests:
	// equal { contains "...xoxo..." "xo"  } true
	// equal { contains "...xoxo..." "lol" } false
	// equal { contains { ".." "xoxo" ".." } "xoxo" } true
	// equal { contains { ".." "xoxo" ".." } "lol"  } false
	// equal { contains list { 1 2 3 } 2 } true
	// Args:
	// * collection: String, block or list to search in
	// * value: Value to search for
	// Returns:
	// * true if the collection contains the value, false otherwise
	"contains": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if a string, block or list contains a specific value, returning true if found or false if not found.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return containsIn(ps, arg0, arg1, 1, 2, "contains")
		},
	},
	// Tests:
	// equal { "xo" .is-in "...xoxo..." } true
	// equal { "lol" .is-in "...xoxo..." } false
	// equal { "xoxo" .is-in { ".." "xoxo" ".." } } true
	// equal { 2 .is-in list { 1 2 3 } } true
	// equal { 4 .is-in list { 1 2 3 } } false
	// Args:
	// * value: Value to search for
	// * collection: String, block or list to search in
	// Returns:
	// * true if the value is in the collection, false otherwise
	"is-in": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if a value is in a string, block, list or bunch. This is the value-first reverse of contains.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return containsIn(ps, arg1, arg0, 2, 1, "is-in")
		},
	},
	// Tests:
	// equal { contains\flag { --help --yello -h } -h|help  } true
	// equal { contains\flag load "hello --help ho" -h|help  } true
	// equal { contains\flag { hello yello --ho } -h|help  } false
	// equal { contains\flag { --hello yello ho } -h|help  } false
	// Args:
	// * collection: block of flagwords or flag strings to search in
	// * value: Flag value to search for
	// Returns:
	// * true if the collection contains the flag in short or long form, false otherwise
	"contains\\flag": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if a block contains a specific flag (long or short), returning true if found or false if not found.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			//contains block
			case env.Block:
				switch value := arg1.(type) {
				case env.Flagword:
					fShort := value.GetShortName(*ps.Idx)
					fLong := value.GetLongName(*ps.Idx)
					for _, item := range s1.Series.S {
						switch candidate := item.(type) {
						case env.Flagword:
							if fShort != "" && candidate.HasShort() && candidate.GetShortName(*ps.Idx) == fShort {
								return *env.NewBoolean(true)
							}
							if fLong != "" && candidate.HasLong() && candidate.GetLongName(*ps.Idx) == fLong {
								return *env.NewBoolean(true)
							}
						case env.String:
							if (fShort != "" && candidate.Value == "-"+fShort) || (fLong != "" && candidate.Value == "--"+fLong) {
								return *env.NewBoolean(true)
							}
						}
					}
					return *env.NewBoolean(false)

				default:
					return MakeArgError(ps, 2, []env.Type{env.FlagwordType}, "contains\\flag")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "contains\\flag")
			}
		},
	},
	// Tests:
	// equal { has-suffix "xoxo..." "xoxo" } false
	// equal { has-suffix "...xoxo" "xoxo" } true
	// equal { has-suffix "hello.txt" ".txt" } true
	// Args:
	// * string: String to check
	// * suffix: Suffix to look for
	// Returns:
	// * true if the string ends with the suffix, false otherwise
	"has-suffix": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if a string ends with a specific suffix, returning true if it does or false if it doesn't.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					if strings.HasSuffix(s1.Value, s2.Value) {
						return *env.NewBoolean(true)
					} else {
						return *env.NewBoolean(false)
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "has-suffix")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "has-suffix")
			}
		},
	},
	// Tests:
	// equal { has-prefix "xoxo..." "xoxo" } true
	// equal { has-prefix "...xoxo" "xoxo" } false
	// equal { has-prefix "http://example.com" "http://" } true
	// Args:
	// * string: String to check
	// * prefix: Prefix to look for
	// Returns:
	// * true if the string starts with the prefix, false otherwise
	"has-prefix": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if a string starts with a specific prefix, returning true if it does or false if it doesn't.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					if strings.HasPrefix(s1.Value, s2.Value) {
						return *env.NewBoolean(true)
					} else {
						return *env.NewBoolean(false)
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "has-prefix")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "has-prefix")
			}
		},
	},

	// Todos:
	// - fail if not found
	// Tests:
	// equal { index? "...xo..." "xo" } 3
	// equal { index? "xo..." "xo" } 0
	// equal { index? { "xo" ".." } "xo" } 0
	// equal { index? { ".." "xo" ".." } "xo" } 1
	// Args:
	// * collection: String or block to search in
	// * value: Value to search for
	// Returns:
	// * integer index (0-based) of the first occurrence of the value, or -1 if not found
	"index?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Finds the 0-based index of the first occurrence of a value in a string or block.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					res := strings.Index(s1.Value, s2.Value)
					return *env.NewInteger(int64(res))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "index?")
				}
			case env.Block:
				res := util.IndexOfSlice(ps, s1.Series.S, arg1)
				if res == -1 {
					return MakeBuiltinError(ps, "not found", "index?")
				}
				return *env.NewInteger(int64(res))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.StringType}, "index?")
			}
		},
	},
	// Todos:
	// - fail if not found
	// Tests:
	// equal { position? "...xo..." "xo" } 4
	// equal { position? "xo..." "xo" } 1
	// equal { position? { "xo" ".." } "xo" } 1
	// equal { position? { ".." "xo" ".." } "xo" } 2
	// Args:
	// * collection: String or block to search in
	// * value: Value to search for
	// Returns:
	// * integer position (1-based) of the first occurrence of the value, or error if not found
	"position?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Finds the 1-based position of the first occurrence of a value in a string or block.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					res := strings.Index(s1.Value, s2.Value)
					return *env.NewInteger(int64(res + 1))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "position?")
				}
			case env.Block:
				res := util.IndexOfSlice(ps, s1.Series.S, arg1)
				if res == -1 {
					return MakeBuiltinError(ps, "not found", "position?")
				}
				return *env.NewInteger(int64(res + 1))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType}, "position?")
			}
		},
	},

	// Tests:
	// equal { encode-to\base64 "abcd" } "YWJjZA=="
	// equal { encode-to\base64 "hello world" } "aGVsbG8gd29ybGQ="
	// Args:
	// * data: String or native bytes/pem-block to encode
	// Returns:
	// * base64-encoded string
	"encode-to\\base64": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Encodes a string or binary data as a base64 string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Bytes:
				ata := base64.StdEncoding.EncodeToString(s1.Value)
				return *env.NewString(string(ata))
			case env.Native:
				switch ps.Idx.GetWord(s1.GetKind()) {
				case "pem-block":
					bb, ok := s1.Value.(*pem.Block)
					if ok {
						ata := base64.StdEncoding.EncodeToString(bb.Bytes)
						return *env.NewString(string(ata))
					}
					return MakeError(ps, "Native not of kind 2: bytes")
				}
				return MakeError(ps, "Native not of kind 3: bytes")
			case env.String:
				ata := base64.StdEncoding.EncodeToString([]byte(s1.Value))
				return *env.NewString(string(ata))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.NativeType, env.BytesType}, "base64-encode")
			}
		},
	},

	// Tests:
	// equal { decode\base64 encode-to\base64 "abcd" } "abcd"
	// equal { decode\base64 "aGVsbG8gd29ybGQ=" } "hello world"
	// Args:
	// * string: Base64-encoded string to decode
	// Returns:
	// * decoded string
	"decode\\base64": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Decodes a base64-encoded string back to its original form.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				ata, err := base64.StdEncoding.DecodeString(s1.Value)
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "base64-decode")
				}
				return *env.NewString(string(ata))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "decode\\base64")
			}
		},
	},

	// Tests:
	// equal { encode-to\hex "abcd" } "61626364"
	// equal { encode-to\hex decode\hex "48656c6c6f20776f726c64" } "48656c6c6f20776f726c64"
	// Args:
	// * data: String or bytes native value to encode
	// Returns:
	// * hexadecimal-encoded string
	"encode-to\\hex": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Encodes a string or bytes value as a hexadecimal string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Bytes:
				return *env.NewString(hex.EncodeToString(s1.Value))
			case env.String:
				return *env.NewString(hex.EncodeToString([]byte(s1.Value)))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BytesType}, "encode-to\\hex")
			}
		},
	},

	// Tests:
	// equal { decode\hex "48656c6c6f20576f726c64" |type? } 'bytes
	// equal { decode\hex "48656c6c6f20576f726c64" |encode-to\hex } "48656c6c6f20576f726c64"
	// error { decode\hex "invalid" }
	// Args:
	// * string: hexadecimal-encoded string to decode
	// Returns:
	// * bytes native value containing the decoded data
	"decode\\hex": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Decodes a hexadecimal string to a bytes native value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				r, err := hex.DecodeString(s1.Value)
				if err != nil {
					return MakeBuiltinError(ps, "Failure to decode string.", "decode\\hex")
				}
				return *env.NewBytes(r)
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "decode\\hex")
			}
		},
	},

	// Tests:
	// equal { "abcd" .space } "abcd "
	// equal { "" .space } " "
	// Args:
	// * string: String to append a space to
	// Returns:
	// * a new string with a space character appended
	"space": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Appends a space character to the end of a string.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewString(s1.Value + " ")
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "space")
			}
		},
	},

	// Tests:
	// equal { capitalize "abcde" } "Abcde"
	// equal { capitalize "hello world" } "Hello World"
	// equal { capitalize "HELLO" } "Hello"
	// Args:
	// * string: String to capitalize
	// Returns:
	// * a new string with the first character converted to uppercase
	"capitalize": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Pure:   true,
		Doc:    "Converts the first character of a string to uppercase, leaving the rest unchanged.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				english := cases.Title(language.English)
				return *env.NewString(english.String(s1.Value))
			case env.Secret:
				english := cases.Title(language.English)
				return *env.NewSecret(english.String(s1.Value))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "capitalize")
			}
		},
	},

	// Tests:
	// equal { lower "ABCDE" } "abcde"
	// equal { lower "Hello World" } "hello world"
	// equal { lower "123ABC" } "123abc"
	// Args:
	// * string: String to convert
	// Returns:
	// * a new string with all characters converted to lowercase
	"lower": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Pure:   true,
		Doc:    "Converts all characters in a string to lowercase.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewString(strings.ToLower(s1.Value))
			case env.Secret:
				return *env.NewSecret(strings.ToLower(s1.Value))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "lower")
			}
		},
	},

	// Tests:
	// equal { upper "abcde" } "ABCDE"
	// equal { upper "Hello World" } "HELLO WORLD"
	// equal { upper "123abc" } "123ABC"
	// Args:
	// * string: String to convert
	// Returns:
	// * a new string with all characters converted to uppercase
	"upper": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Pure:   true,
		Doc:    "Converts all characters in a string to uppercase.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case *env.String:
				return *env.NewString(strings.ToUpper(s1.Value))
			case env.String:
				return *env.NewString(strings.ToUpper(s1.Value))
			case env.Secret:
				return *env.NewSecret(strings.ToUpper(s1.Value))
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "upper")
			}
		},
	},

	// Tests:
	// equal { concat3 "aa" "BB" "cc" } "aaBBcc"
	// equal { concat3 "hello" " " "world" } "hello world"
	// Args:
	// * string1: First string
	// * string2: Second string
	// * string3: Third string
	// Returns:
	// * a new string containing all three strings concatenated together
	"concat3": {
		Effect: env.EffNone,
		Argsn:  3,
		Pure:   true,
		Doc:    "Concatenates three strings together into a single string.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					switch s3 := arg2.(type) {
					case env.String:
						return *env.NewString(s1.Value + s2.Value + s3.Value)
					default:
						return MakeArgError(ps, 3, []env.Type{env.StringType}, "concat3")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "concat3")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "concat3")
			}
		},
	},

	// Tests:
	// equal { join { "Mary" "Anne" } } "MaryAnne"
	// equal { join { "Spot" "Fido" "Rex" } } "SpotFidoRex"
	// equal { join { 1 2 3 } } "123"
	// equal { join { 1.5 2.25 3.0 } } "1.5000002.2500003.000000"
	// equal { join { https://example.com/ "path" } |type? } 'uri
	// equal { join { } } ""
	// Args:
	// * collection: Block or list of strings, numbers (integers and decimals) or URIs to join
	// Returns:
	// * a single string with all values concatenated together, or a URI if first element is a URI
	"join": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Pure:   true,
		Doc:    "Concatenates all strings, numbers (integers and decimals) or URIs in a block or list into a single string with no separator. If the first element is a URI, returns a URI.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.List:
				var str strings.Builder
				var firstUri *env.Uri
				for i, c := range s1.Data {
					switch it := c.(type) {
					case string:
						str.WriteString(it)
					case env.String:
						str.WriteString(it.Value)
					case *env.String:
						str.WriteString(it.Value)
					case int:
						str.WriteString(strconv.Itoa(it))
					case int64:
						str.WriteString(strconv.FormatInt(it, 10))
					case env.Integer:
						str.WriteString(strconv.FormatInt(it.Value, 10))
					case *env.Integer:
						str.WriteString(strconv.FormatInt(it.Value, 10))
					case float64:
						str.WriteString(strconv.FormatFloat(it, 'f', 6, 64))
					case env.Decimal:
						str.WriteString(it.Print(*ps.Idx))
					case *env.Decimal:
						str.WriteString(it.Print(*ps.Idx))
					case env.Uri:
						if i == 0 {
							firstUri = &it
						}
						str.WriteString(it.GetPath())
					case *env.Uri:
						if i == 0 {
							firstUri = it
						}
						str.WriteString(it.GetPath())
					default:
						return MakeBuiltinError(ps, "List data should be integer, decimal, string or uri.", "join")
					}
				}
				if firstUri != nil {
					return *env.NewUri(ps.Idx, firstUri.Scheme, str.String())
				}
				return *env.NewString(str.String())
			case env.Block:

				ser := ps.Ser
				defer func() { ps.Ser = ser }()
				ps.Ser = s1.Series
				res := make([]env.Object, 0)
				for ps.Ser.Pos() < ps.Ser.Len() {
					EvalExpression_CollectArg(ps, false, false)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					res = append(res, ps.Res)
					MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				bloc := *env.NewBlock(*env.NewTSeries(res))

				var str strings.Builder
				var firstUri *env.Uri
				for i, c := range bloc.Series.S {
					switch it := c.(type) {
					case env.String:
						str.WriteString(it.Value)
					case env.Integer:
						str.WriteString(strconv.Itoa(int(it.Value)))
					case env.Decimal:
						str.WriteString(it.Print(*ps.Idx))
					case env.Uri:
						if i == 0 {
							firstUri = &it
							str.WriteString(it.GetPath())
						} else {
							str.WriteString(it.GetPath())
						}
					default:
						return MakeBuiltinError(ps, "Block series data should be string, integer, decimal or uri.", "join")
					}
				}
				if firstUri != nil {
					return *env.NewUri(ps.Idx, firstUri.Scheme, str.String())
				}
				return *env.NewString(str.String())
			default:
				return MakeArgError(ps, 1, []env.Type{env.ListType, env.BlockType}, "join")
			}
		},
	},

	// Tests:
	// equal { join\with { "Mary" "Anne" } " " } "Mary Anne"
	// equal { join\with { "Spot" "Fido" "Rex" } "/" } "Spot/Fido/Rex"
	// equal { join\with { 1 2 3 } "-" } "1-2-3"
	// equal { join\with { 1.5 2.25 3.0 } "-" } "1.500000-2.250000-3.000000"
	// Args:
	// * collection: Block or list of strings, integers or decimals to join
	// * delimiter: String to insert between each value
	// Returns:
	// * a single string with all values concatenated with the delimiter between them
	"join\\with": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Concatenates all strings, integers or decimals in a block or list into a single string with a specified delimiter between values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.List:
				switch s2 := arg1.(type) {
				case env.String:
					var str strings.Builder
					for i, c := range s1.Data {
						if i > 0 {
							str.WriteString(s2.Value)
						}
						switch it := c.(type) {
						case string:
							str.WriteString(it)
						case env.String:
							str.WriteString(it.Value)
						case int:
							str.WriteString(strconv.Itoa(it))
						case env.Integer:
							str.WriteString(strconv.Itoa(int(it.Value)))
						case env.Decimal:
							str.WriteString(it.Print(*ps.Idx))
						default:
							return MakeBuiltinError(ps, "Data should be string, integer or decimal.", "join\\with")
						}
					}
					return *env.NewString(str.String())
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "join\\with")
				}
			case env.Block:
				switch s2 := arg1.(type) {
				case env.String:
					var str strings.Builder
					for i, c := range s1.Series.S {
						if i > 0 {
							str.WriteString(s2.Value)
						}
						switch it := c.(type) {
						case env.String:
							str.WriteString(it.Value)
						case env.Integer:
							str.WriteString(strconv.Itoa(int(it.Value)))
						case env.Decimal:
							str.WriteString(it.Print(*ps.Idx))
						default:
							return MakeBuiltinError(ps, "Block series data should be string, integer or decimal.", "join\\with")
						}
					}
					return *env.NewString(str.String())
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "join\\with")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.ListType, env.BlockType}, "join\\with")
			}
		},
	},

	// Tests:
	// equal { split "a,b,c" "," } { "a" "b" "c" }
	// equal { split "hello world" " " } { "hello" "world" }
	// equal { split "one::two::three" "::" } { "one" "two" "three" }
	// equal { split "no-separator" "," } { "no-separator" }
	// equal { split "a1b22c" regex "[0-9]+" } { "a" "b" "c" }
	// equal { split "a,b;c" regex "[,;]" } { "a" "b" "c" }
	// equal { split "abc" regex "[0-9]+" } { "abc" }
	// Args:
	// * string: String to split
	// * separator: String that separates values, or a compiled regex Native
	// Returns:
	// * a block of strings resulting from splitting the input string
	"split": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Splits a string into a block of strings using a separator string or a compiled regular expression.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				switch sepa := arg1.(type) {
				case env.String:
					spl := strings.Split(str.Value, sepa.Value) // util.StringToFieldsWithQuoted(str.Value, sepa.Value, quote.Value)
					spl2 := make([]env.Object, len(spl))
					for i, val := range spl {
						spl2[i] = *env.NewString(val)
					}
					return *env.NewBlock(*env.NewTSeries(spl2))
				case env.Native:
					re, ok := asRegexp(sepa)
					if !ok {
						return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "split")
					}
					spl := re.Split(str.Value, -1)
					spl2 := make([]env.Object, len(spl))
					for i, val := range spl {
						spl2[i] = *env.NewString(val)
					}
					return *env.NewBlock(*env.NewTSeries(spl2))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, "split")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "split")
			}
		},
	},

	// Tests:
	// equal { "a\nb\rc\r\n\n" |lines } { "a" "b" "c" "" "" }
	// equal { "" |lines } { "" }
	// Args:
	// * string: String to split into lines
	// Returns:
	// * a block of strings, including empty lines
	"lines": {
		Effect: env.EffNone,
		Argsn:  1,
		Pure:   true,
		Doc:    "Splits a string on LF, CR, or CRLF into a block of strings, preserving empty lines.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			str, ok := arg0.(env.String)
			if !ok {
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "lines")
			}
			text := strings.ReplaceAll(str.Value, "\r\n", "\n")
			parts := strings.Split(strings.ReplaceAll(text, "\r", "\n"), "\n")
			result := make([]env.Object, len(parts))
			for i, part := range parts {
				result[i] = *env.NewString(part)
			}
			return *env.NewBlock(*env.NewTSeries(result))
		},
	},

	// Tests:
	// equal { split\quoted "`a,b`,c,d" "," "`" } { "`a,b`" "c" "d" }
	// equal { split\quoted "'hello, world',foo,bar" "," "'" } { "'hello, world'" "foo" "bar" }
	// Args:
	// * string: String to split
	// * separator: String that separates values
	// * quote: String that marks quoted sections that should not be split
	// Returns:
	// * a block of strings resulting from splitting the input string, preserving quoted sections
	"split\\quoted": { // **
		Effect: env.EffNone,
		Argsn:  3,
		Pure:   true,
		Doc:    "Splits a string into a block of strings using a separator, while respecting quoted sections that should remain intact.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				switch sepa := arg1.(type) {
				case env.String:
					switch quote := arg2.(type) {
					case env.String:
						return util.StringToFieldsWithQuoted(str.Value, sepa.Value, quote.Value)
					default:
						return MakeArgError(ps, 3, []env.Type{env.StringType}, "split\\quoted")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "split\\quoted")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "split\\quoted")
			}
		},
	},

	// Tests:
	// equal { split\many "192.0.0.1" "." } { "192" "0" "0" "1" }
	// equal { split\many "abcd..e.q|bar" ".|" } { "abcd" "e" "q" "bar" }
	// equal { split\many "a;b,c:d" ";,:" } { "a" "b" "c" "d" }
	// Args:
	// * string: String to split
	// * separators: String containing all characters that should be treated as separators
	// Returns:
	// * a block of strings resulting from splitting the input string at any of the separator characters
	"split\\many": {
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Splits a string into a block of strings using any character in the separators string as a delimiter.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				switch sepa := arg1.(type) {
				case env.String:
					spl := util.SplitMulti(str.Value, sepa.Value) // util.StringToFieldsWithQuoted(str.Value, sepa.Value, quote.Value)
					spl2 := make([]env.Object, len(spl))
					for i, val := range spl {
						spl2[i] = *env.NewString(val)
					}
					return *env.NewBlock(*env.NewTSeries(spl2))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "split\\many")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "split\\many")
			}
		},
	},

	// Tests:
	// equal { split\every "abcdefg" 3 } { "abc" "def" "g" }
	// equal { split\every "abcdefg" 2 } { "ab" "cd" "ef" "g" }
	// equal { split\every "abcdef" 2 } { "ab" "cd" "ef" }
	// equal { split\every { 1 2 3 4 5 } 2 } { { 1 2 } { 3 4 } { 5 } }
	// Args:
	// * collection: String or block to split
	// * size: Number of elements in each chunk
	// Returns:
	// * a block of strings or blocks, each containing at most 'size' elements
	"split\\every": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Splits a string or block into chunks of the specified size, with any remaining elements in the last chunk.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch str := arg0.(type) {
			case env.String:
				switch sepa := arg1.(type) {
				case env.Integer:
					if sepa.Value <= 0 || sepa.Value > int64(^uint(0)>>1) {
						return MakeBuiltinError(ps, "Chunk size must be a positive, representable integer.", "split\\every")
					}
					spl := util.SplitEveryString(str.Value, int(sepa.Value))
					spl2 := make([]env.Object, len(spl))
					for i, val := range spl {
						spl2[i] = *env.NewString(val)
					}
					return *env.NewBlock(*env.NewTSeries(spl2))
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "split\\every")
				}
			case env.Block:
				switch sepa := arg1.(type) {
				case env.Integer:
					if sepa.Value <= 0 || sepa.Value > int64(^uint(0)>>1) {
						return MakeBuiltinError(ps, "Chunk size must be a positive, representable integer.", "split\\every")
					}
					spl := util.SplitEveryList(str.Series.S, int(sepa.Value))
					spl2 := make([]env.Object, len(spl))
					for i, val := range spl {
						spl2[i] = *env.NewBlock(*env.NewTSeries(val))
					}
					return *env.NewBlock(*env.NewTSeries(spl2))
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "split\\every")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType}, "split\\every")
			}
		},
	},

	//
	// ##### URL Encoding ##### "Encoding and decoding URL components and query strings."
	//
	// Tests:
	// equal { url-encode { name: "John Doe" city: "New York" } |contains "city=New+York" } true
	// equal { url-encode { } } ""
	// equal { url-encode { q: "hello world" } } "q=hello+world"
	// equal { url-encode { a: "foo" b: "bar" } |contains "a=foo" } true
	// equal { url-encode { a: "foo" b: "bar" } |contains "b=bar" } true
	// equal { url-encode { "my-key" "val" } |contains "my-key=val" } true
	// equal { x: "hello" url-encode { q: x } } "q=hello"
	// error { url-encode "not-a-block" }
	// Args:
	// * params: Block of name: value pairs where names are set-words or strings and values are strings, integers, decimals, or words (evaluated from context)
	// Returns:
	// * URL query string with pairs joined with '&', all special characters percent-encoded (no leading '?')
	"url-encode": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Encodes a block of name: value pairs as a URL query string (e.g. name=John+Doe&city=New+York), percent-encoding all special characters. Keys can be set-words (name:) or strings (\"name\"), values can be strings, integers, decimals, or words (looked up in context).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch blk := arg0.(type) {
			case env.Block:
				params := url.Values{}
				series := blk.Series.S
				i := 0
				for i < len(series) {
					obj := series[i]
					// resolve the key name - accept set-words (name:) or plain strings ("name")
					var name string
					switch sw := obj.(type) {
					case env.Setword:
						name = ps.Idx.GetWord(sw.Index)
					case env.String:
						name = sw.Value
					default:
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "url-encode block keys must be set-words or strings, got: "+obj.Inspect(*ps.Idx), "url-encode")
					}
					i++
					if i >= len(series) {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Missing value for key '"+name+"' in url-encode block.", "url-encode")
					}
					// resolve the value - if it is a word, look it up in the context
					valObj := series[i]
					if word, isWord := valObj.(env.Word); isWord {
						resolved, found := ps.Ctx.Get(word.Index)
						if !found {
							ps.FailureFlag = true
							return MakeBuiltinError(ps, "url-encode: word '"+ps.Idx.GetWord(word.Index)+"' not found in context.", "url-encode")
						}
						valObj = resolved
					}
					// accept strings, integers and decimals as values
					switch val := valObj.(type) {
					case env.String:
						params.Add(name, val.Value)
					case env.Integer:
						params.Add(name, strconv.FormatInt(val.Value, 10))
					case env.Decimal:
						params.Add(name, strconv.FormatFloat(val.Value, 'f', -1, 64))
					default:
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "url-encode values must be string, integer or decimal, got: "+valObj.Inspect(*ps.Idx), "url-encode")
					}
					i++
				}
				if len(params) == 0 {
					return *env.NewString("")
				}
				return *env.NewString(params.Encode())
			default:
				ps.FailureFlag = true
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "url-encode")
			}
		},
	},
}
