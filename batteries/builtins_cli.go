//go:build !no_cli
// +build !no_cli

package batteries

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
)

// ArgSpec holds the specification for a single argument
type ArgSpec struct {
	HasNargs     bool
	MinValues    int
	MaxValues    int // -1 means unbounded
	IsGroups     bool
	Name         string     // Name for the result (from flagword long name or setword)
	ShortFlag    string     // Short flag name (e.g., "v")
	LongFlag     string     // Long flag name (e.g., "verbose")
	IsFlag       bool       // True if it's a boolean flag (no value)
	IsPositional bool       // True if it's a positional argument
	IsRequired   bool       // True if required
	IsList       bool       // True if can be repeated (collects into list)
	IsMany       bool       // True if positional accepts many values
	ValueType    string     // "string", "integer", "decimal", "boolean", "file", "any"
	Default      env.Object // Default value
	DoBlock      *env.Block // Action evaluated for each explicitly supplied flag
	CheckBlock   *env.Block // Optional validation block
	CheckError   string     // Error message if check fails
	Doc          string     // Documentation string
}

// SubcommandSpec holds the specification for a subcommand
type SubcommandSpec struct {
	Rules           cliRules
	RequiresCommand bool
	Name            string
	Args            []ArgSpec
	Subcommands     map[string]*SubcommandSpec // Nested subcommands
	Doc             string                     // Documentation for subcommand
}

// CLISpec holds the complete CLI specification
type CLISpec struct {
	Rules           cliRules
	RequiresCommand bool
	ValueStop       string
	GlobalArgs      []ArgSpec
	Subcommands     map[string]*SubcommandSpec
	ProgramName     string // Optional program name for help
	ProgramDoc      string // Optional program description for help
	RequiresArgs    bool   // Optional when some flags must be set or else help is shown
}

// ParsedArgs holds the result of parsing
type ParsedArgs struct {
	Values      map[string]env.Object
	Command     string   // Full command path: "remote add"
	CommandPath []string // ["remote", "add"]
	Positional  []env.Object
	actions     []cliAction
}

type cliAction struct {
	block env.Block
	value env.Object
}

// CLI_ParseSpec parses the specification block into a CLISpec
func CLI_ParseSpec(es *env.ProgramState, specBlock env.Block) (*CLISpec, error) {
	spec := &CLISpec{
		GlobalArgs:  make([]ArgSpec, 0),
		Subcommands: make(map[string]*SubcommandSpec),
	}

	ser := specBlock.Series
	ser.Reset()

	for ser.Pos() < ser.Len() {
		obj := ser.Pop()

		switch item := obj.(type) {
		case env.Flagword:
			// Parse flag specification
			argSpec, err := parseArgSpec(es, &ser, item)
			if err != nil {
				return nil, err
			}
			spec.GlobalArgs = append(spec.GlobalArgs, *argSpec)

		case env.Word:
			wordName := es.Idx.GetWord(item.Index)
			if wordName == "subcommand" {
				// An optional 'required' modifier applies to this command level.
				if word, ok := ser.Peek().(env.Word); ok && es.Idx.GetWord(word.Index) == "required" {
					ser.Pop()
					spec.RequiresCommand = true
				}
				if ser.Pos() >= ser.Len() {
					return nil, fmt.Errorf("expected block after 'subcommand'")
				}
				subBlock, ok := ser.Pop().(env.Block)
				if !ok {
					return nil, fmt.Errorf("expected block after 'subcommand'")
				}
				subcommands, err := parseSubcommands(es, subBlock)
				if err != nil {
					return nil, err
				}
				spec.Subcommands = subcommands
			} else if wordName == "program" {
				// Program name for help generation
				if ser.Pos() < ser.Len() {
					if str, ok := ser.Pop().(env.String); ok {
						spec.ProgramName = str.Value
					}
				}
			} else if wordName == "description" {
				// Program description for help generation
				if ser.Pos() < ser.Len() {
					if str, ok := ser.Pop().(env.String); ok {
						spec.ProgramDoc = str.Value
					}
				}
			} else if wordName == "value-stop" {
				if ser.Pos() >= ser.Len() {
					return nil, fmt.Errorf("expected string after value-stop")
				}
				stop, ok := ser.Pop().(env.String)
				if !ok || stop.Value == "" {
					return nil, fmt.Errorf("value-stop requires a nonempty string")
				}
				spec.ValueStop = stop.Value
			} else if wordName == "exclusive" || wordName == "validate" {
				if err := parseCLIRule(es, &ser, wordName, &spec.Rules); err != nil {
					return nil, err
				}
			} else if wordName == "requires-args" {
				spec.RequiresArgs = true
			} else {
				return nil, fmt.Errorf("program, description or subcommand expected but got %s", wordName)
			}

			/* else if wordName == "_" || strings.HasPrefix(wordName, "_") {
				// Positional argument
				argSpec, err := parsePositionalSpec(es, &ser, wordName)
				if err != nil {
					return nil, err
				}
				spec.GlobalArgs = append(spec.GlobalArgs, *argSpec)
			}*/

		case env.Setword:
			// Named argument using setword (alternative syntax)
			wordName := es.Idx.GetWord(item.Index)
			// if strings.HasPrefix(wordName, "_") || wordName == "_" {
			argSpec, err := parsePositionalSpec(es, &ser, wordName)
			if err != nil {
				return nil, err
			}
			spec.GlobalArgs = append(spec.GlobalArgs, *argSpec)
			// }
		}
	}

	if err := checkCLIRuleNames(spec.Rules, spec.GlobalArgs, spec.Subcommands); err != nil {
		return nil, err
	}
	return spec, nil
}

