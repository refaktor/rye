//go:build !no_validation

package evaldo

import (
	"fmt"
	"strings"

	"github.com/refaktor/rye/env"
)

// Compile before evaluating input. Malformed schemas must not silently pass
// Rule
type validationRule struct {
	name    string
	value   env.Object
	child   *validationSchema // can nest into new schema
	message string
}

// Validation Field can have many validation rules
type validationField struct {
	name  string
	index int
	rules []validationRule
}

// Schema has many fields (for named values (K-V) and fields have rules) or just straight up rules (for direct values)
type validationSchema struct {
	fields        []validationField
	rules         []validationRule
	ownFields     bool
	rejectUnknown bool
	validators    []validationRule
}

func compileValidation(es *env.ProgramState, block env.Block) (*validationSchema, error) {
	schema := &validationSchema{}
	ser := block.Series
	ser.Reset()
	target := &schema.rules
	seen := map[string]bool{}
	for ser.Pos() < ser.Len() {
		obj := ser.Pop()
		// set-word denotes a validation field (name of it)
		if field, ok := obj.(env.Setword); ok {
			name := es.Idx.GetWord(field.Index)
			if seen[name] {
				return nil, fmt.Errorf("duplicate field %s", name)
			}
			seen[name] = true
			schema.fields = append(schema.fields, validationField{name: name, index: field.Index})
			target = &schema.fields[len(schema.fields)-1].rules
			continue
		}
		word, ok := obj.(env.Word)
		if !ok {
			return nil, fmt.Errorf("expected validation rule, got %T", obj)
		}
		rule := validationRule{name: es.Idx.GetWord(word.Index)}
		switch rule.name {
		case "own-fields":
			schema.ownFields = true
			continue
		case "reject-unknown":
			schema.rejectUnknown = true
			continue
		case "required", "integer", "decimal", "string", "boolean", "email", "date", "block", "list", "collection", "uri", "word", "function", "context":
		// declares optionality, and default value
		case "optional":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("optional requires a default")
			}
			rule.value = ser.Pop()
			switch v := rule.value.(type) {
			case env.Setword:
				return nil, fmt.Errorf("optional requires a default before the next field")
			// requires a literal value or true / false (words -- think if we make literal #true #false values or something similar)
			// it would bring internal consistency, but would be another detail of compexity for users (what's with #true??) ... still probably should do it
			case env.Word:
				switch es.Idx.GetWord(v.Index) {
				case "true":
					rule.value = env.Boolean{Value: true}
				case "false":
					rule.value = env.Boolean{Value: false}
				default:
					return nil, fmt.Errorf("optional requires a literal default")
				}
			}
		// determines the lenght of collection
		case "count":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("count requires some, any, or a nonnegative integer")
			}
			rule.value = ser.Pop()
			switch v := rule.value.(type) {
			case env.Integer:
				if v.Value < 0 {
					return nil, fmt.Errorf("count cannot be negative")
				}
			case env.Word:
				n := es.Idx.GetWord(v.Index)
				if n != "some" && n != "any" {
					return nil, fmt.Errorf("invalid count %s", n)
				}
			default:
				return nil, fmt.Errorf("invalid count")
			}
		// determines validation rules for each item in collection. probably should remove some, any, one from here, move one up
		case "each", "some", "any", "one":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("%s requires a schema block", rule.name)
			}
			child, ok := ser.Pop().(env.Block)
			if !ok {
				return nil, fmt.Errorf("%s requires a schema block", rule.name)
			}
			var err error
			rule.child, err = compileValidation(es, child)
			if err != nil {
				return nil, err
			}
		// provides custom check or calc (mapping of value)
		case "check", "calc", "validate":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("%s requires a block", rule.name)
			}
			value := ser.Pop()
			// Keep the old message-first check form as a compatibility spelling.
			if text, ok := value.(env.String); ok && rule.name == "check" {
				rule.message = text.Value
				if ser.Pos() >= ser.Len() {
					return nil, fmt.Errorf("check requires a block")
				}
				value = ser.Pop()
			}
			if _, ok := value.(env.Block); !ok {
				return nil, fmt.Errorf("%s requires a block", rule.name)
			}
			rule.value = value
			if (rule.name == "check" || rule.name == "validate") && rule.message == "" {
				if text, ok := ser.Peek().(env.String); ok {
					rule.message = text.Value
					ser.Pop()
				}
			}
		default:
			return nil, fmt.Errorf("unknown validation rule: %s", rule.name)
		}
		if rule.name == "validate" {
			schema.validators = append(schema.validators, rule)
		} else {
			*target = append(*target, rule)
		}
	}
	if schema.isRecord() && len(schema.rules) > 0 {
		return nil, fmt.Errorf("value rules cannot precede record fields")
	}
	return schema, nil
}

