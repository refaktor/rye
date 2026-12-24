//go:build no_validation
// +build no_validation

package evaldo

import (
	"strconv"
	"strings"
	"time"

	"github.com/refaktor/rye/env"
)

// Stub validation types and functions used when the no_validation build tag is active.

type ValidationError struct {
	message string
}

type validationRule struct {
	name     string
	value    env.Object
	allowed  []env.Object
	child    *validationSchema
	children []*validationSchema
	message  string
}

type validationField struct {
	name  string
	index int
	rules []validationRule
}

type validationExclusive struct {
	names   []string
	message string
}

type validationSchema struct {
	fields        []validationField
	rules         []validationRule
	ownFields     bool
	rejectUnknown bool
	validators    []validationRule
	exclusives    []validationExclusive
}

func compileValidation(es *env.ProgramState, block env.Block) (*validationSchema, error) {
	return &validationSchema{}, nil
}

func applyValidationRules(es *env.ProgramState, value env.Object, rules []validationRule, path string, errors map[string]env.Object) env.Object {
	return value
}

func newVE(n string) *ValidationError {
	return &ValidationError{n}
}

func Validation_EvalBlock(es *env.ProgramState, vals env.Dict) (env.Dict, map[string]env.Object) {
	return vals, map[string]env.Object{}
}

func Validation_EvalBlock_Context(es *env.ProgramState, vals *env.RyeCtx) (*env.RyeCtx, map[string]env.Object) {
	return vals, map[string]env.Object{}
}

func Validation_EvalBlock_List(es *env.ProgramState, vals env.List) (env.Object, []env.Object) {
	return vals, nil
}

func Validation_EvalBlock_Value(es *env.ProgramState, val env.Object) (env.Object, env.Object) {
	return val, nil
}

func evalWord(word env.Word, es *env.ProgramState, val any) (any, env.Object) {
	return val, nil
}

func evalWord_List(word env.Word, es *env.ProgramState, vals env.List) (env.List, env.Object) {
	return vals, nil
}

func evalInteger(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case int64:
		return *env.NewInteger(val1), nil
	case env.Integer:
		return val1, nil
	case string:
		v, e := strconv.Atoi(val1)
		if e != nil {
			return val, *env.NewString("not integer")
		}
		return *env.NewInteger(int64(v)), nil
	case env.String:
		v, e := strconv.Atoi(val1.Value)
		if e != nil {
			return val, *env.NewString("not integer")
		}
		return *env.NewInteger(int64(v)), nil
	default:
		return val, *env.NewString("not integer")
	}
}

func evalDecimal(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case float64:
		return *env.NewDecimal(val1), nil
	case int64:
		return *env.NewDecimal(float64(val1)), nil
	case env.Decimal:
		return val1, nil
	case env.Integer:
		return *env.NewDecimal(float64(val1.Value)), nil
	case string:
		v, e := strconv.ParseFloat(val1, 64)
		if e != nil {
			return val, *env.NewString("not decimal")
		}
		return *env.NewDecimal(v), nil
	case env.String:
		v, e := strconv.ParseFloat(val1.Value, 64)
		if e != nil {
			return val, *env.NewString("not decimal")
		}
		return *env.NewDecimal(v), nil
	default:
		return val, *env.NewString("not decimal")
	}
}

func evalString(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case int64:
		return *env.NewString(strconv.FormatInt(val1, 10)), nil
	case env.Integer:
		return *env.NewString(strconv.FormatInt(val1.Value, 10)), nil
	case string:
		return *env.NewString(val1), nil
	case env.String:
		return val1, nil
	default:
		return val1, *env.NewString("not string")
	}
}

func parseEmail(v string) (any, env.Object) {
	return *env.NewString(v), nil
}

func evalEmail(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case env.String:
		return parseEmail(val1.Value)
	case string:
		return parseEmail(val1)
	default:
		return val, *env.NewString("not email")
	}
}

func parseDate(v string) (any, env.Object) {
	if len(v) >= 3 && strings.Index(v[0:3], ".") > 0 {
		d, e := time.Parse("02.01.2006", v)
		if e != nil {
			return v, *env.NewString("not date")
		}
		return *env.NewDate(d), nil
	} else if len(v) >= 5 && strings.Index(v[3:5], "-") > 0 {
		d, e := time.Parse("2006-01-02", v)
		if e != nil {
			return v, *env.NewString("not date")
		}
		return *env.NewDate(d), nil
	}
	return v, *env.NewString("not date")
}

func evalDate(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case env.String:
		return parseDate(val1.Value)
	case string:
		return parseDate(val1)
	default:
		return val, *env.NewString("not date")
	}
}

func evalBoolean(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case bool:
		return *env.NewBoolean(val1), nil
	case env.Boolean:
		return val1, nil
	case string:
		v := strings.ToLower(val1)
		if v == "true" || v == "1" || v == "yes" {
			return *env.NewBoolean(true), nil
		} else if v == "false" || v == "0" || v == "no" {
			return *env.NewBoolean(false), nil
		}
		return val, *env.NewString("not boolean")
	case env.String:
		v := strings.ToLower(val1.Value)
		if v == "true" || v == "1" || v == "yes" {
			return *env.NewBoolean(true), nil
		} else if v == "false" || v == "0" || v == "no" {
			return *env.NewBoolean(false), nil
		}
		return val, *env.NewString("not boolean")
	case env.Integer:
		return *env.NewBoolean(val1.Value != 0), nil
	case int64:
		return *env.NewBoolean(val1 != 0), nil
	default:
		return val, *env.NewString("not boolean")
	}
}

func evalBlock(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case env.Block:
		return val1, nil
	default:
		return val, *env.NewString("not block")
	}
}

func evalUri(val any) (any, env.Object) {
	switch val1 := val.(type) {
	case env.Uri:
		return val1, nil
	default:
		return val, *env.NewString("not uri")
	}
}

func evalWord_Individual(val any) (any, env.Object) {
	return val, nil
}

func BuiValidate(env1 *env.ProgramState, arg0 env.Object, arg1 env.Object) env.Object {
	return MakeBuiltinError(env1, "validation is disabled in this build", "validate")
}

var Builtins_validation = map[string]*env.Builtin{}