// parseArgSpec parses a single argument specification
func parseArgSpec(es *env.ProgramState, ser *env.TSeries, flagword env.Flagword) (result *ArgSpec, err error) {
	defer func() {
		if err == nil && result != nil {
			if result.IsGroups && result.IsList {
				err = fmt.Errorf("list and groups are mutually exclusive")
			}
			if result.IsFlag && (result.HasNargs || result.IsGroups) {
				err = fmt.Errorf("flag cannot use nargs or groups")
			}
		}
	}()
	spec := &ArgSpec{
		ShortFlag: flagword.GetShortName(*es.Idx),
		LongFlag:  flagword.GetLongName(*es.Idx),
		IsFlag:    false,
		ValueType: "any",
		Default:   env.NewVoid(),
	}

	// Use long name as the result name, fallback to short
	if spec.LongFlag != "" {
		spec.Name = spec.LongFlag
	} else {
		spec.Name = spec.ShortFlag
	}

	// Parse keywords following the flagword
	for ser.Pos() < ser.Len() {
		nextObj := ser.Peek()

		// Stop at the next argument or top-level declaration
		switch next := nextObj.(type) {
		case env.Flagword:
			return spec, nil
		case env.Word:
			wordName := es.Idx.GetWord(next.Index)
			if wordName == "subcommand" || wordName == "value-stop" || wordName == "exclusive" || wordName == "validate" {
				return spec, nil
			}
		case env.Setword:
			// wordName := es.Idx.GetWord(next.Index)
			// if strings.HasPrefix(wordName, "_") {
			return spec, nil
			// }
		}

		obj := ser.Pop()

		switch item := obj.(type) {
		case env.Word:
			wordName := es.Idx.GetWord(item.Index)
			switch wordName {
			case "do":
				if ser.Pos() >= ser.Len() {
					return nil, fmt.Errorf("expected block after 'do'")
				}
				block, ok := ser.Pop().(env.Block)
				if !ok {
					return nil, fmt.Errorf("expected block after 'do'")
				}
				spec.DoBlock = &block
			case "flag":
				spec.IsFlag = true
				spec.ValueType = "boolean"
				spec.Default = *env.NewBoolean(false)
			case "string":
				spec.ValueType = "string"
				spec.Default = *env.NewString("")
			case "integer":
				spec.ValueType = "integer"
				spec.Default = env.NewInteger(0)
			case "decimal":
				spec.ValueType = "decimal"
				spec.Default = env.NewDecimal(0.0)
			case "boolean":
				spec.ValueType = "boolean"
				spec.Default = *env.NewBoolean(false)
			case "file":
				spec.ValueType = "file"
				spec.Default = *env.NewString("")
			case "any":
				spec.ValueType = "any"
				spec.Default = env.NewVoid()
			case "required":
				spec.IsRequired = true
			case "optional":
				spec.IsRequired = false
				// Check if next item is a default value
				if ser.Pos() < ser.Len() {
					nextVal := ser.Peek()
					switch v := nextVal.(type) {
					case env.Integer, env.String, env.Decimal, env.Boolean:
						spec.Default = v
						ser.Pop()
					}
				}
			case "list":
				spec.IsList = true
			case "groups":
				spec.IsGroups = true
			case "nargs":
				if ser.Pos() >= ser.Len() {
					return nil, fmt.Errorf("nargs requires some, any, or a positive integer")
				}
				spec.HasNargs = true
				switch n := ser.Pop().(type) {
				case env.Word:
					switch es.Idx.GetWord(n.Index) {
					case "some":
						spec.MinValues, spec.MaxValues = 1, -1
					case "any":
						spec.MinValues, spec.MaxValues = 0, -1
					default:
						return nil, fmt.Errorf("invalid nargs keyword")
					}
				case env.Integer:
					if n.Value <= 0 || int64(int(n.Value)) != n.Value {
						return nil, fmt.Errorf("nargs count must be positive")
					}
					spec.MinValues, spec.MaxValues = int(n.Value), int(n.Value)
				default:
					return nil, fmt.Errorf("invalid nargs value")
				}
			case "check":
				// Get the check block and optional error message
				// Syntax: check { block } "error message"
				if ser.Pos() < ser.Len() {
					if block, ok := ser.Pop().(env.Block); ok {
						spec.CheckBlock = &block
						// Check for error message after block
						if ser.Pos() < ser.Len() {
							if str, ok := ser.Peek().(env.String); ok {
								spec.CheckError = str.Value
								ser.Pop()
							}
						}
					}
				}
			case "doc":
				// Get the doc string
				if ser.Pos() < ser.Len() {
					if str, ok := ser.Pop().(env.String); ok {
						spec.Doc = str.Value
					}
				}
			}
		case env.Integer, env.String, env.Decimal, env.Boolean:
			// Direct default value
			spec.Default = item
		}
	}

	return spec, nil
}

// parsePositionalSpec parses a positional argument specification
func parsePositionalSpec(es *env.ProgramState, ser *env.TSeries, name string) (*ArgSpec, error) {
	spec := &ArgSpec{
		Name:         name,
		IsPositional: true,
		IsRequired:   false,
		ValueType:    "any",
		Default:      env.NewVoid(),
	}

	// Parse keywords
	for ser.Pos() < ser.Len() {
		nextObj := ser.Peek()

		// Stop if we hit another flagword or positional
		switch next := nextObj.(type) {
		case env.Flagword:
			return spec, nil
		case env.Word:
			wordName := es.Idx.GetWord(next.Index)
			if wordName == "subcommand" || wordName == "value-stop" || wordName == "exclusive" || wordName == "validate" {
				return spec, nil
			}
		case env.Setword:
			// wordName := es.Idx.GetWord(next.Index)
			// if strings.HasPrefix(wordName, "_") {
			return spec, nil
			// }
		}

		obj := ser.Pop()

		switch item := obj.(type) {
		case env.Word:
			wordName := es.Idx.GetWord(item.Index)
			switch wordName {
			case "positional":
				// Already set
			case "string":
				spec.ValueType = "string"
			case "integer":
				spec.ValueType = "integer"
			case "decimal":
				spec.ValueType = "decimal"
			case "file":
				spec.ValueType = "file"
			case "any":
				spec.ValueType = "any"
			case "many":
				spec.IsMany = true
			case "one":
				spec.IsRequired = true
				spec.IsMany = false
			case "required":
				spec.IsRequired = true
			case "optional":
				spec.IsRequired = false
				// Check for default
				if ser.Pos() < ser.Len() {
					nextVal := ser.Peek()
					switch v := nextVal.(type) {
					case env.Integer, env.String, env.Decimal, env.Boolean:
						spec.Default = v
						ser.Pop()
					}
				}
			case "check":
				// Get the check block and optional error message
				if ser.Pos() < ser.Len() {
					if block, ok := ser.Pop().(env.Block); ok {
						spec.CheckBlock = &block
						// Check for error message after block
						if ser.Pos() < ser.Len() {
							if str, ok := ser.Peek().(env.String); ok {
								spec.CheckError = str.Value
								ser.Pop()
							}
						}
					}
				}
			case "doc":
				if ser.Pos() < ser.Len() {
					if str, ok := ser.Pop().(env.String); ok {
						spec.Doc = str.Value
					}
				}
			}
		}
	}

	return spec, nil
}

