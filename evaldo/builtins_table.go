// SECTION: Core/tables

//go:build !no_table
// +build !no_table

package evaldo

import (
	"encoding/csv"
	"fmt"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/loader"
	"github.com/refaktor/rye/util"
	"github.com/xuri/excelize/v2"
)

// LoadXlsxCell converts an XLSX cell string back to a Rye value. Cells that
// start with "{" are loaded as Rye code so dumped blocks round-trip.
func LoadXlsxCell(ps *env.ProgramState, value string) env.Object {
	if !strings.HasPrefix(value, "{") {
		return *env.NewString(value)
	}
	loaded := loader.LoadString(value, false, ps)
	if ps.ErrorFlag || ps.FailureFlag || loaded.Type() == env.ErrorType {
		ps.ErrorFlag = false
		ps.FailureFlag = false
		return *env.NewString(value)
	}
	if wrapper, ok := loaded.(env.Block); ok && wrapper.Series.Len() == 1 {
		if inner, ok := wrapper.Series.Get(0).(env.Block); ok {
			return inner
		}
	}
	return *env.NewString(value)
}

var Builtins_table = map[string]*env.Builtin{

	//
	// ##### Constructors ##### "Create tables from column names and row values."
	//
	// Tests:
	//  equal { table { "a" } { 1 2 } |type? } 'table
	//  equal { table { 'a  } { 1 2 } |type? } 'table
	//  equal { table { 'a 'b } { 1 2 3 4 } |length? } 2
	// Args:
	//  * columns
	//  * data
	// Returns:
	// * new Table built from the column names and row values.
	"table": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a table by accepting block of column names and flat block of values",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch header1 := arg0.(type) {
			case env.Block:
				hlen := header1.Series.Len()
				cols, err := ColNames(ps, header1, "table")
				if err != nil {
					return err
				}
				spr := env.NewTable(cols)
				switch data1 := arg1.(type) {
				case env.Block:
					rdata := data1.Series.S

					if hlen > 0 {
						for i := 0; i < len(rdata)/hlen; i++ {
							rowd := make([]any, hlen)
							for ii := 0; ii < hlen; ii++ {
								rowd[ii] = rdata[i*hlen+ii]
							}
							spr.AddRow(*env.NewTableRow(rowd, spr))
						}
					}
					return *spr
				case env.List:
					rdata := data1.Data
					for i := 0; i < len(rdata)/hlen; i++ {
						rowd := make([]any, hlen)
						for ii := 0; ii < hlen; ii++ {
							rowd[ii] = rdata[i*hlen+ii]
						}
						spr.AddRow(*env.NewTableRow(rowd, spr))
					}
					return *spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "table")
				}
				/* for data.Pos() < data.Len() {
					rowd := make([]any, header.Len())
					for ii := 0; ii < header.Len(); ii++ {
						k1 := data.Pop()
						rowd[ii] = k1
					}
					spr.AddRow(*env.NewTableRow(rowd, spr))
				} */
			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType}, "table")
			}
		},
	},
	// Tests:
	//  equal { table\columns { "a" } { { 1 2 3 } } |type? } 'table
	//  equal { table\columns { "a" "b" } { { 1 2 3 } { 4 5 6 } } |length? } 3
	// Example:
	//  table\columns { 'a 'b } { { 1 2 } { "x" "y" } }
	// Args:
	//  * columns - names of the columns
	//  * data - block or list of columns (each column is a block or list)
	// Returns:
	// * new Table built from the provided columns.
	"table\\columns": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creats a table by accepting a block of columns",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			return SheetFromColumns(ps, arg0, arg1)
		},
	},

	// Tests:
	//  equal { table\rows { 'a 'b } { { 1 2 } { 3 4 } } } table { 'a 'b } { 1 2 3 4 }
	//  equal { table\rows { 'a 'b } list [ list [ 1 2 ] list [ 3 4 ] ] |type? } 'table
	// Args:
	//  * columns - names of the columns
	//  * data - block or list of rows (each row is a block or list)
	// Returns:
	// * new Table built from the provided rows.
	"table\\rows": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates a table by accepting a block or list of rows",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			cols, err := ColNames(ps, arg0, "table\\rows	")
			if err != nil {
				return err
			}
			spr := env.NewTable(cols)
			switch rows := arg1.(type) {
			case env.Block:
				for _, objRow := range rows.Series.S {
					row, err := TableRowsFromBlockOrList(ps, spr, len(cols), objRow)
					if err != nil {
						return err
					}
					spr.AddRow(*row)
				}
				return *spr
			case env.List:
				for _, listRow := range rows.Data {
					row, err := TableRowsFromBlockOrList(ps, spr, len(cols), listRow)
					if err != nil {
						return err
					}
					spr.AddRow(*row)
				}
				return *spr
			default:
				return MakeArgError(ps, 2, []env.Type{env.BlockType, env.ListType}, "table\\rows")
			}
		},
	},
	// Tests:
	//  equal { range 1 3 |table\by { 'plus10 + 10 , 'plus100 + 100 } |column? "plus10" } { 11 12 13 }
	//  equal { range 1 3 |table\by { 'plus10 + 10 , 'plus100 + 100 } |column? "plus100" } { 101 102 103 }
	//  equal { list { 1 2 } |table\by { 'a * 2 , 'b + 5 } |header? } list { "a" "b" }
	// Args:
	//  * collection - collection of values (block, list, ...) to build rows from
	//  * columns - block of alternating column names and comma-separated expressions; each expression is evaluated with the item injected
	// Returns:
	//  * new Table with one column per name and one row per collection item
	// Example:
	//  files |table\by { 'ext .Ext? , 'bytes .os/file-size }
	"table\\by": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Creates a table by evaluating column expressions for each item of a collection, injecting the item into each expression.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			collection, ok := arg0.(env.Collection)
			if !ok {
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "table\\by")
			}
			spec, ok := arg1.(env.Block)
			if !ok {
				return MakeArgError(ps, 2, []env.Type{env.BlockType}, "table\\by")
			}
			if spec.Series.Len() == 0 {
				return MakeBuiltinError(ps, "Block of column names is empty", "table\\by")
			}

			parseKey := func(key env.Object) (string, env.Object) {
				switch k := key.(type) {
				case env.String:
					return k.Value, nil
				case env.Tagword:
					return ps.Idx.GetWord(k.Index), nil
				case env.Word:
					return ps.Idx.GetWord(k.Index), nil
				case env.Setword:
					return ps.Idx.GetWord(k.Index), nil
				default:
					return "", MakeBuiltinError(ps, fmt.Sprintf("invalid column name %s; column names must be strings, tagwords, words, or setwords", key.Inspect(*ps.Idx)), "table\\by")
				}
			}

			resolveBuiltinsInBlock(ps, &spec)

			// Column names are the first token of the block and the first token after each top-level comma.
			cols := make([]string, 0)
			for i := 0; i < spec.Series.Len(); {
				keyStr, keyErr := parseKey(spec.Series.Get(i))
				if keyErr != nil {
					return keyErr
				}
				cols = append(cols, keyStr)
				i++
				for i < spec.Series.Len() {
					if _, isComma := spec.Series.Get(i).(env.Comma); isComma {
						i++
						break
					}
					i++
				}
			}

			spr := env.NewTable(cols)
			origSer := ps.Ser
			defer func() { ps.Ser = origSer }()

			n := collection.Length()
			for r := 0; r < n; r++ {
				item := collection.Get(r)
				ps.Ser = spec.Series
				ps.Ser.Reset()
				row := make([]any, len(cols))
				colIdx := 0
				injnow := true
				for ps.Ser.Pos() < ps.Ser.Len() {
					key := ps.Ser.Pop()
					keyStr, keyErr := parseKey(key)
					if keyErr != nil {
						return keyErr
					}
					if colIdx >= len(cols) {
						return MakeBuiltinError(ps, fmt.Sprintf("unexpected extra column %q", keyStr), "table\\by")
					}
					if cols[colIdx] != keyStr {
						return MakeBuiltinError(ps, fmt.Sprintf("column name %q does not match expected %q", keyStr, cols[colIdx]), "table\\by")
					}
					injnow = EvalExpressionInj(ps, item, injnow)
					if ps.ReturnFlag || ps.ErrorFlag || ps.FailureFlag {
						return ps.Res
					}
					row[colIdx] = ps.Res
					colIdx++
					injnow = MaybeAcceptComma(ps, item, injnow)
				}
				if colIdx != len(cols) {
					return MakeBuiltinError(ps, fmt.Sprintf("expected %d columns but evaluated %d", len(cols), colIdx), "table\\by")
				}
				spr.AddRow(*env.NewTableRow(row, spr))
			}
			return *spr
		},
	},
	// WARN: dict seems not to retain order of keys, so columns aren't ordered as in dict

	// Tests:
	//  equal { to-table list [ dict { "a" 1 } dict { "a" 2 } ] |type? } 'table
	//  equal { to-table list [ dict { "a" 1 "b" "Jim" } dict { "a" 2 "b" "Bob" } ] |header? |sort } list { "a" "b" }
	//  equal { to-table list [ dict { "a" 1 "b" "Jim" } dict { "a" 2 "b" "Bob" } ] |column? "b" |first } "Jim"
	// Args:
	//  * data
	// Returns:
	// * Table built from the block or list of dicts.
	"to-table": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a table by accepting block or list of dicts",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch block := arg0.(type) {
			case env.Block:
				data := block.Series
				if data.Len() == 0 {
					return MakeBuiltinError(ps, "Block is empty", "to-table")
				}
				k := make(map[string]struct{})
				for _, obj := range data.S {
					switch dict := obj.(type) {
					case env.Dict:
						for key := range dict.Data {
							k[key] = struct{}{}
						}
					default:
						return MakeBuiltinError(ps, "Block must contain only dicts", "to-table")
					}
				}
				var keys []string
				for key := range k {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				spr := env.NewTable(keys)
				for _, obj := range data.S {
					switch dict := obj.(type) {
					case env.Dict:
						row := make([]any, len(keys))
						for i, key := range keys {
							data, ok := dict.Data[key]
							if !ok {
								data = env.Void{}
							}
							row[i] = data
						}
						spr.AddRow(*env.NewTableRow(row, spr))
					}
				}
				return *spr

			case env.List:
				data := block.Data
				if len(data) == 0 {
					return MakeBuiltinError(ps, "List is empty", "to-table")
				}
				k := make(map[string]struct{})
				for _, obj := range data {
					switch dict := obj.(type) {
					case map[string]any:
						for key := range dict {
							k[key] = struct{}{}
						}
					case env.Dict:
						for key := range dict.Data {
							k[key] = struct{}{}
						}
					default:
						return MakeBuiltinError(ps, "List must contain only dicts", "to-table")
					}
				}
				var keys []string
				for key := range k {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				spr := env.NewTable(keys)
				for _, obj := range data {
					row := make([]any, len(keys))
					switch dict := obj.(type) {
					case map[string]any:
						for i, key := range keys {
							data, ok := dict[key]
							if !ok {
								data = env.Void{}
							}
							row[i] = env.ToRyeValue(data)
						}
						spr.AddRow(*env.NewTableRow(row, spr))
					case env.Dict:
						row := make([]any, len(keys))
						for i, key := range keys {
							data, ok := dict.Data[key]
							if !ok {
								data = env.Void{}
							}
							row[i] = env.ToRyeValue(data)
						}
						spr.AddRow(*env.NewTableRow(row, spr))
					}
				}
				return *spr

			default:
				return MakeArgError(ps, 1, []env.Type{env.BlockType, env.ListType}, "to-table")
			}
		},
	},

	// Tests:
	//  equal { table { 'k 'v } { "a" 1 "b" 2 } |to-dict |-> "a" } 1
	//  equal { table { 'k 'v } { "x" 100 "y" 200 } |to-dict |type? } 'dict
	//  equal { table { 'k 'v } { "a" 1 "b" 2 } |to-dict |length? } 2
	//  equal { table { 'name 'score } { "Alice" 95 "Bob" 87 } |to-dict |-> "Bob" } 87
	//  error { table { 'a } { 1 2 3 } |to-dict }
	// Args:
	//  * table - a two-column table where the first column becomes keys and the second becomes values
	// Returns:
	//  * a dict mapping each value in the first column (as string key) to the corresponding value in the second column
	"to-dict": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Creates a dict from a two-column table, using the first column as keys and the second column as values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case env.Table:
				spr = &s
			case *env.Table:
				spr = s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "to-dict")
			}
			if len(spr.Cols) != 2 {
				return MakeBuiltinError(ps, fmt.Sprintf("to-dict requires a table with exactly 2 columns, got %d", len(spr.Cols)), "to-dict")
			}
			data := make(map[string]any, len(spr.Rows))
			for _, row := range spr.Rows {
				keyObj := env.ToRyeValue(row.Values[0])
				var keyStr string
				switch k := keyObj.(type) {
				case env.String:
					keyStr = k.Value
				case env.Word:
					keyStr = ps.Idx.GetWord(k.Index)
				case env.Integer:
					keyStr = fmt.Sprintf("%d", k.Value)
				case env.Decimal:
					keyStr = fmt.Sprintf("%g", k.Value)
				default:
					return MakeBuiltinError(ps, fmt.Sprintf("to-dict: key column values must be strings or numbers, got %s", keyObj.Inspect(*ps.Idx)), "to-dict")
				}
				data[keyStr] = env.ToRyeValue(row.Values[1])
			}
			return *env.NewDict(data)
		},
	},
	//
	// ##### Filtering ##### "Select, reject, or fill rows based on column values."
	//
	// Example: filtering for rows with the name "Enno"
	//  sheet: table { "name" } { "Enno" "Enya" "Enid" "Bob" "Bill" }
	//  sheet .where-equal 'name "Enno"
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 } |where-equal "a" 2 |length? } 2
	// Args:
	// * sheet
	// * column
	// * value
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows whose column equals the value.
	"where-equal": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum is equal to given value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case *env.Table:
				spr = s
			case env.Table:
				spr = &s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-equal")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereEquals(ps, spr, ps.Idx.GetWord(col.Index), arg2)
			case env.String:
				return WhereEquals(ps, spr, col.Value, arg2)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-equal")
			}
		},
	},
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 } |where-not-equal "a" 2 |length? } 2
	// Args:
	// * sheet
	// * column
	// * value
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows whose column does not equal the value.
	"where-not-equal": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum is not equal to given value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case *env.Table:
				spr = s
			case env.Table:
				spr = &s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-not-equal")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereNotEquals(ps, spr, ps.Idx.GetWord(col.Index), arg2)
			case env.String:
				return WhereNotEquals(ps, spr, col.Value, arg2)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-not-equal")
			}
		},
	},

	// Notes:
	// Void is not a value that any function can accept or return so far in Rye. But there can be missing data
	// in tables ... for example from SQL query with left-join or plain null values in databases

	// Tests:
	//  equal { table { 'a } { 1 _ 3 _ } |where-void "a" |length? } 2
	// Args:
	// * sheet
	// * column
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows where the column is void.
	"where-void": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns table of rows where specific colum is void.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case *env.Table:
				spr = s
			case env.Table:
				spr = &s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-void")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereEquals(ps, spr, ps.Idx.GetWord(col.Index), env.NewVoid())
			case env.String:
				return WhereEquals(ps, spr, col.Value, env.NewVoid())
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-void")
			}
		},
	},

	// Tests:
	//  equal { table { 'a } { 1 _ 3 _ } |where-not-void "a" |length? } 2
	// Args:
	// * sheet
	// * column
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows where the column is not void.
	"where-not-void": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns table of rows where specific colum is not void.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case *env.Table:
				spr = s
			case env.Table:
				spr = &s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-not-void")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereNotVoid(ps, spr, ps.Idx.GetWord(col.Index))
			case env.String:
				return WhereNotVoid(ps, spr, col.Value)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-not-void")
			}
		},
	},

	// Example: filting for names that start with "En"
	//  sheet: table { "name" } { "Enno" "Enya" "Enid" "Bob" "Bill" }
	//  sheet .where-match 'name "En.+"
	// Tests:
	//  equal { table { 'a } { "1" "2" "a3" "2b" } |where-match 'a regex "^[0-9]$" |length? } 2
	// Args:
	// * sheet
	// * column
	// * regex
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows whose column matches the regular expression.
	"where-match": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where a specific colum matches a regex.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-match")
			}
			switch reNative := arg2.(type) {
			case env.Native:
				re, ok := reNative.Value.(*regexp.Regexp)
				if !ok {
					return MakeArgError(ps, 2, []env.Type{env.NativeType}, "where-match")
				}
				switch col := arg1.(type) {
				case env.Word:
					return WhereMatch(ps, spr, ps.Idx.GetWord(col.Index), re)
				case env.String:
					return WhereMatch(ps, spr, col.Value, re)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-match")
				}
			default:
				return MakeArgError(ps, 3, []env.Type{env.NativeType}, "where-match")
			}
		},
	},

	// Example:
	//  sheet: table { "name" } { "Enno" "Enya" "Enid" "Bob" "Bill" "Benn" }
	//  sheet .where-contains 'name "nn"
	// Tests:
	//  equal { table { 'a } { "1" "2" "a3" "2b" } |where-contains 'a "2" |length? } 2
	// Args:
	// * sheet
	// * column
	// * substring
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows whose column contains the substring.
	"where-contains": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum contains a given string value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-contains")
			}
			switch s := arg2.(type) {
			case env.String:
				switch col := arg1.(type) {
				case env.Word:
					return WhereContains(ps, spr, ps.Idx.GetWord(col.Index), s.Value, false)
				case env.String:
					return WhereContains(ps, spr, col.Value, s.Value, false)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-contains")
				}
			default:
				return MakeArgError(ps, 3, []env.Type{env.StringType}, "where-contains")
			}
		},
	},

	// Example:
	//  sheet: table { "name" } { "Enno" "Enya" "Enid" "Bob" "Bill" "Benn" }
	//  sheet .where-not-contains 'name "nn"
	// Tests:
	//  equal { table { 'a } { "1" "2" "a3" "2b" } |where-not-contains 'a "3" |length? } 3
	// Args:
	// * sheet
	// * column
	// * substring
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows whose column does not contain the substring.
	"where-not-contains": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum does not contain a given string value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-not-contains")
			}
			switch s := arg2.(type) {
			case env.String:
				switch col := arg1.(type) {
				case env.Word:
					return WhereContains(ps, spr, ps.Idx.GetWord(col.Index), s.Value, true)
				case env.String:
					return WhereContains(ps, spr, col.Value, s.Value, true)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-not-contains")
				}
			default:
				return MakeArgError(ps, 3, []env.Type{env.StringType}, "where-not-contains")
			}
		},
	},
	// Example:
	//  sheet: table { "name" "age" } { "Enno" 30 "Enya" 25 "Enid" 40 "Bob" 19 "Bill" 45 "Benn" 29 }
	//  sheet .where-greater 'age 29
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 } |where-greater 'a 1 |length? } 3
	// Args:
	// * sheet
	// * column
	// * value
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column is greater than the value.
	"where-greater": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum is greater than given value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-greater")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereGreater(ps, spr, ps.Idx.GetWord(col.Index), arg2)
			case env.String:
				return WhereGreater(ps, spr, col.Value, arg2)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-greater")
			}
		},
	},
	// Example: filting for names that contain "nn"
	//  sheet: table { "name" "age" } { "Enno" 30 "Enya" 25 "Enid" 40 "Bob" 19 "Bill" 45 "Benn" 29 }
	//  sheet .where-lesser 'age 29
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 } |where-lesser 'a 3 |length? } 3
	// Args:
	// * sheet
	// * column
	// * value
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column is less than the value.
	"where-lesser": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum is lesser than given value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-lesser")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereLesser(ps, spr, ps.Idx.GetWord(col.Index), arg2)
			case env.String:
				return WhereLesser(ps, spr, col.Value, arg2)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-lesser")
			}
		},
	},
	// Returns a spreadhsheet of rows where the given column is between the given
	// values, non-inclusive.
	// Example: filtering for folks in their 20s
	//  sheet: table { "name" "age" } { "Enno" 30 "Enya" 25 "Enid" 40 "Bob" 19 "Bill" 45 "Benn" 29 }
	//  sheet .where-between 'age 19 30
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 } |where-between 'a 1 3 |length? } 2
	// Args:
	// * sheet
	// * column
	// * lower-limit
	// * upper-limit
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column is between the limits (exclusive).
	"where-between": {
		Effect: env.EffNone,
		Argsn:  4,
		Doc:    "Returns table of rows where specific colum is between given values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-between")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereBetween(ps, spr, ps.Idx.GetWord(col.Index), arg2, arg3, false)
			case env.String:
				return WhereBetween(ps, spr, col.Value, arg2, arg3, false)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-between")
			}
		},
	},

	// Returns a spreadhsheet of rows where the given column is between the given
	// values, inclusive.
	// Tests:
	//  equal { table { 'a } { 1 2 3 2 5 } |where-between\inclusive 'a 2 3 |length? } 3
	// Args:
	// * sheet
	// * column
	// * lower-limit
	// * upper-limit
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column is within the inclusive limits.
	"where-between\\inclusive": {
		Effect: env.EffNone,
		Argsn:  4,
		Doc:    "Returns table of rows where specific colum is between given values (inclusive).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch sheet := arg0.(type) {
			case env.Table:
				spr = &sheet
			case *env.Table:
				spr = sheet
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-between\\inclusive")
			}
			switch col := arg1.(type) {
			case env.Word:
				return WhereBetween(ps, spr, ps.Idx.GetWord(col.Index), arg2, arg3, true)
			case env.String:
				return WhereBetween(ps, spr, col.Value, arg2, arg3, true)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-between\\inclusive")
			}
		},
	},

	// Example: filtering for folks named "Enno" or "Enya"
	//  sheet: table { "name" "age" } { "Enno" 30 "Enya" 25 "Enid" 40 "Bob" 19 "Bill" 45 "Benn" 29 }
	//  sheet .where-in 'name { "Enno" "Enya" }
	// Tests:
	//  equal { table { "name" "age" } { "Enno" 30 "Enya" 25 "Bob" 19 }
	//          |where-in 'name { "Enno" "Enya" "Roger" } |column? "age"
	//  } { 30 25 }
	// Args:
	// * sheet
	// * column
	// * values-filtered-for
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column value is in the provided block.
	"where-in": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum value is found in block of values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch s := arg0.(type) {
			case env.Table:
				spr = &s
			case *env.Table:
				spr = s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-in")
			}
			switch vals := arg2.(type) {
			case env.Block:
				switch col := arg1.(type) {
				case env.Word:
					return WhereIn(ps, spr, ps.Idx.GetWord(col.Index), vals.Series.S)
				case env.String:
					return WhereIn(ps, spr, col.Value, vals.Series.S)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-in")
				}
			default:
				return MakeArgError(ps, 3, []env.Type{env.BlockType}, "where-in")
			}
		},
	},

	// Example: filtering for folks named "Enno" or "Enya"
	//  sheet: table { "name" "age" } { "Enno" 30 "Enya" 25 "Enid" 40 "Bob" 19 "Bill" 45 "Benn" 29 }
	//  sheet .where-not-in 'name { "Enno" "Enya" }
	// Tests:
	//  equal { table { "name" "age" } { "Enno" 30 "Enya" 25 "Bob" 19 }
	//          |where-not-in 'name { "Enno" "Enya" "Roger" } |column? "age"
	//  } { 19 }
	// Args:
	// * sheet
	// * column
	// * values-filtered-for
	// Tags: #filter #table
	// Returns:
	// * new Table containing rows whose column value is not in the provided block.
	"where-not-in": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table of rows where specific colum value is not found in block of values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			var spr *env.Table
			switch s := arg0.(type) {
			case env.Table:
				spr = &s
			case *env.Table:
				spr = s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where-not-in")
			}
			switch vals := arg2.(type) {
			case env.Block:
				switch col := arg1.(type) {
				case env.Word:
					return WhereNotIn(ps, spr, ps.Idx.GetWord(col.Index), vals.Series.S)
				case env.String:
					return WhereNotIn(ps, spr, col.Value, vals.Series.S)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "where-not-in")
				}
			default:
				return MakeArgError(ps, 3, []env.Type{env.BlockType}, "where-not-in")
			}
		},
	},

	// Filters table rows using a code block that receives the column value.
	// Example:
	//  table { "name" "age" } { "Jim" 30 "Jane" 25 "Bob" 35 } |where 'age { > 26 }
	//  table { "a" "b" } { 1 10 2 20 3 30 } |where { 'a 'b } { ( a + b ) > 25 }
	// Tests:
	//  equal { table { 'a } { 1 2 3 4 } |where 'a { > 2 } |length? } 2
	//  equal { table { 'a } { 1 2 3 4 } |where 'a { .is-even } |length? } 2
	//  equal { table { 'name 'age } { "Jim" 30 "Jane" 25 } |where 'age { > 26 } |column? 'name } { "Jim" }
	//  equal { table { 'a 'b } { 1 10 2 20 3 30 } |where { 'a 'b } { ( a + b ) > 25 } |length? } 1
	//  equal { table { 'a 'b } { 1 10 2 20 3 30 } |where { 'a 'b } { all { a > 1 b > 15 } } |length? } 2
	//  equal { table { 'a 'b } { 1 10 2 20 3 30 } |where { "a" "b" } { all { a > 1 b > 15 } } |length? } 2
	//  equal { table { 'a 'b } { 1 10 2 20 3 30 } |where { 'a 'b } { > 1 } |length? } 2 ; first column is injected
	// Args:
	// * table
	// * column - column name (word or string) or block of column names
	// * code - block that receives column value (or has columns as words) and returns truthy/falsy
	// Tags: #filter #tables
	// Returns:
	// * new Table containing rows for which the block returns a truthy value.
	"where": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Returns table of rows where code block evaluates to true for the column value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch table := arg0.(type) {
			case env.Table:
				spr = &table
			case *env.Table:
				spr = table
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "where")
			}

			switch col := arg1.(type) {
			case env.Word:
				colName := ps.Idx.GetWord(col.Index)
				switch block := arg2.(type) {
				case env.Block:
					return WhereBlock(ps, spr, colName, block)
				case env.Builtin:
					return WhereBuiltin(ps, spr, colName, block)
				case env.Function:
					return WhereFunction(ps, spr, colName, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "where")
				}
			case env.String:
				colName := col.Value
				switch block := arg2.(type) {
				case env.Block:
					return WhereBlock(ps, spr, colName, block)
				case env.Builtin:
					return WhereBuiltin(ps, spr, colName, block)
				case env.Function:
					return WhereFunction(ps, spr, colName, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "where")
				}
			case env.Block:
				switch block := arg2.(type) {
				case env.Block:
					return WhereBlockMultiCol(ps, spr, col, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType}, "where")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "where")
			}
		},
	},

	// Returns table with duplicate rows removed based on specified column(s).
	// Example:
	//  table { "name" "age" } { "Jim" 30 "Jane" 25 "Jim" 30 } |distinct 'name
	//  table { "a" "b" } { 1 10 1 20 2 10 } |distinct { 'a 'b }
	// Tests:
	//  equal { table { 'a } { 1 2 1 3 2 } |distinct 'a |length? } 3
	//  equal { table { 'a 'b } { 1 10 1 10 1 20 } |distinct { 'a 'b } |length? } 2
	// Args:
	// * table
	// * column - column name (word or string) or block of column names
	// Tags: #filter #tables
	// Returns:
	// * new Table with duplicate rows removed.
	"distinct": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns table with duplicate rows removed based on specified column(s).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case env.Table:
				spr = &s
			case *env.Table:
				spr = s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "distinct")
			}
			switch col := arg1.(type) {
			case env.Word:
				return Distinct(ps, spr, []string{ps.Idx.GetWord(col.Index)})
			case env.String:
				return Distinct(ps, spr, []string{col.Value})
			case env.Block:
				var cols []string
				for _, word := range col.Series.S {
					switch w := word.(type) {
					case env.Word:
						cols = append(cols, ps.Idx.GetWord(w.Index))
					case env.Tagword:
						cols = append(cols, ps.Idx.GetWord(w.Index))
					case env.String:
						cols = append(cols, w.Value)
					default:
						return MakeBuiltinError(ps, "Column names block must contain only words or strings.", "distinct")
					}
				}
				return Distinct(ps, spr, cols)
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "distinct")
			}
		},
	},

	// Replaces void values in a column with the specified value.
	// Example:
	//  table { "name" "age" } { "Jim" 30 "Jane" _ } |fill-void 'age 0
	// Tests:
	//  equal { table { 'a } { 1 _ 3 _ } |fill-void 'a 0 |column? 'a } { 1 0 3 0 }
	//  equal { table { 'a } { 1 _ 3 _ } |fill-void 'a 99 |column? 'a |sum } 202
	// Args:
	// * table
	// * column - column name (word or string)
	// * value - value to replace void with
	// Tags: #transform #tables
	// Returns:
	// * new Table with void cells replaced in the specified column.
	"fill-void": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Returns table with void values in specified column replaced with given value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch s := arg0.(type) {
			case env.Table:
				spr = &s
			case *env.Table:
				spr = s
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "fill-void")
			}
			var colName string
			switch col := arg1.(type) {
			case env.Word:
				colName = ps.Idx.GetWord(col.Index)
			case env.String:
				colName = col.Value
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "fill-void")
			}
			return FillVoid(ps, spr, colName, arg2)
		},
	},

	// Counts rows where the code block evaluates to true for the column value.
	// Example:
	//  table { "name" "age" } { "Jim" 30 "Jane" 25 "Bob" 35 } |count-where 'age { > 26 }
	// Tests:
	//  equal { table { 'a } { 1 2 3 4 } |count-where 'a { > 2 } } 2
	//  equal { table { 'a } { 1 2 3 4 } |count-where 'a { .is-even } } 2
	//  equal { table { 'a 'b } { 1 10 2 20 3 30 } |count-where { 'a 'b } { ( a + b ) > 25 } } 1
	// Args:
	// * table
	// * column - column name (word or string) or block of column names
	// * code - block that receives column value and returns truthy/falsy
	// Tags: #filter #tables
	// Returns:
	// * Integer count of matching rows.
	"count-where": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Returns count of rows where code block evaluates to true for the column value.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var spr *env.Table
			switch table := arg0.(type) {
			case env.Table:
				spr = &table
			case *env.Table:
				spr = table
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "count-where")
			}

			switch col := arg1.(type) {
			case env.Word:
				colName := ps.Idx.GetWord(col.Index)
				switch block := arg2.(type) {
				case env.Block:
					return CountWhereBlock(ps, spr, colName, block)
				case env.Builtin:
					return CountWhereBuiltin(ps, spr, colName, block)
				case env.Function:
					return CountWhereFunction(ps, spr, colName, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "count-where")
				}
			case env.String:
				colName := col.Value
				switch block := arg2.(type) {
				case env.Block:
					return CountWhereBlock(ps, spr, colName, block)
				case env.Builtin:
					return CountWhereBuiltin(ps, spr, colName, block)
				case env.Function:
					return CountWhereFunction(ps, spr, colName, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType, env.BuiltinType, env.FunctionType}, "count-where")
				}
			case env.Block:
				switch block := arg2.(type) {
				case env.Block:
					return CountWhereBlockMultiCol(ps, spr, col, block)
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType}, "count-where")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "count-where")
			}
		},
	},

	//
	// ##### Row level functions ##### "Read, update, add, or remove individual table rows."
	//
	// Tests:
	//  equal {
	//	 table { "a" "b" } { 6 60 7 70 } |add-row { 8 80 } |-> 2 |-> "b"
	//  } 80
	// Args:
	// * sheet
	// * new-row
	// Returns:
	// * new Table with the row appended.
	"add-row": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns a table with new-row added to it",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch table := arg0.(type) {
			case env.Table:
				switch bloc := arg1.(type) {
				case env.Block:
					vals := make([]any, bloc.Series.Len())
					for i := 0; i < bloc.Series.Len(); i++ {
						vals[i] = bloc.Series.Get(i)
					}
					table.AddRow(*env.NewTableRow(vals, &table))
					return table
				case env.List:
					vals := make([]any, len(bloc.Data))
					for i, v := range bloc.Data {
						vals[i] = env.ToRyeValue(v)
					}
					table.AddRow(*env.NewTableRow(vals, &table))
					return table
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.ListType}, "add-row")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "add-row")
			}
		},
	},

	// Tests:
	//  equal {
	//	 table { "a" "b" } { 6 60 7 70 } |get-rows |type?
	//  } 'native
	// Args:
	// * sheet
	// Returns:
	// * native rows value that can be passed to add-rows or add-rows!.
	"get-rows": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Get rows as a native. This value can be used in `add-rows` and `add-rows!`",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				rows := spr.GetRows()
				return *env.NewNative(ps.Idx, rows, "table-rows")
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "get-rows")
			}
		},
	},

	// Add one or more rows to a table, returning a new table
	// The `rows` argument can take one of two types:
	// 1) a block that has one or more rows worth of data.
	// This is given as a single flat collection. This means that if your
	//  sheet has `NumColumns` columns, your block should have `NumColumns * NumRows` values.
	// 2) A native that is a slice of TableRows, like the value returned from `get-rows`
	// Tests:
	//  equal {
	//	 ref table { "a" "b" } { 6 60 7 70 } :sheet
	//   sheet .deref |add-rows [ 3 30 ] |length?
	//  } 3
	//  equal {
	//	 ref table { "a" "b" } { 1 80 2 90 } :sheet
	//   sheet .deref |add-rows { 3 30 } |length?
	//  } 3
	// Args:
	// * sheet - the sheet that is getting rows added to it
	// * rows - a block containing one or more rows worth of values, or a TableRow Native value
	// Returns:
	// * new Table with the rows appended.
	"add-rows": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Add one or more rows to a table",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				switch data1 := arg1.(type) {
				case env.Block:
					data := data1.Series
					for data.Pos() < data.Len() {
						rowd := make([]any, len(spr.Cols))
						for ii := 0; ii < len(spr.Cols); ii++ {
							k1 := data.Pop()
							rowd[ii] = k1
						}
						spr.AddRow(*env.NewTableRow(rowd, &spr))
					}
					return spr
				case env.List:
					data := data1.Data
					for pos := 0; pos < len(data); pos += len(spr.Cols) {
						if len(data)-pos < len(spr.Cols) {
							return MakeBuiltinError(ps, "List does not contain a whole number of rows.", "add-rows")
						}
						rowd := make([]any, len(spr.Cols))
						copy(rowd, data[pos:pos+len(spr.Cols)])
						spr.AddRow(*env.NewTableRow(rowd, &spr))
					}
					return spr
				case env.Native:
					spr.Rows = append(spr.Rows, data1.Value.([]env.TableRow)...)
					return spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.ListType, env.NativeType}, "add-rows")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "add-rows")
			}
		},
	},

	// Add one or more rows to a table ref. Works similarly to `add-rows`, but
	// modified the table ref instead of returning a new copy
	// of the spreasheet
	// Tests:
	//  equal {
	//	 ref table { "a" "b"  } { 1 10 2 20 } :sheet
	//   sheet .add-rows! [ 3 30 ] sheet .deref .length?
	//  } 3
	// Args:
	// * sheet - the reference to the sheet that is getting rows added to it
	// * rows - a block containing one or more rows worth of values, or a TableRow Native value
	// Tags: #spreasheet #mutation
	// Returns:
	// * the updated table.
	"add-rows!": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Add one or more rows to a table ref",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				switch data1 := arg1.(type) {
				case env.Block:
					data := data1.Series
					for data.Pos() < data.Len() {
						rowd := make([]any, len(spr.Cols))
						for ii := 0; ii < len(spr.Cols); ii++ {
							k1 := data.Pop()
							rowd[ii] = k1
						}
						spr.AddRow(*env.NewTableRow(rowd, spr))
					}
					return spr
				case env.Native:
					spr.Rows = append(spr.Rows, data1.Value.([]env.TableRow)...)
					return spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.NativeType}, "add-rows!")
				}
			case *env.PersistentTable:
				switch data1 := arg1.(type) {
				case env.Block:
					data := data1.Series
					for data.Pos() < data.Len() {
						rowd := make([]any, len(spr.Cols))
						for ii := 0; ii < len(spr.Cols); ii++ {
							k1 := data.Pop()
							rowd[ii] = k1
						}
						spr.AddRow(*env.NewTableRow(rowd, spr))
					}
					return spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "add-rows!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType, env.PersistentTableType}, "add-rows!")
			}
		},
	},

	// Update the row at a given index. If given a dict or table row, replace the row with that
	// If given a function, pass the row, its index and replace the row with the return value from the
	// function.
	// Tests:
	//  equal {
	//	 spr1: ref table { "a" "b" } { 1 10 2 20 }
	//	 spr1 .update-row! 1 dict [ "a" 111 ]
	//   spr1 .deref .A1
	//  } 111
	//  equal {
	//	 spr1: ref table { "a" "b" } { 1 10 2 20 }
	//	 incrA: fn { row } { row ++ [ "a" ( "a" <- row ) + 9 ] }
	//	   update-row! spr1 1 ?incrA
	//     spr1 |deref |A1
	//  } 10
	// Args:
	// * sheet-ref - A ref to a table
	// * idx - the index of the row to update, 1-based
	// * updater - One of either a function, a dict, or a Table Row
	// Tags: #table #mutation
	// Returns:
	// * the updated table reference.
	"update-row!": {
		Effect: env.EffIO,
		Argsn:  3, // Table, index function/dict
		Doc:    `Update the row at the given index.`,
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				switch idx := arg1.(type) {
				case env.Integer:
					if idx.Value < 1 || (idx.Value-1) > int64(len(spr.Rows)) {
						errMsg := fmt.Sprintf("update-row! called with row index %d, but table only has %d rows", idx.Value, len(spr.Rows))
						return MakeError(ps, errMsg)
					}
					switch updater := arg2.(type) {
					case env.Function:
						CallFunction_CollectArgs(updater, ps, spr.Rows[idx.Value-1], false, ps.Ctx, false, nil, false, false)
						ret := ps.Res
						if ok, err, row := RyeValueToTableRow(spr, ret); ok {
							spr.Rows[idx.Value-1] = *row
							return spr
						} else if len(err) > 0 {
							return MakeError(ps, err)
						} else {
							return MakeError(ps, fmt.Sprintf(
								"Function given to update-row! should have returned a Dict or a TableRow, but returned a %s %#v instead",
								NameOfRyeType(ret.Type()), ret,
							))
						}
					case env.Dict:
						// dict should be able to have only the columns you want to update
						row := spr.Rows[idx.Value-1]

						for keyStr, val := range updater.Data {
							index := spr.GetColumnIndex(keyStr)
							if index < 0 {
								return MakeError(ps, "Column "+keyStr+" was not found")
							}
							row.Values[index] = val
						}
						return spr
					case env.TableRow:
						spr.Rows[idx.Value-1] = updater
						return spr
					default:
						return MakeArgError(ps, 3, []env.Type{env.FunctionType, env.DictType, env.TableRowType}, "update-row!")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.IntegerType}, "update-row!")
				}
			default:
				return MakeNeedsThawedArgError(ps, "update-row!")
			}

		},
	},
	// Tests:
	//  equal {
	//   spr1: ref table { "a" "b" } { 1 10 2 20 }
	//   spr1 .remove-row! 1
	//   spr1 .deref .A1
	//  } 2
	// Args:
	// * sheet-ref
	// * row-idx - Index of row to remove, 1-based
	// Tags: #table #mutation
	// Returns:
	// * the updated table reference.
	"remove-row!": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Remove a row from a table by index",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				switch data1 := arg1.(type) {
				case env.Integer:
					if data1.Value > 0 && data1.Value <= int64(len(spr.Rows)) {
						spr.RemoveRowByIndex(data1.Value - 1)
						return spr
					} else {
						return MakeError(ps, fmt.Sprintf("Table had less then %d rows", data1.Value))
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType, env.NativeType}, "remove-row!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "remove-row!")
			}
		},
	},

	//
	// ##### Column level functions ##### "Read, rename, add, drop, or transform table columns."
	//
	// Example: Select "name" and "age" columns
	//  sheet: table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Librarian" "Charlie" 19 "Line Cook" }
	//  sheet .columns? { 'name 'age }
	// Tests:
	//  equal { table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 }
	//   |columns? { 'name 'age } |header? } list { "name" "age" }
	// Args:
	// * sheet: Table to select columns from.
	// * columns: Block of column names; lsetwords rename the preceding column.
	//
	// Returns:
	// * new Table containing only the selected columns.
	"columns?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Returns table with just given columns. Use lsetwords (:newName) to rename the previous column.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				switch col := arg1.(type) {
				case env.Block:
					cols := make([]string, 0)
					colNames := make([]string, 0)

					for _, obj := range col.Series.S {
						switch ww := obj.(type) {
						case env.String:
							cols = append(cols, ww.Value)
							colNames = append(colNames, ww.Value)
						case env.Tagword:
							colName := ps.Idx.GetWord(ww.Index)
							cols = append(cols, colName)
							colNames = append(colNames, colName)
						case env.LSetword:
							// Rename the previous column
							if len(colNames) == 0 {
								return MakeBuiltinError(ps, "LSetword :"+ps.Idx.GetWord(ww.Index)+" found but no previous column to rename", "columns?")
							}
							// Replace the last column name with the new name from lsetword
							newName := ps.Idx.GetWord(ww.Index)
							colNames[len(colNames)-1] = newName
						default:
							return MakeBuiltinError(ps, "Expected string, tagword, or lsetword in columns specification", "columns?")
						}
					}
					return spr.ColumnsRenamed(ps, cols, colNames)
				default:
					return MakeArgError(ps, 1, []env.Type{env.BlockType}, "columns?")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "columns?")
			}
		},
	},
	// Example: Get sheet column names
	//  sheet: table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Librarian" "Charlie" 19 "Line Cook" }
	//  sheet .header? ; { "name" "age" "job_title" }
	// Tests:
	//  equal { table { "age" "name" } { 123 "Jim" 29 "Anne" }
	//   |header? } list { "age" "name" }
	// Args:
	// * sheet: Table to read the header from.
	//
	// Returns:
	// * Block of column names.
	"header?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Gets the column names (header) as block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				return spr.GetColumns()
			case env.Table:
				return spr.GetColumns()
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "headers?")
			}
		},
	},

	// Example: Get sheet column names
	//  sheet: table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Librarian" "Charlie" 19 "Line Cook" }
	//  sheet .column? 'name ; => { "Bob" "Alice" "Charlie" }
	// Tests:
	//  equal { table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Teacher" }
	//  |column? 'name }  { "Bob" "Alice" }
	// Args:
	// * sheet: Table or Block to read from.
	// * column: Word or String column name, or Integer index for a Block.
	//
	// Returns:
	// * Block of values from the requested column.
	"column?": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Gets all values of a column as a block.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr := arg0.(type) {
			case env.Table:
				switch col := arg1.(type) {
				case env.Word:
					res := spr.GetColumn(ps.Idx.GetWord(col.Index))
					if _, isErr := res.(*env.Error); isErr {
						ps.FailureFlag = true
					}
					return res
				case env.String:
					res := spr.GetColumn(col.Value)
					if _, isErr := res.(*env.Error); isErr {
						ps.FailureFlag = true
					}
					return res
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "column?")
				}
			case env.Block:
				switch col := arg1.(type) {
				case env.Integer:
					col1 := make([]env.Object, len(spr.Series.S))
					if col.Value < 0 {
						return MakeBuiltinError(ps, "Index can't be negative", "column?")
					}
					for i, item_ := range spr.Series.S {
						switch item := item_.(type) {
						case env.Block:
							if len(item.Series.S) < int(col.Value) {
								return MakeBuiltinError(ps, "index out of bounds for item: "+strconv.Itoa(i), "column?")
							}
							col1[i] = item.Series.S[col.Value]
						}
					}
					return *env.NewBlock(*env.NewTSeries(col1))
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "column?")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "column?")
			}
		},
	},

	// Example: Drop "job_title" column from sheet
	//  sheet: table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Librarian" "Charlie" 19 "Line Cook" }
	//  sheet .drop-column 'job_title ;
	// Tests:
	//  equal { table { "name" "age" "job_title" } { "Bob" 25 "Janitor" "Alice" 29 "Librarian" }
	//  |drop-column "name" |header? } list { "age" "job_title" }
	// Args:
	// * sheet: Table to modify.
	// * column: Word, String, or Block of column names to drop.
	//
	// Returns:
	// * new Table without the dropped column(s).
	"drop-column": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Remove a column from a table. Returns new table",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				switch rmCol := arg1.(type) {
				case env.Word:
					return DropColumn(ps, spr, *env.NewString(ps.Idx.GetWord(rmCol.Index)))
				case env.String:
					return DropColumn(ps, spr, rmCol)
				case env.Block:
					return DropColumnBlock(ps, spr, rmCol)
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "drop-column")
				}
			}
			return MakeArgError(ps, 1, []env.Type{env.TableType}, "drop-column")
		},
	},
	// Tests:
	//  equal { tab: ref table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19 }
	//  tab .rename-column! "name" "first_name" , tab .header? } list { "first_name" "age" }
	// Args:
	// * sheet-ref: reference to the Table.
	// * old-name: String current column name.
	// * new-name: String new column name.
	//
	// Returns:
	// * the updated table reference.
	"rename-column!": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Remove a column from a table. Returns new table",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				switch oldName := arg1.(type) {
				case env.String:
					switch newName := arg2.(type) {
					case env.String:
						return RenameColumn(ps, spr, oldName, newName)
					default:
						return MakeArgError(ps, 2, []env.Type{env.WordType, env.BlockType}, "rename-column")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.BlockType}, "rename-column")
				}
			}
			return MakeArgError(ps, 1, []env.Type{env.TableType}, "rename-column")
		},
	},
	// TODO: also create gen-column\i 'name { +100 }   ( or  \idx \pos)
	// Example: Add a column to a sheet
	//  sheet: table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19 }
	//  sheet .gen-column 'job_title { "Jantior" "Librarian" "Line Cook" } ;
	// Example: Generate column using regex replacement
	//  sheet: table { "email" } { "john@example.com" "jane@test.org" "bob@company.net" }
	//  sheet .gen-column 'domain 'email { regex "@(.+)$" "$1" }
	// Tests:
	//  equal { table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19 }
	//  |gen-column 'job { } { "Cook" } |column? "job" } { "Cook" "Cook" "Cook" }
	//  equal { table { "email" } { "john@example.com" "jane@test.org" }
	//  |gen-column 'domain 'email [ regex ".*@(.+)$" "$1" ] |column? "domain" } { "example.com" "test.org" }
	// Args:
	// * sheet: Table to modify.
	// * new-column: Word or String name for the new column.
	// * source: Word/String source column, or Block of values.
	// * generator: Block or function producing values for the new column.
	//
	// Returns:
	// * the updated table.
	"gen-column": {
		Effect: env.EffIO,
		Argsn:  4,
		Doc:    "Adds a new column to table. Changes in-place and returns the new table.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				switch newCol := arg1.(type) {
				case env.Word:
					switch fromCols := arg2.(type) {
					case env.Block:
						switch code := arg3.(type) {
						case env.Block:
							return GenerateColumn(ps, spr, newCol, fromCols, code)
						default:
							return MakeArgError(ps, 4, []env.Type{env.BlockType}, "gen-column")
						}
					case env.Word:
						switch replaceBlock := arg3.(type) {
						case env.Block:
							if replaceBlock.Series.Len() != 2 {
								return MakeBuiltinError(ps, "Replacement block must contain a regex object and replacement string.", "gen-column")
							}
							regexNative, ok := replaceBlock.Series.S[0].(env.Native)
							if !ok {
								return MakeBuiltinError(ps, "First element of replacement block must be a regex object.", "gen-column")
							}
							regex, ok := regexNative.Value.(*regexp.Regexp)
							if !ok {
								return MakeBuiltinError(ps, "First element of replacement block must be a regex object.", "gen-column")
							}
							replaceStr, ok := replaceBlock.Series.S[1].(env.String)
							if !ok {
								return MakeBuiltinError(ps, "Second element of replacement block must be a string.", "gen-column")
							}
							err := GenerateColumnRegexReplace(ps, &spr, newCol, fromCols, regex, replaceStr.Value)
							if err != nil {
								return err
							}
							return spr
						default:
							return MakeArgError(ps, 3, []env.Type{env.BlockType}, "gen-column")
						}
					default:
						return MakeArgError(ps, 3, []env.Type{env.BlockType}, "gen-column")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType}, "gen-column")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "gen-column")
			}
		},
	},

	// Example: update column "a" by adding 1 to each cell
	//  table { "a" "b" } { 123 234 334 556 } :tab
	//  tab .update-column! "a" fn { cell row } { cell + 1 }
	//  ; column "a" now contains { 124 335 }
	// Tests:
	//  equal { ref table { "a" "b" } { 1 10 2 20 } :tab , tab .update-column! "a" fn { c r } { c + 100 } , tab .deref .column? "a" } { 101 102 }
	//  equal { ref table { "a" "b" } { 1 10 2 20 } :tab , tab .update-column! "a" fn { c r } { r -> "b" } , tab .deref .column? "a" } { 10 20 }
	// Args:
	// * table-ref - a reference to the table to update
	// * column-name - name of the column to update (word or string)
	// * fn - function that accepts (cell, row) and returns the new cell value
	// Tags: #table #column #mutation
	// Returns:
	// * the updated table reference.
	"update-column!": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Updates all cells in a column by applying a function that receives the cell value and the row.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case *env.Table:
				var colName string
				switch col := arg1.(type) {
				case env.Word:
					colName = ps.Idx.GetWord(col.Index)
				case env.String:
					colName = col.Value
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "update-column!")
				}

				colIdx := slices.Index(spr.Cols, colName)
				if colIdx < 0 {
					return MakeBuiltinError(ps, fmt.Sprintf("Column '%s' not found", colName), "update-column!")
				}

				switch updater := arg2.(type) {
				case env.Function:
					for i := range spr.Rows {
						cell := env.ToRyeValue(spr.Rows[i].Values[colIdx])
						CallFunctionArgs2(updater, ps, cell, spr.Rows[i], ps.Ctx)
						if ps.ErrorFlag {
							return AsError(ps)
						}
						spr.Rows[i].Values[colIdx] = ps.Res
					}
					return spr
				default:
					return MakeArgError(ps, 3, []env.Type{env.FunctionType}, "update-column!")
				}
			default:
				return MakeNeedsThawedArgError(ps, "update-column!")
			}
		},
	},

	// Tests:
	//  equal { table { "a" "b" } { 1 10 2 20 3 30 } |add-column 'c { 100 200 300 } |column? "c" } { 100 200 300 }
	//  equal { table { "a" } { 1 2 3 } |add-column 'b list [ "x" "y" "z" ] |column? "b" } { "x" "y" "z" }
	// Args:
	// * table - the table to add a column to
	// * column-name - name of the new column (word or string)
	// * data - block or list containing values for the new column (must match number of rows)
	// Tags: #table #column
	// Returns:
	// * the updated table.
	"add-column": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Adds a new column to table with the given data. Returns the modified table.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				var colName string
				switch col := arg1.(type) {
				case env.Word:
					colName = ps.Idx.GetWord(col.Index)
				case env.String:
					colName = col.Value
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType}, "add-column")
				}

				numRows := len(spr.Rows)

				switch data := arg2.(type) {
				case env.Block:

					if data.Series.Len() != numRows {
						return MakeBuiltinError(ps, fmt.Sprintf("Column data has %d values but table has %d rows", data.Series.Len(), numRows), "add-column")
					}
					// Add column name
					spr.Cols = append(spr.Cols, colName)
					// Add values to each row
					for i, row := range spr.Rows {
						row.Values = append(row.Values, data.Series.S[i])
						spr.Rows[i] = row
					}
					return spr
				case env.List:
					if len(data.Data) != numRows {
						return MakeBuiltinError(ps, fmt.Sprintf("Column data has %d values but table has %d rows", len(data.Data), numRows), "add-column")
					}
					// Add column name
					spr.Cols = append(spr.Cols, colName)
					// Add values to each row
					for i, row := range spr.Rows {
						row.Values = append(row.Values, env.ToRyeValue(data.Data[i]))
						spr.Rows[i] = row
					}
					return spr
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType, env.ListType}, "add-column")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "add-column")
			}
		},
	},

	//
	// ##### Miscellaneous ##### "Ordering, indexing, joining, and type inference for tables."
	//
	// Example: Order by age ascending
	//  sheet: table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19  }
	//  sheet .order-by! 'age 'asc
	// Tests:
	//  equal { tab: table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19  }
	//  tab .order-by! 'age 'asc |column? "age" } { 19 25 29 }
	// Args:
	// * sheet: Table to sort in place.
	// * column: Word or String column name.
	// * direction: Word asc or desc.
	//
	// Returns:
	// * the updated table.
	"order-by!": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Sorts row by given column, changes table in place.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			dir, ok := arg2.(env.Word)
			if !ok {
				return MakeArgError(ps, 3, []env.Type{env.WordType}, "order-by!")
			}
			var dirAsc bool
			if dir.Index == ps.Idx.IndexWord("asc") {
				dirAsc = true
			} else if dir.Index == ps.Idx.IndexWord("desc") {
				dirAsc = false
			} else {
				return MakeBuiltinError(ps, "Direction can be just asc or desc.", "order-by!")
			}
			switch spr := arg0.(type) {
			case env.Table:
				switch col := arg1.(type) {
				case env.String:
					if dirAsc {
						SortByColumn(ps, &spr, col.Value)
					} else {
						SortByColumnDesc(ps, &spr, col.Value)
					}
					return spr
				case env.Word:
					if dirAsc {
						SortByColumn(ps, &spr, ps.Idx.GetWord(col.Index))
					} else {
						SortByColumnDesc(ps, &spr, ps.Idx.GetWord(col.Index))
					}
					return spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType}, "order-by!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "order-by!")
			}
		},
	},

	// Example: Order by age ascending
	//  sheet: table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19  }
	//  sheet .order-by 'age 'asc
	// Tests:
	//  equal { tab: table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19  }
	//  |order-by 'age 'desc |column? "age" } { 29 25 19 }
	// Args:
	// * sheet: Table to sort.
	// * column: Word or String column name.
	// * direction: Word asc or desc.
	//
	// Returns:
	// * new sorted Table.
	"order-by": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Sorts row by given column, changes table in place.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			dir, ok := arg2.(env.Word)
			if !ok {
				return MakeArgError(ps, 3, []env.Type{env.WordType}, "order-by")
			}
			var dirAsc bool
			if dir.Index == ps.Idx.IndexWord("asc") {
				dirAsc = true
			} else if dir.Index == ps.Idx.IndexWord("desc") {
				dirAsc = false
			} else {
				return MakeBuiltinError(ps, "Direction can be just asc or desc.", "order-by")
			}
			switch spr := arg0.(type) {
			case env.Table:
				copied := make([]env.TableRow, len(spr.Rows))
				copy(copied, spr.Rows)
				newSpr := env.NewTable(spr.Cols)
				newSpr.Rows = copied
				switch col := arg1.(type) {
				case env.String:
					if dirAsc {
						SortByColumn(ps, newSpr, col.Value)
					} else {
						SortByColumnDesc(ps, newSpr, col.Value)
					}
					return *newSpr
				case env.Word:
					if dirAsc {
						SortByColumn(ps, newSpr, ps.Idx.GetWord(col.Index))
					} else {
						SortByColumnDesc(ps, newSpr, ps.Idx.GetWord(col.Index))
					}
					return *newSpr
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType}, "order-by")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "order-by")
			}
		},
	},

	// Tests:
	//  equal { table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19 }
	//  |add-indexes! { name } |indexes? } { "name" }
	// Args:
	// * sheet: Table to modify.
	// * columns: Block of column names to index.
	//
	// Returns:
	// * the updated table.
	"add-indexes!": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Creates an index for all values in the provided columns. Changes in-place and returns the new table.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				switch col := arg1.(type) {
				case env.Block:
					colWords := make([]env.Word, col.Series.Len())
					for c := range col.Series.S {
						switch ww := col.Series.S[c].(type) {
						case env.Word:
							colWords[c] = ww
						default:
							return MakeError(ps, "Block of tagwords needed")
						}
					}
					err := AddIndexes(ps, &spr, colWords)
					if err != nil {
						return err
					}
					return spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.BlockType}, "add-indexes!")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "add-indexes!")
			}
		},
	},
	// Tests:
	//  equal { table { "name" "age" } { "Bob" 25 "Alice" 29 "Charlie" 19 }
	//  |add-indexes! { name age } |indexes? |length? } 2
	// Args:
	// * sheet: Table to inspect.
	//
	// Returns:
	// * Block of indexed column names.
	"indexes?": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Returns the columns that are indexed in a table.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr := arg0.(type) {
			case env.Table:
				res := make([]env.Object, 0)
				for col := range spr.Indexes {
					res = append(res, *env.NewString(col))
				}
				return *env.NewBlock(*env.NewTSeries(res))
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "indexes?")
			}
		},
	},
	// Tests:
	//  equal { table { "age" } { 123 29 19 }
	//  |autotype 1.0 |types? } { integer }
	// Args:
	// * sheet: Table whose column types should be inferred.
	// * percent: Decimal fraction of values that must convert for a column to change type.
	//
	// Returns:
	// * the updated table with inferred column types.
	"autotype": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Takes a table and tries to determine and change the types of columns.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr := arg0.(type) {
			case env.Table:
				switch percent := arg1.(type) {
				case env.Decimal:
					return AutoType(ps, &spr, percent.Value)
				default:
					return MakeArgError(ps, 2, []env.Type{env.DecimalType}, "autotype")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "autotype")
			}
		},
	},
	// Example: join two tables, putting in empty cells if the left sheet doesn't have a value
	//  names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//  houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//  names .left-join houses 'id 'id
	// Tests:
	//  equal {
	//    names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//    houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//
	//    names .inner-join houses 'id 'id |header?
	//  } list { "id" "name" "id_2" "house" }
	//  equal {
	//    names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//    houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//
	//    names .left-join houses 'id 'id |column? "name"
	//  } { "Paul" "Chani" "Vladimir" }
	// Args:
	// * left: left Table.
	// * right: right Table.
	// * left-column: Word or String join column in the left table.
	// * right-column: Word or String join column in the right table.
	//
	// Returns:
	// * new joined Table including all left-table rows.
	"left-join": {
		Effect: env.EffNone,
		Argsn:  4,
		Doc:    "Left joins two tables on the given columns.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr1 := arg0.(type) {
			case env.Table:
				switch spr2 := arg1.(type) {
				case env.Table:
					switch col1 := arg2.(type) {
					case env.Word:
						col2, ok := arg3.(env.Word)
						if !ok {
							return MakeArgError(ps, 4, []env.Type{env.WordType}, "left-join")
						}
						return LeftJoin(ps, spr1, spr2, ps.Idx.GetWord(col1.Index), ps.Idx.GetWord(col2.Index), false)
					case env.String:
						col2, ok := arg3.(env.String)
						if !ok {
							MakeArgError(ps, 4, []env.Type{env.StringType}, "left-join")
						}
						return LeftJoin(ps, spr1, spr2, col1.Value, col2.Value, false)
					default:
						return MakeArgError(ps, 3, []env.Type{env.WordType, env.StringType}, "left-join")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.TableType}, "left-join")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "left-join")
			}
		},
	},
	// Example: join two tables
	//  names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//  houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//  names .inner-join houses 'id 'id

	// Tests:
	//  equal {
	//    names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//    houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//
	//    names .inner-join houses 'id 'id |header?
	//  } list { "id" "name" "id_2" "house" }
	//  equal {
	//    names: table { "id" "name" } { 1 "Paul" 2 "Chani" 3 "Vladimir" } ,
	//    houses: table { "id" "house" } { 1 "Atreides" 3 "Harkonnen" } ,
	//
	//    names .inner-join houses 'id 'id |column? "name"
	//  } {  "Paul" "Vladimir" }
	// Args:
	// * left: left Table.
	// * right: right Table.
	// * left-column: Word or String join column in the left table.
	// * right-column: Word or String join column in the right table.
	//
	// Returns:
	// * new joined Table containing only matching rows.
	"inner-join": {
		Effect: env.EffNone,
		Argsn:  4,
		Doc:    "Inner joins two tables on the given columns.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr1 := arg0.(type) {
			case env.Table:
				switch spr2 := arg1.(type) {
				case env.Table:
					switch col1 := arg2.(type) {
					case env.Word:
						col2, ok := arg3.(env.Word)
						if !ok {
							return MakeArgError(ps, 4, []env.Type{env.WordType}, "inner-join")
						}
						return LeftJoin(ps, spr1, spr2, ps.Idx.GetWord(col1.Index), ps.Idx.GetWord(col2.Index), true)
					case env.String:
						col2, ok := arg3.(env.String)
						if !ok {
							MakeArgError(ps, 4, []env.Type{env.StringType}, "inner-join")
						}
						return LeftJoin(ps, spr1, spr2, col1.Value, col2.Value, true)
					default:
						return MakeArgError(ps, 3, []env.Type{env.WordType, env.StringType}, "inner-join")
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.TableType}, "inner-join")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "inner-join")
			}
		},
	},
	// Example: group table rows by name, running various aggregations on the val column
	//  table { "name" "val" } { "a" 1 "b" 6 "a" 5 "b" 10 "a" 7 }
	// 	|group-by 'name { 'name count 'val sum 'val min 'val max 'val avg }
	// 	|order-by! 'name 'asc
	// Tests:
	//  equal {
	//    table { "name" "val" } { "a" 1 "b" 6 "a" 5 "b" 10 "a" 7 }
	// 	  |group-by 'name { 'name count 'val sum } |column? "val_sum" |sort
	//   } { 13 16 }
	// Tests:
	//  equal {
	//    table { "name" "val" } { "a" 1 "b" 6 "a" 5 "b" 10 "a" 7 }
	// 	  |group-by 'name { 'name count 'val min } |column? "val_min" |sort
	//   } { 1 6 }
	// Tests:
	//  equal {
	//    table { "name" "val" } { "a" 1 "b" 6 "a" 5 "b" 10 "a" 12 }
	// 	  |group-by 'name { 'name count 'val avg } |column? "val_avg" |sort
	//   } { 6.0 8.0 }
	// Tests: concat on strings with duplicates
	//  equal {
	//    table { "user" "tag" } { "u1" "a" "u1" "b" "u1" "b" "u2" "a" }
	//    |group-by 'user { 'user count 'tag concat } |order-by! 'user 'asc |column? "tag_concat"
	//  } { { "a" "b" "b" } { "a" } }
	// Tests: concat on integers preserves order
	//  equal {
	//    table { "g" "n" } { "a" 1 "a" 2 "b" 2 "b" 3 "b" 3 }
	//    |group-by 'g { 'n concat } |order-by! 'g 'asc |column? "n_concat"
	//  } { { 1 2 } { 2 3 3 } }
	// Tests: concat skips voids (empty strings become strings, Void is skipped)
	//  equal {
	//    table { "g" "v" } { "a" "x" "a" "" "a" "y" "b" "" }
	//    |group-by 'g { 'v concat } |order-by! 'g 'asc |column? "v_concat"
	//  } { { "x" "" "y" } { "" } }
	// Tests: concat-distinct on strings
	//  equal {
	//    table { "user" "tag" } { "u1" "a" "u1" "b" "u1" "b" "u1" "a" "u2" "a" "u2" "a" }
	//    |group-by 'user { 'tag concat-distinct } |order-by! 'user 'asc |column? "tag_concat_distinct"
	//  } { { "a" "b" } { "a" } }
	// Tests: concat-distinct preserves first-seen order
	//  equal {
	//    table { "g" "v" } { "a" "b" "a" "a" "a" "c" "a" "b" }
	//    |group-by 'g { 'v concat-distinct } |column? "v_concat_distinct"
	//  } { { "b" "a" "c" } }
	// Tests: concat-distinct with integers
	//  equal {
	//    table { "g" "n" } { "a" 1 "a" 1 "a" 2 "b" 3 "b" 2 "b" 3 }
	//    |group-by 'g { 'n concat-distinct } |order-by! 'g 'asc |column? "n_concat_distinct"
	//  } { { 1 2 } { 3 2 } }
	// Args:
	// * sheet: Table to group.
	// * columns: Word, String, or Block of column names to group by.
	// * aggregations: Block of column/function pairs, such as { 'val sum }.
	//
	// Returns:
	// * new Table with one row per group and the requested aggregations.
	"group-by": {
		Effect: env.EffNone,
		Argsn:  3,
		Doc:    "Groups a table by the given column(s) and (optional) aggregations.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) (res env.Object) {
			switch spr := arg0.(type) {
			case env.Table:
				switch aggBlock := arg2.(type) {
				case env.Block:
					if len(aggBlock.Series.S)%2 != 0 {
						return MakeBuiltinError(ps, "Aggregation block must contain pairs of column name and function for each aggregation.", "group-by")
					}
					aggregations := make(map[string][]string)
					// Preserve the order aggregation columns were specified in, so the
					// result table's column order is deterministic.
					aggColsOrder := make([]string, 0, len(aggBlock.Series.S)/2)
					for i := 0; i < len(aggBlock.Series.S); i += 2 {
						col := aggBlock.Series.S[i]
						fun, ok := aggBlock.Series.S[i+1].(env.Word)
						if !ok {
							return MakeBuiltinError(ps, "Aggregation function must be a word", "group-by")
						}
						colStr := ""
						switch col := col.(type) {
						case env.Tagword:
							colStr = ps.Idx.GetWord(col.Index)
						case env.String:
							colStr = col.Value
						default:
							return MakeBuiltinError(ps, "Aggregation column must be a word or string", "group-by")
						}
						funStr := ps.Idx.GetWord(fun.Index)
						colAgg := colStr + "_" + strings.ReplaceAll(funStr, "-", "_")
						aggregations[colStr] = append(aggregations[colStr], funStr)
						aggColsOrder = append(aggColsOrder, colAgg)
					}
					switch col := arg1.(type) {
					case env.Word:
						return GroupBy(ps, spr, []string{ps.Idx.GetWord(col.Index)}, aggregations, aggColsOrder)
					case env.String:
						return GroupBy(ps, spr, []string{col.Value}, aggregations, aggColsOrder)
					case env.Block:
						cols := make([]string, col.Series.Len())
						for c := range col.Series.S {
							switch ww := col.Series.S[c].(type) {
							case env.String:
								cols[c] = ww.Value
							case env.Tagword:
								cols[c] = ps.Idx.GetWord(ww.Index)
							case env.Word:
								cols[c] = ps.Idx.GetWord(ww.Index)
							default:
								return MakeBuiltinError(ps, "Block must contain only strings or words for column names", "group-by")
							}
						}
						return GroupBy(ps, spr, cols, aggregations, aggColsOrder)
					default:
						return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "group-by")
					}
				default:
					return MakeArgError(ps, 3, []env.Type{env.BlockType}, "group-by")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "group-by")
			}
		},
	},

	// Tests:
	// equal { table { "status" } { "ok" "err" "ok" "ok" "err" } |count-by 'status |column? "status_count" } { 3 2 }
	// equal { table { "status" } { "ok" "err" "ok" "ok" "err" } |count-by 'status |column? "status" } { "ok" "err" }
	// equal { table { "g" "n" } { "a" 1 "a" 2 "b" 3 } |count-by 'g |length? } 2
	// equal { table { "g" } { "x" "y" "z" } |count-by "g" |column? "g_count" } { 1 1 1 }
	// Args:
	// * sheet: Table to group and count.
	// * columns: Word, String, or Block of column names to group by.
	//
	// Returns:
	// * new Table with one row per group and a count column, sorted by count descending.
	"count-by": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Groups a table by the given column(s) and counts rows per group, sorted by count descending.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				var cols []string
				switch col := arg1.(type) {
				case env.Word:
					cols = []string{ps.Idx.GetWord(col.Index)}
				case env.String:
					cols = []string{col.Value}
				case env.Block:
					cols = make([]string, col.Series.Len())
					for c := range col.Series.S {
						switch ww := col.Series.S[c].(type) {
						case env.String:
							cols[c] = ww.Value
						case env.Tagword:
							cols[c] = ps.Idx.GetWord(ww.Index)
						case env.Word:
							cols[c] = ps.Idx.GetWord(ww.Index)
						default:
							return MakeBuiltinError(ps, "Block must contain only strings or words for column names", "count-by")
						}
					}
				default:
					return MakeArgError(ps, 2, []env.Type{env.WordType, env.StringType, env.BlockType}, "count-by")
				}
				if len(cols) == 0 {
					return MakeBuiltinError(ps, "At least one column is required.", "count-by")
				}
				countCol := cols[0] + "_count"
				aggregations := map[string][]string{cols[0]: {"count"}}
				aggColsOrder := []string{countCol}
				res := GroupBy(ps, spr, cols, aggregations, aggColsOrder)
				if tbl, ok := res.(env.Table); ok {
					SortByColumnDesc(ps, &tbl, countCol)
					return tbl
				}
				return res
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "count-by")
			}
		},
	},

	// Tests:
	// equal { table { 'a } { 123 234 345 } |A1 } 123
	// Args:
	// * sheet: Table to read from.
	//
	// Returns:
	// * the cell at row 1, column 1.
	"A1": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Accepts a Table and returns the first row first column cell.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s0 := arg0.(type) {
			case env.Table:
				r := s0.Rows[0].Values[0]
				return env.ToRyeValue(r)

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	},
	// TODO: Check for size

	// Tests:
	// equal { table { 'a 'b } { 123 234 345 456 } |B1 } 234
	// Args:
	// * sheet: Table to read from.
	//
	// Returns:
	// * the cell at row 1, column 2.
	"B1": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Accepts a Table and returns the first row second column cell.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s0 := arg0.(type) {
			case env.Table:
				r := s0.Rows[0].Values[1]
				return env.ToRyeValue(r)

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	},
	// TODO: check for size

	// Tests:
	// equal { table { 'a 'b } { 123 234 345 456 } |A2 } 345
	// Args:
	// * sheet: Table to read from.
	//
	// Returns:
	// * the cell at row 2, column 1.
	"A2": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Accepts a Table and returns the second row first column cell.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s0 := arg0.(type) {
			case env.Table:
				r := s0.Rows[1].Values[0]
				return env.ToRyeValue(r)

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	},
	// Tests:
	// equal { table { 'a 'b } { 123 234 345 456 } |B2 } 456
	// Args:
	// * sheet: Table to read from.
	//
	// Returns:
	// * the cell at row 2, column 2.
	"B2": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Accepts a Table and returns the second row second column cell.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch s0 := arg0.(type) {
			case env.Table:
				r := s0.Rows[1].Values[1]
				return env.ToRyeValue(r)

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	},

	// Decided to remove ... .header? .length? seems better than new "vocabulary entry" for frequency of use I expect
	// TODO --- moved from base ... name appropriately and deduplicate
	// Args:
	// * sheet
	/*
		"ncols": {
			Doc:   "Accepts a Table and returns number of columns.",
			Argsn: 1,
			Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
				switch s1 := arg0.(type) {
				case env.Dict:
				case env.Block:
				case env.Table:
					return *env.NewInteger(int64(len(s1.Cols)))
				default:
					fmt.Println("Error")
				}
				return nil
			},
		}, */
	/* 20250126 -- removed ... column? sum makes more sense than another specific word
	// Tests:
	// equal { table { 'a } { 1 2 3 } |col-sum "a" } 6
	"col-sum": {
		Effect: env.EffNone,
		Argsn: 2,
		Doc:   "Accepts a table and a column name and returns a sum of a column.", // TODO -- let it accept a block and list also
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var name string
			switch s1 := arg0.(type) {
			case env.Table:
				switch s2 := arg1.(type) {
				case env.Word:
					name = ps.Idx.GetWord(s2.Index)
				case env.String:
					name = s2.Value
				default:
					ps.ErrorFlag = true
					return env.NewError("second arg not string")
				}
				r := s1.Sum(name)
				if r.Type() == env.ErrorType {
					ps.ErrorFlag = true
				}
				return r

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	},

	// Tests:
	// equal { table { 'a } { 1 2 3 } |col-avg 'a } 2.0
	"col-avg": {
		Effect: env.EffNone,
		Argsn: 2,
		Doc:   "Accepts a table and a column name and returns a sum of a column.", // TODO -- let it accept a block and list also
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var name string
			switch s1 := arg0.(type) {
			case env.Table:
				switch s2 := arg1.(type) {
				case env.Word:
					name = ps.Idx.GetWord(s2.Index)
				case env.String:
					name = s2.Value
				default:
					ps.ErrorFlag = true
					return env.NewError("second arg not string")
				}
				r, err := s1.Sum_Just(name)
				if err != nil {
					ps.ErrorFlag = true
					return env.NewError(err.Error())
				}
				n := s1.NRows()
				return *env.NewDecimal(r / float64(n))

			default:
				ps.ErrorFlag = true
				return env.NewError("first arg not table")
			}
		},
	}, */
	// TODO: Check for size

	//
	// ##### Persistent Tables #####  "Functions for persistent tables using BadgerDB."
	//

	// Tests:
	//  ; equal { persistent-table { "a" "b" } "/tmp/test_db" "test_table" |type? } 'persistent-table
	// Args:
	//  * columns - block of column names
	//  * db-path - path to BadgerDB database
	//  * table-name - name of the table
	// Returns:
	// * persistent table object.
	"persistent-table": {
		Effect: env.EffIO,
		Argsn:  3,
		Doc:    "Creates a persistent table using BadgerDB for storage",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			cols, err := ColNames(ps, arg0, "persistent-table")
			if err != nil {
				return err
			}

			switch dbPath := arg1.(type) {
			case env.String:
				switch tableName := arg2.(type) {
				case env.String:
					pt, err := env.NewPersistentTable(cols, dbPath.Value, tableName.Value)
					if err != nil {
						return MakeBuiltinError(ps, fmt.Sprintf("Failed to create persistent table: %v", err), "persistent-table")
					}
					return pt
				default:
					return MakeArgError(ps, 3, []env.Type{env.StringType}, "persistent-table")
				}
			default:
				return MakeArgError(ps, 2, []env.Type{env.StringType}, "persistent-table")
			}
		},
	},

	// Tests:
	//  ; equal { pt: persistent-table { "a" "b" } "/tmp/test_db" "test_table"
	//  ;        pt .close-persistent-table! |type? } 'persistent-table
	// Args:
	//  * persistent-table - the persistent table to close
	// Returns:
	// * the closed persistent table.
	"close-persistent-table!": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Closes the BadgerDB connection for a persistent table",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch pt := arg0.(type) {
			case *env.PersistentTable:
				err := pt.Close()
				if err != nil {
					return MakeBuiltinError(ps, fmt.Sprintf("Failed to close persistent table: %v", err), "close-persistent-table!")
				}
				return pt
			default:
				return MakeArgError(ps, 1, []env.Type{env.PersistentTableType}, "close-persistent-table!")
			}
		},
	},

	// Tests:
	//  equal { `a,b\n1,2\n3,4` |parse\csv |length? } 2
	//  equal { `a,b\n1,2\n3,4` |parse\csv |column? "a" } { "1" "3" }
	// Args:
	// * csv-string - string containing CSV data
	// Tags: #table #parsing #csv
	// Returns:
	// * Table parsed from the CSV string.
	"parse\\csv": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Parses a CSV string to a table datatype.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch csvData := arg0.(type) {
			case env.String:
				csvReader := csv.NewReader(strings.NewReader(csvData.Value))
				rows, err := csvReader.ReadAll()
				if err != nil {
					return MakeBuiltinError(ps, "Unable to parse string as CSV: "+err.Error(), "parse\\csv")
				}
				if len(rows) == 0 {
					return MakeBuiltinError(ps, "CSV data is empty", "parse\\csv")
				}
				spr := env.NewTable(rows[0])
				if len(rows) > 1 {
					for _, row := range rows[1:] {
						anyRow := make([]any, len(row))
						for i, v := range row {
							anyRow[i] = *env.NewString(v)
						}
						spr.AddRow(*env.NewTableRow(anyRow, spr))
					}
				}
				return *spr
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "parse\\csv")
			}
		},
	},

	// Tests:
	//  equal { `a,b\n1,2\n3,4` |parse\csv\separator "," |length? } 2
	//  equal { `a;b\n1;2\n3;4` |parse\csv\separator ";" |column? "a" } { "1" "3" }
	// Args:
	// * csv-string - string containing CSV data
	// * separator - single character separator
	// Tags: #table #parsing #csv
	// Returns:
	// * Table parsed from the CSV string using the separator.
	"parse\\csv\\separator": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Parses a CSV string to a table datatype with a custom separator character.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch csvData := arg0.(type) {
			case env.String:
				switch separator := arg1.(type) {
				case env.String:
					if len(separator.Value) != 1 {
						return MakeBuiltinError(ps, "Separator must be exactly 1 character long", "parse\\csv\\separator")
					}
					csvReader := csv.NewReader(strings.NewReader(csvData.Value))
					csvReader.Comma = rune(separator.Value[0])
					rows, err := csvReader.ReadAll()
					if err != nil {
						return MakeBuiltinError(ps, "Unable to parse string as CSV: "+err.Error(), "parse\\csv\\separator")
					}
					if len(rows) == 0 {
						return MakeBuiltinError(ps, "CSV data is empty", "parse\\csv\\separator")
					}
					spr := env.NewTable(rows[0])
					if len(rows) > 1 {
						for _, row := range rows[1:] {
							anyRow := make([]any, len(row))
							for i, v := range row {
								anyRow[i] = *env.NewString(v)
							}
							spr.AddRow(*env.NewTableRow(anyRow, spr))
						}
					}
					return *spr
				default:
					return MakeArgError(ps, 2, []env.Type{env.StringType}, "parse\\csv\\separator")
				}
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "parse\\csv\\separator")
			}
		},
	},

	// Tests:
	//  equal { `a	b\n1	2\n3	4` |parse\tsv |length? } 2
	//  equal { `a	b\n1	2\n3	4` |parse\tsv |column? "a" } { "1" "3" }
	// Args:
	// * tsv-string - string containing TSV (tab-separated values) data
	// Tags: #table #parsing #tsv
	// Returns:
	// * Table parsed from the TSV string.
	"parse\\tsv": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Parses a TSV (tab-separated values) string to a table datatype.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch tsvData := arg0.(type) {
			case env.String:
				csvReader := csv.NewReader(strings.NewReader(tsvData.Value))
				csvReader.Comma = '\t'
				rows, err := csvReader.ReadAll()
				if err != nil {
					return MakeBuiltinError(ps, "Unable to parse string as TSV: "+err.Error(), "parse\\tsv")
				}
				if len(rows) == 0 {
					return MakeBuiltinError(ps, "TSV data is empty", "parse\\tsv")
				}
				spr := env.NewTable(rows[0])
				if len(rows) > 1 {
					for _, row := range rows[1:] {
						anyRow := make([]any, len(row))
						for i, v := range row {
							anyRow[i] = *env.NewString(v)
						}
						spr.AddRow(*env.NewTableRow(anyRow, spr))
					}
				}
				return *spr
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType}, "parse\\tsv")
			}
		},
	},

	// Tests:
	//  equal { table { "a" "b" } { 1 2 3 4 } |format\csv } "a,b\n1,2\n3,4\n"
	//  equal { table { "name" "age" } { "Jim" 30 "Jane" 25 } |format\csv |split "\n" |length? } 4
	// Args:
	// * table - the table to convert to CSV string
	// Tags: #table #formatting #csv
	// Returns:
	// * CSV string representation of the table.
	"format\\csv": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Converts a table to a CSV string.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				var buf strings.Builder
				csvWriter := csv.NewWriter(&buf)

				cLen := len(spr.Cols)

				// Write header
				err1 := csvWriter.Write(spr.Cols)
				if err1 != nil {
					return MakeBuiltinError(ps, "Unable to write header.", "format\\csv")
				}

				// Write data rows
				for ir, row := range spr.Rows {
					strVals := make([]string, cLen)
					// Convert values to strings using the same logic as Save\csv
					for i, v := range row.Values {
						var sv string
						switch tv := v.(type) {
						case string:
							sv = tv
						case int64:
							sv = strconv.Itoa(int(tv))
						case float64:
							sv = strconv.FormatFloat(tv, 'f', -1, 64)
						case env.String:
							sv = tv.Value
						case env.Integer:
							sv = strconv.Itoa(int(tv.Value))
						case env.Decimal:
							sv = fmt.Sprintf("%f", tv.Value)
						}
						if i < cLen {
							strVals[i] = sv
						}
					}
					err := csvWriter.Write(strVals)
					if err != nil {
						return MakeBuiltinError(ps, "Unable to write line: "+strconv.Itoa(ir), "format\\csv")
					}
				}
				csvWriter.Flush()
				return *env.NewString(buf.String())
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "format\\csv")
			}
		},
	},

	// Tests:
	//  equal { table { "a" "b" } { 1 2 3 4 } |format\tsv } "a\tb\n1\t2\n3\t4\n"
	//  equal { table { "name" "age" } { "Jim" 30 "Jane" 25 } |format\tsv |split "\n" |length? } 4
	// Args:
	// * table - the table to convert to TSV string
	// Tags: #table #formatting #tsv
	// Returns:
	// * TSV string representation of the table.
	"format\\tsv": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Converts a table to a TSV string.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				var buf strings.Builder
				csvWriter := csv.NewWriter(&buf)
				csvWriter.Comma = '\t'

				cLen := len(spr.Cols)

				// Write header
				err1 := csvWriter.Write(spr.Cols)
				if err1 != nil {
					return MakeBuiltinError(ps, "Unable to write header.", "format\\tsv")
				}

				// Write data rows
				for ir, row := range spr.Rows {
					strVals := make([]string, cLen)
					// Convert values to strings using the same logic as Save\tsv
					for i, v := range row.Values {
						var sv string
						switch tv := v.(type) {
						case string:
							sv = tv
						case int64:
							sv = strconv.Itoa(int(tv))
						case float64:
							sv = strconv.FormatFloat(tv, 'f', -1, 64)
						case env.String:
							sv = tv.Value
						case env.Integer:
							sv = strconv.Itoa(int(tv.Value))
						case env.Decimal:
							sv = fmt.Sprintf("%f", tv.Value)
						}
						if i < cLen {
							strVals[i] = sv
						}
					}
					err := csvWriter.Write(strVals)
					if err != nil {
						return MakeBuiltinError(ps, "Unable to write line: "+strconv.Itoa(ir), "format\\tsv")
					}
				}
				csvWriter.Flush()
				return *env.NewString(buf.String())
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "format\\tsv")
			}
		},
	},

	// Tests:
	// equal { table { "a" "b" } { 1 2 3 4 } |format\xlsx |parse\xlsx |type? } 'table
	// Example:
	// ; Parsing requires real XLSX binary data, so no runnable example is shown here.
	// Args:
	// * data - the string with xlsx binary data or bytes native value
	// Tags: #table #parsing #xlsx
	// Returns:
	// * Table containing the first sheet of the XLSX data.
	"parse\\xlsx": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Parses an xlsx binary string or bytes into a table (first sheet). Cells starting with \"{\" are loaded as Rye code.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			var data []byte

			switch input := arg0.(type) {
			case env.String:
				data = []byte(input.Value)
			case env.Bytes:
				data = input.Value
			default:
				return MakeArgError(ps, 1, []env.Type{env.StringType, env.BytesType}, "parse\\xlsx")
			}

			// Create a temporary file to write the binary data
			tmpFile, err := os.CreateTemp("", "parse_xlsx_*.xlsx")
			if err != nil {
				return MakeBuiltinError(ps, "Unable to create temporary file: "+err.Error(), "parse\\xlsx")
			}
			defer os.Remove(tmpFile.Name())
			defer tmpFile.Close()

			// Write the binary data to the temporary file
			_, err = tmpFile.Write(data)
			if err != nil {
				return MakeBuiltinError(ps, "Unable to write to temporary file: "+err.Error(), "parse\\xlsx")
			}
			tmpFile.Close()

			// Open and parse the xlsx file
			f, err := excelize.OpenFile(tmpFile.Name())
			if err != nil {
				return MakeBuiltinError(ps, "Unable to open xlsx data: "+err.Error(), "parse\\xlsx")
			}
			defer f.Close()

			sheetMap := f.GetSheetMap()
			if len(sheetMap) == 0 {
				return MakeBuiltinError(ps, "No sheets found in xlsx data", "parse\\xlsx")
			}
			// sheets map index is 1-based
			sheetName := sheetMap[1]
			rows, err := f.Rows(sheetName)
			if err != nil {
				return MakeBuiltinError(ps, "Unable to get rows from sheet: "+err.Error(), "parse\\xlsx")
			}
			rows.Next()
			header, err := rows.Columns()
			if err != nil {
				return MakeBuiltinError(ps, "Unable to get columns from sheet: "+err.Error(), "parse\\xlsx")
			}
			if len(header) == 0 {
				return MakeBuiltinError(ps, "Header row is empty", "parse\\xlsx")
			}
			spr := env.NewTable(header)
			for rows.Next() {
				row, err := rows.Columns()
				if err != nil {
					return MakeBuiltinError(ps, "Unable to get row: "+err.Error(), "parse\\xlsx")
				}
				anyRow := make([]any, len(header))
				for i, v := range row {
					if i < len(header) {
						anyRow[i] = LoadXlsxCell(ps, v)
					}
				}
				// fill in any missing columns with empty strings
				for i := len(row); i < len(header); i++ {
					anyRow[i] = *env.NewString("")
				}
				spr.AddRow(*env.NewTableRow(anyRow, spr))
			}
			return *spr
		},
	},

	// Tests:
	// equal { table { "a" "b" } { 1 2 3 4 } |format\xlsx |type? } 'bytes
	// equal { table { "a" "b" } { 1 2 3 4 } |format\xlsx |parse\xlsx |type? } 'table
	// equal { table { "a" } { { 1 2 3 } } |format\xlsx |parse\xlsx |first |-> "a" } { 1 2 3 }
	// Example:
	//  table { "a" "b" } { 1 2 3 4 } |format\xlsx |type? ; => 'bytes
	// Args:
	// * table - the table to convert to XLSX bytes
	// Tags: #table #formatting #xlsx
	// Returns:
	// * XLSX bytes native value.
	"format\\xlsx": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Converts a table to an XLSX as bytes native value. Block cells are serialized with their Rye dump.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch spr := arg0.(type) {
			case env.Table:
				sheetName := "Sheet1"
				f := excelize.NewFile()
				index, err := f.NewSheet(sheetName)
				if err != nil {
					return MakeBuiltinError(ps, "Unable to create new sheet: "+err.Error(), "format\\xlsx")
				}
				err = f.SetSheetRow(sheetName, "A1", &spr.Cols)
				if err != nil {
					return MakeBuiltinError(ps, "Unable to set header row: "+err.Error(), "format\\xlsx")
				}
				for i, row := range spr.Rows {
					// 1-based and skip header row
					rowIndex := i + 2
					vals := make([]any, len(row.Values))
					for j, v := range row.Values {
						val, err := util.FormatXlsxCell(v, ps.Idx)
						if err != nil {
							return MakeBuiltinError(ps, "Unable to format table: "+err.Error(), "format\\xlsx")
						}
						vals[j] = val
					}
					err = f.SetSheetRow(sheetName, fmt.Sprintf("A%d", rowIndex), &vals)
					if err != nil {
						return MakeBuiltinError(ps, "Unable to set row "+strconv.Itoa(rowIndex)+": "+err.Error(), "format\\xlsx")
					}
				}
				f.SetActiveSheet(index)

				// Create temporary file to write xlsx data
				tmpFile, err := os.CreateTemp("", "format_xlsx_*.xlsx")
				if err != nil {
					return MakeBuiltinError(ps, "Unable to create temporary file: "+err.Error(), "format\\xlsx")
				}
				defer os.Remove(tmpFile.Name())
				defer tmpFile.Close()

				err = f.SaveAs(tmpFile.Name())
				if err != nil {
					return MakeBuiltinError(ps, "Unable to save xlsx data: "+err.Error(), "format\\xlsx")
				}

				// Read the binary data back
				data, err := os.ReadFile(tmpFile.Name())
				if err != nil {
					return MakeBuiltinError(ps, "Unable to read xlsx data: "+err.Error(), "format\\xlsx")
				}

				return *env.NewBytes(data)
			default:
				return MakeArgError(ps, 1, []env.Type{env.TableType}, "format\\xlsx")
			}
		},
	},
}

