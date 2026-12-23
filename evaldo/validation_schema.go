//go:build !no_validation

package evaldo

import (
	"fmt"
	"sort"
	"strings"

	"github.com/refaktor/rye/env"
)

// Compile before evaluating input. Malformed schemas must not silently pass
// Rule
type validationRule struct {
	name     string
	value    env.Object
	allowed  []env.Object        // one-of literals
	child    *validationSchema   // can nest into new schema
	children []*validationSchema // alternatives
	message  string
}

// Validation Field can have many validation rules
type validationField struct {
	name  string
	index int
	rules []validationRule
}

// validationExclusive requires at most one of the named fields to be present.
type validationExclusive struct {
	names   []string
	message string
}

// Schema has many fields (for named values (K-V) and fields have rules) or just straight up rules (for direct values)
type validationSchema struct {
	fields        []validationField
	rules         []validationRule
	ownFields     bool
	rejectUnknown bool
	validators    []validationRule
	exclusives    []validationExclusive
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
		var extraRule *validationRule
		switch rule.name {
		case "own-fields":
			schema.ownFields = true
			continue
		case "reject-unknown":
			schema.rejectUnknown = true
			continue
		case "exclusive":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("exclusive requires a block of field names")
			}
			namesBlock, ok := ser.Pop().(env.Block)
			if !ok {
				return nil, fmt.Errorf("exclusive requires a block of field names")
			}
			exclusive := validationExclusive{}
			names := namesBlock.Series
			names.Reset()
			for names.Pos() < names.Len() {
				nameObj := names.Pop()
				switch n := nameObj.(type) {
				case env.Tagword:
					exclusive.names = append(exclusive.names, es.Idx.GetWord(n.Index))
				case env.Word:
					exclusive.names = append(exclusive.names, es.Idx.GetWord(n.Index))
				default:
					return nil, fmt.Errorf("exclusive expects field names")
				}
			}
			if len(exclusive.names) < 2 {
				return nil, fmt.Errorf("exclusive requires at least two field names")
			}
			if text, ok := ser.Peek().(env.String); ok {
				exclusive.message = text.Value
				ser.Pop()
			}
			schema.exclusives = append(schema.exclusives, exclusive)
			continue
		case "required", "integer", "decimal", "string", "boolean", "email", "date", "block", "list", "collection", "uri", "word", "function", "context":
		// declares optionality, and default value
		case "is":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("is requires a type name")
			}
			typeWord, ok := ser.Pop().(env.Word)
			if !ok {
				return nil, fmt.Errorf("is requires a type name")
			}
			typeName := es.Idx.GetWord(typeWord.Index)
			typeCode, ok := validationTypeByName(typeName)
			if !ok {
				return nil, fmt.Errorf("unknown type for is: %s", typeName)
			}
			rule.value = env.Integer{Value: int64(typeCode)}
		case "one-of":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("one-of requires a non-empty block of allowed values")
			}
			allowedBlock, ok := ser.Pop().(env.Block)
			if !ok {
				return nil, fmt.Errorf("one-of requires a block of allowed values")
			}
			allowed, ok := validationItems(allowedBlock)
			if !ok || len(allowed) == 0 {
				return nil, fmt.Errorf("one-of requires a non-empty block of allowed values")
			}
			rule.allowed = allowed
			if text, ok := ser.Peek().(env.String); ok {
				rule.message = text.Value
				ser.Pop()
			}
		case "optional", "optional-empty":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("%s requires a default or type", rule.name)
			}
			if rule.name == "optional-empty" {
				typeWord, ok := ser.Pop().(env.Word)
				if !ok {
					return nil, fmt.Errorf("optional-empty requires a type")
				}
				typeName := es.Idx.GetWord(typeWord.Index)
				typ, ok := env.TypeByName(typeName)
				if !ok {
					return nil, fmt.Errorf("unknown type for optional-empty: %s", typeName)
				}
				rule.value = env.NewEmptyError(typ)
				extra := validationTypeRule(typ)
				extraRule = &extra
			} else {
				rule.value = ser.Pop()
				switch v := rule.value.(type) {
				case env.Setword:
					return nil, fmt.Errorf("optional requires a default before the next field")
				// requires a literal value or true / false (words -- think if we make literal #true #false values or something similar)
				// it would bring internal consistency, but would be another detail of compexity for users (what's with #true??) ... still probably should do it
				case env.Word:
					name := es.Idx.GetWord(v.Index)
					switch name {
					case "true":
						rule.value = env.Boolean{Value: true}
					case "false":
						rule.value = env.Boolean{Value: false}
					default:
						typ, ok := env.TypeByName(name)
						if !ok {
							return nil, fmt.Errorf("optional requires a literal default or type")
						}
						rule.name = "optional-empty"
						rule.value = env.NewEmptyError(typ)
						extra := validationTypeRule(typ)
						extraRule = &extra
					}
				}
			}
		// determines the length of collection
		case "min-count", "max-count":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("%s requires a nonnegative integer", rule.name)
			}
			count, ok := ser.Pop().(env.Integer)
			if !ok || count.Value < 0 {
				return nil, fmt.Errorf("%s requires a nonnegative integer", rule.name)
			}
			rule.value = count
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
		// applies another schema to the current value
		case "schema":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("schema requires a block or a word naming a block")
			}
			block, ok := validationSchemaBlock(es, ser.Pop())
			if !ok {
				return nil, fmt.Errorf("schema requires a block or a word naming a block")
			}
			var err error
			rule.child, err = compileValidation(es, block)
			if err != nil {
				return nil, err
			}
		// tries each branch in order and keeps the first successful normalization
		case "alternatives":
			if ser.Pos() >= ser.Len() {
				return nil, fmt.Errorf("alternatives requires a block of schema blocks")
			}
			block, ok := ser.Pop().(env.Block)
			if !ok {
				return nil, fmt.Errorf("alternatives requires a block of schema blocks")
			}
			branchSer := block.Series
			branchSer.Reset()
			for branchSer.Pos() < branchSer.Len() {
				branchBlock, ok := branchSer.Pop().(env.Block)
				if !ok {
					return nil, fmt.Errorf("alternatives requires a block of schema blocks")
				}
				child, err := compileValidation(es, branchBlock)
				if err != nil {
					return nil, err
				}
				rule.children = append(rule.children, child)
			}
			if len(rule.children) == 0 {
				return nil, fmt.Errorf("alternatives requires at least one schema block")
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
			// is-<type> is the compact spelling of the non-coercing `is <type>` rule.
			name, strict := strings.CutPrefix(rule.name, "is-")
			if !strict {
				return nil, fmt.Errorf("unknown validation rule: %s", rule.name)
			}
			typ, ok := validationTypeByName(name)
			if !ok {
				return nil, fmt.Errorf("unknown type for is: %s", name)
			}
			rule = validationRule{name: "is", value: env.Integer{Value: int64(typ)}}
		}
		if rule.name == "validate" {
			schema.validators = append(schema.validators, rule)
		} else {
			*target = append(*target, rule)
			if extraRule != nil {
				*target = append(*target, *extraRule)
			}
		}
	}
	if schema.isRecord() && len(schema.rules) > 0 {
		return nil, fmt.Errorf("value rules cannot precede record fields")
	}
	for _, exclusive := range schema.exclusives {
		for _, name := range exclusive.names {
			if !seen[name] {
				return nil, fmt.Errorf("exclusive references unknown field %s", name)
			}
		}
	}
	return schema, nil
}

