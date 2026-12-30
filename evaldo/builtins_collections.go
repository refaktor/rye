package evaldo

import (
	"crypto/rand"
	"fmt"
	"math"
	"math/big"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/refaktor/rye/env"

	// JM 20230825	"github.com/refaktor/rye/term"
	"strconv"

	"github.com/refaktor/rye/util"
)

// range eagerly allocates objects; reject unreasonable requests before allocation.
const maxRangeElements = 1 << 24

func tableFromRows(t env.Table, rows []env.TableRow) env.Table {
	nspr := env.NewTable(t.Cols)
	nspr.Kind = t.Kind
	nspr.Rows = make([]env.TableRow, len(rows))
	copy(nspr.Rows, rows)
	for i := range nspr.Rows {
		nspr.Rows[i].Uplink = nspr
	}
	return *nspr
}

func reverseTableRows(t env.Table) env.Table {
	rows := make([]env.TableRow, len(t.Rows))
	for i := range t.Rows {
		rows[i] = t.Rows[len(t.Rows)-1-i]
	}
	return tableFromRows(t, rows)
}

func shuffleTableRows(t env.Table) (env.Table, error) {
	rows := make([]env.TableRow, len(t.Rows))
	copy(rows, t.Rows)
	for i := len(rows) - 1; i > 0; i-- {
		jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			return env.Table{}, err
		}
		j := int(jBig.Int64())
		rows[i], rows[j] = rows[j], rows[i]
	}
	return tableFromRows(t, rows), nil
}

// listNumericElement normalizes a List element for numeric reductions. List.Data
// can hold raw Go scalars (int64/float64) or env.Integer/env.Decimal objects
// (value or pointer), depending on how the list was constructed (e.g. via map).
// Returns the numeric value, whether it is an integer, and whether it was numeric.
func listNumericElement(obj any) (value float64, isInt bool, ok bool) {
	switch v := obj.(type) {
	case int64:
		return float64(v), true, true
	case float64:
		return v, false, true
	case env.Integer:
		return float64(v.Value), true, true
	case *env.Integer:
		return float64(v.Value), true, true
	case env.Decimal:
		return v.Value, false, true
	case *env.Decimal:
		return v.Value, false, true
	default:
		return 0, false, false
	}
}

func splitStringAtFirst(ps *env.ProgramState, value string, sep env.Object, name string) (string, string, env.Object) {
	switch s := sep.(type) {
	case env.String:
		i := strings.Index(value, s.Value)
		if i < 0 {
			return value, "", nil
		}
		return value[:i], value[i+len(s.Value):], nil
	case env.Native:
		re, ok := asRegexp(s)
		if !ok {
			return "", "", MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, name)
		}
		loc := re.FindStringIndex(value)
		if loc == nil {
			return value, "", nil
		}
		return value[:loc[0]], value[loc[1]:], nil
	default:
		return "", "", MakeArgError(ps, 2, []env.Type{env.StringType, env.NativeType}, name)
	}
}

func numericSeriesValue(ps *env.ProgramState, obj env.Object, name string) (float64, env.Object) {
	switch v := obj.(type) {
	case env.Integer:
		return float64(v.Value), nil
	case env.Decimal:
		return v.Value, nil
	default:
		return 0, MakeArgError(ps, 2, []env.Type{env.IntegerType, env.DecimalType}, name)
	}
}

func vectorValues(obj env.Object) ([]float64, bool) {
	switch v := obj.(type) {
	case env.Vector:
		return v.Value, true
	case *env.Vector:
		return v.Value, true
	default:
		return nil, false
	}
}

func vectorBeforeAfter(ps *env.ProgramState, values []float64, sep env.Object, after bool, name string) env.Object {
	target, errObj := numericSeriesValue(ps, sep, name)
	if errObj != nil {
		return errObj
	}
	idx := -1
	for i, v := range values {
		if v == target {
			idx = i
			break
		}
	}
	var data []float64
	if idx < 0 {
		if after {
			data = []float64{}
		} else {
			data = slices.Clone(values)
		}
	} else if after {
		data = slices.Clone(values[idx+1:])
	} else {
		data = slices.Clone(values[:idx])
	}
	return *env.NewVector(data)
}

func matrixBeforeAfter(ps *env.ProgramState, m env.Matrix, sep env.Object, after bool, name string) env.Object {
	sepVals, ok := vectorValues(sep)
	if !ok {
		return MakeArgError(ps, 2, []env.Type{env.VectorType}, name)
	}
	idx := -1
	for r := 0; r < m.Rows; r++ {
		if len(sepVals) != m.Cols {
			continue
		}
		match := true
		for c := 0; c < m.Cols; c++ {
			if m.Get(r, c) != sepVals[c] {
				match = false
				break
			}
		}
		if match {
			idx = r
			break
		}
	}
	start, end := 0, m.Rows
	if idx < 0 {
		if after {
			start, end = 0, 0
		}
	} else if after {
		start = idx + 1
	} else {
		end = idx
	}
	newRows := end - start
	newData := make([]float64, newRows*m.Cols)
	copy(newData, m.Data[start*m.Cols:end*m.Cols])
	return *env.NewMatrixWithData(newRows, m.Cols, newData)
}