func RyeValueToTableRow(spr *env.Table, obj env.Object) (bool, string, *env.TableRow) {
	switch updater := obj.(type) {
	case env.Dict:
		success, missing, row := env.TableRowFromDict(updater, spr)
		if !success {
			return false, "update-row! given a dict that is missing value for the " + missing + " column!", nil
		} else {
			return true, "", row
		}
	case env.TableRow:
		return true, "", &updater
	default:
		return false, "", nil
	}
}

func ColNames(ps *env.ProgramState, from env.Object, fnName string) ([]string, env.Object) {
	switch columns := from.(type) {
	case env.Block:
		colNames := columns.Series
		numCols := colNames.Len()
		if numCols == 0 {
			return nil, MakeBuiltinError(ps, "Block of column names is empty", fnName)
		}
		cols := make([]string, numCols)
		for colNames.Pos() < numCols {
			i := colNames.Pos()
			k1 := colNames.Pop()
			switch k := k1.(type) {
			case env.String:
				cols[i] = k.Value
			case env.Tagword:
				cols[i] = ps.Idx.GetWord(k.Index)
			default:
				return nil, MakeBuiltinError(ps, fmt.Sprintf("Expected a string or word instead of %V", k), fnName)
			}
			// TODO: Error here?
		}
		return cols, nil
	case env.List:
		colNames := columns.Data
		numCols := len(colNames)
		if numCols == 0 {
			return nil, MakeBuiltinError(ps, "Block of column names is empty", fnName)
		}
		cols := make([]string, numCols)
		for i, k1 := range colNames {
			switch k := k1.(type) {
			case env.String:
				cols[i] = k.Value
			case env.Word:
				cols[i] = ps.Idx.GetWord(k.Index)
			default:
				return nil, MakeBuiltinError(ps, fmt.Sprintf("Expected a string or word instead of %V", k), fnName)
			}
			// TODO: Error here?
		}
		return cols, nil
	default:
		return nil, MakeBuiltinError(ps, fmt.Sprintf("Expected a block or a list instead of %V", from), fnName)
	}
}