func (schema *validationSchema) isRecord() bool {
	return len(schema.fields) > 0 || schema.ownFields || schema.rejectUnknown || len(schema.validators) > 0 || len(schema.exclusives) > 0
}

func validationTypeByName(name string) (env.Type, bool) {
	switch strings.ToLower(name) {
	case "binary":
		return env.BytesType, true
	case "bool":
		return env.BooleanType, true
	case "int":
		return env.IntegerType, true
	}
	for typ := 1; typ < len(env.NativeTypes); typ++ {
		if strings.EqualFold(env.NativeTypes[typ], name) {
			return env.Type(typ), true
		}
	}
	return 0, false
}

func validationTypeName(typ env.Type) string {
	if typ > 0 && int(typ) < len(env.NativeTypes) {
		return strings.ToLower(env.NativeTypes[typ])
	}
	return fmt.Sprintf("type-%d", int(typ))
}

// validationTypeRule returns the rule that validates a present value of a
// declared type. Types with conversion rules keep coercion; other types use
// strict is checks.
func validationTypeRule(typ env.Type) validationRule {
	switch typ {
	case env.IntegerType:
		return validationRule{name: "integer"}
	case env.DecimalType:
		return validationRule{name: "decimal"}
	case env.StringType:
		return validationRule{name: "string"}
	case env.BooleanType:
		return validationRule{name: "boolean"}
	case env.EmailType:
		return validationRule{name: "email"}
	case env.DateType:
		return validationRule{name: "date"}
	case env.BlockType:
		return validationRule{name: "block"}
	case env.ListType:
		return validationRule{name: "list"}
	case env.UriType:
		return validationRule{name: "uri"}
	case env.WordType:
		return validationRule{name: "word"}
	case env.FunctionType:
		return validationRule{name: "function"}
	case env.ContextType:
		return validationRule{name: "context"}
	}
	return validationRule{name: "is", value: env.Integer{Value: int64(typ)}}
}

func validationIsEmpty(value env.Object) bool {
	switch v := value.(type) {
	case env.Error:
		return v.IsEmpty()
	case *env.Error:
		return v != nil && v.IsEmpty()
	}
	return false
}

// validationLiteralEqual compares one-of literals. Words and tagwords name the
// same literal; all other values use their normal Rye equality.
func validationLiteralEqual(a, b env.Object) bool {
	aIndex, aIsWord := validationWordIndex(a)
	bIndex, bIsWord := validationWordIndex(b)
	if aIsWord && bIsWord {
		return aIndex == bIndex
	}
	return a.Equal(b)
}