func tableBeforeAfter(s env.Table, sep env.Object, after bool, name string) env.Table {
	idx := -1
	if sepRow, ok := sep.(env.TableRow); ok {
		for i := range s.Rows {
			if s.Rows[i].Equal(sepRow) {
				idx = i
				break
			}
		}
	} else if sepRow, ok := sep.(*env.TableRow); ok && sepRow != nil {
		for i := range s.Rows {
			if s.Rows[i].Equal(*sepRow) {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		if after {
			return tableFromRows(s, nil)
		}
		return tableFromRows(s, s.Rows)
	}
	if after {
		return tableFromRows(s, s.Rows[idx+1:])
	}
	return tableFromRows(s, s.Rows[:idx])
}

func beforeAfterSeries(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, after bool, name string) env.Object {
	switch s := arg0.(type) {
	case env.String:
		before, afterPart, errObj := splitStringAtFirst(ps, s.Value, arg1, name)
		if errObj != nil {
			return errObj
		}
		if after {
			return *env.NewString(afterPart)
		}
		return *env.NewString(before)
	case env.Secret:
		before, afterPart, errObj := splitStringAtFirst(ps, s.Value, arg1, name)
		if errObj != nil {
			return errObj
		}
		if after {
			return *env.NewSecret(afterPart)
		}
		return *env.NewSecret(before)
	case env.Block:
		idx := util.IndexOfSlice(ps, s.Series.S, arg1)
		if idx < 0 {
			if after {
				return *env.NewBlock(*env.NewTSeries([]env.Object{}))
			}
			return *env.NewBlock(*env.NewTSeries(slices.Clone(s.Series.S)))
		}
		if after {
			return *env.NewBlock(*env.NewTSeries(slices.Clone(s.Series.S[idx+1:])))
		}
		return *env.NewBlock(*env.NewTSeries(slices.Clone(s.Series.S[:idx])))
	case env.List:
		idx := -1
		for i, v := range s.Data {
			if env.ToRyeValue(v).Equal(arg1) {
				idx = i
				break
			}
		}
		if idx < 0 {
			if after {
				return env.NewList([]any{})
			}
			return env.NewList(slices.Clone(s.Data))
		}
		if after {
			return env.NewList(slices.Clone(s.Data[idx+1:]))
		}
		return env.NewList(slices.Clone(s.Data[:idx]))
	case env.Bytes:
		sepInt, ok := arg1.(env.Integer)
		if !ok || sepInt.Value < 0 || sepInt.Value > 255 {
			return MakeArgError(ps, 2, []env.Type{env.IntegerType}, name)
		}
		target := byte(sepInt.Value)
		idx := -1
		for i, b := range s.Value {
			if b == target {
				idx = i
				break
			}
		}
		if idx < 0 {
			if after {
				return *env.NewBytes([]byte{})
			}
			return *env.NewBytes(slices.Clone(s.Value))
		}
		if after {
			return *env.NewBytes(slices.Clone(s.Value[idx+1:]))
		}
		return *env.NewBytes(slices.Clone(s.Value[:idx]))
	case env.Vector:
		return vectorBeforeAfter(ps, s.Value, arg1, after, name)
	case *env.Vector:
		return vectorBeforeAfter(ps, s.Value, arg1, after, name)
	case env.Matrix:
		return matrixBeforeAfter(ps, s, arg1, after, name)
	case *env.Matrix:
		return matrixBeforeAfter(ps, *s, arg1, after, name)
	case env.Table:
		return tableBeforeAfter(s, arg1, after, name)
	case *env.Table:
		t := tableBeforeAfter(*s, arg1, after, name)
		return &t
	default:
		return MakeArgError2(ps, 1, []env.Type{env.StringType, env.SecretType, env.BlockType, env.ListType, env.BytesType, env.VectorType, env.MatrixType, env.TableType}, name, arg0)
	}
}

var builtins_collection = map[string]*env.Builtin{

	//
	// ##### Collections ##### "Working with blocks, lists, dicts, sets, and other collection values."
	//
	// Tests:
	// equal { random { 1 2 3 } |type? } 'integer
	// equal { random { 1 2 3 } |contains* { 1 2 3 } } true
	// Args:
	// * block: Block of values to select from
	// Returns:
	// * a randomly selected value from the block
	"random": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Selects a random value from a block of values.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Block:
				val, err := rand.Int(rand.Reader, big.NewInt(int64(len(arg.Series.S))))
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "random")
				}
				return arg.Series.S[int(val.Int64())]
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "random")
			}
		},
	},

	// Tests:
	// equal { randomize { 1 2 3 } |type? } 'block
	// equal { randomize { 1 2 3 } |length? } 3
	// equal { randomize { 1 2 3 } |sort } { 1 2 3 }
	// equal { randomize list { 1 2 3 } |type? } 'list
	// equal { randomize list { 1 2 3 } |length? } 3
	// equal { randomize list { 1 2 3 } |sort } list { 1 2 3 }
	// equal { randomize table { 'a } { 1 2 3 } |type? } 'table
	// equal { randomize table { 'a } { 1 2 3 } |length? } 3
	// Args:
	// * collection: Block, list or table of values to randomize
	// Returns:
	// * a new collection with the same values/rows in a randomized order
	"randomize": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Returns a new block, list or table with the same values as the input but in a randomized (shuffled) order.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch arg := arg0.(type) {
			case env.Block:
				src := arg.Series.S
				newl := make([]env.Object, len(src))
				copy(newl, src)
				// Fisher-Yates shuffle using crypto/rand
				for i := len(newl) - 1; i > 0; i-- {
					jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
					if err != nil {
						return MakeBuiltinError(ps, err.Error(), "randomize")
					}
					j := int(jBig.Int64())
					newl[i], newl[j] = newl[j], newl[i]
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			case env.List:
				src := arg.Data
				newl := make([]any, len(src))
				copy(newl, src)
				// Fisher-Yates shuffle using crypto/rand
				for i := len(newl) - 1; i > 0; i-- {
					jBig, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
					if err != nil {
						return MakeBuiltinError(ps, err.Error(), "randomize")
					}
					j := int(jBig.Int64())
					newl[i], newl[j] = newl[j], newl[i]
				}
				return *env.NewList(newl)
			case env.Table:
				shuffled, err := shuffleTableRows(arg)
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "randomize")
				}
				return shuffled
			case *env.Table:
				shuffled, err := shuffleTableRows(*arg)
				if err != nil {
					return MakeBuiltinError(ps, err.Error(), "randomize")
				}
				return &shuffled
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.TableType}, "randomize")
			}
		},
	},

	// Tests:
	// equal { unpack { { 123 } { 234 } } } { 123 234 }
	// equal { unpack { { { 123 } } { 234 } } } { { 123 } 234 }
	// ; equal { unpack list { list { 1 2 } list { 3 4 } } } list { 1 2 3 4 }
	// Args:
	// * collection: Block or list of blocks/lists to unpack
	// Returns:
	// * a flattened block or list with all inner blocks/lists unpacked
	"unpack": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Flattens a block of blocks or list of lists by one level, combining all inner collections into a single collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				res := make([]env.Object, 0)
				for _, val := range bloc.Series.S {
					switch val_ := val.(type) {
					case env.Block:
						res = append(res, val_.Series.S...)
						//for _, val2 := range val_.Series.S {
						//	res = append(res, val2)
						// }
					default:
						res = append(res, val)
					}
				}
				return *env.NewBlock(*env.NewTSeries(res))
			case env.List:
				res := make([]any, 0)
				for _, val := range bloc.Data {
					switch val_ := val.(type) {
					case env.List:
						res = append(res, val_.Data...)
						//for _, val2 := range val_.Series.S {
						//	res = append(res, val2)
						// }
					default:
						res = append(res, val)
					}
				}
				return *env.NewList(res)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "unpack")
			}
		},
	},

	// Tests:
	// equal { sample { 1 2 3 4 } 2 |length? } 2
	// equal { sample { 123 123 123 123 } 3 |-> 0 } 123
	// equal { sample table { 'a } { 1 2 3 4 } 2 |length? } 2
	// equal { sample table { 'a } { 9 9 9 } 3 |column? "a" |sort } { 9 9 9 }
	// ; equal { sample list { 1 2 3 4 5 } 3 |length? } 3
	// Args:
	// * collection: Block, list or table to sample from
	// * count: Number of random elements to select
	// Returns:
	// * a new collection with randomly selected elements
	"sample": {
		Effect: env.EffInput,
		Argsn:  2,
		Doc:    "Randomly selects a specified number of elements from a collection without replacement.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			num, ok := arg1.(env.Integer)
			if !ok {
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "sample")
			}
			switch arg := arg0.(type) {
			case env.Block:
				blkLen := len(arg.Series.S)
				if blkLen < int(num.Value) {
					return MakeBuiltinError(ps, "size smaller than sample size", "sample")
				}
				indexes := util.GenSampleIndexes(len(arg.Series.S), int(num.Value))
				newl := make([]env.Object, len(indexes))
				for i := 0; i < len(indexes); i++ {
					newl[i] = arg.Series.S[indexes[i]]
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			case env.Table:
				if len(arg.Rows) < int(num.Value) {
					return MakeBuiltinError(ps, "size smaller than sample size", "sample")
				}
				indexes := util.GenSampleIndexes(len(arg.Rows), int(num.Value))
				newl := make([]env.TableRow, len(indexes))
				for i := 0; i < len(indexes); i++ {
					newl[i] = arg.Rows[indexes[i]]
				}
				return tableFromRows(arg, newl)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.TableType}, "sample")
			}
		},
	},

	// Tests:
	// equal { max { 8 2 10 6 } } 10
	// equal { max list { 8 2 10 6 } } 10
	// equal { try { max { } } |type? } 'error
	// equal { try { max list { } } |type? } 'error
	// equal { max vector { 8.0 2.0 10.0 6.0 } } 10.0
	// equal { max matrix { 2 2 } { 1.0 5.0 3.0 2.0 } } 5.0
	// Args:
	// * collection: Block, list, vector or matrix of comparable values
	// Returns:
	// * the maximum value in the collection
	"max": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Finds the maximum value in a block or list of comparable values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				var max env.Object
				l := data.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "max")
				}
				for i := 0; i < l; i++ {
					if max == nil || greaterThanNew(data.Series.Get(i), max) {
						max = data.Series.Get(i)
					}
				}
				return max
			case env.List:
				max := math.SmallestNonzeroFloat64
				l := len(data.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "max")
				}
				var isMaxInt bool
				for i := 0; i < l; i++ {
					val, isInt, ok := listNumericElement(data.Data[i])
					if !ok {
						return MakeBuiltinError(ps, "List type should be Integer or Decimal.", "max")
					}
					if val > max {
						max = val
						isMaxInt = isInt
					}
				}
				if isMaxInt {
					return *env.NewInteger(int64(max))
				} else {
					return *env.NewDecimal(max)
				}
			case env.Vector:
				if len(data.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "max")
				}
				maxVal := data.Value[0]
				for _, v := range data.Value[1:] {
					if v > maxVal {
						maxVal = v
					}
				}
				return *env.NewDecimal(maxVal)
			case env.Matrix:
				if len(data.Data) == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "max")
				}
				maxVal := data.Data[0]
				for _, v := range data.Data[1:] {
					if v > maxVal {
						maxVal = v
					}
				}
				return *env.NewDecimal(maxVal)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.VectorType, env.MatrixType}, "max")
			}
		},
	},
	// Tests:
	// equal { { 1 3 2 } |max\by { * -10 } } 1
	// equal { { "a" "abc" "ab" } |max\by { .length? } } "abc"
	// equal { { 5 -3 2 -8 } |max\by { .math/abs } } -8
	// equal { list { 1 3 2 } |max\by { * -10 } } 1
	// equal { { "a" "abc" "ab" } |max\by ?length? } "abc"
	// Args:
	// * collection: Block or list of values
	// * code: Block, builtin, or function to transform each value for comparison
	// Returns:
	// * the original value that produces the maximum result when transformed by the callable
	"max\\by": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Finds the value in a collection that produces the maximum result when transformed by a code block. Returns the original value, not the transformed result.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "max\\by")
				}

				l := data.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "max\\by")
				}

				var maxValue env.Object
				var maxResult env.Object
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := data.Series.Get(i)

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "max\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "max\\by")
					}

					// Track the value that produces the maximum result
					if maxResult == nil || greaterThanNew(currentResult, maxResult) {
						maxResult = currentResult
						maxValue = currentValue
					}
				}

				return maxValue
			case env.List:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "max\\by")
				}

				l := len(data.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "max\\by")
				}

				var maxValue env.Object
				var maxResult env.Object
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := env.ToRyeValue(data.Data[i])

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "max\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "max\\by")
					}

					// Track the value that produces the maximum result
					if maxResult == nil || greaterThanNew(currentResult, maxResult) {
						maxResult = currentResult
						maxValue = currentValue
					}
				}

				return maxValue
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "max\\by")
			}
		},
	},
	// Tests:
	// equal { min { 8 2 10 6 } } 2
	// equal { min list { 8 2 10 6 } } 2
	// equal { try { min { } } |type? } 'error
	// equal { try { min list { } } |type? } 'error
	// equal { min vector { 8.0 2.0 10.0 6.0 } } 2.0
	// equal { min matrix { 2 2 } { 1.0 5.0 3.0 2.0 } } 1.0
	// Args:
	// * collection: Block, list, vector or matrix of comparable values
	// Returns:
	// * the minimum value in the collection
	"min": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Finds the minimum value in a block or list of comparable values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				var min env.Object
				l := data.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "min")
				}
				for i := 0; i < l; i++ {
					if min == nil || greaterThanNew(min, data.Series.Get(i)) {
						min = data.Series.Get(i)
					}
				}
				return min
			case env.List:
				l := len(data.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "min")
				}
				var isMinInt bool
				min := math.MaxFloat64
				for i := 0; i < l; i++ {
					val, isInt, ok := listNumericElement(data.Data[i])
					if !ok {
						return MakeBuiltinError(ps, "List type should be Integer or Decimal.", "min")
					}
					if val < min {
						min = val
						isMinInt = isInt
					}
				}
				if isMinInt {
					return *env.NewInteger(int64(min))
				} else {
					return *env.NewDecimal(min)
				}
			case env.Vector:
				if len(data.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "min")
				}
				minVal := data.Value[0]
				for _, v := range data.Value[1:] {
					if v < minVal {
						minVal = v
					}
				}
				return *env.NewDecimal(minVal)
			case env.Matrix:
				if len(data.Data) == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "min")
				}
				minVal := data.Data[0]
				for _, v := range data.Data[1:] {
					if v < minVal {
						minVal = v
					}
				}
				return *env.NewDecimal(minVal)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.VectorType, env.MatrixType}, "min")
			}
		},
	},

	// Tests:
	// equal { { 3 1 2 } |min\by { * -10 } } 3
	// equal { { "a" "abc" "ab" } |min\by { .length? } } "a"
	// equal { { 5 -3 2 -8 } |min\by { .math/abs } } 2
	// equal { list { 3 1 2 } |min\by { * -10 } } 3
	// equal { { "a" "abc" "ab" } |min\by ?length? } "a"
	// Args:
	// * collection: Block or list of values
	// * code: Block, builtin, or function to transform each value for comparison
	// Returns:
	// * the original value that produces the minimum result when transformed by the callable
	"min\\by": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Finds the value in a collection that produces the minimum result when transformed by a code block. Returns the original value, not the transformed result.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "min\\by")
				}

				l := data.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "min\\by")
				}

				var minValue env.Object
				var minResult env.Object
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := data.Series.Get(i)

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "min\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "min\\by")
					}

					// Track the value that produces the minimum result
					if minResult == nil || greaterThanNew(minResult, currentResult) {
						minResult = currentResult
						minValue = currentValue
					}
				}

				return minValue
			case env.List:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "min\\by")
				}

				l := len(data.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "min\\by")
				}

				var minValue env.Object
				var minResult env.Object
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := env.ToRyeValue(data.Data[i])

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "min\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "min\\by")
					}

					// Track the value that produces the minimum result
					if minResult == nil || greaterThanNew(minResult, currentResult) {
						minResult = currentResult
						minValue = currentValue
					}
				}

				return minValue
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "min\\by")
			}
		},
	},

	// Tests:
	// equal { avg { 8 2 10 6 } } 6.5
	// equal { avg list { 8 2 10 6 } } 6.5
	// equal { avg { 1 2 3 } } 2.0
	// equal { try { avg { } } |type? } 'error
	// equal { try { avg list { } } |type? } 'error
	// equal { avg vector { 1.0 2.0 3.0 4.0 } } 2.5
	// equal { avg matrix { 2 2 } { 1.0 2.0 3.0 4.0 } } 2.5
	// Args:
	// * collection: Block, list, vector or matrix of numeric values
	// Returns:
	// * the arithmetic mean (average) of the values as a decimal
	"avg": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Calculates the arithmetic mean (average) of numeric values in a collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var sum float64
			switch block := arg0.(type) {
			case env.Block:
				l := block.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "avg")
				}
				for i := 0; i < l; i++ {
					obj := block.Series.Get(i)
					switch val1 := obj.(type) {
					case env.Integer:
						sum += float64(val1.Value)
					case env.Decimal:
						sum += val1.Value
					default:
						return MakeBuiltinError(ps, "Block type should be Integer or Decimal.", "avg")
					}
				}
				return *env.NewDecimal(sum / float64(l))
			case env.List:
				l := len(block.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "avg")
				}
				for i := 0; i < l; i++ {
					val, _, ok := listNumericElement(block.Data[i])
					if !ok {
						return MakeBuiltinError(ps, "List type should be Integer or Decimal.", "avg")
					}
					sum += val
				}
				return *env.NewDecimal(sum / float64(l))
			case env.Vector:
				return *env.NewDecimal(block.Value.Mean())
			case env.Matrix:
				if len(block.Data) == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "avg")
				}
				var sum float64
				for _, v := range block.Data {
					sum += v
				}
				return *env.NewDecimal(sum / float64(len(block.Data)))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.VectorType, env.MatrixType}, "avg")
			}
		},
	},
	// Tests:
	// equal { { 1 2 3 } |avg\by { * 2 } } 4.0
	// equal { { "a" "abc" "ab" } |avg\by { .length? } } 2.0
	// equal { { 10 20 30 } |avg\by { / 10 } } 2.0
	// equal { list { 2 4 6 } |avg\by { + 1 } } 5.0
	// equal { { 1 2 3 } |avg\by ?negate } -2.0
	// Args:
	// * collection: Block or list of values
	// * code: Block, builtin, or function to transform each value before averaging
	// Returns:
	// * the average of all transformed results as a decimal
	"avg\\by": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Calculates the average of the results of transforming each value in a collection by a code block. Returns the average of all transformed results.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "avg\\by")
				}

				l := data.Series.Len()
				if l == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "avg\\by")
				}

				var sum float64
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := data.Series.Get(i)

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "avg\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "avg\\by")
					}

					// Add the result to the sum
					switch val := currentResult.(type) {
					case env.Integer:
						sum += float64(val.Value)
					case env.Decimal:
						sum += val.Value
					default:
						return MakeBuiltinError(ps, "Block should return integer or decimal", "avg\\by")
					}
				}

				return *env.NewDecimal(sum / float64(l))
			case env.List:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "avg\\by")
				}

				l := len(data.Data)
				if l == 0 {
					return MakeBuiltinError(ps, "List is empty.", "avg\\by")
				}

				var sum float64
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := env.ToRyeValue(data.Data[i])

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "avg\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "avg\\by")
					}

					// Add the result to the sum
					switch val := currentResult.(type) {
					case env.Integer:
						sum += float64(val.Value)
					case env.Decimal:
						sum += val.Value
					default:
						return MakeBuiltinError(ps, "Block should return integer or decimal", "avg\\by")
					}
				}

				return *env.NewDecimal(sum / float64(l))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "avg\\by")
			}
		},
	},
	// Tests:
	// equal { sum { 8 2 10 6 } } 26
	// equal { sum { 8 2 10 6.5 } } 26.5
	// equal { sum { } } 0
	// equal { sum list { 8 2 10 6 } } 26
	// equal { sum list { 8 2 10 6.5 } } 26.5
	// equal { sum list { } } 0
	// equal { sum vector { 1.0 2.0 3.0 4.0 } } 10.0
	// equal { sum matrix { 2 3 } { 1.0 2.0 3.0 4.0 5.0 6.0 } } 21.0
	// Args:
	// * collection: Block, list, vector or matrix of numeric values
	// Returns:
	// * the sum of all values (integer if all values are integers, decimal otherwise)
	"sum": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Calculates the sum of all numeric values in a collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var sum float64
			switch block := arg0.(type) {
			case env.Block:
				l := block.Series.Len()
				onlyInts := true
				for i := 0; i < l; i++ {
					obj := block.Series.Get(i)
					switch val1 := obj.(type) {
					case env.Integer:
						sum += float64(val1.Value)
					case env.Decimal:
						sum += val1.Value
						onlyInts = false
					default:
						return MakeBuiltinError(ps, "Block type should be Integer or Decimal.", "sum")
					}
				}
				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}
			case env.List:
				l := len(block.Data)
				onlyInts := true
				for i := 0; i < l; i++ {
					val, isInt, ok := listNumericElement(block.Data[i])
					if !ok {
						return MakeBuiltinError(ps, "List type should be Integer or Decimal.", "sum")
					}
					sum += val
					if !isInt {
						onlyInts = false
					}
				}
				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}

			case env.Vector:
				return *env.NewDecimal(block.Value.Sum())
			case env.Matrix:
				var sum float64
				for _, v := range block.Data {
					sum += v
				}
				return *env.NewDecimal(sum)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.VectorType, env.MatrixType}, "sum")
			}
		},
	},
	// Tests:
	// equal { { 1 2 3 } |sum\by { * 2 } } 12
	// equal { { "a" "abc" "ab" } |sum\by { .length? } } 6
	// equal { { 1.5 2.5 3.5 } |sum\by { * 2 } } 15.0
	// equal { list { 1 2 3 4 } |sum\by { + 10 } } 50
	// equal { { 1 2 3 } |sum\by ?negate } -6
	// Args:
	// * collection: Block or list of values
	// * code: Block, builtin, or function to transform each value before summing
	// Returns:
	// * the sum of all transformed results (integer if all results are integers, decimal otherwise)
	"sum\\by": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Sums the results of transforming each value in a collection by a code block. Returns the sum of all transformed results.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch data := arg0.(type) {
			case env.Block:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "sum\\by")
				}

				l := data.Series.Len()
				if l == 0 {
					return *env.NewInteger(0)
				}

				var sum float64
				onlyInts := true
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := data.Series.Get(i)

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "sum\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "sum\\by")
					}

					// Add the result to the sum
					switch val := currentResult.(type) {
					case env.Integer:
						sum += float64(val.Value)
					case env.Decimal:
						sum += val.Value
						onlyInts = false
					default:
						return MakeBuiltinError(ps, "Block should return integer or decimal", "sum\\by")
					}
				}

				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}
			case env.List:
				switch arg1.(type) {
				case env.Block, env.Builtin, env.Function:
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "sum\\by")
				}

				l := len(data.Data)
				if l == 0 {
					return *env.NewInteger(0)
				}

				var sum float64
				onlyInts := true
				var lc LoopCaller

				for i := 0; i < l; i++ {
					currentValue := env.ToRyeValue(data.Data[i])

					// Evaluate the key callable with the current value injected
					currentResult := callCallable1(ps, arg1, currentValue, &lc)
					MaybeDisplayFailureOrError(ps, ps.Idx, "sum\\by")
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during evaluation of code block", "sum\\by")
					}

					// Add the result to the sum
					switch val := currentResult.(type) {
					case env.Integer:
						sum += float64(val.Value)
					case env.Decimal:
						sum += val.Value
						onlyInts = false
					default:
						return MakeBuiltinError(ps, "Block should return integer or decimal", "sum\\by")
					}
				}

				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "sum\\by")
			}
		},
	},
	// Tests:
	// equal { mul { 1 2 3 4 5 } } 120
	// equal { mul { 1 2.0 3.3 4 5 } } 132.0
	// equal { mul { 2 3 4 } } 24
	// Args:
	// * collection: Block, list or vector of numeric values
	// Returns:
	// * the product of all values (integer if all values are integers, decimal otherwise)
	"mul": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Calculates the product of all numeric values in a collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var sum float64 = 1
			switch block := arg0.(type) {
			case env.Block:
				l := block.Series.Len()
				onlyInts := true
				for i := 0; i < l; i++ {
					obj := block.Series.Get(i)
					switch val1 := obj.(type) {
					case env.Integer:
						sum *= float64(val1.Value)
					case env.Decimal:
						sum *= val1.Value
						onlyInts = false
					default:
						return MakeBuiltinError(ps, "Block type should be Integer or Decimal.", "mul")
					}
				}
				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}
			case env.List:
				l := len(block.Data)
				onlyInts := true
				for i := 0; i < l; i++ {
					val, isInt, ok := listNumericElement(block.Data[i])
					if !ok {
						return MakeBuiltinError(ps, "List type should be Integer or Decimal.", "mul")
					}
					sum *= val
					if !isInt {
						onlyInts = false
					}
				}
				if onlyInts {
					return *env.NewInteger(int64(sum))
				} else {
					return *env.NewDecimal(sum)
				}

			case env.Vector:
				return *env.NewDecimal(block.Value.Sum())
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.VectorType}, "mul")
			}
		},
	},

	// BASIC SERIES FUNCTIONS

	// Tests:
	// equal { first { 1 2 3 4 } } 1
	// equal { first "abcde" } "a"
	// equal { first "é😀" } "é"
	// equal { first list { 1 2 3 } } 1
	// equal { first { { "nested" } 2 3 } } { "nested" }
	// equal { table { 'a } { 42 } |format\xlsx |first |> 0 } true  ; first byte should be positive integer
	// ; equal { first table { 'a 'b } { 1 2 } { 3 4 } } table-row { 'a 1 'b 2 }
	// equal { first vector { 1.0 2.0 3.0 } } 1.0
	// equal { first matrix { 2 3 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |type? } 'vector
	// equal { first matrix { 2 3 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |first } 1.0
	// Args:
	// * collection: Block, list, string, table, vector, matrix or bytes to get the first item from
	// Returns:
	// * the first item in the collection (for matrix: first row as vector)
	"first": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Retrieves the first item from a collection (block, list, string, table, vector, matrix, or bytes).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "first")
				}
				return s1.Series.Get(int(0))
			case env.List:
				if len(s1.Data) == 0 {
					return MakeBuiltinError(ps, "List is empty.", "first")
				}
				return env.ToRyeValue(s1.Data[int(0)])
			case env.String:
				str := []rune(s1.Value)
				if len(str) == 0 {
					return MakeBuiltinError(ps, "String is empty.", "first")
				}
				return *env.NewString(string(str[0]))
			case env.Table:
				if s1.NRows() == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "first")
				}
				return s1.GetRow(ps, int(0))
			case *env.Table:
				if s1.NRows() == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "first")
				}
				return s1.GetRow(ps, int(0))
			case env.Vector:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "first")
				}
				return *env.NewDecimal(s1.Value[0])
			case env.Matrix:
				if s1.Rows == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "first")
				}
				rowData := make([]float64, s1.Cols)
				for j := 0; j < s1.Cols; j++ {
					rowData[j] = s1.Get(0, j)
				}
				return *env.NewVector(rowData)
			case env.Bytes:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Bytes is empty.", "first")
				}
				return *env.NewInteger(int64(s1.Value[0]))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.TableType, env.BlockType, env.StringType, env.ListType, env.VectorType, env.MatrixType, env.BytesType}, "first", arg0)
			}
		},
	},

	// Tests:
	// equal { rest { 1 2 3 4 } } { 2 3 4 }
	// equal { rest "abcde" } "bcde"
	// equal { rest "aé😀" } "é😀"
	// equal { rest list { 1 2 3 } } list { 2 3 }
	// equal { rest { 1 } } { }
	// equal { rest vector { 1.0 2.0 3.0 } |first } 2.0
	// equal { rest matrix { 3 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |rows? } 2
	// equal { rest table { 'a 'b } { 1 2 3 4 } } table { 'a 'b } { 3 4 }
	// error { rest table { 'a } { } }
	// Args:
	// * collection: Block, list, string, vector, matrix or table to get all but the first item from
	// Returns:
	// * a new collection containing all items except the first one (for matrix/table: all rows except first)
	"rest": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a new collection with all items except the first one from the input collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "rest")
				}
				return *env.NewBlock(*env.NewTSeries(s1.Series.S[1:]))
			case env.List:
				if len(s1.Data) == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "rest")
				}
				return env.NewList(s1.Data[int(1):])
			case env.String:
				str := []rune(s1.Value)
				if len(str) < 1 {
					return MakeBuiltinError(ps, "String has only one element.", "rest")
				}
				return *env.NewString(string(str[1:]))
			case env.Secret:
				str := []rune(s1.Value)
				if len(str) < 1 {
					return MakeBuiltinError(ps, "Secret has only one element.", "rest")
				}
				return *env.NewSecret(string(str[1:]))
			case env.Vector:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "rest")
				}
				newData := make([]float64, len(s1.Value)-1)
				copy(newData, s1.Value[1:])
				return *env.NewVector(newData)
			case env.Matrix:
				if s1.Rows == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "rest")
				}
				newRows := s1.Rows - 1
				newData := make([]float64, newRows*s1.Cols)
				copy(newData, s1.Data[s1.Cols:])
				return *env.NewMatrixWithData(newRows, s1.Cols, newData)
			case env.Table:
				if len(s1.Rows) == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "rest")
				}
				return tableFromRows(s1, s1.Rows[1:])
			case *env.Table:
				if len(s1.Rows) == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "rest")
				}
				rest := tableFromRows(*s1, s1.Rows[1:])
				return &rest
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.StringType, env.ListType, env.VectorType, env.MatrixType, env.TableType}, "rest", arg0)
			}
		},
	},

	// Tests:
	// equal { rest\from { 1 2 3 4 5 6 } 3 } { 4 5 6 }
	// equal { rest\from "abcdefg" 1 } "bcdefg"
	// equal { rest\from "aé😀" 1 } "é😀"
	// equal { rest\from list { 1 2 3 4 } 2 } list { 3 4 }
	// equal { rest\from { 1 2 3 } 0 } { 1 2 3 }
	// equal { rest\from vector { 1.0 2.0 3.0 4.0 } 2 |first } 3.0
	// equal { rest\from matrix { 3 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 } 1 |rows? } 2
	// equal { rest\from table { 'a 'b } { 1 2 3 4 } 1 } table { 'a 'b } { 3 4 }
	// error { rest\from table { 'a } { 1 } 1 }
	// Args:
	// * collection: Block, list, string, vector, matrix or table to get items from
	// * n: Integer position to start from (0-based)
	// Returns:
	// * a new collection containing all items starting from position n (for matrix/table: from row n)
	"rest\\from": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a new collection with all items starting from the specified position in the input collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				if num.Value < 0 || uint64(num.Value) > uint64(^uint(0)>>1) {
					return MakeBuiltinError(ps, "Position is out of bounds.", "rest\\from")
				}
				switch s1 := arg0.(type) {
				case env.Block:
					if len(s1.Series.S) == 0 {
						return MakeBuiltinError(ps, "Block is empty.", "rest\\from")
					}
					if len(s1.Series.S) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("Block has less than %d elements.", num.Value+1), "rest\\from")
					}
					return *env.NewBlock(*env.NewTSeries(s1.Series.S[int(num.Value):]))
				case env.List:
					if len(s1.Data) == 0 {
						return MakeBuiltinError(ps, "List is empty.", "rest\\from")
					}
					if len(s1.Data) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("List has less than %d elements.", num.Value+1), "rest\\from")
					}
					return *env.NewList(s1.Data[int(num.Value):])
				case env.String:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return MakeBuiltinError(ps, "String is empty.", "rest\\from")
					}
					if len(str) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("String has less than %d elements.", num.Value+1), "rest\\from")
					}
					return *env.NewString(string(str[int(num.Value):]))
				case env.Secret:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return MakeBuiltinError(ps, "Secret is empty.", "rest\\from")
					}
					if len(str) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("Secret has less than %d elements.", num.Value+1), "rest\\from")
					}
					return *env.NewSecret(string(str[int(num.Value):]))
				case env.Vector:
					n := int(num.Value)
					if len(s1.Value) == 0 {
						return MakeBuiltinError(ps, "Vector is empty.", "rest\\from")
					}
					if len(s1.Value) <= n {
						return MakeBuiltinError(ps, fmt.Sprintf("Vector has less than %d elements.", n+1), "rest\\from")
					}
					newData := make([]float64, len(s1.Value)-n)
					copy(newData, s1.Value[n:])
					return *env.NewVector(newData)
				case env.Matrix:
					n := int(num.Value)
					if s1.Rows == 0 {
						return MakeBuiltinError(ps, "Matrix is empty.", "rest\\from")
					}
					if s1.Rows <= n {
						return MakeBuiltinError(ps, fmt.Sprintf("Matrix has less than %d rows.", n+1), "rest\\from")
					}
					newRows := s1.Rows - n
					newData := make([]float64, newRows*s1.Cols)
					copy(newData, s1.Data[n*s1.Cols:])
					return *env.NewMatrixWithData(newRows, s1.Cols, newData)
				case env.Table:
					if len(s1.Rows) == 0 {
						return MakeBuiltinError(ps, "Table is empty.", "rest\\from")
					}
					if len(s1.Rows) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("Table has less than %d rows.", num.Value+1), "rest\\from")
					}
					return tableFromRows(s1, s1.Rows[int(num.Value):])
				case *env.Table:
					if len(s1.Rows) == 0 {
						return MakeBuiltinError(ps, "Table is empty.", "rest\\from")
					}
					if len(s1.Rows) <= int(num.Value) {
						return MakeBuiltinError(ps, fmt.Sprintf("Table has less than %d rows.", num.Value+1), "rest\\from")
					}
					rest := tableFromRows(*s1, s1.Rows[int(num.Value):])
					return &rest
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.TableType}, "rest\\from")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "rest\\from")
			}
		},
	},

	// Tests:
	// equal { "asd#sad" .before "#" } "asd"
	// equal { "one::two::three" .before "::" } "one"
	// equal { "asd#sad" .before "-" } "asd#sad"
	// equal { { 1 2 3 4 } .before 3 } { 1 2 }
	// equal { list { 1 2 3 4 } .before 3 } list { 1 2 }
	// equal { "aé😀b" .before "😀" } "aé"
	// Args:
	// * series: String, secret, block, list, bytes, vector, matrix, or table to search
	// * separator: Value or substring marking the split point
	// Returns:
	// * the part of the series before the first occurrence of the separator (the whole series if not found)
	"before": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Returns the portion of a string or series before the first occurrence of a separator.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return beforeAfterSeries(ps, arg0, arg1, false, "before")
		},
	},

	// Tests:
	// equal { "asd#sad" .after "#" } "sad"
	// equal { "one::two::three" .after "::" } "two::three"
	// equal { "asd#sad" .after "-" } ""
	// equal { { 1 2 3 4 } .after 3 } { 4 }
	// equal { list { 1 2 3 4 } .after 3 } list { 4 }
	// equal { "aé😀b" .after "😀" } "b"
	// Args:
	// * series: String, secret, block, list, bytes, vector, matrix, or table to search
	// * separator: Value or substring marking the split point
	// Returns:
	// * the part of the series after the first occurrence of the separator (empty series if not found)
	"after": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Pure:   true,
		Doc:    "Returns the portion of a string or series after the first occurrence of a separator.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return beforeAfterSeries(ps, arg0, arg1, true, "after")
		},
	},

	// Tests:
	// equal { tail { 1 2 3 4 5 6 7 } 3 } { 5 6 7 }
	// equal { tail "abcdefg" 4 } "defg"
	// equal { tail list { 1 2 3 4 } 1 } list { 4 }
	// equal { tail { 1 2 } 5 } { 1 2 }
	// equal { tail vector { 1.0 2.0 3.0 4.0 } 2 |first } 3.0
	// equal { tail matrix { 3 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 } 2 |rows? } 2
	// equal { tail { 1 2 3 4 5 } -1 } { 2 3 4 5 }
	// equal { tail { 1 2 3 4 5 } -2 } { 3 4 5 }
	// equal { tail "abcde" -1 } "bcde"
	// equal { tail "abcde" -2 } "cde"
	// equal { tail list { 1 2 3 4 5 } -1 } list { 2 3 4 5 }
	// equal { tail table { 'a 'b } { 1 2 3 4 } 2 } table { 'a 'b } { 1 2 3 4 }
	// equal { tail table { 'a 'b } { 1 2 3 4 } -1 } table { 'a 'b } { 3 4 }
	// equal { tail table { 'a } { 1 2 } 5 } table { 'a } { 1 2 }
	// equal { tail "aé😀" 2 } "é😀"
	// equal { tail "aé😀" -1 } "é😀"
	// Args:
	// * collection: Block, list, string, table, vector or matrix to get the last items from
	// * n: Number of items to retrieve from the end; if negative, all but the first |n| items
	// Returns:
	// * a new collection containing the last n items (for matrix: last n rows), or all except the first |n| if n is negative
	"tail": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a new collection with the last n items from the input collection, or all but the first |n| items if n is negative.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				numVal := int(num.Value)
				switch s1 := arg0.(type) {
				case env.Block:
					if len(s1.Series.S) == 0 {
						return *env.NewBlock(*env.NewTSeries([]env.Object{}))
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(s1.Series.S) {
							startIdx = len(s1.Series.S)
						}
						return *env.NewBlock(*env.NewTSeries(s1.Series.S[startIdx:]))
					}
					if len(s1.Series.S) < numVal {
						numVal = len(s1.Series.S)
					}
					return *env.NewBlock(*env.NewTSeries(s1.Series.S[len(s1.Series.S)-numVal:]))
				case env.List:
					if len(s1.Data) == 0 {
						return *env.NewList([]any{})
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(s1.Data) {
							startIdx = len(s1.Data)
						}
						return *env.NewList(s1.Data[startIdx:])
					}
					if len(s1.Data) < numVal {
						numVal = len(s1.Data)
					}
					return *env.NewList(s1.Data[len(s1.Data)-numVal:])
				case env.String:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return *env.NewString("")
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(str) {
							startIdx = len(str)
						}
						return *env.NewString(string(str[startIdx:]))
					}
					if len(str) < numVal {
						numVal = len(str)
					}
					return *env.NewString(string(str[len(str)-numVal:]))
				case env.Secret:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return *env.NewSecret("")
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(str) {
							startIdx = len(str)
						}
						return *env.NewSecret(string(str[startIdx:]))
					}
					if len(str) < numVal {
						numVal = len(str)
					}
					return *env.NewSecret(string(str[len(str)-numVal:]))
				case env.Table:
					if len(s1.Rows) == 0 {
						return tableFromRows(s1, nil)
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(s1.Rows) {
							startIdx = len(s1.Rows)
						}
						return tableFromRows(s1, s1.Rows[startIdx:])
					}
					if len(s1.Rows) < numVal {
						numVal = len(s1.Rows)
					}
					return tableFromRows(s1, s1.Rows[len(s1.Rows)-numVal:])
				case env.Vector:
					if len(s1.Value) == 0 {
						return *env.NewVector([]float64{})
					}
					if numVal < 0 {
						startIdx := -numVal
						if startIdx > len(s1.Value) {
							startIdx = len(s1.Value)
						}
						count := len(s1.Value) - startIdx
						newData := make([]float64, count)
						copy(newData, s1.Value[startIdx:])
						return *env.NewVector(newData)
					}
					if len(s1.Value) < numVal {
						numVal = len(s1.Value)
					}
					newData := make([]float64, numVal)
					copy(newData, s1.Value[len(s1.Value)-numVal:])
					return *env.NewVector(newData)
				case env.Matrix:
					if s1.Rows == 0 {
						return *env.NewMatrix(0, s1.Cols)
					}
					if numVal < 0 {
						startRow := -numVal
						if startRow > s1.Rows {
							startRow = s1.Rows
						}
						count := s1.Rows - startRow
						newData := make([]float64, count*s1.Cols)
						copy(newData, s1.Data[startRow*s1.Cols:])
						return *env.NewMatrixWithData(count, s1.Cols, newData)
					}
					if s1.Rows < numVal {
						numVal = s1.Rows
					}
					startRow := s1.Rows - numVal
					newData := make([]float64, numVal*s1.Cols)
					copy(newData, s1.Data[startRow*s1.Cols:])
					return *env.NewMatrixWithData(numVal, s1.Cols, newData)
				default:
					return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.TableType}, "tail", arg0)
				}
			default:
				return MakeArgError2(ps, 2, []env.Type{env.IntegerType}, "tail", arg1)
			}
		},
	},

	// Tests:
	// equal { second { 123 234 345 } } 234
	// equal { second "abc" } "b"
	// equal { second "aé😀" } "é"
	// equal { second list { 10 20 30 } } 20
	// equal { second vector { 1.0 2.0 3.0 } } 2.0
	// equal { second matrix { 3 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |first } 3.0
	// equal { table { 'a } { 1 } |format\xlsx |second |type? } 'integer
	// equal { second table { 'a 'b } { 1 2 3 4 } |-> "a" } 3
	// Args:
	// * collection: Block, list, string, vector, matrix or table to get the second item from
	// Returns:
	// * the second item in the collection (for matrix/table: second row)
	"second": {
		Effect: env.EffNone, // **
		Argsn:  1,
		Doc:    "Retrieves the second item from a collection (block, list, string, vector, matrix, or bytes).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) < 2 {
					return MakeBuiltinError(ps, "Block has no second element.", "second")
				}
				return s1.Series.Get(1)
			case env.List:
				if len(s1.Data) < 2 {
					return MakeBuiltinError(ps, "List has no second element.", "second")
				}
				return env.ToRyeValue(s1.Data[1])
			case env.String:
				str := []rune(s1.Value)
				if len(str) < 2 {
					return MakeBuiltinError(ps, "String has no second element.", "second")
				}
				return *env.NewString(string(str[1]))
			case env.Vector:
				if len(s1.Value) < 2 {
					return MakeBuiltinError(ps, "Vector has no second element.", "second")
				}
				return *env.NewDecimal(s1.Value[1])
			case env.Matrix:
				if s1.Rows < 2 {
					return MakeBuiltinError(ps, "Matrix has no second row.", "second")
				}
				rowData := make([]float64, s1.Cols)
				for j := 0; j < s1.Cols; j++ {
					rowData[j] = s1.Get(1, j)
				}
				return *env.NewVector(rowData)
			case env.Bytes:
				if len(s1.Value) < 2 {
					return MakeBuiltinError(ps, "Bytes has no second element.", "second")
				}
				return *env.NewInteger(int64(s1.Value[1]))
			case env.Table:
				if s1.NRows() < 2 {
					return MakeBuiltinError(ps, "Table has no second row.", "second")
				}
				return s1.GetRow(ps, 1)
			case *env.Table:
				if s1.NRows() < 2 {
					return MakeBuiltinError(ps, "Table has no second row.", "second")
				}
				return s1.GetRow(ps, 1)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.BytesType, env.TableType}, "second", arg0)
			}
		},
	},

	// Tests:
	// equal { third { 123 234 345 } } 345
	// equal { third "abcde" } "c"
	// equal { third "aé😀" } "😀"
	// equal { third list { 10 20 30 40 } } 30
	// equal { third vector { 1.0 2.0 3.0 4.0 } } 3.0
	// equal { third matrix { 4 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 7.0 8.0 } |first } 5.0
	// equal { table { 'a } { 1 } |format\xlsx |third |type? } 'integer
	// equal { third table { 'a 'b } { 1 2 3 4 5 6 } |-> "b" } 6
	// Args:
	// * collection: Block, list, string, vector, matrix or table to get the third item from
	// Returns:
	// * the third item in the collection (for matrix/table: third row)
	"third": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Retrieves the third item from a collection (block, list, string, vector, matrix, or bytes).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) < 3 {
					return MakeBuiltinError(ps, "Block has no third element.", "third")
				}
				return s1.Series.Get(int(2))
			case env.List:
				if len(s1.Data) < 3 {
					return MakeBuiltinError(ps, "List has no third element.", "third")
				}
				return env.ToRyeValue(s1.Data[2])
			case env.String:
				str := []rune(s1.Value)
				if len(str) < 3 {
					return MakeBuiltinError(ps, "String has no third element.", "third")
				}
				return *env.NewString(string(str[2]))
			case env.Vector:
				if len(s1.Value) < 3 {
					return MakeBuiltinError(ps, "Vector has no third element.", "third")
				}
				return *env.NewDecimal(s1.Value[2])
			case env.Matrix:
				if s1.Rows < 3 {
					return MakeBuiltinError(ps, "Matrix has no third row.", "third")
				}
				rowData := make([]float64, s1.Cols)
				for j := 0; j < s1.Cols; j++ {
					rowData[j] = s1.Get(2, j)
				}
				return *env.NewVector(rowData)
			case env.Bytes:
				if len(s1.Value) < 3 {
					return MakeBuiltinError(ps, "Bytes has no third element.", "third")
				}
				return *env.NewInteger(int64(s1.Value[2]))
			case env.Table:
				if s1.NRows() < 3 {
					return MakeBuiltinError(ps, "Table has no third row.", "third")
				}
				return s1.GetRow(ps, 2)
			case *env.Table:
				if s1.NRows() < 3 {
					return MakeBuiltinError(ps, "Table has no third row.", "third")
				}
				return s1.GetRow(ps, 2)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.BytesType, env.TableType}, "third", arg0)
			}
		},
	},

	// Tests:
	// equal { last { 1 2 } } 2
	// equal { last "abcd" } "d"
	// equal { last "aé😀" } "😀"
	// equal { last list { 4 5 6 } } 6
	// equal { try { last { } } |type? } 'error
	// equal { last vector { 1.0 2.0 3.0 } } 3.0
	// equal { last matrix { 2 3 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |first } 4.0
	// equal { table { 'a } { 42 } |format\xlsx |last |> -1 } true  ; last byte should be >= 0
	// equal { last table { 'a 'b } { 1 2 3 4 } |-> "a" } 3
	// Args:
	// * collection: Block, list, string, vector, matrix, bytes or table to get the last item from
	// Returns:
	// * the last item in the collection (for matrix/table: last row)
	"last": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Retrieves the last item from a collection (block, list, string, vector, matrix, or bytes).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "last")
				}
				return s1.Series.Get(s1.Series.Len() - 1)
			case env.List:
				if len(s1.Data) == 0 {
					return MakeBuiltinError(ps, "List is empty.", "last")
				}
				return env.ToRyeValue(s1.Data[len(s1.Data)-1])
			case env.String:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "String is empty.", "last")
				}
				runes := []rune(s1.Value)
				return *env.NewString(string(runes[len(runes)-1]))
			case env.Vector:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "last")
				}
				return *env.NewDecimal(s1.Value[len(s1.Value)-1])
			case env.Matrix:
				if s1.Rows == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "last")
				}
				rowData := make([]float64, s1.Cols)
				for j := 0; j < s1.Cols; j++ {
					rowData[j] = s1.Get(s1.Rows-1, j)
				}
				return *env.NewVector(rowData)
			case env.Bytes:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Bytes is empty.", "last")
				}
				return *env.NewInteger(int64(s1.Value[len(s1.Value)-1]))
			case env.Table:
				if s1.NRows() == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "last")
				}
				return s1.GetRow(ps, s1.NRows()-1)
			case *env.Table:
				if s1.NRows() == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "last")
				}
				return s1.GetRow(ps, s1.NRows()-1)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.BytesType, env.TableType}, "last", arg0)
			}
		},
	},

	// Tests:
	// equal { before-last { 1 2 3 4 } } { 1 2 3 }
	// equal { before-last "abcd" } "abc"
	// equal { before-last list { 4 5 6 } } list { 4 5 }
	// equal { before-last { 1 } } { }
	// equal { try { all-before-last { } } |type? } 'error
	// equal { before-last vector { 1.0 2.0 3.0 } |first } 1.0
	// equal { before-last matrix { 3 2 } { 1.0 2.0 3.0 4.0 5.0 6.0 } |rows? } 2
	// equal { before-last table { 'a 'b } { 1 2 3 4 } } table { 'a 'b } { 1 2 }
	// error { before-last table { 'a } { } }
	// Args:
	// * collection: Block, list, string, vector, matrix or table to get all but the last item from
	// Returns:
	// * a new collection containing all items except the last one (for matrix/table: all rows except last)
	"before-last": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a new collection with all items except the last one from the input collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				if len(s1.Series.S) == 0 {
					return MakeBuiltinError(ps, "Block is empty.", "all-before-last")
				}
				return *env.NewBlock(*env.NewTSeries(s1.Series.S[:len(s1.Series.S)-1]))
			case env.List:
				if len(s1.Data) == 0 {
					return MakeBuiltinError(ps, "List is empty.", "all-before-last")
				}
				return *env.NewList(s1.Data[:len(s1.Data)-1])
			case env.String:
				str := []rune(s1.Value)
				if len(str) == 0 {
					return MakeBuiltinError(ps, "String is empty.", "all-before-last")
				}
				return *env.NewString(string(str[:len(str)-1]))
			case env.Vector:
				if len(s1.Value) == 0 {
					return MakeBuiltinError(ps, "Vector is empty.", "before-last")
				}
				newData := make([]float64, len(s1.Value)-1)
				copy(newData, s1.Value[:len(s1.Value)-1])
				return *env.NewVector(newData)
			case env.Matrix:
				if s1.Rows == 0 {
					return MakeBuiltinError(ps, "Matrix is empty.", "before-last")
				}
				newRows := s1.Rows - 1
				newData := make([]float64, newRows*s1.Cols)
				copy(newData, s1.Data[:newRows*s1.Cols])
				return *env.NewMatrixWithData(newRows, s1.Cols, newData)
			case env.Table:
				if len(s1.Rows) == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "before-last")
				}
				return tableFromRows(s1, s1.Rows[:len(s1.Rows)-1])
			case *env.Table:
				if len(s1.Rows) == 0 {
					return MakeBuiltinError(ps, "Table is empty.", "before-last")
				}
				beforeLast := tableFromRows(*s1, s1.Rows[:len(s1.Rows)-1])
				return &beforeLast
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.VectorType, env.MatrixType, env.TableType}, "all-before-last", arg0)
			}
		},
	},

	// Tests:
	// equal { head { 4 5 6 7 } 3 } { 4 5 6 }
	// equal { head "abcdefg" 2 } "ab"
	// equal { head "abcdefg" 4 } "abcd"
	// equal { head list { 10 20 30 40 } 2 } list { 10 20 }
	// equal { head { 4 5 6 7 } -2 } { 4 5 }
	// equal { head "abcdefg" -1 } "abcdef"
	// equal { head "abcdefg" -5 } "ab"
	// equal { head list { 10 20 30 40 } -1 } list { 10 20 30 }
	// equal { head { 1 2 3 } -5 } { }
	// equal { head "aé😀" 2 } "aé"
	// equal { head "aé😀" -1 } "aé"
	// Args:
	// * collection: Block, list, string or table to get the first items from
	// * n: Number of items to retrieve (if positive) or number to exclude from the end (if negative)
	// Returns:
	// * a new collection containing the first n items or all but the last |n| items
	"head": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a new collection with the first n items from the input collection, or all but the last |n| items if n is negative.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				numVal := int(num.Value)
				switch s1 := arg0.(type) {
				case env.Block:
					if len(s1.Series.S) == 0 {
						return *env.NewBlock(*env.NewTSeries([]env.Object{}))
					}
					if len(s1.Series.S) < numVal {
						numVal = len(s1.Series.S)
					}
					if numVal < 0 {
						numVal = len(s1.Series.S) + numVal // warn: numVal is negative so we must add
						if numVal < 0 {
							numVal = 0
						}
					}
					return *env.NewBlock(*env.NewTSeries(s1.Series.S[0:numVal]))
				case env.List:
					if len(s1.Data) == 0 {
						return *env.NewList([]any{})
					}
					if len(s1.Data) < numVal {
						numVal = len(s1.Data)
					}
					if numVal < 0 {
						numVal = len(s1.Data) + numVal // warn: numVal is negative so we must add
						if numVal < 0 {
							numVal = 0
						}
					}
					return *env.NewList(s1.Data[0:numVal])
				case env.String:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return *env.NewString("")
					}
					if len(str) < numVal {
						numVal = len(str)
					}
					if numVal < 0 {
						numVal = len(str) + numVal // warn: numVal is negative so we must add
						if numVal < 0 {
							numVal = 0
						}
					}
					return *env.NewString(string(str[0:numVal]))
				case env.Secret:
					str := []rune(s1.Value)
					if len(str) == 0 {
						return *env.NewSecret("")
					}
					if len(str) < numVal {
						numVal = len(str)
					}
					if numVal < 0 {
						numVal = len(str) + numVal // warn: numVal is negative so we must add
						if numVal < 0 {
							numVal = 0
						}
					}
					return *env.NewSecret(string(str[0:numVal]))
				case env.Table:
					if len(s1.Rows) == 0 {
						nspr := env.NewTable(s1.Cols)
						nspr.Rows = []env.TableRow{}
						return *nspr
					}
					if len(s1.Rows) < numVal {
						numVal = len(s1.Rows)
					}
					if numVal < 0 {
						numVal = len(s1.Rows) + numVal // warn: numVal is negative so we must add
						if numVal < 0 {
							numVal = 0
						}
					}
					return tableFromRows(s1, s1.Rows[0:numVal])
				case env.Vector:
					if len(s1.Value) == 0 {
						return *env.NewVector([]float64{})
					}
					if numVal < 0 {
						numVal = len(s1.Value) + numVal
					}
					if numVal < 0 {
						numVal = 0
					}
					if len(s1.Value) < numVal {
						numVal = len(s1.Value)
					}
					newData := make([]float64, numVal)
					copy(newData, s1.Value[0:numVal])
					return *env.NewVector(newData)
				case env.Matrix:
					if s1.Rows == 0 {
						return *env.NewMatrix(0, s1.Cols)
					}
					if numVal < 0 {
						numVal = s1.Rows + numVal
					}
					if numVal < 0 {
						numVal = 0
					}
					if s1.Rows < numVal {
						numVal = s1.Rows
					}
					newData := make([]float64, numVal*s1.Cols)
					copy(newData, s1.Data[0:numVal*s1.Cols])
					return *env.NewMatrixWithData(numVal, s1.Cols, newData)
				default:
					return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType, env.TableType, env.VectorType, env.MatrixType}, "head", arg0)
				}
			default:
				return MakeArgError2(ps, 2, []env.Type{env.IntegerType}, "head", arg1)
			}
		},
	},

	// Tests:
	// equal { nth { 1 2 3 4 5 } 4 } 4
	// equal { nth { "a" "b" "c" "d" "e" } 2 } "b"
	// ; equal { nth "abcde" 3 } "c"
	// equal { nth list { 10 20 30 40 } 2 } 20
	// error { nth list { 10 20 30 40 } 0 }
	// equal { table { 'a } { 1 } |format\xlsx |nth 1 |type? } 'integer
	// ; equal { nth table { 'a 'b } { 1 2 } { 3 4 } 2 } table-row { 'a 3 'b 4 }
	// Args:
	// * collection: Block, list, string, table, vector, matrix or bytes to get an item from
	// * n: Position of the item to retrieve (1-based)
	// Returns:
	// * the item at position n in the collection
	"nth": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Retrieves the item at the specified position (1-based indexing) from a collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return getFrom(ps, arg0, arg1, true)
			/* switch num := arg1.(type) {
			case env.Integer:
				switch s1 := arg0.(type) {
				case env.Block:
					if num.Value > int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Block has less than %d elements.", num.Value), "nth")
					}
					return s1.Series.Get(int(num.Value - 1))
				case env.List:
					if num.Value > int64(len(s1.Data)) {
						return MakeBuiltinError(ps, fmt.Sprintf("List has less than %d elements.", num.Value), "nth")
					}
					return env.ToRyeValue(s1.Data[int(num.Value-1)])
				case env.String:
					str := []rune(s1.Value)
					if num.Value > int64(len(str)) {
						return MakeBuiltinError(ps, fmt.Sprintf("String has less than %d elements.", num.Value), "nth")
					}
					return *env.NewString(string(str[num.Value-1 : num.Value]))
				case env.Table:
					rows := s1.GetRows()
					if num.Value > int64(len(rows)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Spreadhseet has less than %d rows.", num.Value), "nth")
					}
					return rows[num.Value-1]
				case *env.Table:
					rows := s1.GetRows()
					if num.Value > int64(len(rows)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Spreadhseet has less than %d rows.", num.Value), "nth")
					}
					return rows[num.Value-1]
				default:
					return MakeArgError(ps, 1,
						[]env.Type{env.BlockType, env.ListType, env.StringType, env.TableType},
						"nth")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "nth")
			}*/
		},
	},

	// Tests:
	// equal { pick { 10 20 30 40 } { 2 4 } } { 20 40 }
	// equal { pick { "a" "b" "c" } { 1 } } { "a" }
	// equal { pick "abcdef" { 1 3 5 } } "ace"
	// equal { pick list { 10 20 30 } { 1 3 } } list { 10 30 }
	// error { pick { 1 2 3 } { 5 } }
	// Args:
	// * collection: Block, list or string to select items from
	// * positions: Block of integer positions to select (1-based)
	// Returns:
	// * a new collection containing the elements at the requested positions
	"pick": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Selects the elements at the given 1-based positions from a collection, in the order given.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch positions := arg1.(type) {
			case env.Block:
				idxs := make([]int, len(positions.Series.S))
				for i, p := range positions.Series.S {
					pi, ok := p.(env.Integer)
					if !ok {
						return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "pick")
					}
					idxs[i] = int(pi.Value)
				}
				switch s1 := arg0.(type) {
				case env.Block:
					res := make([]env.Object, len(idxs))
					for i, idx := range idxs {
						if idx < 1 || idx > len(s1.Series.S) {
							return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds (block length is %d)", idx, len(s1.Series.S)), "pick")
						}
						res[i] = s1.Series.Get(idx - 1)
					}
					return *env.NewBlock(*env.NewTSeries(res))
				case env.List:
					res := make([]any, len(idxs))
					for i, idx := range idxs {
						if idx < 1 || idx > len(s1.Data) {
							return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds (list length is %d)", idx, len(s1.Data)), "pick")
						}
						res[i] = s1.Data[idx-1]
					}
					return *env.NewList(res)
				case env.String:
					runes := []rune(s1.Value)
					var bu strings.Builder
					for _, idx := range idxs {
						if idx < 1 || idx > len(runes) {
							return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds (string length is %d)", idx, len(runes)), "pick")
						}
						bu.WriteRune(runes[idx-1])
					}
					return *env.NewString(bu.String())
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType}, "pick")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.BlockType}, "pick")
			}
		},
	},

	// Tests:
	// equal { pluck { { "name" "a" "val" 1 } { "name" "b" "val" 2 } } 1 } { "a" "b" }
	// equal { pluck list { { 1 2 } { 3 4 } } 0 } { 1 3 }
	// equal { pluck { } "x" } { }
	// Args:
	// * collection: Block or list of dicts/rows to extract from
	// * key: String key, word column name, or integer index to extract from each element
	// Returns:
	// * a new block with the extracted value from each element
	"pluck": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Extracts the value of a key from each element of a collection (shorthand for map with ->).",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// Normalize the key to a value type that getFrom understands.
			var key env.Object
			switch k := arg1.(type) {
			case env.String:
				key = k
			case env.Word:
				key = env.String{Value: ps.Idx.GetWord(k.Index)}
			case env.Tagword:
				key = env.String{Value: ps.Idx.GetWord(k.Index)}
			case env.Integer:
				key = k
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.WordType, env.IntegerType}, "pluck")
			}
			switch coll := arg0.(type) {
			case env.Collection:
				l := coll.Length()
				newl := make([]env.Object, l)
				for i := 0; i < l; i++ {
					r := getFrom(ps, coll.Get(i), key, false)
					if ps.ErrorFlag || ps.FailureFlag {
						return r
					}
					newl[i] = r
				}
				return *env.NewBlock(*env.NewTSeries(newl))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "pluck")
			}
		},
	},

	// Tests:
	// equal { dict { "a" 1 "b" 2 "c" 3 } |values } list { 1 2 3 }
	// equal { dict { "x" 10 "y" 20 } |values |length? } 2
	// Args:
	// * dict: Dictionary object to extract values from
	// Returns:
	// * list containing all values from the dictionary
	"values": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Extracts all values from a dictionary and returns them as a list.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch dict := arg0.(type) {
			case env.Dict:
				// Iterate keys in sorted order so the values order is deterministic
				// (Go map iteration order is random).
				keys := make([]string, 0, len(dict.Data))
				for k := range dict.Data {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				newl := make([]any, 0, len(keys))
				for _, k := range keys {
					newl = append(newl, dict.Data[k])
				}
				return *env.NewList(newl)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.DictType}, "values", arg0)
			}
		},
	},

	// Tests:
	// equal { sort { 6 12 1 } } { 1 6 12 }
	// equal { sort x: { 6 12 1 } x } { 6 12 1 }
	// equal { sort { "b" "c" "a" } } { "a" "b" "c" }
	// equal { sort list { 5 3 1 4 } } list { 1 3 4 5 }
	// equal { sort "cba" } "abc"
	// equal { sort { 3.14 1.41 2.71 } } { 1.41 2.71 3.14 }
	// Args:
	// * collection: Block, list or string to sort
	// Returns:
	// * a new collection with items sorted in ascending order
	"sort": { // TODO -- make sort (not in place) and  decide if sort will only work on ref
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a new collection with items sorted in ascending order.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				copied := make([]env.Object, len(block.Series.S))
				copy(copied, block.Series.S)
				sort.Stable(RyeBlockSort(copied))
				return *env.NewBlock(*env.NewTSeries(copied))
			case env.List:
				copied := make([]any, len(block.Data))
				copy(copied, block.Data)
				sort.Stable(RyeListSort(copied))
				return *env.NewList(copied)
			case env.String:
				copied := []rune(block.Value)
				// copy(copied, block.Data)
				sort.Stable(RyeStringSort(copied))
				return *env.NewString(string(copied))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType}, "sort", arg0)
			}
		},
	},

	// Tests:
	// error { x: { 6 12 1 } , sort! x }
	// equal { x: ref { 6 12 1 } , sort! x , x } { 1 6 12 }
	// equal { x: ref list { 5 3 1 4 } , sort! x , x } list { 1 3 4 5 }
	// Args:
	// * collection: Reference to a block or list to sort in-place
	// Returns:
	// * the sorted collection (same reference, modified in-place)
	"sort!": { // TODO -- make sort (not in place) and  decide if sort will only work on ref
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Sorts a block or list in-place in ascending order and returns the modified collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case *env.Block:
				ss := block.Series.S
				sort.Stable(RyeBlockSort(ss))
				return *env.NewBlock(*env.NewTSeries(ss))
			case *env.List:
				ss := block.Data
				sort.Stable(RyeListSort(ss))
				return *env.NewList(ss)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType}, "sort!", arg0) // TODO make it report ref
			}
		},
	},

	// Tests:
	// equal { sort\by { 6 12 1 } fn { a b } { a < b } } { 1 6 12 }
	// equal { sort\by { 6 12 1 } fn { a b } { a > b } } { 12 6 1 }
	// equal { sort\by { { x 6 } { x 12 } { x 1 } } fn { a b } { second a |< second b } } { { x 1 } { x 6 } { x 12 } }
	// equal { sort\by list { 5 3 1 4 } fn { a b } { a > b } } list { 5 4 3 1 }
	// equal { sort\by { 6 12 1 } ?_> } { 12 6 1 }
	// Args:
	// * collection: Block or list to sort
	// * comparator: Function or builtin that takes two arguments and returns a truthy value if they are in the correct order
	// Returns:
	// * a new collection with items sorted according to the comparator function
	"sort\\by": { // TODO -- make sort (not in place) and  decide if sort will only work on ref
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Creates a new collection with items sorted according to a custom comparison function.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				switch fn := arg1.(type) {
				case env.Function, env.Builtin:
					// Validate that the collection is not empty
					if len(block.Series.S) == 0 {
						return *env.NewBlock(*env.NewTSeries([]env.Object{}))
					}

					// Create a defensive copy to avoid modifying the original
					copied := make([]env.Object, len(block.Series.S))
					copy(copied, block.Series.S)

					// Defer panic recovery to handle comparison function errors
					defer func() {
						if r := recover(); r != nil {
							// Log the panic but don't crash - the sort methods already handle this
						}
					}()

					// Create the custom sorter
					sorter := RyeBlockCustomSort{copied, fn, ps}

					// Perform the sort with error handling
					sort.Stable(sorter)

					// Check if any errors occurred during sorting
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during custom sorting - comparison function may have failed", "sort\\by")
					}

					return *env.NewBlock(*env.NewTSeries(copied))
				default:
					return MakeArgError(ps, 2, []env.Type{env.FunctionType, env.BuiltinType}, "sort\\by")
				}
			case env.List:
				switch fn := arg1.(type) {
				case env.Function, env.Builtin:
					// Validate that the collection is not empty
					if len(block.Data) == 0 {
						return *env.NewList([]any{})
					}

					// Create a defensive copy to avoid modifying the original
					copied := make([]any, len(block.Data))
					copy(copied, block.Data)

					// Defer panic recovery to handle comparison function errors
					defer func() {
						if r := recover(); r != nil {
							// Log the panic but don't crash - the sort methods already handle this
						}
					}()

					// Create the custom sorter
					sorter := RyeListCustomSort{copied, fn, ps}

					// Perform the sort with error handling
					sort.Stable(sorter)

					// Check if any errors occurred during sorting
					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during custom sorting - comparison function may have failed", "sort\\by")
					}

					return *env.NewList(copied)
				default:
					return MakeArgError(ps, 2, []env.Type{env.FunctionType, env.BuiltinType}, "sort\\by")
				}
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType}, "sort\\by", arg0)
			}
		},
	},

	// Tests:
	// equal { sort\by\key { 6 12 1 } { * -1 } } { 12 6 1 }
	// equal { sort\by\key { 6 12 1 } { + 0 } } { 1 6 12 }
	// equal { sort\by\key { { x 6 } { x 12 } { x 1 } } { .second } } { { x 1 } { x 6 } { x 12 } }
	// equal { sort\by\key { "abc" "a" "ab" } { .length? } } { "a" "ab" "abc" }
	// equal { sort\by\key list { 5 3 1 4 } { * -1 } } list { 5 4 3 1 }
	// equal { sort\by\key { "abc" "a" "ab" } ?length? } { "a" "ab" "abc" }
	// equal { sort\by\key { 6 12 1 } fn { x } { x * -1 } } { 12 6 1 }
	// Args:
	// * collection: Block or list to sort
	// * key-fn: Block, builtin, or function that transforms each value to a sortable key (evaluated once per element)
	// Returns:
	// * a new collection with items sorted according to the computed keys
	"sort\\by\\key": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Efficiently sorts a collection by pre-computing a sort key for each element using a key function. Much faster than sort\\by for large datasets (Schwartzian Transform).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				switch keyFn := arg1.(type) {
				case env.Block, env.Builtin, env.Function:
					// Validate that the collection is not empty
					if len(block.Series.S) == 0 {
						return *env.NewBlock(*env.NewTSeries([]env.Object{}))
					}

					// Create a defensive copy
					copied := make([]env.Object, len(block.Series.S))
					copy(copied, block.Series.S)

					// Phase 1: Transform - compute keys for all elements (O(n))
					type indexedItem struct {
						value env.Object
						key   env.Object
						index int // for stable sort
					}

					items := make([]indexedItem, len(copied))
					var lc LoopCaller

					for i, val := range copied {
						// Evaluate the key callable with the current value
						key := callCallable1(ps, keyFn, val, &lc)

						if ps.ErrorFlag || ps.FailureFlag {
							return MakeBuiltinError(ps, "Error during key evaluation", "sort\\by\\key")
						}

						items[i] = indexedItem{
							value: val,
							key:   key,
							index: i,
						}
					}

					// Phase 2: Sort using native comparison on cached keys (O(n log n))
					sort.SliceStable(items, func(i, j int) bool {
						// Use native comparison on the pre-computed keys
						return lesserThanNew(items[i].key, items[j].key)
					})

					// Phase 3: Untransform - extract sorted values (O(n))
					result := make([]env.Object, len(items))
					for i, item := range items {
						result[i] = item.value
					}

					return *env.NewBlock(*env.NewTSeries(result))
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "sort\\by\\key")
				}
			case env.List:
				switch keyFn := arg1.(type) {
				case env.Block, env.Builtin, env.Function:
					// Validate that the collection is not empty
					if len(block.Data) == 0 {
						return *env.NewList([]any{})
					}

					// Create a defensive copy
					copied := make([]any, len(block.Data))
					copy(copied, block.Data)

					// Phase 1: Transform - compute keys for all elements (O(n))
					type indexedItem struct {
						value any
						key   env.Object
						index int
					}

					items := make([]indexedItem, len(copied))
					var lc LoopCaller

					for i, val := range copied {
						ryeVal := env.ToRyeValue(val)

						// Evaluate the key callable with the current value
						key := callCallable1(ps, keyFn, ryeVal, &lc)

						if ps.ErrorFlag || ps.FailureFlag {
							return MakeBuiltinError(ps, "Error during key evaluation", "sort\\by\\key")
						}

						items[i] = indexedItem{
							value: val,
							key:   key,
							index: i,
						}
					}

					// Phase 2: Sort using native comparison on cached keys (O(n log n))
					sort.SliceStable(items, func(i, j int) bool {
						// Use native comparison on the pre-computed keys
						return lesserThanNew(items[i].key, items[j].key)
					})

					// Phase 3: Untransform - extract sorted values (O(n))
					result := make([]any, len(items))
					for i, item := range items {
						result[i] = item.value
					}

					return *env.NewList(result)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "sort\\by\\key")
				}
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType}, "sort\\by\\key", arg0)
			}
		},
	},

	// Tests:
	// equal { list { 3 2 3 5 3 2 } .unique |sort } list { 2 3 5 }
	// equal { unique list { 1 1 2 2 3 } |sort } list { 1 2 3 }
	// equal { unique list { 1 1 2 2 } |sort } list { 1 2 }
	// equal { unique { 1 1 2 2 3 } |sort } { 1 2 3 }
	// equal { unique { 1 1 2 2 } |sort } { 1 2 }
	// equal { unique "aabbc" |length? } 3
	// equal { unique "ab" |length? } 2
	// Args:
	// * collection: Block, list or string to remove duplicates from
	// Returns:
	// * a new collection with duplicate values removed
	"unique": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a new collection with duplicate values removed, keeping only the first occurrence of each value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.List:
				return *env.NewList(util.RemoveDuplicateValues(block.Data))
			case env.Block:
				uniqueList := util.RemoveDuplicate(ps, block.Series.S)
				return *env.NewBlock(*env.NewTSeries(uniqueList))
			case env.String:
				unique := util.RemoveDuplicatesString(block.Value)
				return *env.NewString(unique)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.ListType, env.BlockType, env.StringType}, "unique", arg0)
			}
		},
	},

	// Tests:
	// equal { frequencies { 1 2 1 3 2 1 } } { { 1 3 } { 2 2 } { 3 1 } }
	// equal { frequencies { 1 2 1 3 2 1 } |sort\by\key ?second } { { 3 1 } { 2 2 } { 1 3 } }
	// equal { frequencies { "a" "b" "a" } } { { "a" 2 } { "b" 1 } }
	// equal { frequencies "abca" } { { "a" 2 } { "b" 1 } { "c" 1 } }
	// equal { frequencies list { 1 1 2 } |first |first } 1
	// equal { frequencies list { 1 1 2 } |first |second } 2
	// equal { frequencies { } } { }
	// equal { frequencies { 1 2 1 } |first |first |type? } 'integer
	// Args:
	// * collection: Block, list or string to count values in
	// Returns:
	// * Block of pair blocks for Block/String input, List of pair lists for List input
	"frequencies": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns pairs of each distinct value and its occurrence count, preserving key types instead of converting them to dictionary strings.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			type freqEntry struct {
				key   env.Object
				count int64
			}
			entries := make([]freqEntry, 0)
			index := make(map[string]int)

			add := func(obj env.Object) {
				if obj == nil {
					obj = env.Void{}
				}
				key := fmt.Sprintf("%d:%s", obj.Type(), obj.Inspect(*ps.Idx))
				if i, ok := index[key]; ok {
					entries[i].count++
					return
				}
				index[key] = len(entries)
				entries = append(entries, freqEntry{key: obj, count: 1})
			}

			switch coll := arg0.(type) {
			case env.Block:
				for _, obj := range coll.Series.S {
					add(obj)
				}
				result := make([]env.Object, 0, len(entries))
				for _, entry := range entries {
					pair := *env.NewBlock(*env.NewTSeries([]env.Object{entry.key, *env.NewInteger(entry.count)}))
					result = append(result, pair)
				}
				return *env.NewBlock(*env.NewTSeries(result))

			case env.List:
				for _, val := range coll.Data {
					add(env.ToRyeValue(val))
				}
				result := make([]any, 0, len(entries))
				for _, entry := range entries {
					result = append(result, *env.NewList([]any{env.RyeToRaw(entry.key, ps.Idx), entry.count}))
				}
				return *env.NewList(result)

			case env.String:
				for _, ch := range coll.Value {
					add(*env.NewString(string(ch)))
				}
				result := make([]env.Object, 0, len(entries))
				for _, entry := range entries {
					pair := *env.NewBlock(*env.NewTSeries([]env.Object{entry.key, *env.NewInteger(entry.count)}))
					result = append(result, pair)
				}
				return *env.NewBlock(*env.NewTSeries(result))

			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.ListType, env.StringType}, "frequencies", arg0)
			}
		},
	},

	// Tests:
	// equal { reverse { 3 1 2 3 } } { 3 2 1 3 }
	// equal { reverse "abcd" } "dcba"
	// equal { reverse "aé😀" } "😀éa"
	// equal { reverse list { 1 2 3 4 } } list { 4 3 2 1 }
	// equal { reverse table { 'a 'b } { 1 2 3 4 } } table { 'a 'b } { 3 4 1 2 }
	// equal { reverse table { 'a 'b } { } } table { 'a 'b } { }
	// equal { reverse { } } { }
	// Args:
	// * collection: Block, list, string or table to reverse
	// Returns:
	// * a new collection with items in reverse order (for table: rows reversed)
	"reverse": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a new collection with items in reverse order from the input collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				a := make([]env.Object, len(block.Series.S))
				copy(a, block.Series.S)
				for left, right := 0, len(a)-1; left < right; left, right = left+1, right-1 {
					a[left], a[right] = a[right], a[left]
				}
				// sort.Stable(RyeBlockSort(ss))
				return *env.NewBlock(*env.NewTSeries(a))
			case env.String:
				runes := []rune(block.Value)
				for left, right := 0, len(runes)-1; left < right; left, right = left+1, right-1 {
					runes[left], runes[right] = runes[right], runes[left]
				}
				return *env.NewString(string(runes))
			case env.Table:
				reversed := reverseTableRows(block)
				return reversed
			case *env.Table:
				reversed := reverseTableRows(*block)
				return &reversed
			case env.List: // TODO - check if this all is needed, decide in global if list is a temporary data format or keeper
				//                                                should list turn to block after being processed or remain lists?
				// Create slice of env.Object
				dataSlice := make([]env.Object, 0)
				for _, v := range block.Data {
					dataSlice = append(dataSlice, env.ToRyeValue(v))
				}
				// Reverse slice data
				for left, right := 0, len(dataSlice)-1; left < right; left, right = left+1, right-1 {
					dataSlice[left], dataSlice[right] = dataSlice[right], dataSlice[left]
				}
				// Create list frol slice data
				reverseList := make([]any, 0, len(dataSlice))
				for _, value := range dataSlice {
					reverseList = append(reverseList, value)
				}
				return *env.NewList(reverseList)
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.StringType, env.ListType, env.TableType}, "reverse", arg0)
			}
		},
	},

	// Tests:
	// error { reverse! { 3 1 2 3 } }
	// equal { reverse! ref { 3 1 2 3 } } { 3 2 1 3 }
	// equal { x: ref list { 1 2 3 } , reverse! x , x } list { 3 2 1 }
	// equal { x: ref table { 'a 'b } { 1 2 3 4 } , reverse! x , x } table { 'a 'b } { 3 4 1 2 }
	// Args:
	// * collection: Reference to a block, list or table to reverse in-place
	// Returns:
	// * the reversed collection (same reference, modified in-place)
	"reverse!": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Reverses a block or list in-place and returns the modified collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case *env.Block:
				a := block.Series.S
				for left, right := 0, len(a)-1; left < right; left, right = left+1, right-1 {
					a[left], a[right] = a[right], a[left]
				}
				// sort.Stable(RyeBlockSort(ss))
				return *env.NewBlock(*env.NewTSeries(a))
			case *env.List:
				// Create slice of env.Object
				dataSlice := block.Data
				// Reverse slice data
				for left, right := 0, len(dataSlice)-1; left < right; left, right = left+1, right-1 {
					dataSlice[left], dataSlice[right] = dataSlice[right], dataSlice[left]
				}
				return *env.NewList(dataSlice)
			case *env.Table:
				rows := block.Rows
				for left, right := 0, len(rows)-1; left < right; left, right = left+1, right-1 {
					rows[left], rows[right] = rows[right], rows[left]
				}
				for i := range rows {
					rows[i].Uplink = block
				}
				block.Indexes = nil
				return block
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType, env.StringType, env.ListType, env.TableType}, "reverse!", arg0)
			}
		},
	},

	// Tests:
	// equal { { 2 3 } |prepend 1 } { 1 2 3 }
	// equal { { } |prepend 1 } { 1 }
	// equal { { 2 3 } |prepend { 1 } } { { 1 } 2 3 }
	// error { prepend 1 2 }
	// Args:
	// * block: Block to prepend to
	// * value: Value to put at the beginning of the new block
	// Returns:
	// * a new block with value prepended; the original block is not modified
	"prepend": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns a new block with the value prepended. The original block is not modified.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch block := arg0.(type) {
			case env.Block:
				items := block.Series.GetAll()
				result := make([]env.Object, 0, len(items)+1)
				result = append(result, arg1)
				result = append(result, items...)
				return *env.NewBlock(*env.NewTSeries(result))
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType}, "prepend", arg0)
			}
		},
	},

	// Tests:
	// equal { "abcd" .concat "cde" } "abcdcde"
	// equal { concat { 1 2 3 4 } { 2 4 5 } } { 1 2 3 4 2 4 5 }
	// equal { 123 .concat "abc" } "123abc"
	// equal { https://example.com/ .concat "path" |type? } 'uri
	// equal { { 1 } .concat { 2 } .concat { 3 } } { 1 2 3 }
	// Args:
	// * value1: First value (string, integer, block, uri) to concatenate
	// * value2: Second value to concatenate with the first
	// Returns:
	// * result of concatenating the two values
	"concat": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Joins two series values together.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Integer:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strconv.Itoa(int(s1.Value)) + s2.Value)
				case env.Integer:
					return *env.NewString(strconv.Itoa(int(s1.Value)) + strconv.Itoa(int(s2.Value)))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType}, "concat")
				}
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(s1.Value + s2.Value)
				case env.Integer:
					return *env.NewString(s1.Value + strconv.Itoa(int(s2.Value)))
				case env.Uri:
					return *env.NewString(s1.Value + s2.GetFullUri(*ps.Idx))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.UriType}, "concat")
				}
			case env.Uri:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+s2.Value)
				case env.Integer:
					return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+strconv.Itoa(int(s2.Value)))
				case env.Uri:
					return *env.NewUri(ps.Idx, s1.Scheme, filepath.Join(s1.Path, s2.Path))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.UriType}, "concat")
				}
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					// Copy: appending in place to s1's backing array lets two
					// concats of the same block overwrite each other's results.
					s1.Series.S = slices.Concat(s1.Series.S, b2.Series.GetAll())
					return s1
				case env.Object:
					s1.Series.S = slices.Concat(s1.Series.S, []env.Object{b2})
					return s1
				default:
					return MakeBuiltinError(ps, "If Arg 1 is Block then Arg 2 should be Block or Object type.", "concat")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType, env.StringType, env.BlockType, env.UriType}, "concat")
			}
		},
	},

	// Tests:
	// equal { "A" ++ "b" } "Ab"
	// equal { "A" ++ 1 } "A1"
	// equal { { 1 2 } ++ { 3 4 } } { 1 2 3 4 }
	// equal { dict { "a" 1 } | ++ { "b" 2 } } dict { "a" 1 "b" 2 }
	// equal { dict { "a" 1 } | ++ dict { "b" 2 } } dict { "a" 1 "b" 2 }
	// equal { ( file "a/b" ) ++ ( file "c/d" ) |kind? } 'file-uri
	// Args:
	// * value1: First value (string, block, dict, etc.)
	// * value2: Second value to join
	// Returns:
	// * result of joining the values, type depends on input types
	"_++": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Joins two values together, with behavior depending on types: concatenates strings, joins blocks, merges dictionaries, etc.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Integer:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strconv.Itoa(int(s1.Value)) + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.DecimalType}, "_++")
				}
			case env.Decimal:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(strconv.FormatFloat(s1.Value, 'f', -1, 64) + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.DecimalType}, "_++")
				}
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewString(s1.Value + s2.Value)
				case env.Integer:
					return *env.NewString(s1.Value + strconv.Itoa(int(s2.Value)))
				case env.Decimal:
					return *env.NewString(s1.Value + strconv.FormatFloat(s2.Value, 'f', -1, 64))
				case env.Boolean:
					bVal := "false"
					if s2.Value {
						bVal = "true"
					}
					return *env.NewString(s1.Value + bVal)
				case env.Uri:
					return *env.NewString(s1.Value + s2.GetFullUri(*ps.Idx))
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.DecimalType}, "_++")
				}
			case env.Secret:
				switch s2 := arg1.(type) {
				case env.Secret:
					return *env.NewSecret(s1.Value + s2.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.SecretType}, "_++")
				}
			case env.Uri:
				switch s2 := arg1.(type) {
				case env.String:
					return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+s2.Value)
				case env.Integer:
					return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+strconv.Itoa(int(s2.Value)))
				case env.Uri:
					return *env.NewUri(ps.Idx, s1.Scheme, filepath.Join(s1.Path, s2.Path))
				case env.Block: // -- TODO turn tagwords and valvar sb strings.Builderues to uri encoded values , turn files into paths ... think more about it
					var str strings.Builder
					sepa := ""
					for i := 0; i < s2.Series.Len(); i++ {
						switch node := s2.Series.Get(i).(type) {
						case env.Word:
							_, err := str.WriteString(sepa + ps.Idx.GetWord(node.Index) + "=")
							if err != nil {
								return MakeBuiltinError(ps, "WriteString failed for Word type.", "_++")
							}
							sepa = "&"
						case env.String:
							_, err := str.WriteString(node.Value)
							if err != nil {
								return MakeBuiltinError(ps, "WriteString failed for String type.", "_++")
							}
						case env.Integer:
							_, err := str.WriteString(strconv.Itoa(int(node.Value)))
							if err != nil {
								return MakeBuiltinError(ps, "WriteString failed for Integer type.", "_++")
							}
						case env.Uri:
							_, err := str.WriteString(node.GetPath())
							if err != nil {
								return MakeBuiltinError(ps, "WriteString failed for Uri type.", "_++")
							}
						default:
							return MakeBuiltinError(ps, "Value in node is not word, string, int or uri type.", "_++")
						}
					}
					return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+str.String())
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.UriType, env.BlockType}, "_++")
				}
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					s := &s1.Series
					s1.Series = *s.AppendMul(b2.Series.GetAll())
					return s1
				default:
					return MakeBuiltinError(ps, "Value in Block is not block type.", "_++")
				}
			case env.Dict:
				switch b2 := arg1.(type) {
				case env.Dict:
					return env.MergeTwoDicts(s1, b2)
				case env.Block:
					return env.MergeDictAndBlock(s1, b2.Series, ps.Idx)
				default:
					return MakeArgError(ps, 2, []env.Type{env.DictType, env.BlockType}, "_++")
				}
			case env.TableRow:
				switch b2 := arg1.(type) {
				case env.Dict:
					return env.AddTableRowAndDict(s1, b2)
				case env.Block:
					return env.AddTableRowAndBlock(s1, b2.Series, ps.Idx)
				default:
					return MakeArgError(ps, 2, []env.Type{env.DictType, env.BlockType}, "_++")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType, env.DictType, env.TableRowType, env.TimeType, env.UriType}, "_++")
			}
		},
	},

	/*
			case env.String:
			switch s2 := arg1.(type) {
			case env.String:
				return *env.NewString(s1.Value + s2.Value)
			case env.Integer:
				return *env.NewString(s1.Value + strconv.Itoa(int(s2.Value)))
			case env.Decimal:
				return *env.NewString(s1.Value + strconv.FormatFloat(s2.Value, 'f', -1, 64))
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.DecimalType}, "_+")
			}
		case env.Uri:
			switch s2 := arg1.(type) {
			case env.String:
				return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+s2.Value)
			case env.Integer:
				return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+strconv.Itoa(int(s2.Value)))
			case env.Block: // -- TODO turn tagwords and valvar sb strings.Builderues to uri encoded values , turn files into paths ... think more about it
				var str strings.Builder
				sepa := ""
				for i := 0; i < s2.Series.Len(); i++ {
					switch node := s2.Series.Get(i).(type) {
					case env.Word:
						_, err := str.WriteString(sepa + ps.Idx.GetWord(node.Index) + "=")
						if err != nil {
							return MakeBuiltinError(ps, "WriteString failed for Word type.", "_+")
						}
						sepa = "&"
					case env.String:
						_, err := str.WriteString(node.Value)
						if err != nil {
							return MakeBuiltinError(ps, "WriteString failed for String type.", "_+")
						}
					case env.Integer:
						_, err := str.WriteString(strconv.Itoa(int(node.Value)))
						if err != nil {
							return MakeBuiltinError(ps, "WriteString failed for Integer type.", "_+")
						}
					case env.Uri:
						_, err := str.WriteString(node.GetPath())
						if err != nil {
							return MakeBuiltinError(ps, "WriteString failed for Uri type.", "_+")
						}
					default:
						return MakeBuiltinError(ps, "Value in node is not word, string, int or uri type.", "_+")
					}
				}
				return *env.NewUri(ps.Idx, s1.Scheme, s1.Path+str.String())
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.IntegerType, env.BlockType}, "_+")
			}
		case env.Block:
			switch b2 := arg1.(type) {
			case env.Block:
				s := &s1.Series
				s1.Series = *s.AppendMul(b2.Series.GetAll())
				return s1
			default:
				return MakeBuiltinError(ps, "Value in Block is not block type.", "_+")
			}
		case env.Dict:
			switch b2 := arg1.(type) {
			case env.Dict:
				return env.MergeTwoDicts(s1, b2)
			case env.Block:
				return env.MergeDictAndBlock(s1, b2.Series, ps.Idx)
			default:
				return MakeArgError(ps, 2, []env.Type{env.DictType, env.BlockType}, "_+")
			}
		case env.TableRow:
			switch b2 := arg1.(type) {
			case env.Dict:
				return env.AddTableRowAndDict(s1, b2)
			case env.Block:
				return env.AddTableRowAndBlock(s1, b2.Series, ps.Idx)
			default:
				return MakeArgError(ps, 2, []env.Type{env.DictType, env.BlockType}, "_+")
			}

	*/

	// Tests:
	// ; equal { "abcd" .union "cde" } "abcde"
	// equal { union { 1 2 3 4 } { 2 4 5 } |length? } 5 ; order is not certain
	// equal { union list { 1 2 3 4 } list { 2 4 5 } |length? } 5 ; order is not certain
	// equal { union { 8 2 } { 1 9 } |sort } { 1 2 8 9 }
	// equal { union { 1 2 } { } |sort } { 1 2 }
	// equal { union { } { 1 9 } |sort }  { 1 9 }
	// equal { union { } { } } { }
	// equal { union list { 1 2 } list { 1 2 3 4 } |sort } list { 1 2 3 4 }
	// equal { union list { 1 2 } list { 1 } |sort } list { 1 2 }
	// equal { union list { 1 2 } list { } |sort } list { 1 2 }
	// equal { union list { } list { 1 2 } |sort } list { 1 2 }
	// equal { union list { } list { } } list { }
	// Args:
	// * collection1: First block or list
	// * collection2: Second block or list
	// Returns:
	// * a new collection containing all unique values from both collections
	"union": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Combines two collections, removing any duplicate values to create a union of all unique values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					union := util.UnionOfBlocks(ps, s1, b2)
					return *env.NewBlock(*env.NewTSeries(union))
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "union")
				}
			case env.List:
				switch l2 := arg1.(type) {
				case env.List:
					union := util.UnionOfLists(ps, s1, l2)
					return *env.NewList(union)
				default:
					return MakeArgError(ps, 2, []env.Type{env.ListType}, "union")
				}
			case env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Union(s2)
				case *env.Bunch:
					return s1.Union(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "union")
				}
			case *env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Union(s2)
				case *env.Bunch:
					return s1.Union(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "union")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType, env.BunchType}, "union")
			}
		},
	},

	// Tests:
	// equal { range 1 5 } { 1 2 3 4 5 }
	// equal { range 5 10 } { 5 6 7 8 9 10 }
	// equal { range -2 2 } { -2 -1 0 1 2 }
	// equal { range 3 3 } { 3 }
	// Args:
	// * start: Integer starting value (inclusive)
	// * end: Integer ending value (inclusive)
	// Returns:
	// * a block containing all integers from start to end, inclusive
	"range": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a block containing all integers from start to end, inclusive. Requires start <= end and at most 16777216 elements.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch i1 := arg0.(type) {
			case env.Integer:
				switch i2 := arg1.(type) {
				case env.Integer:
					if i2.Value < i1.Value {
						return MakeBuiltinError(ps, "End must not be less than start.", "range")
					}
					// Unsigned subtraction represents the full signed span without overflow.
					span := uint64(i2.Value) - uint64(i1.Value)
					if span >= maxRangeElements {
						return MakeBuiltinError(ps, "Range exceeds the limit of 16777216 elements.", "range")
					}
					objs := make([]env.Object, int(span)+1)
					for idx := range objs {
						objs[idx] = *env.NewInteger(i1.Value + int64(idx))
					}
					return *env.NewBlock(*env.NewTSeries(objs))
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "range")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.IntegerType}, "range")
			}
		},
	},
	// Tests:
	// equal { { } .is-empty } true
	// equal { dict { } |is-empty } true
	// equal { table { 'a 'b } { } |is-empty } true
	// equal { "abc" .is-empty } false
	// equal { { 1 2 3 } .is-empty } false
	// Args:
	// * collection: String, block, dict, list, table, context or vector to check
	// Returns:
	// * boolean true if the collection is empty, false otherwise
	"is-empty": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Checks if a collection is empty, returning true if empty and false otherwise.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewBoolean(len(s1.Value) == 0)
			case env.Dict:
				return *env.NewBoolean(len(s1.Data) == 0)
			case env.List:
				return *env.NewBoolean(len(s1.Data) == 0)
			case env.Bunch:
				return *env.NewBoolean(len(s1.Data) == 0)
			case *env.Bunch:
				return *env.NewBoolean(len(s1.Data) == 0)
			case env.Block:
				return *env.NewBoolean(s1.Series.Len() == 0)
			case env.Table:
				return *env.NewBoolean(len(s1.Rows) == 0)
			case *env.Table:
				return *env.NewBoolean(len(s1.Rows) == 0)
			// case *env.PersistentTable: // TODO: PersistentTable removed temporarily
			// 	return *env.NewBoolean(s1.Length() == 0)
			case *env.RyeCtx:
				return *env.NewBoolean(s1.GetWords(*ps.Idx).Series.Len() == 0)
			case env.Vector:
				return *env.NewBoolean(s1.Value.Len() == 0)
			default:
				// fmt.Println(s1)
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.DictType, env.ListType, env.BunchType, env.BlockType, env.TableType /*env.PersistentTableType,*/, env.VectorType}, "is-empty")
			}
		},
	},
	// Tests:
	// equal { { 1 2 3 } .length? } 3
	// equal { length? "abcd" } 4
	// equal { table { 'val } { 1 2 3 4 } |length? } 4
	// equal { vector { 10 20 30 } |length? } 3
	// equal { dict { "a" 1 "b" 2 } |length? } 2
	// equal { list { 1 2 3 4 5 } |length? } 5
	// equal { table { 'a } { 1 } |format\xlsx |length? |> 100 } true  ; xlsx bytes should have decent length
	// Args:
	// * collection: String, block, dict, list, table, context, vector or bytes to measure
	// Returns:
	// * integer count of elements in the collection
	"length?": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the number of elements in a collection.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewInteger(int64(len([]rune(s1.Value))))
			case env.Dict:
				return *env.NewInteger(int64(len(s1.Data)))
			case env.List:
				return *env.NewInteger(int64(len(s1.Data)))
			case env.Bunch:
				return *env.NewInteger(int64(len(s1.Data)))
			case *env.Bunch:
				return *env.NewInteger(int64(len(s1.Data)))
			case env.Block:
				return *env.NewInteger(int64(s1.Series.Len()))
			case env.Table:
				return *env.NewInteger(int64(len(s1.Rows)))
			case *env.Table:
				return *env.NewInteger(int64(len(s1.Rows)))
			// case *env.PersistentTable: // TODO: PersistentTable removed temporarily
			// 	return *env.NewInteger(int64(s1.Length()))
			case *env.RyeCtx:
				return *env.NewInteger(int64(s1.GetWords(*ps.Idx).Series.Len()))
			case env.Vector:
				return *env.NewInteger(int64(s1.Value.Len()))
			case env.Bytes:
				return *env.NewInteger(int64(len(s1.Value)))
			case env.Markdown:
				return *env.NewInteger(int64(len([]rune(s1.Value))))
			default:
				return MakeArgError2(ps, 2, []env.Type{env.StringType, env.DictType, env.ListType, env.BunchType, env.BlockType, env.TableType /*env.PersistentTableType,*/, env.VectorType, env.BytesType, env.MarkdownType}, "length?", arg0)
			}
		},
	},
	// Tests:
	// equal { { 1 2 3 } .max-idx? } 2
	// equal { max-idx? "abcd" } 3
	// equal { table { 'val } { 1 2 3 4 } |max-idx? } 3
	// equal { vector { 10 20 30 } |max-idx? } 2
	// Args:
	// * collection: String, block, dict, list, table, context or vector to measure
	// Returns:
	// * integer index of the last element in the collection
	"max-idx?": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the maximum valid index in a collection (length? - 1).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				return *env.NewInteger(int64(len([]rune(s1.Value)) - 1))
			case env.Dict:
				return *env.NewInteger(int64(len(s1.Data) - 1))
			case env.List:
				return *env.NewInteger(int64(len(s1.Data) - 1))
			case env.Block:
				return *env.NewInteger(int64(s1.Series.Len() - 1))
			case env.Table:
				return *env.NewInteger(int64(len(s1.Rows) - 1))
			case *env.Table:
				return *env.NewInteger(int64(len(s1.Rows) - 1))
			// case *env.PersistentTable: // TODO: PersistentTable removed temporarily
			// 	return *env.NewInteger(int64(s1.Length() - 1))
			case *env.RyeCtx:
				return *env.NewInteger(int64(s1.GetWords(*ps.Idx).Series.Len() - 1))
			case env.Vector:
				return *env.NewInteger(int64(s1.Value.Len() - 1))
			default:
				return MakeArgError2(ps, 2, []env.Type{env.StringType, env.DictType, env.ListType, env.BlockType, env.TableType /*env.PersistentTableType,*/, env.VectorType}, "length?", arg0)
			}
		},
	},
	// Tests:
	// equal { dict { "a" 1 "b" 2 "c" 3 } |keys |length? } 3
	// equal { table { "a" "b" "c" } { 1 2 3 } |keys |length? } 3
	// ; TODO -- doesn't work yet, .header? also has the same problem -- equal { table { 'a 'b 'c } { 1 2 3 } |keys } { 'a 'b 'c }
	// Args:
	// * collection: Dict or table to extract keys from
	// Returns:
	// * block containing all keys from the dictionary or column names from the table
	"keys": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Extracts the keys from a dictionary or column names from a table as a block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Dict:
				// Sort keys so the result order is deterministic (Go map iteration
				// order is random).
				keyStrs := make([]string, 0, len(s1.Data))
				for k := range s1.Data {
					keyStrs = append(keyStrs, k)
				}
				sort.Strings(keyStrs)
				keys := make([]env.Object, len(keyStrs))
				for i, k := range keyStrs {
					keys[i] = *env.NewString(k)
				}
				return *env.NewBlock(*env.NewTSeries(keys))
			case env.Table:
				return s1.GetColumns()
			default:
				fmt.Println("Error")
			}
			return nil
		},
	},
	// Tests:
	// equal { has-key dict { "a" 1 "b" 2 } "a" } true
	// equal { has-key dict { "a" 1 "b" 2 } "missing" } false
	// equal { ( dict { "a" 1 } ) .has-key 'a } true
	// Args:
	// * dict: Dictionary to inspect
	// * key: String, word or tagword key
	// Returns:
	// * true if the key exists, false otherwise
	"has-key": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Checks whether a dictionary or a context's own fields contain a key, returning true if present or false if not present.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var key string
			var keyIndex int
			haveIndex := false
			switch k := arg1.(type) {
			case env.String:
				key = k.Value
				keyIndex, haveIndex = ps.Idx.GetIndex(key)
			case env.Word:
				keyIndex = k.Index
				key = ps.Idx.GetWord(k.Index)
				haveIndex = true
			case env.Tagword:
				keyIndex = k.Index
				key = ps.Idx.GetWord(k.Index)
				haveIndex = true
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.WordType, env.TagwordType}, "has-key")
			}
			switch container := arg0.(type) {
			case env.Dict:
				_, found := container.Data[key]
				return *env.NewBoolean(found)
			case *env.RyeCtx:
				if !haveIndex {
					return *env.NewBoolean(false)
				}
				_, found := container.GetState()[keyIndex]
				return *env.NewBoolean(found)
			default:
				return MakeArgError(ps, 1, []env.Type{env.DictType, env.ContextType}, "has-key")
			}
		},
	},

	// Tests:
	// equal { { 23 34 45 } -> 1 } 34
	// equal { { "a" "b" "c" } -> 0 } "a"
	// equal { dict { "a" 1 "b" 2 } |-> "b" } 2
	// equal { ref { 23 34 45 } |-> 1 } 34
	// equal { ref dict { "a" 1 "b" 2 } |-> "b" } 2
	// equal { ref list { 10 20 30 } |-> 0 } 10
	// Args:
	// * collection: Block, list, dict or other indexable collection (including refs)
	// * index: Index or key to access
	// Returns:
	// * value at the specified index or key
	"_->": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Accesses a value in a collection by index or key (0-based indexing for blocks and lists).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return getFrom(ps, arg0, arg1, false)
		},
	},
	// Tests:
	// equal { 0 <- { 23 34 45 } } 23
	// equal { 2 <- { "a" "b" "c" } } "c"
	// equal { "a" <- dict { "a" 1 "b" 2 } } 1
	// Args:
	// * index: Index or key to access
	// * collection: Block, list, dict or other indexable collection
	// Returns:
	// * value at the specified index or key
	"_<-": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Accesses a value in a collection by index or key, with reversed argument order (0-based indexing for blocks and lists).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return getFrom(ps, arg1, arg0, false)
		},
	},
	/* "_<-": {
		Argsn: 2,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				switch s2 := arg1.(type) {
				case env.Integer:
					idx := s2.Value
					//					if posMode {
					// 	idx--
					//}
					v := s1.Series.PGet(int(idx))
					ok := true
					if ok {
						return v
					} else {
						ps.FailureFlag = true
						return env.NewError1(5) // NOT_FOUND
					}
				}
				//return getFrom(ps, arg1, arg0, false)
				return nil
			}
			return nil
		},
	},*/
	// Tests:
	// equal { 2 <~ { 23 34 45 } } 34
	// equal { 1 <~ { "a" "b" "c" } } "a"
	// Args:
	// * index: Index to access (1-based)
	// * collection: Block, list or other indexable collection
	// Returns:
	// * value at the specified index
	"_<~": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Accesses a value in a collection by index with reversed argument order (1-based indexing).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return getFrom(ps, arg1, arg0, true)
		},
	},
	// Tests:
	// equal { { 23 34 45 } ~> 1 } 23
	// equal { { "a" "b" "c" } ~> 1 } "a"
	// Args:
	// * collection: Block, list or other indexable collection
	// * index: Index to access (0-based)
	// Returns:
	// * value at the specified index
	"_~>": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Accesses a value in a collection by index (1-based indexing).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return getFrom(ps, arg0, arg1, true)
		},
	},

	// Tests:
	// equal { "abcd" .intersection "cde" } "cd"
	// equal { intersection { 1 2 3 4 } { 2 4 5 } } { 2 4 }
	// equal { intersection { 1 3 5 6 } { 2 3 4 5 } } { 3 5 }
	// equal { intersection { 1 2 3 } { } } {  }
	// equal { intersection { } { 2 3 4  } } { }
	// equal { intersection { 1 2 3 } { 4 5 6 } } { }
	// equal { intersection { } { } } { }
	// equal { intersection list { 1 3 5 6 } list { 2 3 4 5 } } list { 3 5 }
	// equal { intersection list { 1 2 3 } list { } } list {  }
	// equal { intersection list { } list { 2 3 4 } } list { }
	// equal { intersection list { 1 2 3 } list { 4 5 6 } } list { }
	// equal { intersection list { } list { } } list { }
	// Args:
	// * collection1: First string, block or list
	// * collection2: Second string, block or list (same type as first)
	// Returns:
	// * a new collection containing only values that appear in both input collections
	"intersection": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Finds the common elements between two collections, returning only values that appear in both.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					inter := util.IntersectStrings(s1.Value, s2.Value)
					return *env.NewString(inter)
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "intersection")
				}
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					inter := util.IntersectBlocks(ps, s1, b2)
					return *env.NewBlock(*env.NewTSeries(inter))
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "intersection")
				}
			case env.List:
				switch l2 := arg1.(type) {
				case env.List:
					inter := util.IntersectLists(ps, s1, l2)
					return *env.NewList(inter)
				default:
					return MakeArgError(ps, 2, []env.Type{env.ListType}, "intersection")
				}
			case env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Intersection(s2)
				case *env.Bunch:
					return s1.Intersection(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "intersection")
				}
			case *env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Intersection(s2)
				case *env.Bunch:
					return s1.Intersection(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "intersection")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType, env.ListType, env.BunchType}, "intersection")
			}
		},
	},

	// Tests:
	// equal { intersection\by "foobar" "fbx" fn { a b } { a .contains b } } "fb"
	// equal { intersection\by "fooBar" "Fbx" fn { a b } { a .lower .contains lower b } } "fB"
	// equal { intersection\by { "foo" 33 } { 33 33 } fn { a b } { a .contains b } } { 33 }
	// equal { intersection\by { "foo" "bar" 33 } { 42 } fn { a b } { map a { .type? } |contains b .type? } } { 33 }
	// equal { intersection\by { { "foo" x } { "bar" y } } { { "bar" z } } fn { a b } { map a { .first } |contains first b } } { { "bar" y } }
	// equal { intersection\by { 1 2 3 } { 2 3 4 } ?contains } { 2 3 }
	// Args:
	// * collection1: First string or block
	// * collection2: Second string or block
	// * comparator: Function or builtin that takes two arguments and returns a truthy value if they should be considered matching
	// Returns:
	// * a new collection containing values from the first collection that match with values from the second collection according to the comparator
	"intersection\\by": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Finds the intersection of two collections using a custom comparison function to determine matching elements.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					switch s3 := arg2.(type) {
					case env.Function, env.Builtin:
						inter := IntersectStringsCustom(s1, s2, ps, s3)
						if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
							return ps.Res
						}
						return *env.NewString(inter)
					default:
						return MakeArgError(ps, 2, []env.Type{env.FunctionType, env.BuiltinType}, "intersection\\by")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "intersection\\by")
				}
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					switch s3 := arg2.(type) {
					case env.Function, env.Builtin:
						inter := IntersectBlocksCustom(s1, b2, ps, s3)
						if ps.ErrorFlag || ps.ReturnFlag || ps.FailureFlag {
							return ps.Res
						}
						return *env.NewBlock(*env.NewTSeries(inter))
					default:
						return MakeArgError(ps, 3, []env.Type{env.FunctionType, env.BuiltinType}, "intersection\\by")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "intersection\\by")
				}
			/* case env.List:
			switch l2 := arg1.(type) {
			case env.List:
				inter := util.IntersectLists(ps, s1, l2)
				return *env.NewList(inter)
			default:
				return MakeArgError(ps, 2, []env.Type{env.ListType}, "intersection")
			} */
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType, env.ListType}, "intersection")
			}
		},
	},

	// Tests:
	// equal { "abcde" .difference "cde" } "ab"
	// equal { difference { 1 2 3 4 } { 2 4 } } { 1 3 }
	// equal { difference list { "Bob" "Sal" "Joe" } list { "Joe" } } list { "Bob" "Sal" }
	// equal { difference "abc" "bc" } "a"
	// equal { difference "abc" "abc" } ""
	// equal { difference "abc" "" } "abc"
	// equal { difference "" "" } ""
	// equal { difference { 1 3 5 6 } { 2 3 4 5 } } { 1 6 }
	// equal { difference { 1 2 3 } {  } } { 1 2 3 }
	// equal { difference { } { 2 3 4  } } { }
	// equal { difference { } { } } { }
	// equal { difference list { 1 3 5 6 } list { 2 3 4 5 } } list { 1 6 }
	// equal { difference list { 1 2 3 } list {  } } list { 1 2 3 }
	// equal { difference list { } list { 2 3 4 } } list { }
	// equal { difference list { } list { } } list { }
	// Args:
	// * collection1: First string, block or list
	// * collection2: Second string, block or list (same type as first)
	// Returns:
	// * a new collection containing values from the first collection that do not appear in the second collection
	"difference": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a new collection containing elements from the first collection that are not present in the second collection.",
		Pure:   true,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.String:
				switch s2 := arg1.(type) {
				case env.String:
					diff := util.DiffStrings(s1.Value, s2.Value)
					return *env.NewString(diff)
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "difference")
				}
			case env.Block:
				switch b2 := arg1.(type) {
				case env.Block:
					diff := util.DiffBlocks(ps, s1, b2)
					return *env.NewBlock(*env.NewTSeries(diff))
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "difference")
				}
			case env.List:
				switch l2 := arg1.(type) {
				case env.List:
					diff := util.DiffLists(ps, s1, l2)
					return *env.NewList(diff)
				default:
					return MakeArgError(ps, 2, []env.Type{env.ListType}, "difference")
				}
			case env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Difference(s2)
				case *env.Bunch:
					return s1.Difference(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "difference")
				}
			case *env.Bunch:
				switch s2 := arg1.(type) {
				case env.Bunch:
					return s1.Difference(s2)
				case *env.Bunch:
					return s1.Difference(*s2)
				default:
					return MakeArgError(ps, 2, []env.Type{env.BunchType}, "difference")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BlockType, env.ListType, env.BunchType}, "difference")
			}
		},
	},

	// add distinct? and count? functions
	// make functions work with list, which column and row can return

	// Tests:
	// equal { { { 1 2 3 } { 4 5 6 } } .transpose } { { 1 4 } { 2 5 } { 3 6 } }
	// equal { { { 1 4 } { 2 5 } { 3 6 } } .transpose } { { 1 2 3 } { 4 5 6 } }
	// Args:
	// * matrix: Block of blocks representing a matrix
	// Returns:
	// * transposed matrix (rows become columns and columns become rows)
	"transpose": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Transposes a matrix (block of blocks), converting rows to columns and columns to rows.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch blk := arg0.(type) {
			case env.Block:

				// Get the number of subblocks
				rows := len(blk.Series.S)
				if rows == 0 {
					return *env.NewBlock(*env.NewTSeries([]env.Object{}))
				}

				// get the size of first block
				frstBlk, ok := blk.Series.S[0].(env.Block)
				if !ok {
					return MakeBuiltinError(ps, "First element is not block", "transpose")
				}
				cols := len(frstBlk.Series.S)
				// Validate the entire shape before allocating or indexing any row.
				for i, row := range blk.Series.S {
					subBlk, ok := row.(env.Block)
					if !ok {
						return MakeBuiltinError(ps, fmt.Sprintf("Element %d is not block", i), "transpose")
					}
					if len(subBlk.Series.S) != cols {
						return MakeBuiltinError(ps, "All rows must have the same length.", "transpose")
					}
				}

				// Create the matrix from which new blocks will be created
				transposed := make([][]env.Object, cols)
				for i := range transposed {
					transposed[i] = make([]env.Object, rows)
				}

				// Fill the contents of new block
				for i := 0; i < rows; i++ {
					subBlk, ok := blk.Series.S[i].(env.Block)
					if !ok {
						return MakeBuiltinError(ps, fmt.Sprintf("Element %d is not block", i), "transpose")
					}
					for j := 0; j < cols; j++ {
						transposed[j][i] = subBlk.Series.S[j]
					}
				}

				// we could probably make this in for loop above ... look at it in the future
				newblk := make([]env.Object, cols)
				for top := 0; top < cols; top++ {
					subblk := make([]env.Object, rows)
					for sub := 0; sub < rows; sub++ {
						subblk[sub] = transposed[top][sub]
					}
					newblk[top] = *env.NewBlock(*env.NewTSeries(subblk))
				}

				return *env.NewBlock(*env.NewTSeries(newblk))
				// From the matrix create the new subblocks and blocks

			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "next")
			}
		},
	},

	// Tests:
	// equal { zip { 1 2 3 } { "a" "b" "c" } } { { 1 "a" } { 2 "b" } { 3 "c" } }
	// equal { zip { 1 2 } { 10 20 } } { { 1 10 } { 2 20 } }
	// equal { zip list { 1 2 3 } list { "a" "b" "c" } } { { 1 "a" } { 2 "b" } { 3 "c" } }
	// equal { try { zip { 1 2 3 } { "a" "b" } } |type? } 'error
	// equal { try { zip { } { } } |type? } 'error
	// Args:
	// * collection1: First block or list
	// * collection2: Second block or list (must be same length? as first)
	// Returns:
	// * a block of blocks, where each inner block contains paired elements from both collections
	"zip": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Combines two same-size collections into a block of pairs, where each pair contains corresponding elements from both collections.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch col1 := arg0.(type) {
			case env.Block:
				switch col2 := arg1.(type) {
				case env.Block:
					len1 := col1.Series.Len()
					len2 := col2.Series.Len()

					if len1 != len2 {
						return MakeBuiltinError(ps, fmt.Sprintf("Collections must be same length: first has %d elements, second has %d elements", len1, len2), "zip")
					}

					if len1 == 0 {
						return MakeBuiltinError(ps, "Collections are empty", "zip")
					}

					pairs := make([]env.Object, len1)
					for i := 0; i < len1; i++ {
						pair := make([]env.Object, 2)
						pair[0] = col1.Series.Get(i)
						pair[1] = col2.Series.Get(i)
						pairs[i] = *env.NewBlock(*env.NewTSeries(pair))
					}

					return *env.NewBlock(*env.NewTSeries(pairs))
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "zip")
				}
			case env.List:
				switch col2 := arg1.(type) {
				case env.List:
					len1 := len(col1.Data)
					len2 := len(col2.Data)

					if len1 != len2 {
						return MakeBuiltinError(ps, fmt.Sprintf("Collections must be same length: first has %d elements, second has %d elements", len1, len2), "zip")
					}

					if len1 == 0 {
						return MakeBuiltinError(ps, "Collections are empty", "zip")
					}

					pairs := make([]env.Object, len1)
					for i := 0; i < len1; i++ {
						pair := make([]env.Object, 2)
						pair[0] = env.ToRyeValue(col1.Data[i])
						pair[1] = env.ToRyeValue(col2.Data[i])
						pairs[i] = *env.NewBlock(*env.NewTSeries(pair))
					}

					return *env.NewBlock(*env.NewTSeries(pairs))
				default:
					return MakeArgError(ps, 2, []env.Type{env.ListType}, "zip")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "zip")
			}
		},
	},

	// Tests:
	// equal { var 'x ref { 1 2 3 4 } remove-last! 'x x } { 1 2 3 }
	// equal { var 'x ref { 1 2 3 4 } remove-last! 'x } { 1 2 3 }
	// Args:
	// * word: Word referring to a block to modify
	// Returns:
	// * the modified block with the last element removed
	"remove-last!": { // **
		Effect: env.EffNone,
		Argsn:  1,
		Pure:   false,
		Doc:    "Removes the last element from a block in-place and returns the modified block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch wrd := arg0.(type) {
			case env.Word:
				val, found, ctx := ps.Ctx.Get2(wrd.Index)
				if found {
					switch oldval := val.(type) {
					case *env.Block:
						s := &oldval.Series
						oldval.Series = *s.RmLast()
						if ok := ctx.Mod(wrd.Index, oldval); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(wrd.Index) + "', use 'var' or mod-word for a variable")
						}
						return oldval
					default:
						return MakeBuiltinError(ps, "Old value should be Block type.", "remove-last!")
					}
				} else {
					return MakeBuiltinError(ps, "Word not found in context.", "remove-last!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.WordType}, "remove-last!")
			}
		},
	},
	// Tests:
	// ; TODO equal { x: ref { 1 2 3 } append! { 4 } x , x } { 1 2 3 4 }
	// equal { var 'x ref { 1 2 3 } append! 4 'x , x } { 1 2 3 4 }
	// equal { var 's "hello" append! " world" 's , s } "hello world"
	// Args:
	// * value: Value to append
	// * word: Word referring to a block, list or string to modify
	// Returns:
	// * the modified collection with the value appended
	"append!": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Appends a value to a block, list or string in-place and returns the modified collection.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch val1 := arg1.(type) {
			case env.Word:
				val, found, ctx := ps.Ctx.Get2(val1.Index)
				if found {
					switch oldval := val.(type) {
					case env.String:
						var newval env.String
						switch s3 := arg0.(type) {
						case env.String:
							newval = *env.NewString(oldval.Value + s3.Value)
						case env.Integer:
							newval = *env.NewString(oldval.Value + strconv.Itoa(int(s3.Value)))
						}
						if ok := ctx.Mod(val1.Index, newval); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(val1.Index) + "', use 'var' or mod-word for a variable")
						}
						return newval
					case env.Block: // TODO
						return MakeBuiltinError(ps, "Value of word is not a ref of a Block", "append!")
					case *env.Block: // TODO
						// 	fmt.Println(123)
						s := &oldval.Series
						oldval.Series = *s.Append(arg0)
						if ok := ctx.Mod(val1.Index, oldval); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(val1.Index) + "', use 'var' or mod-word for a variable")
						}
						return oldval
					case env.List: // TODO
						return MakeBuiltinError(ps, "Value of word is not a ref of a List", "append!")
					case *env.List:
						dataSlice := make([]any, 0)
						switch listData := arg0.(type) {
						case env.List:
							for _, v1 := range oldval.Data {
								dataSlice = append(dataSlice, env.ToRyeValue(v1))
							}
							for _, v2 := range listData.Data {
								dataSlice = append(dataSlice, env.ToRyeValue(v2))
							}
						default:
							return makeError(ps, "Need to pass List of data")
						}
						combineList := make([]any, 0, len(dataSlice))
						for _, v := range dataSlice {
							combineList = append(combineList, env.ToRyeValue(v))
						}
						finalList := *env.NewList(combineList)
						if ok := ctx.Mod(val1.Index, finalList); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(val1.Index) + "', use 'var' or mod-word for a variable")
						}
						return finalList
					default:
						return makeError(ps, "Type of tagword is not String or Block")
					}
				}
				return makeError(ps, "Tagword not found.")
			case env.Block: // TODO
				return MakeBuiltinError(ps, "Value of word is not a ref of a Block", "append!")
			case *env.Block: // TODO
				// 	fmt.Println(123)
				s := &val1.Series
				val1.Series = *s.Append(arg0)
				return val1
			case env.List: // TODO
				return MakeBuiltinError(ps, "Value of word is not a ref of a List", "append!")
			case *env.List:
				dataSlice := make([]any, 0)
				switch listData := arg0.(type) {
				case env.List:
					for _, v1 := range val1.Data {
						dataSlice = append(dataSlice, env.ToRyeValue(v1))
					}
					for _, v2 := range listData.Data {
						dataSlice = append(dataSlice, env.ToRyeValue(v2))
					}
				default:
					return makeError(ps, "Need to pass List of data")
				}
				combineList := make([]any, 0, len(dataSlice))
				for _, v := range dataSlice {
					combineList = append(combineList, env.ToRyeValue(v))
				}
				finalList := *env.NewList(combineList)
				return finalList
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType, env.BlockType, env.ListType}, "append! (ref)")
			}
		},
	},

	// Tests:
	// equal { x: ref { 1 2 3 } update! x 1 222 , x } { 1 222 3 }
	// equal { x: ref list { "a" "b" "c" } update! x 0 "X" , x } list { "X" "b" "c" }
	// equal { x: ref { 10 20 30 } update! x 2 99 , x } { 10 20 99 }
	// Args:
	// * collection: Reference to a block or list to modify
	// * index: Index of the element to change (0-based)
	// * value: New value to set at the specified index
	// Returns:
	// * the modified collection with the value changed at the specified index
	"update!": { // **
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Updates the value at a specific index in a block or list in-place and returns the modified collection (0-based indexing).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				switch s1 := arg0.(type) {
				case *env.Block:
					if num.Value < 0 || num.Value >= int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Index %d is out of bounds for block with %d elements.", num.Value, s1.Series.Len()), "update!")
					}
					s1.Series.S[num.Value] = arg2
					return s1
				case *env.List:
					if num.Value < 0 || num.Value >= int64(len(s1.Data)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Index %d is out of bounds for list with %d elements.", num.Value, len(s1.Data)), "update!")
					}
					s1.Data[num.Value] = env.RyeToRaw(arg2, ps.Idx)
					return s1
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "update!")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "update!")
			}
		},
	},

	// Tests:
	// equal { x: ref { 10 20 30 } update\with! x 1 { * 2 } , x } { 10 40 30 }
	// equal { x: ref { 1 2 3 } update\with! x 0 { + 100 } , x } { 101 2 3 }
	// ; equal { x: ref list { 5 10 15 } update\with! x 2 { / 3 } , x } list { 5 10 5 }
	// equal { x: ref { "a" "b" "c" } update\with! x 1 { .concat "!" } , x } { "a" "b!" "c" }
	// equal { x: ref { 10 20 30 } update\with! x 1 ?negate , x } { 10 -20 30 }
	// Args:
	// * collection: Reference to a block or list to modify
	// * index: Index of the element to transform (0-based)
	// * transform: Block, builtin, or function that receives the current value and returns the new value
	// Returns:
	// * the modified collection with the value at the index transformed by the code block
	"update\\with!": { // **
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Updates the value at a specific index by evaluating a code block with the current value injected and storing the result (0-based indexing).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				switch s1 := arg0.(type) {
				case *env.Block:
					if num.Value < 0 || num.Value >= int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Index %d is out of bounds for block with %d elements.", num.Value, s1.Series.Len()), "update\\with!")
					}

					switch arg2.(type) {
					case env.Block, env.Builtin, env.Function:
					default:
						return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "update\\with!")
					}

					// Get the current value at the index
					currentValue := s1.Series.S[num.Value]

					// Evaluate the transform callable with the current value injected
					newValue := callCallable1(ps, arg2, currentValue, nil)

					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during transformation evaluation", "update\\with!")
					}

					// Update the value with the result
					s1.Series.S[num.Value] = newValue

					return s1
				case *env.List:
					if num.Value < 0 || num.Value >= int64(len(s1.Data)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Index %d is out of bounds for list with %d elements.", num.Value, len(s1.Data)), "update\\with!")
					}

					switch arg2.(type) {
					case env.Block, env.Builtin, env.Function:
					default:
						return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "update\\with!")
					}

					// Get the current value at the index and convert to Rye value
					currentValue := env.ToRyeValue(s1.Data[num.Value])

					// Evaluate the transform callable with the current value injected
					newValue := callCallable1(ps, arg2, currentValue, nil)

					if ps.ErrorFlag || ps.FailureFlag {
						return MakeBuiltinError(ps, "Error during transformation evaluation", "update\\with!")
					}

					// Update the value with the result
					s1.Data[num.Value] = env.RyeToRaw(newValue, ps.Idx)

					return s1
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "update\\with!")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "update\\with!")
			}
		},
	},

	// Tests:
	// equal { x: ref { 1 2 3 } update\pos! x 2 222 , x } { 1 222 3 }
	// equal { x: ref list { "a" "b" "c" } update\pos! x 1 "X" , x } list { "X" "b" "c" }
	// equal { x: ref { 10 20 30 } update\pos! x 3 99 , x } { 10 20 99 }
	// Args:
	// * collection: Reference to a block or list to modify
	// * position: Position of the element to change (1-based)
	// * value: New value to set at the specified position
	// Returns:
	// * the modified collection with the value changed at the specified position
	"update\\pos!": { // **
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Updates the value at a specific position in a block or list in-place and returns the modified collection (1-based indexing).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				if num.Value < 1 {
					return MakeBuiltinError(ps, "Position must be >= 1 for 1-based indexing", "update\\pos!")
				}
				switch s1 := arg0.(type) {
				case *env.Block:
					if num.Value > int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds for block with %d elements.", num.Value, s1.Series.Len()), "update\\pos!")
					}
					s1.Series.S[num.Value-1] = arg2
					return s1
				case *env.List:
					if num.Value > int64(len(s1.Data)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds for list with %d elements.", num.Value, len(s1.Data)), "update\\pos!")
					}
					s1.Data[num.Value-1] = env.RyeToRaw(arg2, ps.Idx)
					return s1
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "update\\pos!")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "update\\pos!")
			}
		},
	},

	// Deprecated: renamed to update\pos!
	// Tests:
	// equal { x: ref { 1 2 3 } change\nth! x 2 222 , x } { 1 222 3 }
	// Args:
	// * collection: Block or List to update.
	// * index: Integer 1-based position.
	// * value: New value for the position.
	//
	// Returns:
	// * the updated collection.
	"change\\nth!": { // **
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Updates the value at a specific position in a block or list in-place and returns the modified collection (1-based indexing).",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch num := arg1.(type) {
			case env.Integer:
				if num.Value < 1 {
					return MakeBuiltinError(ps, "Position must be >= 1 for 1-based indexing", "update\\pos!")
				}
				switch s1 := arg0.(type) {
				case *env.Block:
					if num.Value > int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds for block with %d elements.", num.Value, s1.Series.Len()), "update\\pos!")
					}
					s1.Series.S[num.Value-1] = arg2
					return s1
				case *env.List:
					if num.Value > int64(len(s1.Data)) {
						return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds for list with %d elements.", num.Value, len(s1.Data)), "update\\pos!")
					}
					s1.Data[num.Value-1] = env.RyeToRaw(arg2, ps.Idx)
					return s1
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "update\\pos!")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "update\\pos!")
			}
		},
	},

	// Appends each value in a block to a collection in place.
	//
	// Like `append!`, but takes a block of values and appends each of them, one
	// at a time, to the target collection. The target is specified either as a
	// word referring to a mutable collection (block, list or string) or as a
	// mutable block value (a `ref` block) passed directly, in which case the
	// block is modified in place and returned.
	//
	// Tests:
	// equal { var 'x ref { 1 2 3 } append\each! { 4 5 6 } 'x , x } { 1 2 3 4 5 6 }
	// equal { var 'x ref { 1 2 } append\each! { 3 4 5 6 } 'x , x } { 1 2 3 4 5 6 }
	// equal { var 's "hello" append\each! { " " "world" "!" } 's , s } "hello world!"
	// equal { var 'l ref list { 10 20 } append\each! { 30 40 } 'l , l } list { 10 20 30 40 }
	// equal { b: ref { 1 2 } append\each! { 3 4 } b } { 1 2 3 4 }
	// Args:
	// * values: Block of values to append
	// * word: Word referring to a block, list or string to modify (or a mutable block value)
	// Returns:
	// * the modified collection with each value from the block appended
	"append\\each!": { // **
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Appends each value from a block to a collection (block, list or string) in-place and returns the modified collection.",
		Pure:   false,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			// Validate that first argument is a block
			valuesBlock, ok := arg0.(env.Block)
			if !ok {
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "append\\each")
			}

			switch wrd := arg1.(type) {
			case env.Word:
				val, found, ctx := ps.Ctx.Get2(wrd.Index)
				if found {
					switch oldval := val.(type) {
					case env.String:
						var newval env.String
						var result strings.Builder
						result.WriteString(oldval.Value)

						// Append each value from the block
						for i := 0; i < valuesBlock.Series.Len(); i++ {
							switch elem := valuesBlock.Series.Get(i).(type) {
							case env.String:
								result.WriteString(elem.Value)
							case env.Integer:
								result.WriteString(strconv.Itoa(int(elem.Value)))
							case env.Decimal:
								result.WriteString(strconv.FormatFloat(elem.Value, 'f', -1, 64))
							default:
								return MakeBuiltinError(ps, "Block element must be String, Integer or Decimal for string append", "append\\each")
							}
						}

						newval = *env.NewString(result.String())
						if ok := ctx.Mod(wrd.Index, newval); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(wrd.Index) + "', use 'var' or mod-word for a variable")
						}
						return newval
					case env.Block: // TODO
						return MakeBuiltinError(ps, "Value of word is not a ref of a Block", "append\\each")
					case *env.Block:
						s := &oldval.Series
						oldval.Series = *s.AppendMul(valuesBlock.Series.GetAll())
						if ok := ctx.Mod(wrd.Index, oldval); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(wrd.Index) + "', use 'var' or mod-word for a variable")
						}
						return oldval
					case env.List: // TODO
						return MakeBuiltinError(ps, "Value of word is not a ref of a List", "append\\each")
					case *env.List:
						dataSlice := make([]any, 0)
						// Add existing data
						for _, v1 := range oldval.Data {
							dataSlice = append(dataSlice, v1)
						}
						// Add new values from block
						for i := 0; i < valuesBlock.Series.Len(); i++ {
							dataSlice = append(dataSlice, env.RyeToRaw(valuesBlock.Series.Get(i), ps.Idx))
						}

						combineList := make([]any, 0, len(dataSlice))
						for _, v := range dataSlice {
							combineList = append(combineList, v)
						}
						finalList := *env.NewList(combineList)
						if ok := ctx.Mod(wrd.Index, finalList); !ok {
							ps.FailureFlag = true
							return env.NewError("cannot modify constant '" + ps.Idx.GetWord(wrd.Index) + "', use 'var' or mod-word for a variable")
						}
						return finalList
					default:
						return MakeBuiltinError(ps, "Type of word value is not String, Block or List", "append\\each")
					}
				}
				return MakeBuiltinError(ps, "Word not found.", "append\\each")
			case *env.Block:
				s := &wrd.Series
				wrd.Series = *s.AppendMul(valuesBlock.Series.GetAll())
				return wrd
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.BlockType}, "append\\each")
			}
		},
	},

	// end of collections exploration

	// These are rebol like functions for blocks with carret ... I'm not sure yet it they will be included in long term
	// a carret is an imperative concept, doint blocks on the otheh hand requires a carret

	// Tests:
	// equal { x: { 1 2 3 } peek x } 1
	// Args:
	// * block: Block to peek at
	// Returns:
	// * the current value at the block's cursor position without advancing the cursor
	"peek": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the current value at a block's cursor position without advancing the cursor.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				r := s1.Series.Peek()
				if r != nil {
					return r
				} else {
					return MakeBuiltinError(ps, "past end", "peek")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "peek")
			}
		},
	},
	// Tests:
	// equal { x: { 1 2 3 } pop x } 1
	// Args:
	// * block: Block to pop from
	// Returns:
	// * the current value at the block's cursor position, advancing the cursor
	"pop": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the current value at a block's cursor position and advances the cursor.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				return s1.Series.Pop()
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "pop")
			}
		},
	},
	// Tests:
	// equal { x: { 1 2 3 } pos x } 0
	// equal { x: { 1 2 3 } pos next x } 1
	// Args:
	// * block: Block to get position from
	// Returns:
	// * the current cursor position in the block
	"pos": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the current cursor position in a block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				return *env.NewInteger(int64(s1.Series.Pos()))
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "pos")
			}
		},
	},

	// Question: Should blocks really have cursor, like in Rebol? We don't really use them in that stateful way, except maybe when they
	// represent code? Look at it.
	// Tests:
	// equal { x: { 11 22 33 } peek next next x } 33
	// Args:
	// * block: Block to advance cursor in
	// Returns:
	// * the block with its cursor advanced to the next position
	"next": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Advances the cursor position in a block and returns the block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				s1.Series.Next()
				return s1
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "next")
			}
		},
	},

	// Tests:
	// equal { { 1 2 3 4 5 } .at 0 |peek } 1
	// equal { { 1 2 3 4 5 } .at 2 |peek } 3
	// equal { { 1 2 3 4 5 } .at 4 |peek } 5
	// equal { x: { 10 20 30 } at x 1 |pos } 1
	// equal { { "a" "b" "c" } .at 0 |pop } "a"
	// Args:
	// * block: Block to set cursor position in
	// * position: Integer position to set the cursor to (0-based)
	// Returns:
	// * the block with its cursor set to the specified position
	"at": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Sets the cursor position in a block to the specified index and returns the block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s1 := arg0.(type) {
			case env.Block:
				switch pos := arg1.(type) {
				case env.Integer:
					if pos.Value < 0 || pos.Value > int64(s1.Series.Len()) {
						return MakeBuiltinError(ps, fmt.Sprintf("Position %d is out of bounds for block with %d elements.", pos.Value, s1.Series.Len()), "at")
					}
					s1.Series.SetPos(int(pos.Value))
					return s1
				default:
					return MakeArgError2(ps, 2, []env.Type{env.IntegerType}, "at", arg1)
				}
			default:
				return MakeArgError2(ps, 1, []env.Type{env.BlockType}, "at", arg0)
			}
		},
	},

	// TODOC
	// Tests:
	// equal { x: 1 y: 2 evals { x y } } { 1 2 }
	// equal { x: 1 y: 2 evals { 1 y } } { 1 2 }
	// equal { x: 1 y: 2 try { evals { z y } } |type? } 'error
	// Args:
	// * block-or-word: Block of expressions to evaluate, or a word to resolve
	// Returns:
	// * block of evaluated results (for a block input) or the resolved word value
	"evals": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Takes a block of Rye values and evaluates each value or expression.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				defer func() { ps.Ser = ser }()
				ps.Ser = bloc.Series
				res := make([]env.Object, 0)
				for ps.Ser.Pos() < ps.Ser.Len() {
					// ps, injnow = EvalExpressionInj(ps, inj, injnow)
					EvalExpression_CollectArg(ps, false, false)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					res = append(res, ps.Res)
					// check and raise the flags if needed if true (error) return
					//if checkFlagsAfterBlock(ps, 101) {
					//	return ps
					//}
					// if return flag was raised return ( errorflag I think would return in previous if anyway)
					MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				return *env.NewBlock(*env.NewTSeries(res))
			case env.Word:
				val, found := ps.Ctx.Get(bloc.Index)
				if found {
					return val
				}
				return MakeBuiltinError(ps, "Value not found.", "vals")
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.WordType}, "vals")
			}
		},
	},

	// Test/s:
	// equal { x: 1 y: 2 evals\with 10 { + x , * y } } { 11 20 }
	// equal { x: 1 y: 2 evals\with 100 { + 10 , * 8.9 } } { 110 890.0 }
	// Args:
	// * value: Value injected into each expression
	// * block: Block of expressions to evaluate
	// Returns:
	// * block of evaluated results
	"evals\\with": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Evaluate a block with injecting the first argument.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg1.(type) {
			case env.Block:
				ser := ps.Ser
				defer func() { ps.Ser = ser }()
				ps.Ser = bloc.Series
				res := make([]env.Object, 0)
				injnow := true
				for ps.Ser.Pos() < ps.Ser.Len() {
					injnow = EvalExpressionInj(ps, arg0, injnow)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					res = append(res, ps.Res)
					injnow = MaybeAcceptComma(ps, arg0, injnow)
				}
				ps.Ser = ser
				return *env.NewBlock(*env.NewTSeries(res))
			default:
				return MakeArgError(ps, 2, []env.Type{env.BlockType}, "vals\\with")
			}
		},
	},

	// Tests:
	//  equal { x: 1 y: 2 evals\dict { 'a x 'b y } |-> "a" } 1
	//  equal { x: 1 y: 2 evals\dict { 'a x 'b y } |-> "b" } 2
	//  equal { x: 1 y: 2 evals\dict { 'a x 'b y } |type? } 'dict
	//  equal { x: 1 y: 2 evals\dict { "a" x "b" y } |-> "b" } 2
	// Args:
	//  * block - block of alternating keys and expressions; keys may be strings, tagwords, words, or setwords
	// Returns:
	//  * dict mapping each key to its evaluated expression
	"evals\\dict": { // **
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Evaluates a block of alternating keys and expressions and returns a dict.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg0.(type) {
			case env.Block:
				ser := ps.Ser
				defer func() { ps.Ser = ser }()
				ps.Ser = bloc.Series
				data := make(map[string]any)
				// res := make([]env.Object, 0) //WWWW
				for ps.Ser.Pos() < ps.Ser.Len() {
					key := ps.Ser.Pop()
					var keyStr string
					switch k := key.(type) {
					case env.String:
						keyStr = k.Value
					case env.Tagword:
						keyStr = ps.Idx.GetWord(k.Index)
					case env.Word:
						keyStr = ps.Idx.GetWord(k.Index)
					case env.Setword:
						keyStr = ps.Idx.GetWord(k.Index)
					default:
						return MakeBuiltinError(ps, fmt.Sprintf("invalid key %s at position %d; keys must be strings, tagwords, words, or setwords", key.Inspect(*ps.Idx), ps.Ser.Pos()), "evals\\dict")
					}

					// ps, injnow = EvalExpressionInj(ps, inj, injnow)
					EvalExpression_CollectArg(ps, false, false)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					data[keyStr] = ps.Res
					// check and raise the flags if needed if true (error) return
					//if checkFlagsAfterBlock(ps, 101) {
					//	return ps
					//}
					// if return flag was raised return ( errorflag I think would return in previous if anyway)
					// MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				return *env.NewDict(data)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.WordType}, "evals\\dict")
			}
		},
	},

	// Tests:
	//  equal { 12 |evals\dict\with { 'p10 + 10 , 'p100 + 100 } |-> "p10" } 22
	//  equal { 12 |evals\dict\with { 'p10 + 10 , 'p100 + 100 } |-> "p100" } 112
	//  equal { x: 1 y: 2 evals\dict\with 10 { 'a + x , 'b * y } |-> "a" } 11
	//  equal { x: 1 y: 2 evals\dict\with 10 { 'a + x , 'b * y } |-> "b" } 20
	//  equal { 12 |evals\dict\with { 'p10 + 10 , 'p100 + 100 } |type? } 'dict
	// Args:
	//  * value - value injected into each expression
	//  * block - block of alternating keys and comma-separated expressions; keys may be strings, tagwords, words, or setwords
	// Returns:
	//  * dict mapping each key to its evaluated expression
	"evals\\dict\\with": { // **
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Evaluates a block with a value injected into each expression and returns a dict of key/result pairs.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch bloc := arg1.(type) {
			case env.Block:
				ser := ps.Ser
				defer func() { ps.Ser = ser }()
				ps.Ser = bloc.Series
				data := make(map[string]any)
				// res := make([]env.Object, 0) //WWWW
				injnow := true
				for ps.Ser.Pos() < ps.Ser.Len() {
					key := ps.Ser.Pop()
					var keyStr string
					switch k := key.(type) {
					case env.String:
						keyStr = k.Value
					case env.Tagword:
						keyStr = ps.Idx.GetWord(k.Index)
					case env.Word:
						keyStr = ps.Idx.GetWord(k.Index)
					case env.Setword:
						keyStr = ps.Idx.GetWord(k.Index)
					default:
						return MakeBuiltinError(ps, fmt.Sprintf("invalid key %s at position %d; keys must be strings, tagwords, words, or setwords", key.Inspect(*ps.Idx), ps.Ser.Pos()), "evals\\dict")
					}

					injnow = EvalExpressionInj(ps, arg0, injnow)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					data[keyStr] = ps.Res
					injnow = MaybeAcceptComma(ps, arg0, injnow)
					// check and raise the flags if needed if true (error) return
					//if checkFlagsAfterBlock(ps, 101) {
					//	return ps
					//}
					// if return flag was raised return ( errorflag I think would return in previous if anyway)
					// MaybeAcceptComma(ps, nil, false)
				}
				ps.Ser = ser
				return *env.NewDict(data)
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.WordType}, "evals\\dict")
			}
		},
	},
}