func MakeColError(ps *env.ProgramState, builtinName string, colName string, expectedRowCount int, actualRowCount int) *env.Error {
	return MakeBuiltinError(
		ps,
		fmt.Sprintf("Column %s should have %d rows of data, but has %d instead",
			colName,
			expectedRowCount,
			actualRowCount,
		),
		builtinName,
	)
}

func LoadColumnData(ps *env.ProgramState, data any, colIdx int, numRows int, colData []env.TableRow, cols []string) *env.Error {
	switch colSeries := data.(type) {
	case env.Block:
		if colSeries.Series.Len() != numRows {
			return MakeColError(ps, "table\\columns", cols[colIdx], numRows, colSeries.Series.Len())
		}
		for rowIdx, value := range colSeries.Series.S {
			colData[rowIdx].Values[colIdx] = value
		}
	case env.List:
		if len(colSeries.Data) != numRows {
			return MakeColError(ps, "table\\columns", cols[colIdx], numRows, len(colSeries.Data))
		}
		for rowIdx, value := range colSeries.Data {
			colData[rowIdx].Values[colIdx] = value
		}
	}
	return nil
}

func GetNumRowsFrom(ps *env.ProgramState, data any) (int, *env.Error) {
	switch firstCol := data.(type) {
	case env.Block:
		return firstCol.Series.Len(), nil
	case env.List:
		return len(firstCol.Data), nil
	default:
		return -1, MakeBuiltinError(ps, fmt.Sprintf("Expected a block or a list instead of %V", firstCol), "table\\columns")
	}
}