// parseSubcommands parses the subcommand block (supports nesting)
func parseSubcommands(es *env.ProgramState, block env.Block) (map[string]*SubcommandSpec, error) {
	subcommands := make(map[string]*SubcommandSpec)

	ser := block.Series
	ser.Reset()

	for ser.Pos() < ser.Len() {
		// Expect word (subcommand name) followed by block
		nameObj := ser.Pop()
		nameWord, ok := nameObj.(env.Tagword)
		if !ok {
			return nil, fmt.Errorf("expected subcommand name ('litword), got %T", nameObj)
		}
		cmdName := es.Idx.GetWord(nameWord.Index)

		if ser.Pos() >= ser.Len() {
			return nil, fmt.Errorf("expected block after subcommand name '%s'", cmdName)
		}

		cmdBlock, ok := ser.Pop().(env.Block)
		if !ok {
			return nil, fmt.Errorf("expected block after subcommand name '%s'", cmdName)
		}

		// Parse subcommand's arguments
		subSpec := &SubcommandSpec{
			Name:        cmdName,
			Args:        make([]ArgSpec, 0),
			Subcommands: make(map[string]*SubcommandSpec),
		}

		subSer := cmdBlock.Series
		subSer.Reset()

		for subSer.Pos() < subSer.Len() {
			obj := subSer.Pop()

			switch item := obj.(type) {
			case env.Flagword:
				argSpec, err := parseArgSpec(es, &subSer, item)
				if err != nil {
					return nil, err
				}
				subSpec.Args = append(subSpec.Args, *argSpec)

			case env.Word:
				wordName := es.Idx.GetWord(item.Index)
				if wordName == "subcommand" {
					// Nested subcommand - recursive parsing
					if word, ok := subSer.Peek().(env.Word); ok && es.Idx.GetWord(word.Index) == "required" {
						subSer.Pop()
						subSpec.RequiresCommand = true
					}
					if subSer.Pos() >= subSer.Len() {
						return nil, fmt.Errorf("expected block after nested 'subcommand' in '%s'", cmdName)
					}
					nestedBlock, ok := subSer.Pop().(env.Block)
					if !ok {
						return nil, fmt.Errorf("expected block after nested 'subcommand' in '%s'", cmdName)
					}
					nestedSubcommands, err := parseSubcommands(es, nestedBlock)
					if err != nil {
						return nil, err
					}
					subSpec.Subcommands = nestedSubcommands
				} else if wordName == "exclusive" || wordName == "validate" {
					if err := parseCLIRule(es, &subSer, wordName, &subSpec.Rules); err != nil {
						return nil, err
					}
				} else if wordName == "doc" {
					// Subcommand documentation
					if subSer.Pos() < subSer.Len() {
						if str, ok := subSer.Pop().(env.String); ok {
							subSpec.Doc = str.Value
						}
					}
				} else {
					return nil, fmt.Errorf("program, description or subcommand expected but got %s", wordName)
				}
				//else if strings.HasPrefix(wordName, "_") || wordName == "_" {
			case env.Setword:
				wordName := es.Idx.GetWord(item.Index)
				argSpec, err := parsePositionalSpec(es, &subSer, wordName)
				if err != nil {
					return nil, err
				}
				subSpec.Args = append(subSpec.Args, *argSpec)
			}

		}
		subcommands[cmdName] = subSpec
	}

	return subcommands, nil
}

// flagwordMatches checks if a flagword from args matches a spec
func flagwordMatches(fw env.Flagword, spec *ArgSpec, idx *env.Idxs) bool {
	// Check if short flag matches
	if fw.HasShort() && spec.ShortFlag != "" {
		if fw.GetShortName(*idx) == spec.ShortFlag {
			return true
		}
	}
	// Check if long flag matches
	if fw.HasLong() && spec.LongFlag != "" {
		if fw.GetLongName(*idx) == spec.LongFlag {
			return true
		}
	}
	return false
}

// stringFlagMatches checks if a string flag (e.g., "--verbose", "-v") matches a spec
func stringFlagMatches(flagStr string, spec *ArgSpec) bool {
	if strings.HasPrefix(flagStr, "--") {
		// Long flag
		longName := strings.TrimPrefix(flagStr, "--")
		return spec.LongFlag != "" && spec.LongFlag == longName
	} else if strings.HasPrefix(flagStr, "-") && len(flagStr) > 1 {
		// Short flag
		shortName := strings.TrimPrefix(flagStr, "-")
		return spec.ShortFlag == shortName
	}
	return false
}

// findFlagSpec finds the spec that matches a given flag (flagword or string)
func findFlagSpec(specs []ArgSpec, obj env.Object, idx *env.Idxs) *ArgSpec {
	switch item := obj.(type) {
	case env.Flagword:
		for i := range specs {
			if flagwordMatches(item, &specs[i], idx) {
				return &specs[i]
			}
		}
	case env.String:
		for i := range specs {
			if stringFlagMatches(item.Value, &specs[i]) {
				return &specs[i]
			}
		}
	}
	return nil
}

// isFlag checks if an object looks like a flag
func isFlag(obj env.Object) bool {
	switch item := obj.(type) {
	case env.Flagword:
		return true
	case env.String:
		return strings.HasPrefix(item.Value, "-")
	}
	return false
}

// getFlagName returns the flag name for error reporting
func getFlagName(obj env.Object, idx *env.Idxs) string {
	switch item := obj.(type) {
	case env.Flagword:
		return item.Print(*idx)
	case env.String:
		return item.Value
	}
	return "unknown"
}

// coerceToType coerces a Rye value to the expected type
func coerceToType(value env.Object, valueType string, es *env.ProgramState) (env.Object, error) {
	switch valueType {
	case "any":
		return value, nil
	case "integer":
		switch v := value.(type) {
		case env.Integer:
			return v, nil
		case env.Decimal:
			return *env.NewInteger(int64(v.Value)), nil
		case env.String:
			// Try to parse string as integer
			result, verr := evaldo.EvalToInteger(v)
			if verr != nil {
				return nil, fmt.Errorf("expected integer, got string: %s", v.Value)
			}
			if resultObj, ok := result.(env.Object); ok {
				return resultObj, nil
			}
			return env.ToRyeValue(result), nil
		default:
			return nil, fmt.Errorf("expected integer, got %T", value)
		}
	case "decimal":
		switch v := value.(type) {
		case env.Decimal:
			return v, nil
		case env.Integer:
			return *env.NewDecimal(float64(v.Value)), nil
		case env.String:
			result, verr := evaldo.EvalToDecimal(v)
			if verr != nil {
				return nil, fmt.Errorf("expected decimal, got string: %s", v.Value)
			}
			if resultObj, ok := result.(env.Object); ok {
				return resultObj, nil
			}
			return env.ToRyeValue(result), nil
		default:
			return nil, fmt.Errorf("expected decimal, got %T", value)
		}
	case "string", "file":
		switch v := value.(type) {
		case env.String:
			return v, nil
		case env.Uri:
			return *env.NewString(v.GetPath()), nil
		case env.Word:
			return *env.NewString(es.Idx.GetWord(v.Index)), nil
		case env.Integer:
			return *env.NewString(v.Print(*es.Idx)), nil
		default:
			return nil, fmt.Errorf("expected string, got %T", value)
		}
	case "boolean":
		switch v := value.(type) {
		case env.Boolean:
			return v, nil
		case env.Integer:
			return env.Boolean{Value: v.Value != 0}, nil
		case env.String:
			result, verr := evaldo.EvalToBoolean(v)
			if verr != nil {
				return nil, fmt.Errorf("expected boolean, got %T", value)
			}
			if resultObj, ok := result.(env.Object); ok {
				return resultObj, nil
			}
			return env.ToRyeValue(result), nil
		default:
			return nil, fmt.Errorf("expected boolean, got %T", value)
		}
	default:
		return value, nil
	}
}

