package term

import (
	"fmt"
	"github.com/mattn/go-runewidth"
	goterm "golang.org/x/term"
	"io"
	"os"
	"sort"
	"strings"
	"unicode"

	"github.com/refaktor/rye/util"

	"github.com/refaktor/rye/env"
)

const (
	// DisplayMaxValueWidth is the longest compact value shown in a table cell.
	// Values longer than this are truncated with an ellipsis.
	DisplayMaxValueWidth = 52

	// displayValueMaxItems keeps nested collections readable: show a few items,
	// then an ellipsis. The same rule is used by tables and by display/explore.
	displayValueMaxItems = 5
)

// DisplayValueText formats a cell or entry in human (Print) or developer
// (Inspect) mode. Collections are summarized so nested blocks, lists and dicts
// stay readable; both static output and the interactive views use it.
func DisplayValueText(value any, idx *env.Idxs, developer bool) string {
	if obj, ok := value.(env.Object); ok {
		switch v := obj.(type) {
		case env.Block:
			return util.TruncateString(displayBlockItems(v.Series.GetAll(), idx, developer), DisplayMaxValueWidth)
		case *env.Block:
			return util.TruncateString(displayBlockItems(v.Series.GetAll(), idx, developer), DisplayMaxValueWidth)
		case env.List:
			return util.TruncateString(displayListItems(v.Data, idx, developer), DisplayMaxValueWidth)
		case *env.List:
			return util.TruncateString(displayListItems(v.Data, idx, developer), DisplayMaxValueWidth)
		case env.Dict:
			return util.TruncateString(displayDictItems(v, idx, developer), DisplayMaxValueWidth)
		case *env.Dict:
			return util.TruncateString(displayDictItems(*v, idx, developer), DisplayMaxValueWidth)
		case env.Bunch:
			return util.TruncateString(displayBunchItems(v), DisplayMaxValueWidth)
		case *env.Bunch:
			return util.TruncateString(displayBunchItems(*v), DisplayMaxValueWidth)
		case env.Table:
			return v.Inspect(*idx)
		case *env.Table:
			return v.Inspect(*idx)
		}
		if developer {
			return obj.Inspect(*idx)
		}
		return obj.Print(*idx)
	}
	return fmt.Sprint(value)
}

// CompactValueText is DisplayValueText capped to the width used by table cells.
func CompactValueText(value any, idx *env.Idxs, developer bool) string {
	return util.TruncateString(DisplayValueText(value, idx, developer), DisplayMaxValueWidth)
}

func displayBlockItems(items []env.Object, idx *env.Idxs, developer bool) string {
	parts, truncated := displayItemParts(items, idx, developer)
	return joinDisplayParts(parts, truncated, "", "")
}

func displayListItems(items []any, idx *env.Idxs, developer bool) string {
	parts, truncated := displayAnyItemParts(items, idx, developer)
	return joinDisplayParts(parts, truncated, "L[", " ]")
}