func SheetFromColumnsMapData(ps *env.ProgramState, cols []string, arg1 env.Object) env.Object {
	spr := *env.NewTable(cols)
	numCols := len(cols)

	var colData []env.TableRow

	switch colSet := arg1.(type) {
	case env.Block:
		blockColData := colSet.Series.S
		numRows, err := GetNumRowsFrom(ps, blockColData[0])
		if err != nil {
			return err
		}

		colData = make([]env.TableRow, numRows)
		for rowIdx := 0; rowIdx < numRows; rowIdx++ {
			colData[rowIdx].Values = make([]any, numCols)
		}

		for colIdx, c := range blockColData {
			err := LoadColumnData(ps, c, colIdx, numRows, colData, cols)
			if err != nil {
				return err
			}
		}
		spr.Rows = colData
		return spr
	case env.List:
		blockColData := colSet.Data
		numRows, err := GetNumRowsFrom(ps, blockColData[0])
		if err != nil {
			return err
		}

		colData = make([]env.TableRow, numRows)
		for rowIdx := 0; rowIdx < numRows; rowIdx++ {
			colData[rowIdx].Values = make([]any, numCols)
		}
		for colIdx, c := range blockColData {
			err := LoadColumnData(ps, c, colIdx, numRows, colData, cols)
			if err != nil {
				return err
			}
		}
		return spr
	default:
		return MakeBuiltinError(ps, fmt.Sprintf("Expected either a Block of a list of data columns, got %v instead", colSet), "table\\columns")
	}
}