// validateWithCheck runs the check block against a value
func validateWithCheck(es *env.ProgramState, value env.Object, spec *ArgSpec) error {
	if spec.CheckBlock == nil {
		return nil
	}

	// Save current series position
	ser := es.Ser

	// Create a copy of the block series for evaluation
	blockSer := spec.CheckBlock.Series
	blockSer.Reset()
	es.Ser = blockSer

	// Evaluate block with value injected
	evaldo.EvalBlockInj(es, value, true)

	// Restore series
	es.Ser = ser

	// Check for error during evaluation
	if es.ErrorFlag {
		es.ErrorFlag = false
		errMsg := spec.CheckError
		if errMsg == "" {
			errMsg = "validation failed"
		}
		return fmt.Errorf("%s", errMsg)
	}

	// Check result - integer > 0 or truthy boolean means success
	switch result := es.Res.(type) {
	case env.Integer:
		if result.Value > 0 {
			return nil
		}
	case env.Boolean:
		if result.Value {
			return nil
		}
	}

	errMsg := spec.CheckError
	if errMsg == "" {
		errMsg = "validation failed"
	}
	return fmt.Errorf("%s", errMsg)
}

// isSubcommandWord checks if a word matches a subcommand name
func isSubcommandWord(obj env.Object, subcommands map[string]*SubcommandSpec, es *env.ProgramState) (string, bool) {
	switch item := obj.(type) {
	case env.Word:
		cmdName := es.Idx.GetWord(item.Index)
		if _, exists := subcommands[cmdName]; exists {
			return cmdName, true
		}
	case env.String:
		// Also support string subcommand names (from command line)
		if _, exists := subcommands[item.Value]; exists {
			return item.Value, true
		}
	}
	return "", false
}

func cliValueStop(obj env.Object, stop string) bool {
	s, ok := obj.(env.String)
	return ok && stop != "" && s.Value == stop
}

// consumeCLIOption is shared by command discovery and parsing. It never validates
// or executes actions. Explicit nargs options return an occurrence collection.
func consumeCLIOption(args []env.Object, start int, spec *ArgSpec, stop string) ([]env.Object, int, error) {
	min, max := 1, 1
	if spec.HasNargs {
		min, max = spec.MinValues, spec.MaxValues
	}
	i := start + 1
	values := []env.Object{}
	for i < len(args) && (max < 0 || len(values) < max) {
		if spec.HasNargs {
			if max < 0 && cliValueStop(args[i], stop) {
				i++
				break
			}
			if isFlag(args[i]) {
				// Negative numbers are values, not option boundaries.
				s, ok := args[i].(env.String)
				if !ok {
					break
				}
				if _, err := strconv.ParseFloat(s.Value, 64); err != nil {
					break
				}
			}
		}
		values = append(values, args[i])
		i++
	}
	if len(values) < min {
		return values, i, fmt.Errorf("requires at least %d value(s)", min)
	}
	return values, i, nil
}

// CLI_ParseArgs parses command line arguments (as Rye values) according to the spec
func CLI_ParseArgs(es *env.ProgramState, args env.Block, spec *CLISpec) (*ParsedArgs, map[string]env.Object) {
	result := &ParsedArgs{
		Values:      make(map[string]env.Object),
		CommandPath: make([]string, 0),
		Positional:  make([]env.Object, 0),
	}
	errors := make(map[string]env.Object)
	supplied := make(map[string]bool)
	rules := []cliRules{spec.Rules}

	// Initialize defaults for global args
	for _, argSpec := range spec.GlobalArgs {
		if !argSpec.IsPositional {
			if argSpec.IsList || argSpec.IsGroups || argSpec.HasNargs {
				result.Values[argSpec.Name] = *env.NewList(make([]any, 0))
			} else {
				result.Values[argSpec.Name] = argSpec.Default
			}
		}
	}

	// Convert args to a slice for easier manipulation
	argsSer := args.Series
	argsSer.Reset()
	argsList := make([]env.Object, 0)
	for argsSer.Pos() < argsSer.Len() {
		argsList = append(argsList, argsSer.Pop())
	}

	// Track active specs and current subcommands
	activeSpecs := append([]ArgSpec(nil), spec.GlobalArgs...)
	currentSubcommands := spec.Subcommands
	requiresCommand := spec.RequiresCommand

	// Process args, looking for subcommands at each level
	i := 0
	for i < len(argsList) && len(currentSubcommands) > 0 {
		obj := argsList[i]
		if cliValueStop(obj, spec.ValueStop) {
			i++
			continue
		}

		// Skip flags and their values
		if isFlag(obj) {
			flagSpec := findFlagSpec(activeSpecs, obj, es.Idx)
			if flagSpec == nil {
				errors[getFlagName(obj, es.Idx)] = *env.NewString("unknown flag before command")
				return result, errors
			}
			if !flagSpec.IsFlag {
				_, next, err := consumeCLIOption(argsList, i, flagSpec, spec.ValueStop)
				if err != nil {
					errors[flagSpec.Name] = *env.NewString(err.Error())
					return result, errors
				}
				i = next
			} else {
				i++ // Skip just the flag
			}
			continue
		}

		// Check if this is a subcommand
		if cmdName, ok := isSubcommandWord(obj, currentSubcommands, es); ok {
			result.CommandPath = append(result.CommandPath, cmdName)
			subCmd := currentSubcommands[cmdName]
			rules = append(rules, subCmd.Rules)

			// Merge subcommand args with active specs
			activeSpecs = append(activeSpecs, subCmd.Args...)

			// Initialize subcommand defaults
			for _, argSpec := range subCmd.Args {
				if !argSpec.IsPositional {
					if argSpec.IsList || argSpec.IsGroups || argSpec.HasNargs {
						result.Values[argSpec.Name] = *env.NewList(make([]any, 0))
					} else {
						result.Values[argSpec.Name] = argSpec.Default
					}
				}
			}

			// Move to nested subcommands
			currentSubcommands = subCmd.Subcommands
			requiresCommand = subCmd.RequiresCommand

			// Remove this subcommand from args
			argsList = append(argsList[:i], argsList[i+1:]...)
			// Don't increment i - we removed an element
		} else {
			errors["command"] = *env.NewString(fmt.Sprintf("unknown command %s", obj.Print(*es.Idx)))
			return result, errors
		}
	}
	if requiresCommand {
		path := strings.Join(result.CommandPath, " ")
		message := "command required"
		if path != "" {
			message = "command required after " + path
		}
		errors["command"] = *env.NewString(message)
	}

	// Set the full command path
	if len(result.CommandPath) > 0 {
		result.Command = strings.Join(result.CommandPath, " ")
	}

	// Second pass: parse remaining arguments
	positionalIndex := 0
	for i := 0; i < len(argsList); i++ {
		obj := argsList[i]
		if cliValueStop(obj, spec.ValueStop) {
			continue
		}

		if isFlag(obj) {
			// Find matching spec
			flagSpec := findFlagSpec(activeSpecs, obj, es.Idx)
			if flagSpec == nil {
				flagName := getFlagName(obj, es.Idx)
				errors[flagName] = *env.NewString("unknown flag")
				continue
			}

			supplied[flagSpec.Name] = true
			if flagSpec.IsFlag {
				value := *env.NewBoolean(true)
				if err := validateWithCheck(es, value, flagSpec); err != nil {
					errors[flagSpec.Name] = *env.NewString(err.Error())
					continue
				}
				result.Values[flagSpec.Name] = value
				if flagSpec.DoBlock != nil {
					result.actions = append(result.actions, cliAction{*flagSpec.DoBlock, value})
				}
			} else {
				raw, next, err := consumeCLIOption(argsList, i, flagSpec, spec.ValueStop)
				i = next - 1
				if err != nil {
					errors[flagSpec.Name] = *env.NewString(err.Error())
					continue
				}
				values := make([]any, 0, len(raw))
				for _, value := range raw {
					var converted env.Object
					converted, err = coerceToType(value, flagSpec.ValueType, es)
					if err == nil {
						err = validateWithCheck(es, converted, flagSpec)
					}
					if err != nil {
						break
					}
					values = append(values, converted)
				}
				if err != nil {
					errors[flagSpec.Name] = *env.NewString(err.Error())
					continue
				}
				var occurrence env.Object = *env.NewList(values)
				if !flagSpec.HasNargs && !flagSpec.IsGroups {
					occurrence = values[0].(env.Object)
				}
				if flagSpec.DoBlock != nil {
					result.actions = append(result.actions, cliAction{*flagSpec.DoBlock, occurrence})
				}
				if flagSpec.IsGroups {
					appendToListCli(result.Values, flagSpec.Name, occurrence)
				} else if flagSpec.IsList {
					for _, v := range values {
						appendToListCli(result.Values, flagSpec.Name, v.(env.Object))
					}
				} else {
					result.Values[flagSpec.Name] = occurrence
				}
			}
		} else {
			// Positional argument
			posSpecs := findAllPositionalSpecsCli(activeSpecs)
			if positionalIndex < len(posSpecs) || (len(posSpecs) > 0 && posSpecs[len(posSpecs)-1].IsMany) {
				var posSpec *ArgSpec
				if positionalIndex < len(posSpecs) {
					posSpec = posSpecs[positionalIndex]
				} else if len(posSpecs) > 0 && posSpecs[len(posSpecs)-1].IsMany {
					posSpec = posSpecs[len(posSpecs)-1]
				}

				if posSpec != nil {
					coerced, err := coerceToType(obj, posSpec.ValueType, es)
					if err != nil {
						errors[posSpec.Name] = *env.NewString(err.Error())
					} else {
						// Run check block if present
						if err := validateWithCheck(es, coerced, posSpec); err != nil {
							errors[posSpec.Name] = *env.NewString(err.Error())
						} else {
							result.Positional = append(result.Positional, coerced)
						}
					}

					if !posSpec.IsMany {
						positionalIndex++
					}
				}
			} else {
				// Never silently discard arguments outside the declared positional schema.
				errors[fmt.Sprintf("argument[%d]", i+1)] = *env.NewString(fmt.Sprintf("unexpected positional argument %s", obj.Print(*es.Idx)))
			}
		}
	}

	// Validate required arguments
	for _, argSpec := range activeSpecs {
		if argSpec.IsRequired && !argSpec.IsPositional {
			val, exists := result.Values[argSpec.Name]
			if !exists || isDefaultOrEmpty(val, argSpec.Default) {
				errors[argSpec.Name] = *env.NewString("required")
			}
		}
	}

	// Store positional args in result
	posSpecs := findAllPositionalSpecsCli(activeSpecs)
	for idx, posSpec := range posSpecs {
		if posSpec.IsMany {
			// Collect all remaining positional args from index onwards
			listData := make([]any, 0)
			for j := idx; j < len(result.Positional); j++ {
				listData = append(listData, result.Positional[j])
			}
			result.Values[posSpec.Name] = *env.NewList(listData)

			// Check required
			if posSpec.IsRequired && len(listData) == 0 {
				errors[posSpec.Name] = *env.NewString("required")
			}
		} else {
			if idx < len(result.Positional) {
				result.Values[posSpec.Name] = result.Positional[idx]
			} else if posSpec.IsRequired {
				errors[posSpec.Name] = *env.NewString("required")
			} else {
				result.Values[posSpec.Name] = posSpec.Default
			}
		}
	}

	if len(errors) > 0 {
		return result, errors
	}

	if validationErrors := validateCLIResult(es, result, rules, supplied); len(validationErrors) > 0 {
		return result, validationErrors
	}
	return result, nil
}

