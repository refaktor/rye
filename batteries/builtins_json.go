//go:build !no_json
// +build !no_json

package batteries

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
)

func _emptyJSONDict() env.Dict {
	return env.Dict{}
}

func resultToJS(res env.Object) any {
	switch v := res.(type) {
	case env.String:
		return v.Value
	case env.Integer:
		return v.Value
	case *env.Integer:
		return v.Value
	case env.Decimal:
		return v.Value
	case *env.Decimal:
		return v.Value
	case *env.RyeCtx:
		return "{ 'state': 'todo' }"
	default:
		// TODO-FIXME - ps - ProgramState is not available, can not add error handling.
	}
	return nil
}

func RyeToJSON(res any) string {
	return RyeToJSONWithIdxs(res, nil)
}

func RyeToJSONWithIdxs(res any, idxs *env.Idxs) string {
	// fmt.Printf("Type: %T", res)
	switch v := res.(type) {
	case nil:
		return "null"
	case int:
		return strconv.Itoa(v)
	case int32:
		return strconv.Itoa(int(v))
	case int64:
		return strconv.Itoa(int(v))
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case string:
		return EscapeJson(v)
	case bool:
		if v {
			return "true"
		}
		return "false"
	case env.Boolean:
		if v.Value {
			return "true"
		}
		return "false"
	case *env.Boolean:
		if v.Value {
			return "true"
		}
		return "false"
	case env.String:
		return EscapeJson(v.Value)
	case *env.String:
		return EscapeJson(v.Value)
	case env.Integer:
		return strconv.Itoa(int(v.Value))
	case *env.Integer:
		return strconv.Itoa(int(v.Value))
	case env.Decimal:
		return strconv.FormatFloat(v.Value, 'f', -1, 64)
	case *env.Decimal:
		return strconv.FormatFloat(v.Value, 'f', -1, 64)
	case env.Void, *env.Void:
		return "null"
	case env.Block:
		return BlockToJSONWithIdxs(v, idxs)
	case *env.Block:
		return BlockToJSONWithIdxs(*v, idxs)
	case env.List:
		return ListToJSONWithIdxs(v, idxs)
	case *env.List:
		return ListToJSONWithIdxs(*v, idxs)
	case []any:
		return ListToJSONWithIdxs(*env.NewList(v), idxs)
	case env.Vector:
		return VectorToJSONWithIdxs(v, idxs)
	case env.Dict:
		return DictToJSONWithIdxs(v, idxs)
	case *env.Dict:
		return DictToJSONWithIdxs(*v, idxs)
	case map[string]any:
		return DictToJSONWithIdxs(*env.NewDict(v), idxs)
	case *env.Table:
		return TableToJSONWithIdxs(*v, idxs)
	case env.Table:
		return TableToJSONWithIdxs(v, idxs)
	case env.TableRow:
		return TableRowToJSONWithIdxs(v, idxs)
	case *env.Error:
		return errorToJSON(v, idxs, false)
	case env.Error:
		return errorToJSON(&v, idxs, false)
	case *env.RyeCtx:
		if idxs != nil {
			return ContextToJSON(v, idxs)
		}
		return "{ \"error\": \"context requires idxs for JSON conversion\" }"
	default:
		return fmt.Sprintf("\"type %T not handeled\"", v)
		// TODO-FIXME
	}
}

func RyeToJSONLines(res any) string {
	// fmt.Printf("Type: %T", res)
	switch v := res.(type) {
	case env.Table:
		return TableToJSONLines(v)
	case *env.Error:
		return errorToJSON(v, nil, true)
	case env.Error:
		return errorToJSON(&v, nil, true)
	case *env.RyeCtx:
		return `{"error":"context requires idxs for JSON conversion"}`
	default:
		return "\"not handeled\""
		// TODO-FIXME
	}
}

func errorToJSON(v *env.Error, idxs *env.Idxs, lines bool) string {
	data := make(map[string]json.RawMessage, len(v.Values))
	for key, value := range v.Values {
		var encoded string
		if lines {
			encoded = RyeToJSON(value)
		} else {
			encoded = RyeToJSONWithIdxs(value, idxs)
		}
		data[key] = json.RawMessage(encoded)
	}

	object := map[string]any{
		"message": v.Message,
		"data":    data,
	}
	if v.Status != 0 {
		object["status"] = v.Status
	}
	if v.Parent != nil {
		if lines {
			object["parent"] = json.RawMessage(RyeToJSON(v.Parent))
		} else {
			object["parent"] = json.RawMessage(RyeToJSONWithIdxs(v.Parent, idxs))
		}
	}

	encoded, err := json.Marshal(object)
	if err != nil {
		return `{}`
	}
	return string(encoded)
}