func displayDictItems(dict env.Dict, idx *env.Idxs, developer bool) string {
	keys := make([]string, 0, len(dict.Data))
	for key := range dict.Data {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	limit := min(len(keys), displayValueMaxItems)
	parts := make([]string, 0, limit)
	for _, key := range keys[:limit] {
		parts = append(parts, key+": "+displayItemText(dict.Data[key], idx, developer))
	}
	return joinDisplayParts(parts, len(keys) > limit, "[", " ]")
}

func displayBunchItems(bunch env.Bunch) string {
	keys := bunch.SortedKeys()
	limit := min(len(keys), displayValueMaxItems)
	parts := make([]string, 0, limit)
	for _, key := range keys[:limit] {
		parts = append(parts, fmt.Sprintf("%q", key))
	}
	return joinDisplayParts(parts, len(keys) > limit, "Bunch[", " ]")
}

func displayItemParts(items []env.Object, idx *env.Idxs, developer bool) ([]string, bool) {
	limit := min(len(items), displayValueMaxItems)
	parts := make([]string, 0, limit)
	for _, item := range items[:limit] {
		if item == nil {
			parts = append(parts, "[NIL]")
			continue
		}
		parts = append(parts, displayItemText(item, idx, developer))
	}
	return parts, len(items) > limit
}

func displayAnyItemParts(items []any, idx *env.Idxs, developer bool) ([]string, bool) {
	limit := min(len(items), displayValueMaxItems)
	parts := make([]string, 0, limit)
	for _, item := range items[:limit] {
		parts = append(parts, displayItemText(item, idx, developer))
	}
	return parts, len(items) > limit
}

func displayItemText(value any, idx *env.Idxs, developer bool) string {
	// Recurse so nested collections get the same item limit.
	switch v := value.(type) {
	case nil:
		return "[NIL]"
	case map[string]any:
		return displayDictItems(*env.NewDict(v), idx, developer)
	case []any:
		return displayListItems(v, idx, developer)
	case env.Block, *env.Block, env.List, *env.List, env.Dict, *env.Dict, env.Bunch, *env.Bunch, env.Table, *env.Table:
		return DisplayValueText(value, idx, developer)
	}
	if obj, ok := value.(env.Object); ok {
		if developer {
			return obj.Inspect(*idx)
		}
		return obj.Print(*idx)
	}
	return fmt.Sprint(value)
}

func joinDisplayParts(parts []string, truncated bool, open string, close string) string {
	text := strings.Join(parts, " ")
	if truncated {
		if text != "" {
			text += " "
		}
		text += "..."
	}
	if open == "" && close == "" {
		return text
	}
	if text == "" {
		return open + close
	}
	return open + " " + text + close
}

// TableDisplayWidths lays out static and interactive tables consistently.
// Interactive tables show compact values capped at DisplayMaxValueWidth; static
// output may expand complete scalar values, but collections remain summarized.
func TableDisplayWidths(table env.Table, idx *env.Idxs, full bool) []int {
	widths := make([]int, len(table.Cols))
	for i, col := range table.Cols {
		widths[i] = runewidth.StringWidth(tableText(col)) + 1
	}
	for _, row := range table.Rows {
		for i, value := range row.Values {
			if i >= len(widths) {
				continue
			}
			text := DisplayValueText(value, idx, false)
			if !full {
				text = util.TruncateString(text, DisplayMaxValueWidth)
			}
			width := runewidth.StringWidth(tableText(text)) + 1
			if widths[i] < width {
				widths[i] = width
			}
		}
	}
	return widths
}

func tableText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return '�'
		}
		return r
	}, s)
}

// A negative final width denotes omitted columns. A nil fitted layout is
// rendered as just a marker on exceptionally narrow terminals.
func fitTable(natural []int, budget int) []int {
	if budget <= 0 {
		return natural
	}
	widths := append([]int(nil), natural...)
	n := len(widths)
	if n > (budget-1)/3 {
		n = (budget - 1) / 3
		widths = widths[:n]
		if n > 0 {
			widths[n-1] = -1
		}
	}
	available := budget - 1 - 2*n
	lo, hi := 1, max(1, available)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		sum := 0
		for _, w := range widths {
			sum += min(max(1, w), mid)
		}
		if sum > available {
			hi = mid - 1
		} else {
			lo = mid
		}
	}
	for i, w := range widths {
		widths[i] = min(w, lo)
	}
	return widths
}

func tableField(w io.Writer, text string, width int) {
	if width < 0 {
		fmt.Fprint(w, "| ~")
		return
	}
	text = runewidth.Truncate(tableText(text), width, "~")
	fmt.Fprint(w, "| ", text, strings.Repeat(" ", max(0, width-runewidth.StringWidth(text))))
}

// RenderTableHeader writes the column names and separator without terminal
// cursor effects, so both display and explore can use the same layout.
func RenderTableHeader(w io.Writer, columns []string, widths []int) {
	if len(widths) == 0 {
		fmt.Fprintln(w, "~\n+")
		return
	}
	for i, width := range widths {
		tableField(w, columns[i], width)
	}
	fmt.Fprintln(w, "|")
	fullWidth := 0
	for _, width := range widths {
		fullWidth += max(1, width) + 2
	}
	fmt.Fprintln(w, "+"+strings.Repeat("-", max(0, fullWidth-1))+"+")
}

