package evaldo

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"time"

	"github.com/refaktor/rye/env"
	// JM 20230825	"github.com/refaktor/rye/term"
)

// Divide before truncating decimal operands, and validate before converting to int64.
func truncatedDivision(ps *env.ProgramState, dividend, divisor float64) env.Object {
	if divisor == 0 {
		return MakeBuiltinError(ps, "Can't divide by Zero.", "_//")
	}
	if math.IsNaN(dividend) || math.IsInf(dividend, 0) || math.IsNaN(divisor) || math.IsInf(divisor, 0) {
		return MakeBuiltinError(ps, "Integer division requires finite operands.", "_//")
	}
	quotient := math.Trunc(dividend / divisor)
	// The upper limit is exclusive: float64(MaxInt64) rounds to 2^63.
	if math.IsNaN(quotient) || quotient < -0x1p63 || quotient >= 0x1p63 {
		return MakeBuiltinError(ps, "Integer division result is out of range.", "_//")
	}
	return *env.NewInteger(int64(quotient))
}

type conversionUnit struct {
	family string
	scale  float64
}

var conversionUnits = map[string]conversionUnit{
	"b": {"data", 1}, "kb": {"data", 1e3}, "mb": {"data", 1e6},
	"gb": {"data", 1e9}, "tb": {"data", 1e12},
	"kib": {"data", 1 << 10}, "mib": {"data", 1 << 20},
	"gib": {"data", 1 << 30}, "tib": {"data", 1 << 40},
	"mm": {"length", 1e-3}, "cm": {"length", 1e-2},
	"m": {"length", 1}, "km": {"length", 1e3},
	"ms": {"time", 1e-3}, "sec": {"time", 1}, "min": {"time", 60},
	"hr": {"time", 3600}, "day": {"time", 86400}, "week": {"time", 604800},
	"unit": {"scale", 1}, "kilo": {"scale", 1e3}, "mega": {"scale", 1e6},
	"giga": {"scale", 1e9}, "tera": {"scale", 1e12}, "milli": {"scale", 1e-3},
	"micro": {"scale", 1e-6}, "nano": {"scale", 1e-9}, "pico": {"scale", 1e-12},
}

var conversionUnitLabels = map[string]string{
	"b": "B", "kb": "kB", "mb": "MB", "gb": "GB", "tb": "TB",
	"kib": "KiB", "mib": "MiB", "gib": "GiB", "tib": "TiB",
	"sec": "s", "hr": "h",
}

func convertUnit(format bool) func(*env.ProgramState, env.Object, env.Object, env.Object, env.Object, env.Object) env.Object {
	name := "convert\\unit"
	if format {
		name += "\\format"
	}
	return func(ps *env.ProgramState, arg0, arg1, arg2, _, _ env.Object) env.Object {
		var value float64
		switch n := arg0.(type) {
		case env.Integer:
			value = float64(n.Value)
		case env.Decimal:
			value = n.Value
		default:
			return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, name)
		}
		from, ok := arg1.(env.Word)
		if !ok {
			return MakeArgError(ps, 2, []env.Type{env.WordType}, name)
		}
		to, ok := arg2.(env.Word)
		if !ok {
			return MakeArgError(ps, 3, []env.Type{env.WordType}, name)
		}
		fromName, toName := ps.Idx.GetWord(from.Index), ps.Idx.GetWord(to.Index)
		src, ok := conversionUnits[fromName]
		if !ok {
			return MakeBuiltinError(ps, "Unknown source unit: "+fromName, name)
		}
		dst, ok := conversionUnits[toName]
		if !ok {
			return MakeBuiltinError(ps, "Unknown destination unit: "+toName, name)
		}
		if src.family != dst.family {
			return MakeBuiltinError(ps, "Cannot convert between "+fromName+" and "+toName+".", name)
		}
		value *= src.scale / dst.scale
		if !format {
			return *env.NewDecimal(value)
		}
		label, ok := conversionUnitLabels[toName]
		if !ok {
			label = toName
		}
		return *env.NewString(fmt.Sprintf("%.2f %s", value, label))
	}
}

