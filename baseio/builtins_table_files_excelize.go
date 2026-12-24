//go:build !no_table && !no_excelize
// +build !no_table,!no_excelize

package baseio

import (
	"fmt"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
	"github.com/refaktor/rye/util"
	"github.com/xuri/excelize/v2"
)

var builtins_table_files_excelize = map[string]*env.Builtin{
	// Tests:
	// equal { type? Save\xlsx (os/mktemp ++ "/test.xlsx") table { "a" "b" } { 1 "x" 2 "y" } } 'table
	// Example:
	//  equal {
	//	 cc os
	//   f:: mktemp ++ "/test.xlsx"
	//   spr1:: table { "a" "b" "c" } { 1 1.1 "a" 2 2.2 "b" 3 3.3 "c" }
	//   f .Save\xlsx spr1
	//   spr2:: Load\xlsx f |autotype 1.0
	//   spr1 = spr2
	//  } true
	// Args:
	// * file-uri - location of xlsx file to load
	// Tags: #table #loading #xlsx
	// Returns:
	// * Table containing the first sheet of the XLSX file.
	"file-uri//Load\\xlsx": {
		Effect: env.EffInput,
		Argsn:  1,
		Doc:    "Loads the first sheet in an .xlsx file to a Table. Cells starting with \"{\" are loaded as Rye code.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch file := arg0.(type) {
			case env.Uri:
				f, err := excelize.OpenFile(file.GetPath())
				if err != nil {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to open file '%s': %s", file.GetPath(), err), "Load\\xlsx")
				}
				defer f.Close()

				sheetMap := f.GetSheetMap()
				if len(sheetMap) == 0 {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("No sheets found in file '%s'", file.GetPath()), "Load\\xlsx")
				}
				// sheets map index is 1-based
				sheetName := sheetMap[1]
				rows, err := f.Rows(sheetName)
				if err != nil {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to get rows from sheet in '%s': %s", file.GetPath(), err), "Load\\xlsx")
				}
				defer rows.Close()
				if !rows.Next() {
					if err := rows.Error(); err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to read header row in '%s': %s", file.GetPath(), err), "Load\\xlsx")
					}
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("No header row in '%s'", file.GetPath()), "Load\\xlsx")
				}
				header, err := rows.Columns()
				if err != nil {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to get columns from sheet in '%s': %s", file.GetPath(), err), "Load\\xlsx")
				}
				if len(header) == 0 {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Header row is empty in '%s'", file.GetPath()), "Load\\xlsx")
				}
				spr := env.NewTable(header)
				physicalRow := 1
				for rows.Next() {
					physicalRow++
					row, err := rows.Columns()
					if err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to get row in '%s': %s", file.GetPath(), err), "Load\\xlsx")
					}
					// Worksheets often contain styled or previously edited rows far
					// below the data. Columns can return empty strings for those
					// cells: ignore blank rows rather than making empty table rows.
					// Trim only trailing empty cells; whitespace and internal gaps
					// remain meaningful data.
					for len(row) > 0 && row[len(row)-1] == "" {
						row = row[:len(row)-1]
					}
					if len(row) == 0 {
						continue
					}
					if len(row) > len(spr.Cols) {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Row %d in '%s' has %d cells but the header has %d columns", physicalRow, file.GetPath(), len(row), len(spr.Cols)), "Load\\xlsx")
					}
					// Size each nonempty row to the header's width.
					anyRow := make([]any, len(spr.Cols))
					for i, v := range row {
						anyRow[i] = evaldo.LoadXlsxCell(ps, v)
					}
					for i := len(row); i < len(spr.Cols); i++ {
						anyRow[i] = *env.NewString("")
					}
					spr.AddRow(*env.NewTableRow(anyRow, spr))
				}
				if err := rows.Error(); err != nil {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to read rows in '%s': %s", file.GetPath(), err), "Load\\xlsx")
				}
				return *spr
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.UriType}, "Load\\xlsx")
			}
		},
	},

	// Tests:
	// equal { type? Save\xlsx (os/mktemp ++ "/save.xlsx") table { "a" "b" } { 1 "x" } } 'table
	// equal { f:: (os/mktemp ++ "/block.xlsx") Save\xlsx f table { "a" } { { 12 123 123 "asds" } } Load\xlsx f |first |-> "a" } { 12 123 123 "asds" }
	// Example:
	//  equal {
	//	 cc os
	//   f:: mktemp ++ "/test.xlsx"
	//   spr1:: table { "a" "b" "c" } { 1 1.1 "a" 2 2.2 "b" 3 3.3 "c" }
	//   f .Save\xlsx spr1
	//   spr2:: Load\xlsx f |autotype 1.0
	//   spr1 = spr2
	//  } true
	// Args:
	// * file-uri - where to save the table as a .xlsx file
	// * table    - the table to save
	// Tags: #table #saving #xlsx
	// Returns:
	// * the saved Table.
	"file-uri//Save\\xlsx": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Saves a Table to a .xlsx file. Block cells are serialized with their Rye dump.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch file := arg0.(type) {
			case env.Uri:
				switch spr := arg1.(type) {
				case env.Table:
					sheetName := "Sheet1"
					f := excelize.NewFile()
					index, err := f.NewSheet(sheetName)
					if err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to create new sheet: %s", err), "file-uri//Save\\xlsx")
					}
					err = f.SetSheetRow(sheetName, "A1", &spr.Cols)
					if err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to set header row: %s", err), "file-uri//Save\\xlsx")
					}
					for i, row := range spr.Rows {
						// 1-based and skip header row
						rowIndex := i + 2
						vals := make([]any, len(row.Values))
						for j, v := range row.Values {
							val, err := util.FormatXlsxCell(v, ps.Idx)
							if err != nil {
								return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to save table: %s", err), "file-uri//Save\\xlsx")
							}
							vals[j] = val
						}
						err = f.SetSheetRow(sheetName, fmt.Sprintf("A%d", rowIndex), &vals)
						if err != nil {
							return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to set row %d: %s", rowIndex, err), "file-uri//Save\\xlsx")
						}
					}
					f.SetActiveSheet(index)
					err = f.SaveAs(file.GetPath())
					if err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Unable to save table: %s", err), "file-uri//Save\\xlsx")
					}
					return spr
				default:
					return evaldo.MakeArgError(ps, 2, []env.Type{env.TableType}, "file-uri//Save\\xlsx")
				}
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.UriType}, "file-uri//Save\\xlsx")
			}
		},
	},
}

func init() {
	for name, builtin := range builtins_table_files_excelize {
		Builtins_table_files[name] = builtin
	}
}
