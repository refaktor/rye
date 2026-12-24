//go:build !no_table && !no_excelize
// +build !no_table,!no_excelize

package evaldo

import (
	"fmt"
	"os"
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

var builtins_table_excelize = map[string]*env.Builtin{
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

func init() {
	for name, builtin := range builtins_table_excelize {
		Builtins_table[name] = builtin
	}
}