// Helper functions

func findAllPositionalSpecsCli(specs []ArgSpec) []*ArgSpec {
	result := make([]*ArgSpec, 0)
	for i := range specs {
		if specs[i].IsPositional {
			result = append(result, &specs[i])
		}
	}
	return result
}

func appendToListCli(values map[string]env.Object, name string, value env.Object) {
	if existing, ok := values[name]; ok {
		if list, ok := existing.(*env.List); ok {
			list.Data = append(list.Data, value)
		} else if list, ok := existing.(env.List); ok {
			list.Data = append(list.Data, value)
			values[name] = list
		}
	} else {
		values[name] = *env.NewList([]any{value})
	}
}

func isDefaultOrEmpty(val env.Object, defaultVal env.Object) bool {
	switch v := val.(type) {
	case env.String:
		if def, ok := defaultVal.(env.String); ok {
			return v.Value == def.Value
		}
		if def, ok := defaultVal.(*env.String); ok {
			return v.Value == def.Value
		}
		return v.Value == ""
	case *env.String:
		if def, ok := defaultVal.(env.String); ok {
			return v.Value == def.Value
		}
		if def, ok := defaultVal.(*env.String); ok {
			return v.Value == def.Value
		}
		return v.Value == ""
	case env.List:
		return len(v.Data) == 0
	case env.Void, *env.Void:
		return true
	}
	return false
}