func SheetFromColumns(ps *env.ProgramState, arg0 env.Object, arg1 env.Object) (res env.Object) {
	cols, err := ColNames(ps, arg0, "table\\columns")
	if err != nil {
		return err
	}

	return SheetFromColumnsMapData(ps, cols, arg1)
}

func TableRowsFromBlockOrList(ps *env.ProgramState, spr *env.Table, numCols int, arg1 any) (*env.TableRow, *env.Error) {
	switch row := arg1.(type) {
	case env.Block:
		if len(row.Series.S) != numCols {
			return nil, MakeBuiltinError(
				ps,
				fmt.Sprintf("All rows must have the same number elements as the number of columns (%d)", numCols),
				"table\\rows",
			)
		}
		rowAny := make([]any, len(row.Series.S))
		for i, d := range row.Series.S {
			rowAny[i] = d
		}

		return env.NewTableRow(rowAny, spr), nil
	case env.List:
		if len(row.Data) != numCols {
			return nil, MakeBuiltinError(
				ps,
				fmt.Sprintf("All rows must have the same number elements as the number of columns (%d)", numCols),
				"table\\rows",
			)
		}
		return env.NewTableRow(row.Data, spr), nil
	default:
		return nil, MakeBuiltinError(ps, "Rows must be blocks or lists", "table\\rows")
	}
}

