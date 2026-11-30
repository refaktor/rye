//go:build !no_cli

package batteries

import (
	"fmt"
	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
	"strings"
)

type cliValidation struct {
	block   env.Block
	message string
}
type cliRules struct {
	exclusive  [][]string
	validators []cliValidation
}

func parseCLIRule(es *env.ProgramState, ser *env.TSeries, keyword string, rules *cliRules) error {
	if ser.Pos() >= ser.Len() {
		return fmt.Errorf("%s requires a block", keyword)
	}
	block, ok := ser.Pop().(env.Block)
	if !ok {
		return fmt.Errorf("%s requires a block", keyword)
	}
	if keyword == "validate" {
		rule := cliValidation{block: block, message: "command line validation failed"}
		if text, ok := ser.Peek().(env.String); ok {
			rule.message = text.Value
			ser.Pop()
		}
		rules.validators = append(rules.validators, rule)
		return nil
	}
	names := []string{}
	seen := map[string]bool{}
	bs := block.Series
	bs.Reset()
	for bs.Pos() < bs.Len() {
		word, ok := bs.Pop().(env.Tagword)
		if !ok {
			return fmt.Errorf("exclusive expects quoted option names")
		}
		name := es.Idx.GetWord(word.Index)
		if seen[name] {
			return fmt.Errorf("duplicate exclusive option %s", name)
		}
		seen[name] = true
		names = append(names, name)
	}
	if len(names) < 2 {
		return fmt.Errorf("exclusive requires at least two option names")
	}
	rules.exclusive = append(rules.exclusive, names)
	return nil
}

func checkCLIRuleNames(rules cliRules, args []ArgSpec, subs map[string]*SubcommandSpec) error {
	names := map[string]bool{}
	for _, arg := range args {
		if !arg.IsPositional {
			names[arg.Name] = true
		}
	}
	for _, group := range rules.exclusive {
		for _, name := range group {
			if !names[name] {
				return fmt.Errorf("exclusive references unknown option %s", name)
			}
		}
	}
	for _, sub := range subs {
		active := append(append([]ArgSpec(nil), args...), sub.Args...)
		if err := checkCLIRuleNames(sub.Rules, active, sub.Subcommands); err != nil {
			return err
		}
	}
	return nil
}

func validateCLIResult(es *env.ProgramState, result *ParsedArgs, rules []cliRules, supplied map[string]bool) map[string]env.Object {
	errors := map[string]env.Object{}
	for _, scope := range rules {
		for _, group := range scope.exclusive {
			present := []string{}
			for _, name := range group {
				if supplied[name] {
					present = append(present, name)
				}
			}
			if len(present) > 1 {
				errors[fmt.Sprintf("validation[%d]", len(errors)+1)] = *env.NewString("mutually exclusive options: " + strings.Join(present, ", "))
			}
		}
	}
	if len(errors) > 0 {
		return errors
	}
	data := map[string]any{}
	for k, v := range result.Values {
		data[k] = v
	}
	if result.Command != "" {
		data["command"] = *env.NewString(result.Command)
		path := []any{}
		for _, name := range result.CommandPath {
			path = append(path, *env.NewString(name))
		}
		data["command-path"] = *env.NewList(path)
	}
	value := *env.NewDict(data)
	for _, scope := range rules {
		for _, rule := range scope.validators {
			ser := es.Ser
			oldError, oldFailure, oldReturn := es.ErrorFlag, es.FailureFlag, es.ReturnFlag
			es.Ser = rule.block.Series
			es.Ser.Reset()
			evaldo.EvalBlockInj(es, value, true)
			valid := false
			if !es.ErrorFlag && !es.FailureFlag && !es.ReturnFlag {
				switch v := es.Res.(type) {
				case env.Boolean:
					valid = v.Value
				case env.Integer:
					valid = v.Value > 0
				}
			}
			es.Ser = ser
			es.ErrorFlag, es.FailureFlag, es.ReturnFlag = oldError, oldFailure, oldReturn
			if !valid {
				errors[fmt.Sprintf("validation[%d]", len(errors)+1)] = *env.NewString(rule.message)
			}
		}
	}
	return errors
}
