package evaldo

import (
	"fmt"
	"os"
	"strings"

	"github.com/refaktor/rye/env"
	"golang.org/x/term"
)

func stdoutHasColor() bool {
	info, err := os.Stdout.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0 && os.Getenv("NO_COLOR") == "" && os.Getenv("TERM") != "dumb" && term.IsTerminal(int(os.Stdout.Fd()))
}

var printColors = map[string]string{
	"black": "30", "red": "31", "green": "32", "yellow": "33",
	"blue": "34", "magenta": "35", "cyan": "36", "white": "37", "default": "39",
}

func terminalText(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' || r >= ' ' && !(r >= 0x7f && r <= 0x9f) {
			return r
		}
		return -1
	}, s)
}

func printRich(ps *env.ProgramState, value, _, _, _, _ env.Object) env.Object {
	s, ok := value.(env.String)
	if !ok {
		return MakeArgError(ps, 1, []env.Type{env.StringType}, "print\\rich")
	}
	fmt.Println(renderRichMarkdown(s.Value, stdoutHasColor()))
	return value
}

func printColor(ps *env.ProgramState, value, color, _, _, _ env.Object) env.Object {
	word, ok := color.(env.Word)
	if !ok {
		return MakeArgError(ps, 2, []env.Type{env.WordType}, "print\\color")
	}
	name := ps.Idx.GetWord(word.Index)
	code, ok := printColors[name]
	if !ok {
		return MakeBuiltinError(ps, "Unknown color: "+name, "print\\color")
	}
	var text string
	if s, ok := value.(env.String); ok {
		text = terminalText(s.Value)
	} else {
		text = terminalText(value.Print(*ps.Idx))
	}
	if stdoutHasColor() {
		fmt.Printf("\x1b[%sm%s\x1b[0m\n", code, text)
	} else {
		fmt.Println(text)
	}
	return value
}