func DropColumnBlock(ps *env.ProgramState, s env.Table, names env.Block) env.Object {
	toDrop := make([]env.String, 0)
	for _, obj := range names.Series.S {
		switch word := obj.(type) {
		case env.Word:
			toDrop = append(toDrop, *env.NewString(ps.Idx.GetWord(word.Index)))
		default:
			return MakeError(ps, "Cannot use a non-word to specify a column to drop")
		}
	}
	return DropColumns(ps, s, toDrop)
}

func DropColumn(ps *env.ProgramState, s env.Table, name env.String) env.Object {
	return DropColumns(ps, s, []env.String{name})
}

// Drop one or more columns from a table, returning a new table
func DropColumns(ps *env.ProgramState, s env.Table, names []env.String) env.Object {
	var columnsToCopy []int = make([]int, len(s.Cols)-len(names))
	var keepColIdx int = 0

	for colIdx, col := range s.Cols {
		keep := true
		for _, name := range names {
			nameStr := name.Value
			if col == nameStr {
				keep = false
				break
			}
		}
		if keep {
			columnsToCopy[keepColIdx] = colIdx
			keepColIdx++
		}
	}

	newCols := make([]string, len(columnsToCopy))

	for toIdx, fromIdx := range columnsToCopy {
		newCols[toIdx] = s.Cols[fromIdx]
	}

	newSheet := env.NewTable(newCols)
	newSheet.Rows = make([]env.TableRow, len(s.Rows))

	for rowIdx, row := range s.Rows {
		newValues := make([]any, len(columnsToCopy))
		for toIdx, fromIdx := range columnsToCopy {
			newValues[toIdx] = row.Values[fromIdx]
		}
		newSheet.Rows[rowIdx] = *env.NewTableRow(newValues, newSheet)
	}
	newSheet.Indexes = make(map[string]map[any][]int)

	for _, colName := range newCols {
		newSheet.Indexes[colName] = s.Indexes[colName]
	}
	newSheet.Kind = s.Kind

	return *newSheet
}