// generateHelpText generates help text from a CLI specification
func generateHelpText(es *env.ProgramState, spec *CLISpec, cmdPath []string) string {
	var sb strings.Builder

	// Program name and description
	programName := spec.ProgramName
	if programName == "" {
		programName = "program"
	}

	// If we have a command path, we're generating help for a subcommand
	if len(cmdPath) > 0 {
		programName = programName + " " + strings.Join(cmdPath, " ")
	}

	sb.WriteString(fmt.Sprintf("Usage: %s [options]", programName))

	// Get the relevant subcommand spec if we have a path
	var activeSubcommands map[string]*SubcommandSpec
	activeArgs := append([]ArgSpec(nil), spec.GlobalArgs...)
	activeRules := []cliRules{spec.Rules}
	requiresCommand := spec.RequiresCommand

	if len(cmdPath) > 0 {
		// Navigate to the subcommand
		currentSubs := spec.Subcommands
		var currentSpec *SubcommandSpec
		for _, cmd := range cmdPath {
			if sub, exists := currentSubs[cmd]; exists {
				currentSpec = sub
				activeArgs = append(activeArgs, sub.Args...)
				activeRules = append(activeRules, sub.Rules)
				currentSubs = sub.Subcommands
			}
		}
		if currentSpec != nil {
			activeSubcommands = currentSpec.Subcommands
			requiresCommand = currentSpec.RequiresCommand
		}
	} else {
		activeSubcommands = spec.Subcommands
	}

	// Add subcommand indicator if there are subcommands
	if len(activeSubcommands) > 0 {
		if requiresCommand {
			sb.WriteString(" <command>")
		} else {
			sb.WriteString(" [command]")
		}
	}

	// Add positional args indicator
	posSpecs := findAllPositionalSpecsCli(activeArgs)
	for _, pos := range posSpecs {
		name := strings.TrimPrefix(pos.Name, "_")
		if name == "" {
			name = "arg"
		}
		if pos.IsMany {
			sb.WriteString(fmt.Sprintf(" [%s...]", name))
		} else if pos.IsRequired {
			sb.WriteString(fmt.Sprintf(" <%s>", name))
		} else {
			sb.WriteString(fmt.Sprintf(" [%s]", name))
		}
	}

	sb.WriteString("\n")

	// Program description
	if spec.ProgramDoc != "" && len(cmdPath) == 0 {
		sb.WriteString(fmt.Sprintf("\n%s\n", spec.ProgramDoc))
	}

	// Options section
	flagSpecs := make([]ArgSpec, 0)
	for _, arg := range activeArgs {
		if !arg.IsPositional {
			flagSpecs = append(flagSpecs, arg)
		}
	}

	if len(flagSpecs) > 0 {
		sb.WriteString("\nOptions:\n")
		for _, arg := range flagSpecs {
			var flagStr string
			if arg.ShortFlag != "" && arg.LongFlag != "" {
				flagStr = fmt.Sprintf("  -%s, --%s", arg.ShortFlag, arg.LongFlag)
			} else if arg.LongFlag != "" {
				flagStr = fmt.Sprintf("      --%s", arg.LongFlag)
			} else {
				flagStr = fmt.Sprintf("  -%s", arg.ShortFlag)
			}

			// Add value placeholder for non-flags
			if !arg.IsFlag {
				typeName := strings.ToUpper(arg.ValueType)
				if typeName == "ANY" {
					typeName = "VALUE"
				}
				placeholder := typeName
				if arg.HasNargs {
					if arg.MaxValues < 0 {
						placeholder = "[" + typeName + " ...]"
						if arg.MinValues > 0 {
							placeholder = typeName + " " + placeholder
						}
					} else {
						placeholder = strings.TrimSpace(strings.Repeat(typeName+" ", arg.MaxValues))
					}
				}
				flagStr = fmt.Sprintf("%s %s", flagStr, placeholder)
			}

			// Always separate long signatures from their descriptions.
			flagStr += "  "
			for len(flagStr) < 28 {
				flagStr += " "
			}

			// Add doc and required/default info
			doc := arg.Doc
			if arg.IsRequired {
				if doc != "" {
					doc += " (required)"
				} else {
					doc = "(required)"
				}
			} else if !arg.IsFlag {
				switch def := arg.Default.(type) {
				case env.String:
					if def.Value != "" {
						if doc != "" {
							doc += fmt.Sprintf(" (default: %q)", def.Value)
						} else {
							doc = fmt.Sprintf("(default: %q)", def.Value)
						}
					}
				case *env.String:
					if def.Value != "" {
						if doc != "" {
							doc += fmt.Sprintf(" (default: %q)", def.Value)
						} else {
							doc = fmt.Sprintf("(default: %q)", def.Value)
						}
					}
				case env.Integer:
					if doc != "" {
						doc += fmt.Sprintf(" (default: %d)", def.Value)
					} else {
						doc = fmt.Sprintf("(default: %d)", def.Value)
					}
				case *env.Integer:
					if doc != "" {
						doc += fmt.Sprintf(" (default: %d)", def.Value)
					} else {
						doc = fmt.Sprintf("(default: %d)", def.Value)
					}
				}
			}

			sb.WriteString(fmt.Sprintf("%s%s\n", flagStr, doc))
		}
	}

	// Subcommands section
	if len(activeSubcommands) > 0 {
		sb.WriteString("\nCommands:\n")
		for name, sub := range activeSubcommands {
			cmdStr := fmt.Sprintf("  %s", name)
			for len(cmdStr) < 20 {
				cmdStr += " "
			}
			sb.WriteString(fmt.Sprintf("%s%s\n", cmdStr, sub.Doc))
		}
		sb.WriteString(fmt.Sprintf("\nRun '%s <command> --help' for more information on a command.\n", programName))
	}

	for _, rules := range activeRules {
		for _, group := range rules.exclusive {
			labels := make([]string, 0, len(group))
			for _, name := range group {
				for _, arg := range activeArgs {
					if arg.Name == name && !arg.IsPositional {
						label := "--" + arg.LongFlag
						if arg.LongFlag == "" {
							label = "-" + arg.ShortFlag
						}
						labels = append(labels, label)
						break
					}
				}
			}
			fmt.Fprintf(&sb, "\nMutually exclusive: %s\n", strings.Join(labels, ", "))
		}
	}
	if spec.ValueStop != "" {
		fmt.Fprintf(&sb, "\nUse %q to end an option's value list before the command.\n", spec.ValueStop)
	}
	return sb.String()
}

// formatParseErrors formats error dict into user-friendly messages
func formatParseErrors(errors map[string]env.Object) string {
	var sb strings.Builder

	for name, errObj := range errors {
		var errStr string
		if s, ok := errObj.(env.String); ok {
			errStr = s.Value
		} else if s, ok := errObj.(*env.String); ok {
			errStr = s.Value
		} else {
			errStr = errObj.Print(env.Idxs{})
		}

		// Format the flag name nicely
		flagName := name
		if name != "command" && !strings.HasPrefix(name, "validation[") && !strings.HasPrefix(name, "argument[") && !strings.HasPrefix(name, "-") && !strings.HasPrefix(name, "_") {
			flagName = "--" + name
		}

		sb.WriteString(fmt.Sprintf("Error: %s %s\n", flagName, errStr))
	}

	return strings.TrimSuffix(sb.String(), "\n")
}

// BuiParseArgs is the main builtin function for parse-args
func BuiParseArgs(es *env.ProgramState, args env.Object, specBlock env.Object) env.Object {
	argsBlock, ok := args.(env.Block)
	if !ok {
		es.FailureFlag = true
		return evaldo.MakeArgError(es, 1, []env.Type{env.BlockType}, "parse-args")
	}

	spec, ok := specBlock.(env.Block)
	if !ok {
		es.FailureFlag = true
		return evaldo.MakeArgError(es, 2, []env.Type{env.BlockType}, "parse-args")
	}

	// Parse the specification
	cliSpec, err := CLI_ParseSpec(es, spec)
	if err != nil {
		es.FailureFlag = true
		return env.NewError2(400, "spec error: "+err.Error())
	}

	if cliSpec.RequiresArgs && argsBlock.Series.Len() == 0 {
		es.FailureFlag = true
		return env.NewError2(400, "spec error: requires args but none given")
	}

	// Parse the arguments
	result, parseErrs := CLI_ParseArgs(es, argsBlock, cliSpec)
	if parseErrs != nil {
		es.FailureFlag = true
		return env.NewError4(400, "argument parsing error", nil, parseErrs)
	}

	// Run actions only after the entire command line has passed validation.
	// Preserve the caller's context and inject the validated occurrence value.
	for _, action := range result.actions {
		ser := es.Ser
		es.Ser = action.block.Series
		es.Ser.Reset()
		evaldo.EvalBlockInj(es, action.value, true)
		es.Ser = ser
		if es.ErrorFlag || es.FailureFlag || es.ReturnFlag {
			return es.Res
		}
	}

	// Convert result to Dict
	resultData := make(map[string]any)
	for k, v := range result.Values {
		resultData[k] = v
	}

	// Add command if subcommand was used
	if result.Command != "" {
		resultData["command"] = *env.NewString(result.Command)
	}

	// Add command-path as a list
	if len(result.CommandPath) > 0 {
		pathList := make([]any, len(result.CommandPath))
		for i, cmd := range result.CommandPath {
			pathList[i] = *env.NewString(cmd)
		}
		resultData["command-path"] = *env.NewList(pathList)
	}

	return *env.NewDict(resultData)
}