var builtins_numbers = map[string]*env.Builtin{
	// Tests:
	// equal { 100000 .convert\unit 'b 'kb } 100.0
	// equal { 1536 .convert\unit 'b 'kib } 1.5
	// equal { 2500 .convert\unit 'm 'km } 2.5
	// equal { 90 .convert\unit 'min 'hr } 1.5
	// equal { 100000 .convert\unit 'unit 'kilo } 100.0
	// Args:
	// * value: Integer or decimal amount.
	// * from: Source unit word.
	// * to: Destination unit word in the same family.
	// Returns:
	// * the converted amount as a decimal.
	"convert\\unit": {
		Effect: env.EffNone,
		Argsn:  3,
		Pure:   true,
		Doc:    "Converts between data (b, kb, mb, gb, tb, kib, mib, gib, tib), length (mm, cm, m, km), time (ms, sec, min, hr, day, week), or generic metric scales (unit, kilo, mega, giga, tera, milli, micro, nano, pico). Returns a decimal. Data units are bytes; kb is 1000 bytes and kib is 1024 bytes.",
		Fn:     convertUnit(false),
	},

	// Tests:
	// equal { 100000 .convert\unit\format 'b 'kb } "100.00 kB"
	// equal { 90 .convert\unit\format 'min 'hr } "1.50 h"
	// Args:
	// * value: Integer or decimal amount.
	// * from: Source unit word.
	// * to: Destination unit word in the same family.
	// Returns:
	// * the converted value formatted to two decimal places followed by the destination unit label.
	"convert\\unit\\format": {
		Effect: env.EffNone,
		Argsn:  3,
		Pure:   true,
		Doc:    "Converts units like convert\\unit and returns a string with two decimal places and the destination unit label.",
		Fn:     convertUnit(true),
	},

	// ##### Numbers ##### "Integer arithmetic, sign checks, random numbers, and numeric predicates."

	// Tests:
	// equal { inc 123 } 124
	// equal { inc 0 } 1
	// equal { inc -5 } -4
	// error { inc "123" }
	// Args:
	// * value: Integer to increment
	// Returns:
	// * integer value incremented by 1
	"inc": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Increments an integer value by 1.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				return *env.NewInteger(1 + arg.Value)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "inc")
			}
		},
	},

	// Tests:
	// equal { dec 124 } 123
	// equal { dec 1 } 0
	// equal { dec -4 } -5
	// error { dec "123" }
	// Args:
	// * value: Integer to decrement
	// Returns:
	// * integer value decremented by 1
	"dec": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Decrements an integer value by 1.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				return *env.NewInteger(arg.Value - 1)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "dec")
			}
		},
	},

	// Tests:
	// equal { negate 123 } -123
	// equal { negate -123 } 123
	// equal { negate 0 } 0
	// equal { negate 5.5 } -5.5
	// equal { negate -2.3 } 2.3
	// error { negate "123" }
	// Args:
	// * value: Number (integer, decimal, or complex) to negate
	// Returns:
	// * negated number of the same type
	"negate": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Negates a number by multiplying it by -1, works with integers, decimals, and complex numbers.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				return *env.NewInteger(-arg.Value)
			case env.Decimal:
				return *env.NewDecimal(-arg.Value)
			case env.Complex:
				return *env.NewComplex(-arg.Value)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "negate")
			}
		},
	},

	// Tests:
	// equal { invert 2 } 0.5
	// equal { invert 4 } 0.25
	// equal { invert 0.5 } 2.0
	// equal { invert -2 } -0.5
	// equal { invert 1 } 1.0
	// error { invert 0 }
	// error { invert "123" }
	// Args:
	// * value: Number (integer, decimal, or complex) to invert (must not be zero)
	// Returns:
	// * reciprocal (1/value) as decimal or complex number
	"invert": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Calculates the reciprocal (1/x) of a number, works with integers, decimals, and complex numbers.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				if arg.Value == 0 {
					ps.FailureFlag = true
					return MakeBuiltinError(ps, "Can't invert zero.", "invert")
				}
				return *env.NewDecimal(1.0 / float64(arg.Value))
			case env.Decimal:
				if arg.Value == 0.0 {
					ps.FailureFlag = true
					return MakeBuiltinError(ps, "Can't invert zero.", "invert")
				}
				return *env.NewDecimal(1.0 / arg.Value)
			case env.Complex:
				if arg.Value == complex(0, 0) {
					ps.FailureFlag = true
					return MakeBuiltinError(ps, "Can't invert zero complex number.", "invert")
				}
				return *env.NewComplex(complex(1.0, 0.0) / arg.Value)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "invert")
			}
		},
	},

	// Tests:
	// equal { is-positive 123 } true
	// equal { is-positive -123 } false
	// equal { is-positive 0 } false
	// equal { is-positive 5.5 } true
	// error { is-positive "123" }
	// Args:
	// * value: Integer or decimal to check
	// Returns:
	// * boolean true if the value is positive, false otherwise
	"is-positive": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Checks if a number is positive (greater than zero).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				if arg.Value > 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			case env.Decimal:
				if arg.Value > 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "is-positive")
			}
		},
	},

	// Tests:
	// equal { sign 123 } 1
	// equal { sign -123 } -1
	// equal { sign 0 } 0
	// equal { sign 5.5 } 1
	// equal { sign -0.5 } -1
	// error { sign "123" }
	// Args:
	// * value: Integer or decimal to check
	// Returns:
	// * integer sign of the value (-1 for negative, 0 for zero, 1 for positive)
	"sign": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the sign of a number as -1, 0, or 1.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				if arg.Value > 0 {
					return *env.NewInteger(1)
				} else if arg.Value == 0 {
					return *env.NewInteger(0)
				} else {
					return *env.NewInteger(-1)
				}
			case env.Decimal:
				if arg.Value > 0 {
					return *env.NewInteger(1)
				} else if arg.Value == 0.0 {
					return *env.NewInteger(0)
				} else {
					return *env.NewInteger(-1)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "sign")
			}
		},
	},

	// Tests:
	// equal { is-zero 0 } true
	// equal { is-zero 123 } false
	// equal { is-zero 0.0 } true
	// error { is-zero "123" }
	// Args:
	// * value: Integer or decimal to check
	// Returns:
	// * boolean true if the value is zero, false otherwise
	"is-zero": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Checks if a number is exactly zero.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch arg := arg0.(type) {
			case env.Integer:
				if arg.Value == 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			case env.Decimal:
				if arg.Value == 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "is-zero")
			}
		},
	},

	// Tests:
	// equal { 10 .is-multiple-of 2 } true
	// equal { 10 .is-multiple-of 3 } false
	// equal { 15 .is-multiple-of 5 } true
	// equal { 0 .is-multiple-of 5 } true
	// Args:
	// * value: Integer to check
	// * divisor: Integer divisor to check against
	// Returns:
	// * boolean true if value is divisible by divisor with no remainder, false otherwise
	"is-multiple-of": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks if the first integer is evenly divisible by the second integer.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					if a.Value%b.Value == 0 {
						return *env.NewBoolean(true)
					} else {
						return *env.NewBoolean(false)
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "multiple-of")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "multiple-of")
			}
		},
	},
	// Tests:
	// equal { 3 .is-odd } true
	// equal { 2 .is-odd } false
	// equal { 0 .is-odd } false
	// equal { -5 .is-odd } true
	// Args:
	// * value: Integer to check
	// Returns:
	// * boolean true if the value is odd, false if even
	"is-odd": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Checks if an integer is odd (not divisible by 2).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				if a.Value%2 != 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "is-odd")
			}
		},
	},
	// Tests:
	// equal { 3 .is-even } false
	// equal { 2 .is-even } true
	// equal { 0 .is-even } true
	// equal { -4 .is-even } true
	// Args:
	// * value: Integer to check
	// Returns:
	// * boolean true if the value is even, false if odd
	"is-even": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Checks if an integer is even (divisible by 2).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				if a.Value%2 == 0 {
					return *env.NewBoolean(true)
				} else {
					return *env.NewBoolean(false)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "is-even")
			}
		},
	},

	// Tests:
	// equal { 5 .is-between 1 10 } true
	// equal { 1 .is-between 1 10 } true
	// equal { 10 .is-between 1 10 } true
	// equal { 0 .is-between 1 10 } false
	// equal { 11 .is-between 1 10 } false
	// equal { 5.5 .is-between 1.0 10.0 } true
	// equal { 5 .is-between 5.5 10.5 } false
	// error { "x" .is-between 1 10 }
	// Args:
	// * value: Integer or decimal value to check
	// * min: Integer or decimal lower bound (inclusive)
	// * max: Integer or decimal upper bound (inclusive)
	// Returns:
	// * boolean true if min <= value <= max, false otherwise
	"is-between": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Checks if a number is within an inclusive range [min, max].",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			toNum := func(o env.Object) (float64, bool) {
				switch v := o.(type) {
				case env.Integer:
					return float64(v.Value), true
				case env.Decimal:
					return v.Value, true
				default:
					return 0, false
				}
			}
			val, ok1 := toNum(arg0)
			min, ok2 := toNum(arg1)
			max, ok3 := toNum(arg2)
			if !ok1 || !ok2 || !ok3 {
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "is-between")
			}
			return *env.NewBoolean(val >= min && val <= max)
		},
	},

	// Tests:
	// equal { 4 .mod 2 } 0
	// equal { 5 .mod 2 } 1
	// equal { 5 .mod 3 } 2
	// equal { -5 .mod 3 } -2
	// error { 4 .mod 0 }
	// Args:
	// * value: Integer dividend
	// * divisor: Integer divisor
	// Returns:
	// * integer remainder after division
	"mod": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Calculates the modulo (remainder) when dividing the first integer by the second.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "mod")
					}
					return *env.NewInteger(a.Value % b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "mod")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "mod")
			}
		},
	},

	// Tests:
	// equal { random\integer 2 |type? } 'integer
	// equal { random\integer 1 |< 2 } true
	// equal { random\integer 100 | >= 0 } true
	// Args:
	// * max: Upper bound (exclusive) for the random number
	// Returns:
	// * random integer in the range [0, max)
	"random\\integer": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Generates a cryptographically secure random integer between 0 (inclusive) and the specified maximum (exclusive).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Integer:
				if arg.Value <= 0 {
					return MakeBuiltinError(ps, "Upper bound must be positive.", "random\\integer")
				}
				val, err := rand.Int(rand.Reader, big.NewInt(arg.Value))
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "random-integer")
				}
				return *env.NewInteger(val.Int64())
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "random-integer")
			}
		},
	},

	// Tests:
	// equal { random\decimal 2.0 |type? } 'decimal
	// equal { random\decimal 1.0 |< 1.0 } true
	// equal { random\decimal 100.0 | >= 0.0 } true
	// Args:
	// * max: Upper bound (exclusive) for the random number
	// Returns:
	// * random decimal in the range [0.0, max)
	"random\\decimal": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Generates a cryptographically secure random decimal between 0.0 (inclusive) and the specified maximum (exclusive).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Decimal:
				if arg.Value <= 0 || math.IsNaN(arg.Value) || math.IsInf(arg.Value, 0) {
					return MakeBuiltinError(ps, "Upper bound must be positive and finite.", "random\\decimal")
				}
				// Generate a random integer in a large range to get good precision
				maxInt := int64(1000000000000) // 10^12 for good precision
				val, err := rand.Int(rand.Reader, big.NewInt(maxInt))
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "random-decimal")
				}
				// Convert to float64 in range [0, 1) and scale by max
				randomFloat := float64(val.Int64()) / float64(maxInt)
				value := randomFloat * arg.Value
				// Rounding at subnormal bounds can otherwise produce the exclusive upper bound.
				if value >= arg.Value {
					value = math.Nextafter(arg.Value, 0)
				}
				return *env.NewDecimal(value)
			case env.Integer:
				if arg.Value <= 0 {
					return MakeBuiltinError(ps, "Upper bound must be positive.", "random\\decimal")
				}
				// Allow integer input, convert to decimal
				maxInt := int64(1000000000000) // 10^12 for good precision
				val, err := rand.Int(rand.Reader, big.NewInt(maxInt))
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "random-decimal")
				}
				// Convert to float64 in range [0, 1) and scale by max
				randomFloat := float64(val.Int64()) / float64(maxInt)
				return *env.NewDecimal(randomFloat * float64(arg.Value))
			default:
				return MakeArgError(ps, 1, []env.Type{env.DecimalType, env.IntegerType}, "random-decimal")
			}
		},
	},

	// Tests:
	// equal { a:: 123 inc! 'a a } 124
	// equal { counter:: 0 inc! 'counter counter } 1
	// error { inc! 123 }
	// Args:
	// * word: Word referring to an integer value to increment
	// Returns:
	// * the new incremented integer value
	"inc!": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Increments an integer value stored in a variable (word) by 1 and updates the variable in-place.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Word:
				intval, found, ctx := ps.Ctx.Get2(arg.Index)
				if found {
					switch iintval := intval.(type) {
					case env.Integer:

						// Attempt to modify the word
						ret := *env.NewInteger(1 + iintval.Value)

						if ok := ctx.Mod(arg.Index, ret); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(arg.Index) + "', use 'var' or mod-word for a variable")
						}

						return ret

					default:
						return MakeBuiltinError(ps, "Value in word is not integer.", "inc!")
					}
				}
				return MakeBuiltinError(ps, "Word not found in context.", "inc!")

			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "inc!")
			}
		},
	},

	// Tests:
	// equal { a:: 123 dec! 'a a } 122
	// equal { counter:: 1 dec! 'counter counter } 0
	// error { dec! 123 }
	// Args:
	// * word: Word referring to an integer value to decrement
	// Returns:
	// * the new decremented integer value
	"dec!": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Decrements an integer value stored in a variable (word) by 1 and updates the variable in-place.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Word:
				intval, found, ctx := ps.Ctx.Get2(arg.Index)
				if found {
					switch iintval := intval.(type) {
					case env.Integer:
						// Attempt to modify the word
						ret := *env.NewInteger(iintval.Value - 1)

						if ok := ctx.Mod(arg.Index, ret); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(arg.Index) + "', use 'var' or mod-word for a variable")
						}

						return ret
					default:
						return MakeBuiltinError(ps, "Value in word is not integer.", "decr!")
					}
				}
				return MakeBuiltinError(ps, "Word not found in context.", "decr!")

			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "decr!")
			}
		},
	},

	// Tests:
	// equal { 4 . .type? } 'integer
	// equal { "hello" . .type? } 'string
	// equal { map { 12 2 } { . } } { 12 2 }
	// Args:
	// * value: Any value to pass through
	// Returns:
	// * the input value (identity opword)
	"_.": { // ***
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Identity opword: returns its input unchanged. Useful for passing an injected value through, e.g. map { 12 2 } { . }.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return arg0
		},
	},

	// Tests:
	// equal { 1 + 1 } 2
	// equal { 3 + 4 } 7
	// equal { 5.6 + 7.8 } 13.400000
	// equal { 2 + 3.5 } 5.5
	// equal { vector [ 1 2 3 ] |+ vector [ 4 5 6 ] |block } { 5.0 7.0 9.0 }
	// Args:
	// * value1: First value (integer, decimal, complex, time, vector)
	// * value2: Second value to add (integer, decimal, complex, duration, vector)
	// Returns:
	// * result of adding values, type depends on input types
	"_+": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Adds two numerical values. Accepts Integer, Decimal, Complex, Time and Vector.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Integer:
				switch s2 := arg1.(type) {
				case env.Integer:
					return *env.NewInteger(s1.Value + s2.Value)
				case env.Decimal:
					return *env.NewDecimal(float64(s1.Value) + s2.Value)
				case env.Complex:
					return *env.NewComplex(complex(float64(s1.Value), 0) + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_+")
				}
			case env.Decimal:
				switch s2 := arg1.(type) {
				case env.Integer:
					return *env.NewDecimal(s1.Value + float64(s2.Value))
				case env.Decimal:
					return *env.NewDecimal(s1.Value + s2.Value)
				case env.Complex:
					return *env.NewComplex(complex(s1.Value, 0) + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_+")
				}
			case env.Complex:
				switch s2 := arg1.(type) {
				case env.Integer:
					return *env.NewComplex(s1.Value + complex(float64(s2.Value), 0))
				case env.Decimal:
					return *env.NewComplex(s1.Value + complex(s2.Value, 0))
				case env.Complex:
					return *env.NewComplex(s1.Value + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_+")
				}
			case env.Time:
				switch b2 := arg1.(type) {
				case env.Integer:
					v := s1.Value.Add(time.Duration(b2.Value * 1000000))
					return *env.NewTime(v)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "_+")
				}
			case env.Vector:
				switch v2 := arg1.(type) {
				case env.Vector:
					if len(s1.Value) != len(v2.Value) {
						return MakeBuiltinError(ps, "Vectors must have the same length", "_+")
					}
					result := make([]float64, len(s1.Value))
					for i := 0; i < len(s1.Value); i++ {
						result[i] = s1.Value[i] + v2.Value[i]
					}
					return *env.NewVector(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.VectorType}, "_+")
				}
			case env.Matrix:
				switch m2 := arg1.(type) {
				case env.Matrix:
					if s1.Rows != m2.Rows || s1.Cols != m2.Cols {
						return MakeBuiltinError(ps, "Matrix dimensions must match", "_+")
					}
					result := make([]float64, len(s1.Data))
					for i := range s1.Data {
						result[i] = s1.Data[i] + m2.Data[i]
					}
					return *env.NewMatrixWithData(s1.Rows, s1.Cols, result)
				case env.Decimal:
					// Matrix + scalar: add scalar to each element
					result := make([]float64, len(s1.Data))
					for i := range s1.Data {
						result[i] = s1.Data[i] + m2.Value
					}
					return *env.NewMatrixWithData(s1.Rows, s1.Cols, result)
				case env.Integer:
					// Matrix + scalar: add scalar to each element
					result := make([]float64, len(s1.Data))
					scalar := float64(m2.Value)
					for i := range s1.Data {
						result[i] = s1.Data[i] + scalar
					}
					return *env.NewMatrixWithData(s1.Rows, s1.Cols, result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.MatrixType, env.DecimalType, env.IntegerType}, "_+")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType, env.TimeType, env.VectorType, env.MatrixType}, "_+")
			}
		},
	},

	// Tests:
	// equal { 2 - 1 } 1
	// equal { 5 - 6 } -1
	// equal { 5.5 - 2.2 } 3.3
	// equal { 5 - 2.5 } 2.5
	// equal { vector [ 5 7 9 ] |- vector [ 4 5 6 ] |block } { 1.0 2.0 3.0 }
	// Args:
	// * value1: First number (integer, decimal, or vector)
	// * value2: Second number to subtract from the first
	// Returns:
	// * result of subtracting value2 from value1
	"_-": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Subtracts the second number from the first, working with integers, decimals, complex numbers, and vectors.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewInteger(a.Value - b.Value)
				case env.Decimal:
					return *env.NewDecimal(float64(a.Value) - b.Value)
				case env.Complex:
					return *env.NewComplex(complex(float64(a.Value), 0) - b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_-")
				}
			case env.Decimal:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewDecimal(a.Value - float64(b.Value))
				case env.Decimal:
					return *env.NewDecimal(a.Value - b.Value)
				case env.Complex:
					return *env.NewComplex(complex(a.Value, 0) - b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_-")
				}
			case env.Complex:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewComplex(a.Value - complex(float64(b.Value), 0))
				case env.Decimal:
					return *env.NewComplex(a.Value - complex(b.Value, 0))
				case env.Complex:
					return *env.NewComplex(a.Value - b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_-")
				}
			case env.Time:
				switch b2 := arg1.(type) {
				case env.Integer:
					v := a.Value.Add(time.Duration(-1000000 * b2.Value))
					return *env.NewTime(v)
				case env.Time:
					v1 := a.Value.Sub(b2.Value)
					return *env.NewInteger(int64(v1) / 1000000)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.TimeType}, "_-")
				}
			case env.Vector:
				switch v2 := arg1.(type) {
				case env.Vector:
					if len(a.Value) != len(v2.Value) {
						return MakeBuiltinError(ps, "Vectors must have the same length", "_-")
					}
					result := make([]float64, len(a.Value))
					for i := 0; i < len(a.Value); i++ {
						result[i] = a.Value[i] - v2.Value[i]
					}
					return *env.NewVector(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.VectorType}, "_-")
				}
			case env.Matrix:
				switch m2 := arg1.(type) {
				case env.Matrix:
					if a.Rows != m2.Rows || a.Cols != m2.Cols {
						return MakeBuiltinError(ps, "Matrix dimensions must match", "_-")
					}
					result := make([]float64, len(a.Data))
					for i := range a.Data {
						result[i] = a.Data[i] - m2.Data[i]
					}
					return *env.NewMatrixWithData(a.Rows, a.Cols, result)
				case env.Decimal:
					// Matrix - scalar: subtract scalar from each element
					result := make([]float64, len(a.Data))
					for i := range a.Data {
						result[i] = a.Data[i] - m2.Value
					}
					return *env.NewMatrixWithData(a.Rows, a.Cols, result)
				case env.Integer:
					// Matrix - scalar: subtract scalar from each element
					result := make([]float64, len(a.Data))
					scalar := float64(m2.Value)
					for i := range a.Data {
						result[i] = a.Data[i] - scalar
					}
					return *env.NewMatrixWithData(a.Rows, a.Cols, result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.MatrixType, env.DecimalType, env.IntegerType}, "_-")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType, env.TimeType, env.VectorType, env.MatrixType}, "_-")
			}
		},
	},

	// Tests:
	// equal { 4 * 2 } 8
	// equal { 2.5 * -2 } -5.0
	// equal { 0 * 5 } 0
	// equal { 1.5 * 2.5 } 3.75
	// equal { vector [ 1 2 3 ] |* 2.0 |block } { 2.0 4.0 6.0 }
	// equal { vector [ 10 20 ] |* 0.5 |block } { 5.0 10.0 }
	// Args:
	// * value1: First number (integer, decimal, or vector)
	// * value2: Second number to multiply by (scalar for vectors)
	// Returns:
	// * product of the two numbers, or scaled vector
	"_*": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Multiplies two numbers, working with integers, decimals, complex numbers, and vectors (scalar multiplication).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewInteger(a.Value * b.Value)
				case env.Decimal:
					return *env.NewDecimal(float64(a.Value) * b.Value)
				case env.Complex:
					return *env.NewComplex(complex(float64(a.Value), 0) * b.Value)
				case env.Vector:
					// Integer * Vector = scaled vector
					result := make([]float64, len(b.Value))
					scalar := float64(a.Value)
					for i := 0; i < len(b.Value); i++ {
						result[i] = b.Value[i] * scalar
					}
					return *env.NewVector(result)
				case env.Matrix:
					// Integer * Matrix = scaled matrix
					result := make([]float64, len(b.Data))
					scalar := float64(a.Value)
					for i := range b.Data {
						result[i] = b.Data[i] * scalar
					}
					return *env.NewMatrixWithData(b.Rows, b.Cols, result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType, env.VectorType, env.MatrixType}, "_*")
				}
			case env.Decimal:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewDecimal(a.Value * float64(b.Value))
				case env.Decimal:
					return *env.NewDecimal(a.Value * b.Value)
				case env.Complex:
					return *env.NewComplex(complex(a.Value, 0) * b.Value)
				case env.Vector:
					// Decimal * Vector = scaled vector
					result := make([]float64, len(b.Value))
					for i := 0; i < len(b.Value); i++ {
						result[i] = b.Value[i] * a.Value
					}
					return *env.NewVector(result)
				case env.Matrix:
					// Decimal * Matrix = scaled matrix
					result := make([]float64, len(b.Data))
					for i := range b.Data {
						result[i] = b.Data[i] * a.Value
					}
					return *env.NewMatrixWithData(b.Rows, b.Cols, result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType, env.VectorType, env.MatrixType}, "_*")
				}
			case env.Complex:
				switch b := arg1.(type) {
				case env.Integer:
					return *env.NewComplex(a.Value * complex(float64(b.Value), 0))
				case env.Decimal:
					return *env.NewComplex(a.Value * complex(b.Value, 0))
				case env.Complex:
					return *env.NewComplex(a.Value * b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_*")
				}
			case env.Vector:
				var scalar float64
				switch s := arg1.(type) {
				case env.Decimal:
					scalar = s.Value
				case env.Integer:
					scalar = float64(s.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.DecimalType, env.IntegerType}, "_*")
				}
				result := make([]float64, len(a.Value))
				for i := 0; i < len(a.Value); i++ {
					result[i] = a.Value[i] * scalar
				}
				return *env.NewVector(result)
			case env.Matrix:
				// Matrix * scalar = scaled matrix
				var scalar float64
				switch s := arg1.(type) {
				case env.Decimal:
					scalar = s.Value
				case env.Integer:
					scalar = float64(s.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.DecimalType, env.IntegerType}, "_*")
				}
				result := make([]float64, len(a.Data))
				for i := range a.Data {
					result[i] = a.Data[i] * scalar
				}
				return *env.NewMatrixWithData(a.Rows, a.Cols, result)
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType, env.VectorType, env.MatrixType}, "_*")
			}
		},
	},

	// Tests:
	// equal { 4 / 2 } 2.000
	// equal { 102.0 / 2.0 } 51.000
	// equal { 5 / 2 } 2.5
	// error { 5 / 0 }
	// Args:
	// * value1: Dividend (integer or decimal)
	// * value2: Divisor (integer or decimal, must not be zero)
	// Returns:
	// * decimal result of dividing value1 by value2
	"_/": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Divides the first number by the second and returns a result, with error checking for division by zero.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewDecimal(float64(a.Value) / float64(b.Value))
				case env.Decimal:
					if b.Value == 0.0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewDecimal(float64(a.Value) / b.Value)
				case env.Complex:
					if b.Value == complex(0, 0) {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero complex number.", "_/")
					}
					return *env.NewComplex(complex(float64(a.Value), 0) / b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_/")
				}
			case env.Decimal:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewDecimal(a.Value / float64(b.Value))
				case env.Decimal:
					if b.Value == 0.0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewDecimal(a.Value / b.Value)
				case env.Complex:
					if b.Value == complex(0, 0) {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero complex number.", "_/")
					}
					return *env.NewComplex(complex(a.Value, 0) / b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_/")
				}
			case env.Complex:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewComplex(a.Value / complex(float64(b.Value), 0))
				case env.Decimal:
					if b.Value == 0.0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_/")
					}
					return *env.NewComplex(a.Value / complex(b.Value, 0))
				case env.Complex:
					if b.Value == complex(0, 0) {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero complex number.", "_/")
					}
					return *env.NewComplex(a.Value / b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_/")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType, env.ComplexType}, "_/")
			}
		},
	},

	// Tests:
	// equal { 5 // 2 } 2
	// equal { 102 // 5 } 20
	// equal { 7.99 // 2 } 3
	// equal { -5 // 2 } -2
	// error { 5 // 0 }
	// Args:
	// * value1: Dividend (integer or decimal)
	// * value2: Divisor (integer or decimal, must not be zero)
	// Returns:
	// * integer result of dividing value1 by value2 (truncated)
	"_//": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Performs integer division, dividing the first number by the second and truncating to an integer result.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_//")
					}
					if a.Value == math.MinInt64 && b.Value == -1 {
						return MakeBuiltinError(ps, "Integer division result is out of range.", "_//")
					}
					return *env.NewInteger(a.Value / b.Value)
				case env.Decimal:
					if b.Value == 0.0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_//")
					}
					return truncatedDivision(ps, float64(a.Value), b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType}, "_//")
				}
			case env.Decimal:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_//")
					}
					return truncatedDivision(ps, a.Value, float64(b.Value))
				case env.Decimal:
					if b.Value == 0.0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_//")
					}
					return truncatedDivision(ps, a.Value, b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType}, "_//")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "_//")
			}
		},
	},

	// Tests:
	// equal { 4 % 2 } 0
	// equal { 5 % 2 } 1
	// equal { 5 % 3 } 2
	// error { 4 % 0 }
	// Args:
	// * value: Integer dividend
	// * divisor: Integer divisor
	// Returns:
	// * integer remainder after division
	"_%": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Alias for mod - calculates the modulo (remainder) when dividing the first integer by the second.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch a := arg0.(type) {
			case env.Integer:
				switch b := arg1.(type) {
				case env.Integer:
					if b.Value == 0 {
						ps.FailureFlag = true
						return MakeBuiltinError(ps, "Can't divide by Zero.", "_%")
					}
					return *env.NewInteger(a.Value % b.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "mod")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "mod")
			}
		},
	},

	// Tests:
	// equal { clamp 5 0 10 } 5
	// equal { clamp -5 0 10 } 0
	// equal { clamp 15 0 10 } 10
	// equal { clamp 5.5 0.0 10.0 } 5.5
	// equal { clamp -2.3 0 10 } 0.0
	// equal { clamp 12.7 0 10 } 10.0
	// error { clamp "5" 0 10 }
	// Args:
	// * value: Number (integer or decimal) to clamp
	// * min: Minimum value (integer or decimal)
	// * max: Maximum value (integer or decimal)
	// Returns:
	// * clamped number, ensuring value is between min and max (inclusive)
	"clamp": { // ***
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Clamps a number between a minimum and maximum value, ensuring the result stays within the specified bounds.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// Handle different combinations of Integer and Decimal for all three arguments
			switch val := arg0.(type) {
			case env.Integer:
				switch minVal := arg1.(type) {
				case env.Integer:
					switch maxVal := arg2.(type) {
					case env.Integer:
						// All integers
						result := val.Value
						if result < minVal.Value {
							result = minVal.Value
						}
						if result > maxVal.Value {
							result = maxVal.Value
						}
						return *env.NewInteger(result)
					case env.Decimal:
						// Integer, Integer, Decimal -> Decimal result
						result := float64(val.Value)
						minFloat := float64(minVal.Value)
						maxFloat := maxVal.Value
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
					}
				case env.Decimal:
					switch maxVal := arg2.(type) {
					case env.Integer:
						// Integer, Decimal, Integer -> Decimal result
						result := float64(val.Value)
						minFloat := minVal.Value
						maxFloat := float64(maxVal.Value)
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					case env.Decimal:
						// Integer, Decimal, Decimal -> Decimal result
						result := float64(val.Value)
						minFloat := minVal.Value
						maxFloat := maxVal.Value
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
				}
			case env.Decimal:
				switch minVal := arg1.(type) {
				case env.Integer:
					switch maxVal := arg2.(type) {
					case env.Integer:
						// Decimal, Integer, Integer -> Decimal result
						result := val.Value
						minFloat := float64(minVal.Value)
						maxFloat := float64(maxVal.Value)
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					case env.Decimal:
						// Decimal, Integer, Decimal -> Decimal result
						result := val.Value
						minFloat := float64(minVal.Value)
						maxFloat := maxVal.Value
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
					}
				case env.Decimal:
					switch maxVal := arg2.(type) {
					case env.Integer:
						// Decimal, Decimal, Integer -> Decimal result
						result := val.Value
						minFloat := minVal.Value
						maxFloat := float64(maxVal.Value)
						if result < minFloat {
							result = minFloat
						}
						if result > maxFloat {
							result = maxFloat
						}
						return *env.NewDecimal(result)
					case env.Decimal:
						// All decimals
						result := val.Value
						if result < minVal.Value {
							result = minVal.Value
						}
						if result > maxVal.Value {
							result = maxVal.Value
						}
						return *env.NewDecimal(result)
					default:
						return MakeArgError(ps, 3, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.DecimalType}, "clamp")
			}
		},
	},
	// Tests:
	// equal { 5 = 5 } true
	// equal { 5 = 4 } false
	// equal { "abc" = "abc" } true
	// equal { { 1 2 } = { 1 2 } } true
	// equal { { 1 2 } = { 2 1 } } false
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if values are equal, false otherwise
	"_=": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares two values for equality, returning 1 if equal or 0 if not equal.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Equal(arg1) {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal { 5 != 5 } false
	// equal { 5 != 4 } true
	// equal { "abc" != "abc" } false
	// equal { "abc" != "def" } true
	// equal { { 1 2 } != { 1 2 } } false
	// equal { { 1 2 } != { 2 1 } } true
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if values are not equal, false otherwise
	"_!=": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares two values for inequality, returning true if not equal or false if equal.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Equal(arg1) {
				return *env.NewBoolean(false)
			} else {
				return *env.NewBoolean(true)
			}
		},
	},

	// Tests:
	// equal { 6 > 5 } true
	// equal { 5 > 5 } false
	// equal { 4 > 5 } false
	// equal { 5.5 > 5 } true
	// equal { "b" > "a" } true
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if value1 is greater than value2, false otherwise
	"_>": { // ***
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares if the first value is greater than the second value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if greaterThanNew(arg0, arg1) {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal { 5 >= 6 } false
	// equal { 5 >= 5 } true
	// equal { 6.0 >= 5 } true
	// equal { 4 >= 5 } false
	// equal { "b" >= "a" } true
	// equal { "a" >= "a" } true
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if value1 is greater than or equal to value2, false otherwise
	"_>=": { // * *
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares if the first value is greater than or equal to the second value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Equal(arg1) || greaterThanNew(arg0, arg1) {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal { 5 < 6 } true
	// equal { 5 < 5 } false
	// equal { 6 < 5 } false
	// equal { 4.5 < 5 } true
	// equal { "a" < "b" } true
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if value1 is less than value2, false otherwise
	"_<": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares if the first value is less than the second value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if lesserThanNew(arg0, arg1) {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},

	// Tests:
	// equal { 5 <= 6 } true
	// equal { 5 <= 5 } true
	// equal { 6 <= 5 } false
	// equal { 4.5 <= 5 } true
	// equal { "a" <= "b" } true
	// equal { "a" <= "a" } true
	// Args:
	// * value1: First value to compare
	// * value2: Second value to compare
	// Returns:
	// * boolean true if value1 is less than or equal to value2, false otherwise
	"_<=": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Compares if the first value is less than or equal to the second value.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			if arg0.Equal(arg1) || lesserThanNew(arg0, arg1) {
				return *env.NewBoolean(true)
			} else {
				return *env.NewBoolean(false)
			}
		},
	},
}