// Drop one or more columns from a table, returning a new table
func RenameColumn(ps *env.ProgramState, s *env.Table, oldName env.String, newName env.String) env.Object {
	colI := -1

	for i, name := range s.Cols {
		if name == oldName.Value {
			colI = i
			break
		}
	}

	if colI == -1 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", oldName.Value), "rename-column")
	}

	s.Cols[colI] = newName.Value
	return s
}

func GenerateColumn(ps *env.ProgramState, s env.Table, name env.Word, extractCols env.Block, code env.Block) env.Object {
	// add name to columns
	s.Cols = append(s.Cols, ps.Idx.GetWord(name.Index))
	for ix, row := range s.Rows {
		// create a empty context connected to current context
		ctx := env.NewEnv(ps.Ctx)
		// for each word in extractCols get a value from current row and set word in context to it
		var firstVal env.Object
		for _, word := range extractCols.Series.S {
			switch w := word.(type) {
			case env.Word:
				val, er := s.GetRowValue(ps.Idx.GetWord(w.Index), row)
				if val == nil {
					val = ""
				}
				// fmt.Println(val)
				if er != nil {
					return MakeBuiltinError(ps, er.Error(), "gen-column")
				}
				if firstVal == nil {
					var ok bool
					firstVal, ok = val.(env.Object)
					if !ok {
						firstVal = *env.NewString(val.(string))
					}
				}
				val1, ok := val.(env.Object)
				if !ok {
					val1 = *env.NewString(val.(string))
				}
				ctx.Set(w.Index, val1)
			}
		}
		// execute the block of code injected with first value
		ser := ps.Ser
		ps.Ser = code.Series
		EvalBlockInCtxInj(ps, ctx, firstVal, firstVal != nil)
		if ps.ErrorFlag {
			return AsError(ps)
		}
		ps.Ser = ser
		// set the result of code block as the new column value in this row
		// TODO -- make
		row.Values = append(row.Values, ps.Res)
		row.Uplink = &s
		s.Rows[ix] = row
	}
	return s
}

func GenerateColumnRegexReplace(ps *env.ProgramState, s *env.Table, name env.Word, fromColName env.Word, re *regexp.Regexp, pattern string) env.Object {
	// add name to columns
	s.Cols = append(s.Cols, ps.Idx.GetWord(name.Index))
	for ix, row := range s.Rows {
		// get value from current row
		val, err := s.GetRowValue(ps.Idx.GetWord(fromColName.Index), row)
		if err != nil {
			return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", ix, err))
		}

		var newVal any
		valStr, ok := val.(env.String)
		if !ok {
			newVal = ""
		} else {
			// replace the value with the regex
			newVal = *env.NewString(re.ReplaceAllString(valStr.Value, pattern))
		}
		// set the result of code block as the new column value in this row
		row.Values = append(row.Values, newVal)
		s.Rows[ix] = row
	}
	return nil
}

func AddIndexes(ps *env.ProgramState, s *env.Table, columns []env.Word) env.Object {
	s.Indexes = make(map[string]map[any][]int, 0)
	for _, column := range columns {
		colstr := ps.Idx.GetWord(column.Index)
		s.Indexes[colstr] = make(map[any][]int, 0)
		for ir, row := range s.Rows {
			val, err := s.GetRowValue(colstr, row)
			if err != nil {
				return MakeError(ps, "Couldn't retrieve index at row "+strconv.Itoa(ir))
			}
			if subidx, ok := s.Indexes[colstr][val]; ok {
				s.Indexes[colstr][val] = append(subidx, ir)
			} else {
				subidx := []int{ir}
				s.Indexes[colstr][val] = subidx
			}
		}
	}
	return nil
}

func SortByColumn(ps *env.ProgramState, s *env.Table, name string) {
	idx := slices.Index[[]string](s.Cols, name)

	compareCol := func(i, j int) bool {
		if s.Rows[i].Values[idx] == nil {
			return true
		}
		if s.Rows[j].Values[idx] == nil {
			return false
		}
		return greaterThanNew(s.Rows[j].Values[idx].(env.Object), s.Rows[i].Values[idx].(env.Object))
	}

	sort.SliceStable(s.Rows, compareCol)
}

func SortByColumnDesc(ps *env.ProgramState, s *env.Table, name string) {
	idx := slices.Index[[]string](s.Cols, name)

	compareCol := func(i, j int) bool {
		if s.Rows[j].Values[idx] == nil {
			return true
		}
		if s.Rows[i].Values[idx] == nil {
			return false
		}
		return greaterThanNew(s.Rows[i].Values[idx].(env.Object), s.Rows[j].Values[idx].(env.Object))
	}

	sort.SliceStable(s.Rows, compareCol)
}

func WhereEquals(ps *env.ProgramState, s *env.Table, name string, val env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-equal")
	}
	nspr := env.NewTable(s.Cols)
	if index, ok := s.Indexes[name]; ok {
		idxs := index[val]
		for _, i := range idxs {
			nspr.AddRow(s.Rows[i])
		}
	} else {
		for _, row := range s.Rows {
			if len(row.Values) > idx {
				if val.Equal(env.ToRyeValue(row.Values[idx])) {
					nspr.AddRow(row)
				}
			}
		}
	}
	return *nspr
}

func WhereNotEquals(ps *env.ProgramState, s *env.Table, name string, val env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-not-equal")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			if !val.Equal(env.ToRyeValue(row.Values[idx])) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereNotVoid(ps *env.ProgramState, s *env.Table, name string) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-not-void")
	}
	nspr := env.NewTable(s.Cols)
	void := env.NewVoid()
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			if !void.Equal(env.ToRyeValue(row.Values[idx])) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereMatch(ps *env.ProgramState, s *env.Table, name string, r *regexp.Regexp) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-match")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			if rvStr, ok := row.Values[idx].(env.String); ok {
				if r.MatchString(rvStr.Value) {
					nspr.AddRow(row)
				}
			}
		}
	}
	return *nspr
}

func WhereContains(ps *env.ProgramState, s *env.Table, name string, val string, not bool) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-contains")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			if rvStr, ok := row.Values[idx].(env.String); ok {
				contains := strings.Contains(rvStr.Value, val)
				if contains != not {
					nspr.AddRow(row)
				}
			}
		}
	}
	return *nspr
}

func WhereIn(ps *env.ProgramState, s *env.Table, name string, b []env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-in")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			rv := env.ToRyeValue(row.Values[idx])
			if util.ContainsVal(ps, b, rv) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereNotIn(ps *env.ProgramState, s *env.Table, name string, b []env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-not-in")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			rv := env.ToRyeValue(row.Values[idx])
			if !util.ContainsVal(ps, b, rv) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereBlock(ps *env.ProgramState, s *env.Table, name string, block env.Block) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where")
	}
	nspr := env.NewTable(s.Cols)
	ser := ps.Ser
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			ps.Ser = block.Series
			EvalBlockInj(ps, val, true)
			if ps.ErrorFlag {
				ps.Ser = ser
				return AsError(ps)
			}
			if util.IsTruthy(ps.Res) {
				nspr.AddRow(row)
			}
			ps.Ser.Reset()
		}
	}
	ps.Ser = ser
	return *nspr
}

func WhereBuiltin(ps *env.ProgramState, s *env.Table, name string, builtin env.Builtin) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			res := DirectlyCallBuiltin(ps, builtin, val, nil)
			if ps.ErrorFlag {
				return AsError(ps)
			}
			if util.IsTruthy(res) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereFunction(ps *env.ProgramState, s *env.Table, name string, fn env.Function) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			CallFunctionArgsN(fn, ps, ps.Ctx, val)
			if ps.ErrorFlag {
				return AsError(ps)
			}
			if util.IsTruthy(ps.Res) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereBlockMultiCol(ps *env.ProgramState, s *env.Table, cols env.Block, code env.Block) env.Object {
	nspr := env.NewTable(s.Cols)
	ser := ps.Ser
	for _, row := range s.Rows {
		// create a new context connected to current context
		ctx := env.NewEnv(ps.Ctx)
		// for each word in cols, get the value from current row and set it in context
		var firstVal env.Object
		for _, word := range cols.Series.S {
			var wordIdx int
			switch w := word.(type) {
			case env.Word:
				wordIdx = w.Index
			case env.Tagword:
				wordIdx = w.Index
			case env.String:
				wordIdx = ps.Idx.IndexWord(w.Value)
			default:
				ps.Ser = ser
				return MakeBuiltinError(ps, "Column names block must contain only words or strings.", "where")
			}
			val, err := s.GetRowValue(ps.Idx.GetWord(wordIdx), row)
			if err != nil {
				ps.Ser = ser
				return MakeBuiltinError(ps, err.Error(), "where")
			}
			if val == nil {
				val = env.NewVoid()
			}
			val1 := env.ToRyeValue(val)
			if firstVal == nil {
				firstVal = val1
			}
			ctx.Set(wordIdx, val1)
		}
		// execute the block of code in context, injected with first value
		ps.Ser = code.Series
		EvalBlockInCtxInj(ps, ctx, firstVal, firstVal != nil)
		if ps.ErrorFlag {
			ps.Ser = ser
			return AsError(ps)
		}
		if util.IsTruthy(ps.Res) {
			nspr.AddRow(row)
		}
		ps.Ser.Reset()
	}
	ps.Ser = ser
	return *nspr
}

func Distinct(ps *env.ProgramState, s *env.Table, colNames []string) env.Object {
	// Get column indices
	colIdxs := make([]int, len(colNames))
	for i, name := range colNames {
		idx := slices.Index(s.Cols, name)
		if idx < 0 {
			return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "distinct")
		}
		colIdxs[i] = idx
	}

	nspr := env.NewTable(s.Cols)
	seen := make(map[string]bool)

	for _, row := range s.Rows {
		// Build key from column values
		var keyParts []string
		valid := true
		for _, idx := range colIdxs {
			if len(row.Values) <= idx {
				valid = false
				break
			}
			val := env.ToRyeValue(row.Values[idx])
			keyParts = append(keyParts, val.Print(*ps.Idx))
		}
		if !valid {
			continue
		}
		key := strings.Join(keyParts, "\x00")
		if !seen[key] {
			seen[key] = true
			nspr.AddRow(row)
		}
	}
	return *nspr
}

func FillVoid(ps *env.ProgramState, s *env.Table, colName string, fillValue env.Object) env.Object {
	idx := slices.Index(s.Cols, colName)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", colName), "fill-void")
	}

	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		newRow := make([]any, len(row.Values))
		copy(newRow, row.Values)
		if len(newRow) > idx {
			val := newRow[idx]
			if val == nil {
				newRow[idx] = fillValue
			} else if _, isVoid := val.(env.Void); isVoid {
				newRow[idx] = fillValue
			}
		}
		nspr.AddRow(*env.NewTableRow(newRow, nspr))
	}
	return *nspr
}

func CountWhereBlock(ps *env.ProgramState, s *env.Table, name string, block env.Block) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "count-where")
	}
	count := 0
	ser := ps.Ser
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			ps.Ser = block.Series
			EvalBlockInj(ps, val, true)
			if ps.ErrorFlag {
				ps.Ser = ser
				return AsError(ps)
			}
			if util.IsTruthy(ps.Res) {
				count++
			}
			ps.Ser.Reset()
		}
	}
	ps.Ser = ser
	return *env.NewInteger(int64(count))
}

func CountWhereBuiltin(ps *env.ProgramState, s *env.Table, name string, builtin env.Builtin) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "count-where")
	}
	count := 0
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			res := DirectlyCallBuiltin(ps, builtin, val, nil)
			if ps.ErrorFlag {
				return AsError(ps)
			}
			if util.IsTruthy(res) {
				count++
			}
		}
	}
	return *env.NewInteger(int64(count))
}

func CountWhereFunction(ps *env.ProgramState, s *env.Table, name string, fn env.Function) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "count-where")
	}
	count := 0
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			val := env.ToRyeValue(row.Values[idx])
			CallFunctionArgsN(fn, ps, ps.Ctx, val)
			if ps.ErrorFlag {
				return AsError(ps)
			}
			if util.IsTruthy(ps.Res) {
				count++
			}
		}
	}
	return *env.NewInteger(int64(count))
}

func CountWhereBlockMultiCol(ps *env.ProgramState, s *env.Table, cols env.Block, code env.Block) env.Object {
	count := 0
	ser := ps.Ser
	for _, row := range s.Rows {
		// create a new context connected to current context
		ctx := env.NewEnv(ps.Ctx)
		// for each word in cols, get the value from current row and set it in context
		var firstVal env.Object
		for _, word := range cols.Series.S {
			var wordIdx int
			switch w := word.(type) {
			case env.Word:
				wordIdx = w.Index
			case env.Tagword:
				wordIdx = w.Index
			default:
				ps.Ser = ser
				return MakeBuiltinError(ps, "Column names block must contain only words.", "count-where")
			}
			val, err := s.GetRowValue(ps.Idx.GetWord(wordIdx), row)
			if err != nil {
				ps.Ser = ser
				return MakeBuiltinError(ps, err.Error(), "count-where")
			}
			if val == nil {
				val = env.NewVoid()
			}
			val1 := env.ToRyeValue(val)
			if firstVal == nil {
				firstVal = val1
			}
			ctx.Set(wordIdx, val1)
		}
		// execute the block of code in context, injected with first value
		ps.Ser = code.Series
		EvalBlockInCtxInj(ps, ctx, firstVal, firstVal != nil)
		if ps.ErrorFlag {
			ps.Ser = ser
			return AsError(ps)
		}
		if util.IsTruthy(ps.Res) {
			count++
		}
		ps.Ser.Reset()
	}
	ps.Ser = ser
	return *env.NewInteger(int64(count))
}

func WhereGreater(ps *env.ProgramState, s *env.Table, name string, val env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-greater")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			rv := env.ToRyeValue(row.Values[idx])
			if greaterThanNew(rv, val) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereLesser(ps *env.ProgramState, s *env.Table, name string, val env.Object) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-lesser")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			rv := env.ToRyeValue(row.Values[idx])
			if lesserThanNew(rv, val) {
				nspr.AddRow(row)
			}
		}
	}
	return *nspr
}

func WhereBetween(ps *env.ProgramState, s *env.Table, name string, val1 env.Object, val2 env.Object, inclusiveMode bool) env.Object {
	idx := slices.Index(s.Cols, name)
	if idx < 0 {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found", name), "where-between")
	}
	nspr := env.NewTable(s.Cols)
	for _, row := range s.Rows {
		if len(row.Values) > idx {
			rv := env.ToRyeValue(row.Values[idx])
			if inclusiveMode {
				if !greaterThanNew(rv, val2) && !lesserThanNew(rv, val1) {
					nspr.AddRow(row)
				}
			} else {
				if greaterThanNew(rv, val1) && lesserThanNew(rv, val2) {
					nspr.AddRow(row)
				}
			}
		}
	}
	return *nspr
}