// BuiParseArgsFull parses arguments and on failure prints both the parse errors
// and the generated help text. It returns the parsed Dict on success and the
// help text on failure.
func BuiParseArgsFull(es *env.ProgramState, args env.Object, specBlock env.Object) env.Object {
	spec, ok := specBlock.(env.Block)
	if !ok {
		es.FailureFlag = true
		return evaldo.MakeArgError(es, 2, []env.Type{env.BlockType}, "parse-args\\full")
	}

	result := BuiParseArgs(es, args, specBlock)
	if !es.FailureFlag && result.Type() != env.ErrorType {
		return result
	}

	// Propagate failures coming from action blocks; those are runtime errors,
	// not argument parsing or specification errors.
	if es.ReturnFlag || es.ErrorFlag {
		return result
	}
	if errObj, ok := result.(*env.Error); ok && errObj.Values == nil && !strings.HasPrefix(errObj.Message, "spec error: ") {
		return result
	}

	es.FailureFlag = false

	switch errObj := result.(type) {
	case *env.Error:
		if errObj.Values != nil {
			fmt.Println(formatParseErrors(errObj.Values))
		} else if errObj.Message != "" {
			fmt.Println(errObj.Message)
		}
	default:
		fmt.Println(result.Print(*es.Idx))
	}

	cliSpec, err := CLI_ParseSpec(es, spec)
	if err != nil {
		fmt.Println("spec error: " + err.Error())
		es.ReturnFlag = true
		return *env.NewString("")
	}
	helpText := generateHelpText(es, cliSpec, nil)
	if helpText != "" {
		fmt.Println(helpText)
	}
	es.ReturnFlag = true
	return *env.NewString(helpText)
}

func ryeItselfArgsForCLI(ps *env.ProgramState) env.Object {
	return ps.CommandLineArgsBlock()
}

