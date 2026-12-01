package term

import (
	"fmt"
	"io"
	"sort"
	"strings"

	"github.com/mattn/go-runewidth"
	"github.com/refaktor/rye/env"
)

type cardEntry struct {
	name, text string
	value      env.Object
}

// pane 0 holds functions , 1 other values
type contextCard struct {
	title string
	panes [2][]cardEntry
}

func newContextCard(ctx *env.RyeCtx, idx *env.Idxs) contextCard {
	c := contextCard{title: "Context"}
	if ctx.Doc != "" {
		c.title += " — " + tableText(ctx.Doc)
	}
	// iterate over words of a context
	for word, v := range ctx.GetState() {
		name := idx.GetWord(word)
		pane := 0
		desc := ""
		// functions have docstring for description
		switch f := v.(type) {
		case env.Function:
			desc = f.Doc
		case *env.Function:
			desc = f.Doc
		case env.Builtin:
			desc = f.Doc
		case *env.Builtin:
			desc = f.Doc
		// other values we display / dump / probe
		default:
			pane = 1
			if _, ok := v.(*env.RyeCtx); ok {
				desc = "[Context]"
			} else {
				desc = DisplayValueText(v, idx, false)
			}
			if ctx.IsVariable(word) {
				desc = "var: " + desc
			}
		}
		text := name
		if desc != "" {
			text += "  " + desc
		}
		c.panes[pane] = append(c.panes[pane], cardEntry{name, tableText(text), v})
	}
	// sort both panes by name
	for _, p := range c.panes {
		sort.Slice(p, func(i, j int) bool { return p[i].name < p[j].name })
	}
	return c
}

// Positions are stable pane/index pairs even when a resize stacks the panes.
func (c contextCard) lines(cols, active, selected int) ([]string, int) {
	head := [2]string{"Functions", "Values"}
	focus := 0
	lines := []string{fitEntry(c.title, cols)}
	cell := func(p, i int) string {
		if i >= len(c.panes[p]) {
			return ""
		}
		s := c.panes[p][i].text
		if active >= 0 {
			if p == active && i == selected {
				focus = len(lines)
				return "> " + s
			}
			return "  " + s
		}
		return s
	}
	if cols >= 50 {
		left := (cols - 3) / 2
		pair := func(a, b string) {
			a = fitEntry(a, left)
			lines = append(lines, a+strings.Repeat(" ", left-runewidth.StringWidth(a))+" | "+fitEntry(b, cols-left-3))
		}
		pair(head[0], head[1])
		for i := 0; i < max(len(c.panes[0]), len(c.panes[1])); i++ {
			pair(cell(0, i), cell(1, i))
		}
	} else {
		for p, entries := range c.panes {
			if len(entries) == 0 {
				continue
			}
			lines = append(lines, fitEntry(head[p], cols))
			for i := range entries {
				lines = append(lines, fitEntry(cell(p, i), cols))
			}
		}
	}
	return lines, focus
}
func renderContext(w io.Writer, ctx *env.RyeCtx, idx *env.Idxs) {
	c := newContextCard(ctx, idx)
	cols := writerColumns(w)
	if cols <= 0 {
		widest := 8
		for _, entries := range c.panes {
			for _, e := range entries {
				widest = max(widest, runewidth.StringWidth(e.text))
			}
		}
		cols = max(50, 2*widest+3, runewidth.StringWidth(c.title))
	}
	lines, _ := c.lines(cols, -1, 0)
	for _, line := range lines {
		fmt.Fprintln(w, line)
	}
}

// display context interactively , loop for keypresses
func ExploreContext(ctx *env.RyeCtx, idx *env.Idxs) (env.Object, bool) {
	c := newContextCard(ctx, idx)
	p, i := 0, 0
	if len(c.panes[p]) == 0 {
		p = 1
	}
	if len(c.panes[p]) == 0 {
		termPrintln(fitEntry(c.title+" (empty)", max(1, GetTerminalColumns())))
		return ctx, true
	}
	HideCur()
	defer ShowCur()
	previous := 0
	for {
		cols := max(1, GetTerminalColumns())
		lines, focus := c.lines(cols, p, i)
		height := max(1, GetTerminalHeight()-2)
		start := max(0, focus-height+1)
		frame := append([]string(nil), lines[start:min(len(lines), start+height)]...)
		frame = append(frame, fitEntry("↑↓ word  ←→ section  enter=select  esc=cancel", cols))
		if previous > 0 {
			CurUp(previous)
		}
		for j := 0; j < max(previous, len(frame)); j++ {
			ClearLine()
			if j < len(frame) {
				termPrintln(frame[j])
			} else {
				termPrintln("")
			}
		}
		if previous > len(frame) {
			CurUp(previous - len(frame))
		}
		previous = len(frame)
		ascii, key, err := GetChar()
		if err != nil || ascii == 3 || ascii == 27 {
			return ctx, true
		}
		switch {
		case ascii == 13:
			return c.panes[p][i].value, false
		case key == 38:
			i = (i + len(c.panes[p]) - 1) % len(c.panes[p])
		case key == 40:
			i = (i + 1) % len(c.panes[p])
		case key == 37 || key == 39:
			target := 0 // left: functions
			if key == 39 {
				target = 1
			} // right: values
			if len(c.panes[target]) > 0 {
				p = target
				i = min(i, len(c.panes[p])-1)
			}
		}
	}
}