func AutoType(ps *env.ProgramState, s *env.Table, percent float64) env.Object {
	colTypeCount := make(map[int]map[string]int)
	for i := range s.Cols {
		colTypeCount[i] = make(map[string]int)
	}
	for _, row := range s.Rows {
		for i, val := range row.Values {
			switch stringVal := val.(type) {
			case env.String:
				if _, err := strconv.Atoi(stringVal.Value); err == nil {
					colTypeCount[i]["int"]++
				} else if _, err = strconv.ParseFloat(stringVal.Value, 64); err == nil {
					colTypeCount[i]["dec"]++
				} else {
					colTypeCount[i]["str"]++
				}
			case env.Integer:
				colTypeCount[i]["int"]++
			case env.Decimal:
				colTypeCount[i]["dec"]++
			default:
				continue
			}
		}
	}

	lenRows := len(s.Rows)
	newS := env.NewTable(s.Cols)
	for range s.Rows {
		newRow := make([]any, len(s.Cols))
		newS.AddRow(*env.NewTableRow(newRow, newS))
	}

	for colNum, typeCount := range colTypeCount {
		minRows := int(float64(lenRows) * percent)
		var newType string
		// if there's a mix of floats and ints, make it a float
		if typeCount["dec"] > 0 && typeCount["dec"]+typeCount["int"] >= minRows {
			newType = "dec"
		} else if typeCount["int"] >= minRows {
			newType = "int"
		} else {
			newType = "str"
		}
		for i, row := range s.Rows {
			switch newType {
			case "int":
				switch val := row.Values[colNum].(type) {
				case env.String:
					intVal, _ := strconv.Atoi(val.Value)
					newS.Rows[i].Values[colNum] = *env.NewInteger(int64(intVal))
				case env.Integer:
					//intVal, _ := strconv.Atoi(row.Values[colNum].(env.String).Value)
					newS.Rows[i].Values[colNum] = val
				case env.Decimal:
					//intVal, _ := strconv.Atoi(row.Values[colNum].(env.String).Value)
					newS.Rows[i].Values[colNum] = val
				}
			case "dec":
				switch val1 := row.Values[colNum].(type) {
				case env.String:
					floatVal, _ := strconv.ParseFloat(val1.Value, 64)
					newS.Rows[i].Values[colNum] = *env.NewDecimal(floatVal)
				case env.Integer:
					//intVal, _ := strconv.Atoi(row.Values[colNum].(env.String).Value)
					//newS.Rows[i].Values[colNum] = *env.NewInteger(int64(intVal))
					newS.Rows[i].Values[colNum] = *env.NewDecimal(float64(val1.Value))
				case env.Decimal:
					//intVal, _ := strconv.Atoi(row.Values[colNum].(env.String).Value)
					//newS.Rows[i].Values[colNum] = *env.NewInteger(int64(intVal))
					newS.Rows[i].Values[colNum] = val1
				}
			case "str":
				newS.Rows[i].Values[colNum] = row.Values[colNum]
			}
		}
	}

	return *newS
}

func LeftJoin(ps *env.ProgramState, s1 env.Table, s2 env.Table, col1 string, col2 string, innerJoin bool) env.Object {
	fn := "left-join"
	if innerJoin {
		fn = "inner-join"
	}
	if !slices.Contains(s1.Cols, col1) {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found in first table", col1), fn)
	}
	if !slices.Contains(s2.Cols, col2) {
		return MakeBuiltinError(ps, fmt.Sprintf("column '%s' not found in second table", col2), fn)
	}

	combinedCols := make([]string, len(s1.Cols)+len(s2.Cols))
	copy(combinedCols, s1.Cols)
	for i, v := range s2.Cols {
		if slices.Contains(combinedCols, v) {
			combinedCols[i+len(s1.Cols)] = v + "_2"
		} else {
			combinedCols[i+len(s1.Cols)] = v
		}
	}
	nspr := env.NewTable(combinedCols)
	for i, row1 := range s1.GetRows() {
		val1, err := s1.GetRowValue(col1, row1)
		if err != nil {
			return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", i, err))
		}

		// the row ids of the second table which match the values in the current first table row
		var s2RowIds []int
		// use index if available
		if ix, ok := s2.Indexes[col2]; ok {
			if rowIds, ok := ix[val1]; ok {
				s2RowIds = rowIds
			}
		} else {
			for j, row2 := range s2.GetRows() {
				val2, err := s2.GetRowValue(col2, row2)
				if err != nil {
					return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", j, err))
				}
				val1o, ok := val1.(env.Object)
				if ok {
					val2o, ok1 := val2.(env.Object)
					if ok1 {
						if val1o.Equal(val2o) {
							s2RowIds = append(s2RowIds, j)
							continue
						}
					} else {
						if env.RyeToRaw(val1o, ps.Idx) == val2 {
							s2RowIds = append(s2RowIds, j)
							continue
						}
					}
				}
				val1s, ok := val1.(string)
				if ok {
					if val1s == val2.(string) {
						s2RowIds = append(s2RowIds, j)
						continue
					}
				}
			}
		}
		if innerJoin && len(s2RowIds) == 0 {
			continue
		}
		buildCombinedRow := func(row1Values []any, row2Values []any) []any {
			newRow := make([]any, len(combinedCols))
			copy(newRow, row1Values)

			if row2Values != nil {
				// copy values from second table
				for i, v := range row2Values {
					newRow[i+len(s1.Cols)] = v
				}
			} else {
				// fill with Void{} values when no match
				for i := len(s1.Cols); i < len(combinedCols); i++ {
					newRow[i] = env.Void{}
				}
			}
			return newRow
		}

		if len(s2RowIds) > 0 {
			// add a row for each matching record from s2
			for _, s2RowId := range s2RowIds {
				row2Values := s2.GetRow(ps, s2RowId).Values
				combinedValues := buildCombinedRow(row1.Values, row2Values)
				nspr.AddRow(*env.NewTableRow(combinedValues, nspr))
			}
		} else {
			// add a single row with Void values for s2 columns
			combinedValues := buildCombinedRow(row1.Values, nil)
			nspr.AddRow(*env.NewTableRow(combinedValues, nspr))
		}
	}
	return *nspr
}

func groupByKey(parts []string) string {
	var b strings.Builder
	for _, part := range parts {
		// Length-prefix each part so values containing the separator cannot
		// produce the same composite key as a different combination of values.
		b.WriteString(strconv.Itoa(len(part)))
		b.WriteByte(':')
		b.WriteString(part)
	}
	return b.String()
}

// mergeIntOnly records whether the aggregation column colAgg for groupKey has
// seen only integer values so far, so sum/min/max can preserve integer type.
func mergeIntOnly(intOnlyByGroup map[string]map[string]bool, groupKey, colAgg string, isInt bool) {
	if intOnlyByGroup[groupKey] == nil {
		intOnlyByGroup[groupKey] = make(map[string]bool)
	}
	if cur, ok := intOnlyByGroup[groupKey][colAgg]; !ok {
		intOnlyByGroup[groupKey][colAgg] = isInt
	} else {
		intOnlyByGroup[groupKey][colAgg] = cur && isInt
	}
}

func GroupBy(ps *env.ProgramState, s env.Table, cols []string, aggregations map[string][]string, aggColsOrder []string) env.Object {
	// Validate that all grouping columns exist
	for _, col := range cols {
		if !slices.Contains(s.Cols, col) {
			return MakeBuiltinError(ps, fmt.Sprintf("Column '%s' not found.", col), "group-by")
		}
	}

	aggregatesByGroup := make(map[string]map[string]float64)
	// Keep the original grouping values (not their stringified key parts) so
	// the result table retains the source column types.
	groupValues := make(map[string][]any)
	// Order in which groups first appear, so result row order is deterministic.
	groupKeysOrder := make([]string, 0)
	// Track whether each group's numeric aggregation has seen only integers so
	// far, so sum/min/max can preserve integer type (like the standalone `sum`).
	intOnlyByGroup := make(map[string]map[string]bool)
	// for avg counts
	countByGroup := make(map[string]int)
	// for concat results per group per agg column
	type aggConcat struct{ vals []any }
	concatByGroup := make(map[string]map[string]*aggConcat)
	// for concat-distinct tracking per group per agg column
	type aggConcatDistinct struct {
		order []any
		seen  map[string]bool
	}
	concatDistinctByGroup := make(map[string]map[string]*aggConcatDistinct)
	for i, row := range s.Rows {
		// Create composite key for multi-column grouping
		groupKeyParts := make([]string, len(cols))
		rowGroupValues := make([]any, len(cols))
		for j, col := range cols {
			groupingVal, err := s.GetRowValue(col, row)
			if err != nil {
				return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", i, err))
			}
			var groupValStr string
			var groupValType byte
			switch val := groupingVal.(type) {
			case env.String:
				groupValStr = val.Value
				groupValType = 's'
			case string:
				groupValStr = val
				groupValType = 's'
			case env.Integer:
				groupValStr = strconv.Itoa(int(val.Value))
				groupValType = 'i'
			case int:
				groupValStr = strconv.Itoa(val)
				groupValType = 'i'
			default:
				return MakeBuiltinError(ps, "Grouping column value must be a string or number", "group-by")
			}
			// Include the value type so that, for example, integer 1 and
			// string "1" do not end up in the same group.
			groupKeyParts[j] = string(groupValType) + ":" + groupValStr
			rowGroupValues[j] = groupingVal
		}
		groupKey := groupByKey(groupKeyParts)

		if _, ok := groupValues[groupKey]; !ok {
			groupValues[groupKey] = rowGroupValues
			groupKeysOrder = append(groupKeysOrder, groupKey)
		}
		if _, ok := aggregatesByGroup[groupKey]; !ok {
			aggregatesByGroup[groupKey] = make(map[string]float64)
		}
		groupAggregates := aggregatesByGroup[groupKey]

		for aggCol, funs := range aggregations {
			for _, fun := range funs {
				// Aggregation names use hyphens in Rye (concat-distinct), while
				// generated column names use underscores (tag_concat_distinct).
				colAgg := aggCol + "_" + strings.ReplaceAll(fun, "-", "_")
				if fun == "count" {
					// Count aggregation can be applied on any of the grouping columns
					isGroupingCol := false
					for _, gcol := range cols {
						if aggCol == gcol {
							isGroupingCol = true
							break
						}
					}
					if !isGroupingCol {
						return MakeBuiltinError(ps, "Count aggregation can only be applied on the grouping columns", "group-by")
					}
					groupAggregates[colAgg]++
					continue
				}
				if fun == "concat" || fun == "concat-distinct" {
					// For concat, we keep values as-is (Rye values), skipping Void
					valObj, err := s.GetRowValue(aggCol, row)
					if err != nil {
						return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", i, err))
					}
					v := env.ToRyeValue(valObj)
					if _, isVoid := v.(env.Void); isVoid {
						continue
					}
					if fun == "concat" {
						if _, ok := concatByGroup[groupKey]; !ok {
							concatByGroup[groupKey] = make(map[string]*aggConcat)
						}
						agg := concatByGroup[groupKey][aggCol]
						if agg == nil {
							agg = &aggConcat{}
							concatByGroup[groupKey][aggCol] = agg
						}
						agg.vals = append(agg.vals, v)
						continue
					}
					if fun == "concat-distinct" {
						if _, ok := concatDistinctByGroup[groupKey]; !ok {
							concatDistinctByGroup[groupKey] = make(map[string]*aggConcatDistinct)
						}
						agg := concatDistinctByGroup[groupKey][aggCol]
						if agg == nil {
							agg = &aggConcatDistinct{seen: make(map[string]bool)}
							concatDistinctByGroup[groupKey][aggCol] = agg
						}
						key := env.ToRyeValue(v).Print(*ps.Idx)
						if !agg.seen[key] {
							agg.seen[key] = true
							agg.order = append(agg.order, v)
						}
						continue
					}
				}
				valObj, err := s.GetRowValue(aggCol, row)
				if err != nil {
					return MakeError(ps, fmt.Sprintf("Couldn't retrieve value at row %d (%s)", i, err))
				}
				var val float64
				var isInt bool
				switch valObj := env.ToRyeValue(valObj).(type) {
				case env.Integer:
					val = float64(valObj.Value)
					isInt = true
				case env.Decimal:
					val = valObj.Value
				default:
					return MakeBuiltinError(ps, "Aggregation column value must be a number", "group-by")
				}
				switch fun {
				case "sum":
					groupAggregates[colAgg] += val
					mergeIntOnly(intOnlyByGroup, groupKey, colAgg, isInt)
				case "avg":
					groupAggregates[colAgg] += val
					countByGroup[groupKey]++
				case "min":
					if min, ok := groupAggregates[colAgg]; !ok || val < min {
						groupAggregates[colAgg] = val
					}
					mergeIntOnly(intOnlyByGroup, groupKey, colAgg, isInt)
				case "max":
					if max, ok := groupAggregates[colAgg]; !ok || val > max {
						groupAggregates[colAgg] = val
					}
					mergeIntOnly(intOnlyByGroup, groupKey, colAgg, isInt)
				default:
					return MakeBuiltinError(ps, fmt.Sprintf("Unknown aggregation function: %s", fun), "group-by")
				}
			}
		}
	}

	// Create result columns: grouping columns + aggregation columns, in the
	// order the aggregations were specified.
	newCols := make([]string, len(cols))
	copy(newCols, cols)
	newCols = append(newCols, aggColsOrder...)
	newS := env.NewTable(newCols)

	for _, groupKey := range groupKeysOrder {
		groupAggregates := aggregatesByGroup[groupKey]
		newRow := make([]any, len(newCols))
		// Use the original grouping values so their types are preserved.
		copy(newRow, groupValues[groupKey])

		// Add aggregation results
		for i, colName := range newCols[len(cols):] {
			if strings.HasSuffix(colName, "_count") {
				newRow[len(cols)+i] = *env.NewInteger(int64(groupAggregates[colName]))
			} else if strings.HasSuffix(colName, "_avg") {
				newRow[len(cols)+i] = *env.NewDecimal(groupAggregates[colName] / float64(countByGroup[groupKey]))
			} else if strings.HasSuffix(colName, "_concat") {
				// build block from concatByGroup
				parts := strings.Split(colName, "_")
				aggCol := strings.Join(parts[:len(parts)-1], "_")
				if cg, ok := concatByGroup[groupKey]; ok {
					if agg := cg[aggCol]; agg != nil {
						b := env.NewBlock(*env.NewTSeries(nil))
						b.Series.S = make([]env.Object, 0, len(agg.vals))
						for _, v := range agg.vals {
							b.Series.S = append(b.Series.S, env.ToRyeValue(v))
						}
						newRow[len(cols)+i] = *b
					} else {
						newRow[len(cols)+i] = *env.NewBlock(*env.NewTSeries(nil))
					}
				} else {
					newRow[len(cols)+i] = *env.NewBlock(*env.NewTSeries(nil))
				}
			} else if strings.HasSuffix(colName, "_concat_distinct") {
				parts := strings.Split(colName, "_")
				aggCol := strings.Join(parts[:len(parts)-2], "_")
				if cdg, ok := concatDistinctByGroup[groupKey]; ok {
					if agg := cdg[aggCol]; agg != nil {
						b := env.NewBlock(*env.NewTSeries(nil))
						b.Series.S = make([]env.Object, 0, len(agg.order))
						for _, v := range agg.order {
							b.Series.S = append(b.Series.S, env.ToRyeValue(v))
						}
						newRow[len(cols)+i] = *b
					} else {
						newRow[len(cols)+i] = *env.NewBlock(*env.NewTSeries(nil))
					}
				} else {
					newRow[len(cols)+i] = *env.NewBlock(*env.NewTSeries(nil))
				}
			} else {
				// sum/min/max: preserve integer type when all source values were integers.
				if intOnlyByGroup[groupKey][colName] {
					newRow[len(cols)+i] = *env.NewInteger(int64(groupAggregates[colName]))
				} else {
					newRow[len(cols)+i] = *env.NewDecimal(groupAggregates[colName])
				}
			}
		}
		newS.AddRow(*env.NewTableRow(newRow, newS))
	}
	return *newS
}