func (schema *validationSchema) isRecord() bool {
	return len(schema.fields) > 0 || schema.ownFields || schema.rejectUnknown || len(schema.validators) > 0
}

func validationItems(value env.Object) ([]env.Object, bool) {
	switch v := value.(type) {
	case env.Block:
		ser := v.Series
		ser.Reset()
		items := []env.Object{}
		for ser.Pos() < ser.Len() {
			items = append(items, ser.Pop())
		}
		return items, true
	case *env.Block:
		return validationItems(*v)
	case env.List:
		items := make([]env.Object, len(v.Data))
		for i, x := range v.Data {
			items[i] = env.ToRyeValue(x)
		}
		return items, true
	case *env.List:
		return validationItems(*v)
	}
	return nil, false
}
func validationCollection(original env.Object, items []env.Object) env.Object {
	switch original.(type) {
	case env.Block, *env.Block:
		return *env.NewBlock(*env.NewTSeries(items))
	}
	data := make([]any, len(items))
	for i, x := range items {
		data[i] = x
	}
	return *env.NewList(data)
}
func validationPath(parent, field string) string {
	if parent == "" {
		return field
	}
	return parent + "." + field
}
func validationFailure(errors map[string]env.Object, path, message string) {
	if path == "" {
		path = "$"
	}
	errors[path] = *env.NewString(message)
}

func runValidationBlock(es *env.ProgramState, block env.Block, value env.Object) (result env.Object, failed bool) {
	// store current programState
	ser, res := es.Ser, es.Res
	err, fail, ret := es.ErrorFlag, es.FailureFlag, es.ReturnFlag
	// on end return programState to current
	defer func() { es.Ser, es.Res = ser, res; es.ErrorFlag, es.FailureFlag, es.ReturnFlag = err, fail, ret }()
	// clear the flags
	es.ErrorFlag, es.FailureFlag, es.ReturnFlag = false, false, false
	es.Ser = block.Series
	es.Ser.Reset()
	// evaluate block of Rye code
	EvalBlockInj(es, value, true)
	// return result and flags
	return es.Res, es.ErrorFlag || es.FailureFlag || es.ReturnFlag
}

func applyValidation(es *env.ProgramState, value env.Object, schema *validationSchema, path string, errors map[string]env.Object) env.Object {
	// if there are field we expect keyed value (dict, context)
	if schema.isRecord() {
		before := len(errors)
		var data map[string]any
		var context *env.RyeCtx
		// can apply on dicts and contexts
		switch v := value.(type) {
		case env.Dict:
			data = v.Data
		case *env.RyeCtx:
			context = v
		default:
			validationFailure(errors, path, "expected dictionary or context")
			return value
		}
		// Unknown-key policy applies only to local keys, not parent helpers.
		own := map[int]env.Object{}
		if context != nil {
			own = context.GetState()
		}
		if schema.rejectUnknown {
			known := map[string]bool{}
			for _, field := range schema.fields {
				known[field.name] = true
			}
			if context != nil {
				for index := range own {
					name := es.Idx.GetWord(index)
					if !known[name] {
						validationFailure(errors, validationPath(path, name), "unknown field")
					}
				}
			} else {
				for name := range data {
					if !known[name] {
						validationFailure(errors, validationPath(path, name), "unknown field")
					}
				}
			}
		}
		output := map[string]any{}
		var resultCtx *env.RyeCtx
		if context != nil {
			resultCtx = env.NewEnv(context.Parent)
		}
		for _, field := range schema.fields {
			var input env.Object
			if context != nil {
				if schema.ownFields {
					input = own[field.index]
				} else {
					input, _ = context.Get(field.index)
				}
			} else {
				input = env.ToRyeValue(data[field.name])
			}
			result := applyValidationRules(es, input, field.rules, validationPath(path, field.name), errors)
			if resultCtx != nil {
				if result != nil {
					resultCtx.Set(field.index, result)
				}
			} else {
				output[field.name] = result
			}
		}
		var normalized env.Object = *env.NewDict(output)
		if resultCtx != nil {
			normalized = resultCtx
		}
		if len(errors) == before {
			for i, rule := range schema.validators {
				result, failed := runValidationBlock(es, rule.value.(env.Block), normalized)
				valid := false
				if !failed {
					switch v := result.(type) {
					case env.Boolean:
						valid = v.Value
					case env.Integer:
						valid = v.Value > 0
					}
				}
				if !valid {
					message := rule.message
					if message == "" {
						message = "record validation failed"
					}
					validationFailure(errors, validationPath(path, fmt.Sprintf("validation[%d]", i+1)), message)
				}
			}
		}
		return normalized
	}
	// for non-keyed specma (part apply rules directly)
	return applyValidationRules(es, value, schema.rules, path, errors)
}

