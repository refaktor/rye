package env

import (
	"flag"
	"os"
)

func cloneProcessArgs(args []string) []string {
	if args == nil {
		return nil
	}
	return append(make([]string, 0, len(args)), args...)
}

// CommandLineArgs returns application arguments without converting their contents.
// Hosts can provide ProcessArgs explicitly (a non-nil empty slice means no args).
// The runner's flag parser leaves the script and its arguments in flag.Args().
func (ps *ProgramState) CommandLineArgs() []string {
	if ps.ProcessArgs != nil {
		return ps.ProcessArgs
	}
	if ps.Embedded {
		if len(os.Args) > 1 {
			return os.Args[1:]
		}
		return nil
	}
	if flag.Parsed() {
		args := flag.Args()
		// Hosts/tests may replace os.Args after flag.Parse; only use a
		// parsed suffix that still belongs to the current invocation.
		if len(args) > 0 && len(args) < len(os.Args) {
			start := len(os.Args) - len(args)
			matches := true
			for i, arg := range args {
				if os.Args[start+i] != arg {
					matches = false
					break
				}
			}
			if matches {
				return args[1:]
			}
		}
	}
	// Compatibility for hosts that have not invoked the runner's flag parser.
	if len(os.Args) > 2 {
		return os.Args[2:]
	}
	return nil
}

// CommandLineArgsBlock preserves empty strings, whitespace and numeric spelling.
func (ps *ProgramState) CommandLineArgsBlock() Block {
	args := ps.CommandLineArgs()
	values := make([]Object, len(args))
	for i, arg := range args {
		values[i] = *NewString(arg)
	}
	return *NewBlock(*NewTSeries(values))
}