func validationWordIndex(value env.Object) (int, bool) {
	switch v := value.(type) {
	case env.Word:
		return v.Index, true
	case env.Tagword:
		return v.Index, true
	}
	return 0, false
}

// validationSchemaBlock resolves a literal schema block or a word whose value is
// a block. It deliberately does not evaluate arbitrary Rye expressions while
// compiling a schema.
func validationSchemaBlock(es *env.ProgramState, value env.Object) (env.Block, bool) {
	switch v := value.(type) {
	case env.Block:
		return v, true
	case *env.Block:
		return *v, true
	case env.Word:
		resolved, found := es.Ctx.Get(v.Index)
		if !found {
			return env.Block{}, false
		}
		block, ok := resolved.(env.Block)
		return block, ok
	case env.Tagword:
		resolved, found := es.Ctx.Get(v.Index)
		if !found {
			return env.Block{}, false
		}
		block, ok := resolved.(env.Block)
		return block, ok
	}
	return env.Block{}, false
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
		supplied := map[string]bool{}
		fieldValues := map[string]env.Object{}
		var resultCtx *env.RyeCtx
		if context != nil {
			resultCtx = env.NewEnv(context.Parent)
		}
		for _, field := range schema.fields {
			var input env.Object
			var exists bool
			if context != nil {
				if schema.ownFields {
					input, exists = own[field.index]
				} else {
					input, exists = context.Get(field.index)
				}
			} else {
				var raw any
				raw, exists = data[field.name]
				if exists {
					input = env.ToRyeValue(raw)
				}
			}
			supplied[field.name] = exists
			result := applyValidationRules(es, input, field.rules, validationPath(path, field.name), errors)
			fieldValues[field.name] = result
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
			for i, exclusive := range schema.exclusives {
				present := []string{}
				for _, name := range exclusive.names {
					if supplied[name] && !validationIsEmpty(fieldValues[name]) {
						present = append(present, name)
					}
				}
				if len(present) > 1 {
					message := exclusive.message
					if message == "" {
						message = "mutually exclusive fields: " + strings.Join(present, ", ")
					}
					validationFailure(errors, validationPath(path, fmt.Sprintf("exclusive[%d]", i+1)), message)
				}
			}
		}
		if len(errors) == before {
			for i, rule := range schema.validators {
				if !EvalValidationCondition(es, rule.value.(env.Block), normalized) {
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
			if value == nil || validationIsEmpty(value) {
				value = rule.value
			}
			continue
		case "optional-empty":
			if value == nil || validationIsEmpty(value) {
				return rule.value
			}
			continue
		case "is":
			if value == nil {
				validationFailure(errors, path, "missing value")
				return value
			}
			expected := env.Type(rule.value.(env.Integer).Value)
			if value.Type() != expected {
				validationFailure(errors, path, fmt.Sprintf("expected %s, got %s", validationTypeName(expected), validationTypeName(value.Type())))
				return value
			}
			continue
		case "one-of":
			if value == nil || validationIsEmpty(value) {
				validationFailure(errors, path, "missing value")
				return value
			}
			matched := false
			for _, allowed := range rule.allowed {
				if validationLiteralEqual(value, allowed) {
					matched = true
					break
				}
			}
			if !matched {
				message := rule.message
				if message == "" {
					values := make([]string, len(rule.allowed))
					for i, allowed := range rule.allowed {
						values[i] = allowed.Print(*es.Idx)
					}
					message = "must be one of " + strings.Join(values, ", ")
				}
				validationFailure(errors, path, message)
				return value
			}
			continue
		case "schema":
			if value == nil {
				validationFailure(errors, path, "missing value")
				return value
			}
			value = applyValidation(es, value, rule.child, path, errors)
			continue
		case "alternatives":
			if value == nil {
				validationFailure(errors, path, "missing value")
				return value
			}
			matched := false
			messages := []string{}
			for i, child := range rule.children {
				notes := map[string]env.Object{}
				result := applyValidation(es, value, child, path, notes)
				if len(notes) == 0 {
					value = result
					matched = true
					break
				}
				keys := make([]string, 0, len(notes))
				for key := range notes {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					messages = append(messages, fmt.Sprintf("alternative %d at %s: %s", i+1, key, notes[key].Print(*es.Idx)))
				}
			}
			if !matched {
				validationFailure(errors, path, "no alternative matched ("+strings.Join(messages, "; ")+")")
				return value
			}
			continue
		case "collection", "count", "min-count", "max-count", "each", "some", "any", "one":
			items, ok := validationItems(value)
			if !ok {
				validationFailure(errors, path, "expected collection")
				return value
			}
			switch rule.name {
			case "min-count":
				minimum := rule.value.(env.Integer).Value
				if int64(len(items)) < minimum {
					validationFailure(errors, path, fmt.Sprintf("requires at least %d item(s)", minimum))
					return value
				}
			case "max-count":
				maximum := rule.value.(env.Integer).Value
				if int64(len(items)) > maximum {
					validationFailure(errors, path, fmt.Sprintf("allows at most %d item(s)", maximum))
					return value
				}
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