func applyValidationRules(es *env.ProgramState, value env.Object, rules []validationRule, path string, errors map[string]env.Object) env.Object {
	for _, rule := range rules {
		var converted any
		var err env.Object
		// switch over all words that validation rules contain of
		// some rules use just the name, some require additional info, usually stored in rule.value
		switch rule.name {
		case "required":
			if value == nil {
				validationFailure(errors, path, "required")
				return value
			}
			continue
		case "optional":
			if value == nil {
				value = rule.value
			}
			continue
		case "collection", "count", "each", "some", "any", "one":
			items, ok := validationItems(value)
			if !ok {
				validationFailure(errors, path, "expected collection")
				return value
			}
			switch rule.name {
			case "count":
				valid := true
				description := ""
				switch n := rule.value.(type) {
				case env.Integer:
					valid = int64(len(items)) == n.Value
					description = fmt.Sprintf("exactly %d", n.Value)
				case env.Word:
					if es.Idx.GetWord(n.Index) == "some" {
						valid = len(items) > 0
						description = "at least one"
					}
				}
				if !valid {
					validationFailure(errors, path, "requires "+description+" item(s)")
					return value
				}
			case "each", "some":
				before := len(errors)
				for i, item := range items {
					items[i] = applyValidation(es, item, rule.child, fmt.Sprintf("%s[%d]", path, i+1), errors)
				}
				if len(errors) > before {
					return value
				}
				value = validationCollection(value, items)
			case "any", "one":
				matches := 0
				for _, item := range items {
					notes := map[string]env.Object{}
					applyValidation(es, item, rule.child, path, notes)
					if len(notes) == 0 {
						matches++
					}
				}
				if matches == 0 || (rule.name == "one" && matches != 1) {
					validationFailure(errors, path, "collection match count failed for legacy "+rule.name)
					return value
				}
			}
			continue
		case "check", "calc":
			if value == nil {
				validationFailure(errors, path, "missing value")
				return value
			}
			// run the Rye code (stored in rule.value)
			result, failed := runValidationBlock(es, rule.value.(env.Block), value)
			// calc replaces the value with the result
			if rule.name == "calc" && !failed {
				value = result
				continue
			}
			// check requires true result, or it fails with a rule.message
			valid := false
			if !failed {
				switch v := result.(type) {
				case env.Boolean:
					valid = v.Value
				case env.Integer:
					valid = v.Value > 0
				}
			}
			if failed || !valid {
				message := rule.message
				if message == "" {
					message = rule.name + " failed"
				}
				validationFailure(errors, path, message)
				return value
			}
			continue
		case "integer":
			converted, err = evalInteger(value)
		case "decimal":
			converted, err = evalDecimal(value)
		case "string":
			converted, err = evalString(value)
		case "boolean":
			converted, err = evalBoolean(value)
		case "email":
			converted, err = evalEmail(value)
		case "date":
			// parseDate's historical implementation slices strings; reject short input safely.
			if s, ok := value.(env.String); ok && len(s.Value) < 5 {
				err = *env.NewString("not date")
			} else {
				converted, err = evalDate(value)
			}
		case "block":
			converted, err = evalBlock(value)
		case "uri":
			converted, err = evalUri(value)
		case "word":
			converted, err = evalWord_Individual(value)
		case "list":
			switch value.(type) {
			case env.List, *env.List:
				converted = value
			default:
				err = *env.NewString("expected list")
			}
		case "function":
			if _, ok := value.(env.Function); ok {
				converted = value
			} else {
				err = *env.NewString("expected function")
			}
		case "context":
			if _, ok := value.(*env.RyeCtx); ok {
				converted = value
			} else {
				err = *env.NewString("expected context")
			}
		}
		if err != nil {
			message := strings.TrimSpace(err.Print(*es.Idx))
			if s, ok := err.(env.String); ok {
				message = s.Value
			}
			validationFailure(errors, path, message)
			return value
		}
		value = env.ToRyeValue(converted)
	}
	return value
}

func validateSchema(es *env.ProgramState, input env.Object, block env.Block) env.Object {
	schema, err := compileValidation(es, block)
	if err != nil {
		es.FailureFlag = true
		return env.NewError2(400, "validation spec error: "+err.Error())
	}
	errors := map[string]env.Object{}
	result := applyValidation(es, input, schema, "", errors)
	if len(errors) > 0 {
		es.FailureFlag = true
		return env.NewError4(403, "validation error", nil, errors)
	}
	return result
}