func EscapeJson(val string) string {
	b, err := json.Marshal(val)
	if err != nil {
		return `""`
	}
	// Marshal returns the complete JSON string, including its surrounding quotes.
	return string(b)
}

func VectorToJSON(vector env.Vector) string {
	return VectorToJSONWithIdxs(vector, nil)
}

func VectorToJSONWithIdxs(vector env.Vector, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("[")
	for i, val := range vector.Value {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(RyeToJSONWithIdxs(val, idxs))
	}
	bu.WriteString("]")
	return bu.String()
}

// BlockToJSON converts a Block to JSON array format.
func BlockToJSON(block env.Block) string {
	return BlockToJSONWithIdxs(block, nil)
}

// BlockToJSONWithIdxs converts a Block to JSON array format with Idxs for context support.
func BlockToJSONWithIdxs(block env.Block, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("[")
	for i, val := range block.Series.S {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(RyeToJSONWithIdxs(val, idxs))
	}
	bu.WriteString("]")
	return bu.String()
}

// ListToJSON converts a List to JSON array format.
func ListToJSON(list env.List) string {
	return ListToJSONWithIdxs(list, nil)
}

// ListToJSONWithIdxs converts a List to JSON array format with Idxs for context support.
func ListToJSONWithIdxs(list env.List, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("[")
	for i, val := range list.Data {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(RyeToJSONWithIdxs(val, idxs))
	}
	bu.WriteString("]")
	return bu.String()
}

// DictToJSON converts a Dict to JSON object format.
func DictToJSON(dict env.Dict) string {
	return DictToJSONWithIdxs(dict, nil)
}

// DictToJSONWithIdxs converts a Dict to JSON object format with Idxs for context support.
func DictToJSONWithIdxs(dict env.Dict, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("{")
	// Sort keys so the JSON output is deterministic (Go map iteration order is
	// random), matching the behaviour of Go's encoding/json.
	keys := make([]string, 0, len(dict.Data))
	for key := range dict.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for i, key := range keys {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(RyeToJSONWithIdxs(key, idxs))
		bu.WriteString(": ")
		bu.WriteString(RyeToJSONWithIdxs(dict.Data[key], idxs))
	}
	bu.WriteString("}")
	return bu.String()
}