// RenderTableCells writes one row with the same widths and value formatting
// used by explore. Interactive mode adds its highlighting outside this helper.
func RenderTableCells(w io.Writer, values []any, widths []int, idx *env.Idxs, developer bool) {
	if len(widths) == 0 {
		fmt.Fprintln(w, "~")
		return
	}
	for i, width := range widths {
		text := ""
		if i < len(values) && width > 0 {
			text = DisplayValueText(values[i], idx, developer)
		}
		tableField(w, text, width)
	}
	fmt.Fprintln(w, "|")
}

// RenderMarkdownItems prints every preformatted Markdown section without
// selecting or paging; the interactive view uses the same DisplayLines.
func RenderMarkdownItems(w io.Writer, items []interface{}) {
	cols := writerColumns(w)
	for i, item := range items {
		if section, ok := item.(map[string]interface{}); ok {
			if lines, ok := section["DisplayLines"].([]string); ok {
				if i > 0 {
					fmt.Fprintln(w)
				}
				for _, line := range lines {
					if cols > 0 {
						line = fitMarkdownLine(line, cols)
					}
					fmt.Fprintln(w, line)
				}
			}
		}
	}
}

// RenderValue writes every entry without cursor control, pagination or input.
func RenderValue(w io.Writer, value env.Object, idx *env.Idxs) {
	switch v := value.(type) {
	case *env.RyeCtx:
		renderContext(w, v, idx)
	case env.Block:
		cols := writerColumns(w)
		for _, item := range v.Series.GetAll() {
			fmt.Fprintln(w, outputEntry(DisplayValueText(item, idx, false), cols))
		}
	case *env.Block:
		RenderValue(w, *v, idx)
	case env.List:
		cols := writerColumns(w)
		for _, item := range v.Data {
			fmt.Fprintln(w, outputEntry(displayItemText(item, idx, false), cols))
		}
	case *env.List:
		RenderValue(w, *v, idx)
	case env.Dict:
		keys := make([]string, 0, len(v.Data))
		for key := range v.Data {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		cols := writerColumns(w)
		for _, key := range keys {
			fmt.Fprintln(w, outputEntry(key+": "+DisplayValueText(v.Data[key], idx, false), cols))
		}
	case *env.Dict:
		RenderValue(w, *v, idx)
	case env.Table:
		widths := TableDisplayWidths(v, idx, true)
		if f, ok := w.(*os.File); ok {
			if cols, _, err := goterm.GetSize(int(f.Fd())); err == nil {
				widths = fitTable(widths, cols)
			}
		}
		RenderTableHeader(w, v.Cols, widths)
		for _, row := range v.Rows {
			RenderTableCells(w, row.Values, widths, idx, false)
		}
	case *env.Table:
		RenderValue(w, *v, idx)
	case env.TableRow:
		for i, key := range v.Uplink.GetColumnNames() {
			if i < len(v.Values) {
				fmt.Fprintf(w, "%s: %s\n", key, DisplayValueText(v.Values[i], idx, false))
			}
		}
	case *env.TableRow:
		RenderValue(w, *v, idx)
	case env.Error:
		RenderValue(w, &v, idx)
	case *env.Error:
		color := StrColorBrRed()
		switch idx.GetWord(v.Kind.Index) {
		case "warning":
			color = StrColorRed()
		case "note":
			color = StrColorMagenta()
		}
		fmt.Fprintln(w, color+v.Print2(*idx, 3, true)+StrCloseProps())
	default:
		fmt.Fprintln(w, DisplayValueText(value, idx, false))
	}
}

func tableFooter(s string, cols int) string { return runewidth.Truncate(s, cols, "~") }

func writerColumns(w io.Writer) int {
	if f, ok := w.(*os.File); ok {
		if cols, _, err := goterm.GetSize(int(f.Fd())); err == nil {
			return cols
		}
	}
	return 0
}
func outputEntry(s string, cols int) string {
	if cols <= 0 {
		return s
	}
	return fitEntry(s, cols)
}
func fitEntry(s string, cols int) string {
	if cols <= 0 {
		return ""
	}
	return tableFooter(tableText(s), cols)
}
func fitMarkdownLine(s string, cols int) string {
	if strings.HasPrefix(s, StrBold()) && strings.HasSuffix(s, StrCloseProps()) {
		return StrBold() + fitEntry(strings.TrimSuffix(strings.TrimPrefix(s, StrBold()), StrCloseProps()), cols) + StrCloseProps()
	}
	return fitEntry(s, cols)
}