var Builtins_cli = map[string]*env.Builtin{

	//
	// ##### CLI Argument Parsing dialect ##### "CLI argument parsing dialect for Rye"
	//
	// The parse-args function takes a block of Rye values (from parsed command line)
	// and a specification block, returning a dictionary with parsed values.
	//
	// Args can be:
	// - Flagwords: -v, --verbose, -v|verbose (from Rye code)
	// - Strings: "--verbose", "-o" (from command line via rye .Args?)
	// - Integers: 123
	// - Words: unquoted-word
	// - etc.
	//
	// ## Basic Flag and Option Tests
	// equal { parse-args { --verbose } { -v|verbose flag } -> "verbose" } true
	// equal { parse-args { -v } { -v|verbose flag } -> "verbose" } true
	// equal { parse-args { --output "file.txt" } { -o|output string required } -> "output" } "file.txt"
	// equal { parse-args { -o "file.txt" } { -o|output string required } -> "output" } "file.txt"
	// equal { parse-args { --count 5 } { -n|count integer optional 1 } -> "count" } 5
	// equal { parse-args { } { -n|count integer optional 3 } -> "count" } 3
	// equal { parse-args { "file1.txt" "file2.txt" } { _files string many } -> "_files" |length? } 2
	// error { parse-args { } { -o|output string required } }
	//
	// ## Type Coercion Tests
	// equal { parse-args { --port "8080" } { -p|port integer } -> "port" } 8080
	// equal { parse-args { --rate "3.14" } { -r|rate decimal } -> "rate" } 3.14
	// equal { parse-args { --enabled "true" } { -e|enabled boolean } -> "enabled" } true
	// equal { parse-args { --disabled "false" } { -d|disabled boolean } -> "disabled" } false
	//
	// ## List/Repeated Options Tests
	// equal { parse-args { -I "/usr/include" -I "/opt/include" } { -I|include string list } -> "include" |length? } 2
	// equal { parse-args { --exclude "*.tmp" --exclude "*.log" } { -x|exclude string list } -> "exclude" |length? } 2
	//
	// ## Positional Arguments Tests
	// equal { parse-args { "input.txt" } { _input string required } -> "_input" } "input.txt"
	// equal { parse-args { "input.txt" "output.txt" } { _input string required _output string required } -> "_output" } "output.txt"
	// equal { parse-args { } { _input string optional "default.txt" } -> "_input" } "default.txt"
	// equal { parse-args { "a" "b" "c" } { _first string required _rest string many } -> "_rest" |length? } 2
	//
	// ## Validation (Check Block) Tests
	// equal { parse-args { --count 5 } { -n|count integer check { > 0 } "must be positive" } -> "count" } 5
	// error { parse-args { --count 0 } { -n|count integer check { > 0 } "must be positive" } }
	// error { parse-args { --port 80 } { -p|port integer check { >= 1024 } "privileged port" } }
	// equal { parse-args { --file "test.txt" } { -f|file string check { .ends-with? ".txt" } "must be .txt file" } -> "file" } "test.txt"
	//
	// ## String flag tests (for command line args):
	// equal { parse-args { "--verbose" } { -v|verbose flag } -> "verbose" } true
	// equal { parse-args { "-v" } { -v|verbose flag } -> "verbose" } true
	// equal { parse-args { "-o" "file.txt" } { -o|output string required } -> "output" } "file.txt"
	//
	// ## Simple Subcommand Tests
	// equal { parse-args { init --force } { subcommand { init { -f|force flag } } } -> "command" } "init"
	// equal { parse-args { init --force } { subcommand { init { -f|force flag } } } -> "force" } true
	// equal { parse-args { build -o "dist" } { subcommand { build { -o|output string } } } -> "output" } "dist"
	//
	// ## Complex Subcommand Tests
	// equal { parse-args { --verbose remote add origin "url" } { -v|verbose flag subcommand { remote { subcommand { add { _name string required _url string required } } } } } -> "verbose" } true
	// equal { parse-args { remote add origin "url" } { subcommand { remote { subcommand { add { _name string required _url string required } } } } } -> "command" } "remote add"
	// equal { parse-args { remote add origin "url" } { subcommand { remote { subcommand { add { _name string required _url string required } } } } } -> "_name" } "origin"
	//
	// ## Git-like CLI Example
	// equal { parse-args { --verbose commit -m "message" --amend } {
	//   -v|verbose flag
	//   subcommand {
	//     commit {
	//       -m|message string required doc "Commit message"
	//       -a|amend flag doc "Amend last commit"
	//     }
	//     push {
	//       -f|force flag doc "Force push"
	//       _remote string optional "origin" doc "Remote name"
	//     }
	//   }
	// } -> "message" } "message"
	//
	// ## Docker-like CLI Example
	// equal { parse-args { run --detach --port "8080:80" nginx } {
	//   subcommand {
	//     run {
	//       -d|detach flag doc "Run in background"
	//       -p|port string list doc "Port mapping"
	//       _image string required doc "Container image"
	//       _command string many doc "Command to run"
	//     }
	//     build {
	//       -t|tag string doc "Tag for image"
	//       _path string optional "." doc "Build context"
	//     }
	//   }
	// } -> "image" } "nginx"
	//
	// ## Help Generation Tests
	// equal { generate-help { -v|verbose flag doc "Enable verbose output" } |type? } 'string
	// equal { generate-help { subcommand { test { doc "Run tests" } } } |.contains? "test" } true
	//
	// Args:
	// * args: Block of Rye values representing command line arguments
	// * spec: Block containing argument specifications
	// Returns:
	// * Dict with parsed argument values or error if parsing fails
	"parse-args": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Parses command line arguments according to a specification block, returning a dictionary with the parsed values.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return BuiParseArgs(es, arg0, arg1)
		},
	},

	// Tests:
	// equal { parse-args\ctx { --verbose } { -v|verbose flag } -> 'verbose } true
	// equal { parse-args\ctx { -o "out.txt" } { -o|output string required } -> 'output } "out.txt"
	//
	// Args:
	// * args: Block of Rye values representing command line arguments
	// * spec: Block containing argument specifications
	// Returns:
	// * Context with parsed argument values or error if parsing fails
	"parse-args\\ctx": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Parses command line arguments according to a specification block, returning a context for easy field access.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			result := BuiParseArgs(es, arg0, arg1)
			if es.FailureFlag || es.ErrorFlag || es.ReturnFlag {
				return result
			}
			switch dict := result.(type) {
			case env.Dict:
				// Convert Dict to Context
				ctx := env.NewEnv(es.Ctx)
				for k, v := range dict.Data {
					idx := es.Idx.IndexWord(k)
					if obj, ok := v.(env.Object); ok {
						ctx.Set(idx, obj)
					} else {
						ctx.Set(idx, env.ToRyeValue(v))
					}
				}
				return ctx
			default:
				return result
			}
		},
	},

	// Tests:
	// equal { parse-args\full { -v } { -v|verbose flag } -> "verbose" } true
	// Args:
	// * args: Block of Rye values representing command line arguments
	// * spec: Block containing argument specifications
	// Returns:
	// * Dict with parsed values on success, or generated help text on failure
	"parse-args\\full": {
		Effect: env.EffOutput,
		Argsn:  2,
		Doc:    "Parses command line arguments and on failure prints parse errors plus generated help, returning the parsed Dict or help text.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return BuiParseArgsFull(es, arg0, arg1)
		},
	},

	// Tests:
	// ; rye-runtime//Parse-args\full reads the process arguments directly.
	// Args:
	// * rye-runtime: Native rye-runtime object passed via dot dispatch.
	// * spec: Block containing argument specifications
	// Returns:
	// * Dict with parsed values on success, or generated help text on failure
	"rye-runtime//Parse-args\\full": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Parses process arguments using a CLI specification, printing parse errors and generated help on failure. Equivalent to rye .Args? |parse-args spec with automatic error/help output.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			return BuiParseArgsFull(es, ryeItselfArgsForCLI(es), arg1)
		},
	},

	// Tests:
	// ; Basic help generation
	// equal { generate-help { -v|verbose flag doc "Enable verbose output" } |type? } 'string
	//
	// Args:
	// * spec: Block containing argument specifications
	// Returns:
	// * String containing formatted help text
	"generate-help": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Generates help text from a CLI specification block.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			spec, ok := arg0.(env.Block)
			if !ok {
				es.FailureFlag = true
				return evaldo.MakeArgError(es, 1, []env.Type{env.BlockType}, "generate-help")
			}

			cliSpec, err := CLI_ParseSpec(es, spec)
			if err != nil {
				es.FailureFlag = true
				return env.NewError2(400, "spec error: "+err.Error())
			}

			helpText := generateHelpText(es, cliSpec, nil)
			return *env.NewString(helpText)
		},
	},

	// Tests:
	// ; Help for specific subcommand
	// equal { generate-help\command { subcommand { init { -f|force flag } } } "init" |type? } 'string
	//
	// Args:
	// * spec: Block containing argument specifications
	// * command: String with command path (e.g., "remote add")
	// Returns:
	// * String containing formatted help text for the subcommand
	"generate-help\\command": {
		Effect: env.EffNone,
		Argsn:  2,
		Doc:    "Generates help text for a specific subcommand.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			spec, ok := arg0.(env.Block)
			if !ok {
				es.FailureFlag = true
				return evaldo.MakeArgError(es, 1, []env.Type{env.BlockType}, "generate-help\\command")
			}

			cmdPath := make([]string, 0)
			switch cmd := arg1.(type) {
			case env.String:
				if cmd.Value != "" {
					cmdPath = strings.Split(cmd.Value, " ")
				}
			case env.Block:
				ser := cmd.Series
				ser.Reset()
				for ser.Pos() < ser.Len() {
					obj := ser.Pop()
					if s, ok := obj.(env.String); ok {
						cmdPath = append(cmdPath, s.Value)
					} else if w, ok := obj.(env.Word); ok {
						cmdPath = append(cmdPath, es.Idx.GetWord(w.Index))
					}
				}
			default:
				es.FailureFlag = true
				return evaldo.MakeArgError(es, 2, []env.Type{env.StringType, env.BlockType}, "generate-help\\command")
			}

			cliSpec, err := CLI_ParseSpec(es, spec)
			if err != nil {
				es.FailureFlag = true
				return env.NewError2(400, "spec error: "+err.Error())
			}

			helpText := generateHelpText(es, cliSpec, cmdPath)
			return *env.NewString(helpText)
		},
	},

	// Tests:
	// equal { format-parse-errors dict { "output" "required" } |type? } 'string
	//
	// Args:
	// * errors: Dict with error information (from failed parse-args)
	// Returns:
	// * String with formatted error messages
	"format-parse-errors": {
		Effect: env.EffNone,
		Argsn:  1,
		Doc:    "Formats parse errors into human-readable messages.",
		Fn: func(es *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch errObj := arg0.(type) {
			case env.Dict:
				errors := make(map[string]env.Object)
				for k, v := range errObj.Data {
					if obj, ok := v.(env.Object); ok {
						errors[k] = obj
					}
				}
				return *env.NewString(formatParseErrors(errors))
			case *env.Error:
				// Extract details from error if it has them
				if errObj.Values != nil {
					return *env.NewString(formatParseErrors(errObj.Values))
				}
				return *env.NewString(errObj.Message)
			default:
				es.FailureFlag = true
				return evaldo.MakeArgError(es, 1, []env.Type{env.DictType}, "format-parse-errors")
			}
		},
	},
}