// ContextToJSON converts a RyeCtx to JSON object format.
func ContextToJSON(ctx *env.RyeCtx, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("{")
	// Sort keys so the JSON output is deterministic (Go map iteration order is
	// random).
	state := ctx.GetState()
	keys := make([]int, 0, len(state))
	for key := range state {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	for i, key := range keys {
		if i > 0 {
			bu.WriteString(", ")
		}
		// Convert word index to string key
		bu.WriteString(EscapeJson(idxs.GetWord(key)))
		bu.WriteString(": ")
		bu.WriteString(RyeToJSONWithIdxs(state[key], idxs))
	}
	bu.WriteString("}")
	return bu.String()
}

// TableRowToJSON converts a TableRow to JSON object format.
func TableRowToJSON(row env.TableRow) string {
	return TableRowToJSONWithIdxs(row, nil)
}

// TableRowToJSONWithIdxs converts a TableRow to JSON object format with Idxs for context support.
func TableRowToJSONWithIdxs(row env.TableRow, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("{")
	for i, val := range row.Values {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(EscapeJson(row.Uplink.GetColumnNames()[i]))
		bu.WriteString(": ")
		bu.WriteString(RyeToJSONWithIdxs(val, idxs))
	}
	bu.WriteString("}")
	return bu.String()
}

// TableToJSON converts a Table to JSON array format.
func TableToJSON(s env.Table) string {
	return TableToJSONWithIdxs(s, nil)
}

// TableToJSONWithIdxs converts a Table to JSON array format with Idxs for context support.
func TableToJSONWithIdxs(s env.Table, idxs *env.Idxs) string {
	var bu strings.Builder
	bu.WriteString("[")
	for i, row := range s.Rows {
		if i > 0 {
			bu.WriteString(", ")
		}
		bu.WriteString(TableRowToJSONWithIdxs(row, idxs))
	}
	bu.WriteString("]")
	return bu.String()
}

func TableToJSONLines(s env.Table) string {
	var bu strings.Builder
	for _, row := range s.Rows {
		bu.WriteString(TableRowToJSON(row))
		bu.WriteString("\n")
	}
	return bu.String()
}

// normalizeJSONValue converts JSON nulls into Rye Void values recursively. so
// dictionary keys whose that are null are preserved. Other values keep their
// raw representation so existing
// list/dict handling continues to works
func normalizeJSONValue(value any) any {
	switch v := value.(type) {
	case nil:
		return env.Void{}
	case map[string]any:
		for key, item := range v {
			v[key] = normalizeJSONValue(item)
		}
		return v
	case []any:
		for i, item := range v {
			v[i] = normalizeJSONValue(item)
		}
		return v
	default:
		return value
	}
}

// { <person> [ .print ] }
// { <person> { _ [ .print ] <name> <surname> <age> { _ [ .print2 ";" ] } }

var Builtins_json = map[string]*env.Builtin{

	//
	// ##### JSON #####  "Parsing and generating JSON"
	//
	// Tests:
	// equal { "[ 1, 2, 3 ]" |parse-json |length? } 3
	// equal { "[ 1, 2, 3 ]" |parse-json |type? } 'list
	// equal { `{"name": "John", "age": 30}` |parse-json -> "name" } "John"
	// Args:
	// * json: string containing JSON data
	// Returns:
	// * parsed Rye value (list, dict, string, integer, etc.)
	"parse-json": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Parses JSON string into Rye values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch input := arg0.(type) {
			case env.String:
				var m any
				err := json.Unmarshal([]byte(input.Value), &m)
				if err != nil {
					return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Failed to parse JSON: %s", err), "parse-json")
					//panic(err)
				}
				return env.ToRyeValue(normalizeJSONValue(m))
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "parse-json")
			}
		},
	},

	// Tests:
	// equal { `{"a": 2, "b": "x"} \n{"a": 3, "b": "y"} \n` |parse-json\lines |to-table } table { "a" "b" } { 2 "x" 3 "y" }
	// Args:
	// * json: string containing consecutive JSON values
	// Returns:
	// * list of parsed Rye values
	"parse-json\\lines": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Parses JSON string into Rye values.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch input := arg0.(type) {
			case env.String:
				var vals []any
				decoder := json.NewDecoder(strings.NewReader(input.Value))
				for decoder.More() {
					var m any
					err := decoder.Decode(&m)
					if err != nil {
						return evaldo.MakeBuiltinError(ps, fmt.Sprintf("Failed to parse JSON: %s", err), "parse-json\\lines")
					}
					vals = append(vals, env.ToRyeValue(normalizeJSONValue(m)))
				}
				return *env.NewList(vals)
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "parse-json\\lines")
			}
		},
	},

	// Tests:
	// equal { list { 1 2 3 } |to-json } "[1, 2, 3] "
	// equal { dict { a: 1 b: 2 c: 3 } |to-json |parse-json |-> "b" } 2
	// equal { { 1 2 3 } |to-json } "[1, 2, 3] "
	// equal { context { a: 1 b: 2 } |to-json |parse-json |-> "a" } 1
	// equal { true |to-json } "true"
	// equal { false |to-json } "false"
	// equal { `[true, false]` |parse-json |to-json } "[true, false] "
	// Args:
	// * value: any Rye value to encode (block, list, dict, context, string, integer, etc.)
	// Returns:
	// * string containing the JSON representation
	"to-json": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Converts a Rye value to a JSON string. Supports block (like list) and context (like dict).",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewString(RyeToJSONWithIdxs(arg0, ps.Idx))
		},
	},
	// Tests:
	// equal { table { "a" "b" } { 2 "x" 3 "y" } |to-json\lines } `{"a": 2, "b": "x"} \n{"a": 3, "b": "y"} \n`
	// Args:
	// * table: table value to encode
	// Returns:
	// * string containing the JSON representation with each row on a new line
	"to-json\\lines": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Converts a table to JSON with each row on a separate line.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return *env.NewString(RyeToJSONLines(arg0))
		},
	},
}
