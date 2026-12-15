//go:build !b_norepl && !wasm && !js

package batteries

import (
	"fmt"

	"github.com/refaktor/rye/console"
	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
)

func enterConsole(ps *env.ProgramState, name env.String, initial ...env.Object) env.Object {
	ser := ps.Ser

	fmt.Println("Welcome to console: \033[1m" + name.Value + "\033[0m")
	fmt.Println("* use \033[1mlc\033[0m to list current context")
	if len(initial) > 0 {
		fmt.Println("* injected value: \033[1m" + initial[0].Inspect(*ps.Idx) + "\033[0m")
	}
	fmt.Println("-------------------------------------------------------------")
	console.DoRyeRepl(ps, "rye", evaldo.ShowResults, false, "", initial...)
	fmt.Println("-------------------------------------------------------------")

	ps.Ser = ser
	return ps.Res
}

var Builtins_console = map[string]*env.Builtin{

	//
	// ##### Console ##### "Interactive debugging console functions"
	//
	// Example: enter-console "debug"
	// Args:
	// * name: String name for the console session
	// Returns:
	// * the last result from the console session
	"enter-console": {
		Effect: env.EffIO,
		Argsn:  1,
		Doc:    "Stops execution and gives you an interactive Rye console to test code in the current environment.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch name := arg0.(type) {
			case env.String:
				return enterConsole(ps, name)
			default:
				return evaldo.MakeArgError(ps, 1, []env.Type{env.StringType}, "enter-console")
			}
		},
	},

	// Example: value |enter-console\w "debug"
	// Args:
	// * value: Value injected into each line entered in the console
	// * name: String name for the console session
	// Returns:
	// * the last result from the console session
	"enter-console\\w": {
		Effect: env.EffIO,
		Argsn:  2,
		Doc:    "Stops execution and opens an interactive Rye console with a value injected into entered code blocks, so it can be used as the left-side value in expressions.",
		Fn: func(ps *env.ProgramState, arg0 env.Object, arg1 env.Object, arg2 env.Object, arg3 env.Object, arg4 env.Object) env.Object {
			switch name := arg1.(type) {
			case env.String:
				return enterConsole(ps, name, arg0)
			default:
				return evaldo.MakeArgError(ps, 2, []env.Type{env.StringType}, "enter-console\\w")
			}
		},
	},
}
