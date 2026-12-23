package term

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
	"github.com/refaktor/rye/env"
)

// Constants for key codes and terminal behavior
const (
	// Default terminal dimensions
	DefaultColumns = 80
	DefaultRows    = 24

	// Minimum terminal width for proper operation
	MinTerminalWidth = 6
)

// HistoryLimit is the maximum number of entries saved in the scrollback history.
const HistoryLimit = 1000

// These character classes are mostly zero width (when combined).
// A few might not be, depending on the user's font. Fixing this
// is non-trivial, given that some terminals don't support ANSI DSR/CPR
var zeroWidth = []*unicode.RangeTable{
	unicode.Mn,
	unicode.Me,
	unicode.Cc,
	unicode.Cf,
}

// countGlyphs considers zero-width characters to be zero glyphs wide,
// and members of Chinese, Japanese, and Korean scripts to be 2 glyphs wide.
func countGlyphs(s []rune) int {
	n := 0
	for _, r := range s {
		// speed up the common case
		if r < 127 {
			n++
			continue
		}

		n += runewidth.RuneWidth(r)
	}
	return n
}

func getPrefixGlyphs(s []rune, num int) []rune {
	if len(s) == 0 {
		return s
	}
	p := 0
	for n := 0; n < num && p < len(s); p++ {
		// speed up the common case
		if s[p] < 127 {
			n++
			continue
		}
		if !unicode.IsOneOf(zeroWidth, s[p]) {
			n++
		}
	}
	for p < len(s) && unicode.IsOneOf(zeroWidth, s[p]) {
		p++
	}
	// Ensure p doesn't exceed slice bounds
	if p > len(s) {
		p = len(s)
	}
	return s[:p]
}

func getSuffixGlyphs(s []rune, num int) []rune {
	if len(s) == 0 {
		return s
	}
	p := len(s)
	for n := 0; n < num && p > 0; p-- {
		// speed up the common case
		if s[p-1] < 127 {
			n++
			continue
		}
		if !unicode.IsOneOf(zeroWidth, s[p-1]) {
			n++
		}
	}
	// Ensure p doesn't go negative
	if p < 0 {
		p = 0
	}
	return s[p:]
}

type KeyEvent struct {
	Key   string
	Code  int
	Ctrl  bool
	Alt   bool
	Shift bool
}

func NewKeyEvent(key string, code int, ctrl bool, alt bool, shift bool) KeyEvent {
	return KeyEvent{key, code, ctrl, alt, shift}
}

func (s *MLState) cursorPos(x int) {
	// 'C' is "Cursor Forward (CUF)"
	s.sendBack("\r")
	if x > 0 {
		s.sendBack(fmt.Sprintf("\x1b[%dC", x))
	}
}

func (s *MLState) cursorPos2(x int, y int) {
	// 'C' is "Cursor Forward (CUF)"
	s.sendBack("\r")
	if x > 0 {
		trace("CURSOR POS:")
		trace(x)
		s.sendBack(fmt.Sprintf("\x1b[%dC", x))
	}
	if y > 0 {
		trace("CURSOR POS:")
		trace(y)
		s.sendBack(fmt.Sprintf("\x1b[%dA", y))
	}
}

// HISTORY

// ReadHistory reads history entries from an io.Reader and adds them to the history buffer.
// It returns the number of entries successfully read and any error encountered.
// If an error occurs, some entries may have been added to the history buffer.
func (s *MLState) ReadHistory(r io.Reader) (num int, err error) {
	if r == nil {
		return 0, fmt.Errorf("reader cannot be nil")
	}

	s.historyMutex.Lock()
	defer s.historyMutex.Unlock()

	in := bufio.NewReader(r)
	num = 0
	for {
		line, part, err := in.ReadLine()
		if err == io.EOF {
			break
		}
		if err != nil {
			return num, fmt.Errorf("error reading history at line %d: %w", num+1, err)
		}
		if part {
			return num, fmt.Errorf("line %d is too long", num+1)
		}
		if !utf8.Valid(line) {
			return num, fmt.Errorf("invalid UTF-8 string at line %d", num+1)
		}
		num++
		s.history = append(s.history, string(line))
		if len(s.history) > HistoryLimit {
			s.history = s.history[1:]
		}
	}
	return num, nil
}

// WriteHistory writes scrollback history to w. Returns the number of lines
// successfully written, and any write error.
//
// Unlike the rest of liner's API, WriteHistory is safe to call
// from another goroutine while Prompt is in progress.
// This exception is to facilitate the saving of the history buffer
// during an unexpected exit (for example, due to Ctrl-C being invoked)
func (s *MLState) WriteHistory(w io.Writer) (num int, err error) {
	if w == nil {
		return 0, fmt.Errorf("writer cannot be nil")
	}

	s.historyMutex.RLock()
	defer s.historyMutex.RUnlock()

	for _, item := range s.history {
		_, err := fmt.Fprintln(w, item)
		if err != nil {
			return num, fmt.Errorf("error writing history at line %d: %w", num+1, err)
		}
		num++
	}
	return num, nil
}

// TAB COMPLETER

func (s *MLState) circularTabs(items []string) func(direction int) (string, int, error) {
	item := -1
	return func(direction int) (string, int, error) {
		if direction == 1 {
			if item < len(items)-1 {
				item++
			} else {
				item = 0
			}
		}
		return items[item], item, nil
	}
}

// reserveSuggestionSpace allocates space at the bottom of the terminal for suggestions
// This prevents dynamic line creation that causes scrolling issues
func (s *MLState) reserveSuggestionSpace(lines int) {
	if s.suggestionSpace == 0 && lines > 0 {
		// Reserve space by moving everything up
		for i := 0; i < lines; i++ {
			s.sendBack("\n")
		}
		// Move cursor back up to the original input position
		s.sendBack(fmt.Sprintf("\033[%dA", lines))
		s.suggestionSpace = lines
	}
}

// clearSuggestionSpace cleans up the reserved suggestion space
func (s *MLState) clearSuggestionSpace() {
	if s.suggestionSpace > 0 {
		// Save cursor position
		s.sendBack("\033[s")

		// Move down to the suggestion area and clear it completely
		s.sendBack(fmt.Sprintf("\033[%dB", s.suggestionSpace))
		for i := 0; i < s.suggestionSpace; i++ {
			s.sendBack("\r")     // Move to beginning of line
			s.sendBack("\033[K") // Clear entire line
			if i < s.suggestionSpace-1 {
				s.sendBack("\033[A") // Move up one line
			}
		}

		// Restore cursor position
		s.sendBack("\033[u")

		s.suggestionSpace = 0
	}
}

// updateSuggestionContent updates the content in the reserved suggestion space
func (s *MLState) updateSuggestionContent(content []string) {
	if s.suggestionSpace > 0 {
		// Save cursor position
		s.sendBack("\033[s")

		// Move to the first suggestion line
		s.sendBack(fmt.Sprintf("\033[%dB", s.suggestionSpace))

		// Update each line of content
		for i := 0; i < s.suggestionSpace && i < len(content); i++ {
			if i == 0 {
				// We're already on the first suggestion line
			} else {
				s.sendBack("\033[A") // Move up one line
			}
			s.sendBack("\r")     // Move to beginning of line
			s.sendBack("\033[K") // Clear entire line
			if i < len(content) {
				s.sendBack(content[i])
			}
		}

		// Restore cursor position
		s.sendBack("\033[u")
	}
}

// displayTabSuggestions shows the tab completion suggestions using reserved space
func (s *MLState) displayTabSuggestions(items []string, currentIndex int, mode int) {
	if len(items) == 0 {
		// Show mode indicator even with no items
		if s.suggestionSpace == 0 {
			s.reserveSuggestionSpace(2)
		}
		var modeIndicator string
		switch mode {
		case 0:
			modeIndicator = "\033[33m[local]\033[0m "
		case 1:
			modeIndicator = "\033[36m[index]\033[0m "
		case 2:
			modeIndicator = "\033[35m[methods]\033[0m "
		}
		content := []string{modeIndicator + "\033[90m-\033[0m", ""}
		s.updateSuggestionContent(content)
		return
	}

	// Always use 2 lines: probe on top, suggestions below (truncated to fit)
	if s.suggestionSpace == 0 {
		s.reserveSuggestionSpace(2)
	}

	// Build suggestion line - words we tab over (truncated to terminal width)
	maxWidth := s.columns - 3
	if maxWidth < 20 {
		maxWidth = 20
	}

	// Add mode indicator at the beginning
	var modeIndicator string
	switch mode {
	case 0:
		modeIndicator = "\033[33m[local]\033[0m "
	case 1:
		modeIndicator = "\033[36m[index]\033[0m "
	case 2:
		modeIndicator = "\033[35m[methods]\033[0m "
	}

	var suggestionLine strings.Builder
	suggestionLine.WriteString(modeIndicator)
	currentWidth := len("[local] ") // Account for mode indicator width (approximate)
	truncated := false

	for i, item := range items {
		// Calculate visible width for this item: space + item + space + separator
		itemWidth := len(item) + 2
		if i < len(items)-1 {
			itemWidth++ // separator space
		}

		// Check if adding this item would exceed max width
		if currentWidth+itemWidth > maxWidth && i > 0 {
			truncated = true
			break
		}

		// Check if this item is in the CURRENT context only (not parent contexts)
		// This distinguishes user-defined words from builtins
		isInContext := false
		if s.programState != nil {
			wordIndex, found := s.programState.Idx.GetIndex(item)
			if found {
				_, isInContext = s.programState.Ctx.GetCurrent(wordIndex)
			}
		}

		if i == currentIndex {
			// Highlight current selection with magenta background and black text
			suggestionLine.WriteString("\033[45;30m ")
			suggestionLine.WriteString(item)
			suggestionLine.WriteString(" \033[0m")
		} else if isInContext {
			// Context items in bold cyan
			suggestionLine.WriteString("\033[1;36m ")
			suggestionLine.WriteString(item)
			suggestionLine.WriteString(" \033[0m")
		} else {
			// Non-context items in regular cyan (dimmer)
			suggestionLine.WriteString("\033[36m ")
			suggestionLine.WriteString(item)
			suggestionLine.WriteString(" \033[0m")
		}

		currentWidth += itemWidth

		if i < len(items)-1 && !truncated {
			suggestionLine.WriteString(" ")
		}
	}

	// Show indicator if there are more items
	if truncated {
		suggestionLine.WriteString("\033[90m...\033[0m")
	}

	// Build probe line - show docstring/value for current selection (shown at top)
	// Truncate to terminal width to prevent wrapping
	var probeLine strings.Builder
	if currentIndex >= 0 && currentIndex < len(items) {
		probe := s.getItemProbe(items[currentIndex])
		probeRunes := []rune(probe)
		if len(probeRunes) > maxWidth {
			probe = string(probeRunes[:maxWidth-3]) + "..."
		}
		probeLine.WriteString("\033[38;5;247m")
		probeLine.WriteString(probe)
		probeLine.WriteString("\033[0m")
	}

	// Update the reserved space with the new content
	// Order: suggestionLine first (goes to bottom), probeLine second (goes to top)
	content := []string{suggestionLine.String(), probeLine.String()}
	s.updateSuggestionContent(content)
}

// getItemProbe returns a preview/description of the given item by looking it up in the environment
func (s *MLState) getItemProbe(item string) string {
	// If we don't have access to the program state, fall back to simple categorization
	if s.programState == nil {
		return "xxx"
	}

	// Look up the word in the index
	wordIndex, found := s.programState.Idx.GetIndex(item)
	if !found {
		return fmt.Sprintf("undefined word: %s", item)
	}

	// Try to get the object from the context
	obj, exists := s.programState.Ctx.Get(wordIndex)
	if !exists {
		return fmt.Sprintf("unbound in current context chain: %s", item)
	}

	// Call the Inspect method on the object to get detailed information
	return obj.Inspect(*s.programState.Idx)
}

// getItemProbeSimple provides fallback categorization when program state is not available
func (s *MLState) getItemProbeSimple(item string) string {
	switch {
	case strings.HasSuffix(item, "?"):
		return "predicate function"
	case strings.Contains(item, "print"):
		return "output function"
	case strings.Contains(item, "get"):
		return "accessor function"
	case strings.Contains(item, "set"):
		return "mutator function"
	case strings.Contains(item, "new"):
		return "constructor function"
	case strings.Contains(item, "load"):
		return "loader function"
	case strings.Contains(item, "save"):
		return "persistence function"
	default:
		return fmt.Sprintf("word: %s", item)
	}
}

// tabComplete handles tab completion functionality.
// It returns the completed line, new cursor position, next key event, and any error.
func (s *MLState) tabComplete(p []rune, line []rune, pos int, mode int) ([]rune, int, KeyEvent, error) {
	// if no completer defined
	if s.completer == nil {
		return line, pos, KeyEvent{Code: 27}, nil
	}

	// Set flag to indicate we're in tab completion mode
	s.inTabCompletion = true

	// Extract the current word being completed
	s.currentTabWord = s.extractCurrentWord(string(line), pos)
	// fmt.Printf("Tab completion started for: '%s'\n", s.currentTabWord)

	defer func() {
		// Always clear the flag and suggestion space when exiting tab completion
		s.inTabCompletion = false
		s.currentTabWord = ""
		s.clearSuggestionSpace()
	}()

	// Run the completer
	head, list, tail := s.completer(string(line), pos, mode)
	if len(list) <= 0 {
		return line, pos, KeyEvent{Code: 27}, nil
	}

	hl := utf8.RuneCountInString(head)
	// If there is one result, use it immediately
	/*
		if len(list) == 11231 {
			completedLine := []rune(head + list[0] + tail)
			newPos := hl + utf8.RuneCountInString(list[0])
			err := s.refresh(p, completedLine, newPos)
			if err != nil {
				return line, pos, KeyEvent{Code: 27}, fmt.Errorf("failed to refresh display: %w", err)
			}
			return completedLine, newPos, KeyEvent{Code: 27}, nil
		}*/

	// Save original line and position so we can restore on backspace
	originalLine := line
	originalPos := pos

	// Handle multiple completion options
	direction := 1
	tabPrinter := s.circularTabs(list)
	for {
		pick, currentIndex, err := tabPrinter(direction)
		if err != nil {
			return line, pos, KeyEvent{Code: 27}, fmt.Errorf("tab completion error: %w", err)
		}

		completedLine := []rune(head + pick + tail)
		newPos := hl + utf8.RuneCountInString(pick)
		err = s.refresh(p, completedLine, newPos)
		if err != nil {
			return line, pos, KeyEvent{Code: 27}, fmt.Errorf("failed to refresh display: %w", err)
		}

		// Display suggestions with current selection highlighted
		s.displayTabSuggestions(list, currentIndex, mode)

		// Wait for next key input
		next := <-s.next

		if next.Code == 9 {
			direction = 1
			continue
		}
		if next.Code == 27 {
			// Escape: return original line
			return originalLine, originalPos, KeyEvent{Code: 27}, nil
		}
		if next.Code == 8 {
			// Backspace: exit tab completion, return to original input
			// Refresh display with original line
			err = s.refresh(p, originalLine, originalPos)
			if err != nil {
				return originalLine, originalPos, KeyEvent{Code: 27}, fmt.Errorf("failed to refresh display: %w", err)
			}
			// Return original line, but pass the backspace key for potential further processing
			// Actually, just return to edit mode with original line intact
			return originalLine, originalPos, KeyEvent{Code: 27}, nil
		}
		// Check for Ctrl+S to cycle modes - return original line and pass the key event
		if next.Ctrl && strings.ToLower(next.Key) == "s" {
			// Exit tab completion with original line, pass Ctrl+S event to cycle mode
			err = s.refresh(p, originalLine, originalPos)
			if err != nil {
				return originalLine, originalPos, next, fmt.Errorf("failed to refresh display: %w", err)
			}
			return originalLine, originalPos, next, nil
		}
		// Check for Ctrl+X to display word info while in tab completion
		if next.Ctrl && strings.ToLower(next.Key) == "x" {
			s.sendBack("\n") // Move to a new line first
			fmt.Printf("Ctrl+X triggered! Word: '%s', Has state: %v\n", s.currentTabWord, s.programState != nil)
			if s.programState != nil && s.currentTabWord != "" {
				// Display word info without exiting tab completion

				// Get word information
				wordInfo := FindWordInfo(s.programState, s.currentTabWord)
				if wordInfo != "" {
					fmt.Print(wordInfo)
				} else {
					fmt.Printf("No documentation found for '%s'\n", s.currentTabWord)
				}

				// Refresh the completion display
				err = s.refresh(p, completedLine, newPos)
				if err != nil {
					return line, pos, KeyEvent{Code: 27}, fmt.Errorf("failed to refresh display: %w", err)
				}
				s.displayTabSuggestions(list, currentIndex, mode)
				direction = 0 // Don't change selection
				continue
			}
		}
		return completedLine, newPos, next, nil
	}

}

// Completer takes the currently edited line content at the left of the cursor
// to the completer which may return {"Hello, world", "Hello, Word"} to have "Hello, world!!!".
type Completer func(line string, mode int) []string

// WordCompleter takes the currently edited line with the cursor position and
// to the completer which may returns ("Hello, ", {"world", "Word"}, "!!!") to have "Hello, world!!!".
type WordCompleter func(line string, pos int, mode int) (head string, completions []string, tail string)

// SetCompleter sets the completion function that Liner will call to
// fetch completion candidates when the user presses tab.
func (s *MLState) SetCompleter(f Completer) {
	if f == nil {
		s.completer = nil
		return
	}

	s.completer = func(line string, pos int, mode int) (string, []string, string) {
		if pos < 0 || pos > len(line) {
			// Handle invalid position safely
			pos = 0
			if len(line) > 0 {
				pos = len(line)
			}
		}

		// Convert to runes to handle multi-byte characters correctly
		runes := []rune(line)
		if pos > len(runes) {
			pos = len(runes)
		}

		// Call the user-provided completer function
		completions := f(string(runes[:pos]), mode)

		return "", completions, string(runes[pos:])
	}
}

// END COMPLETER

func (s *MLState) eraseLine() {
	s.sendBack("\x1b[2Kr")
}

func (s *MLState) doBeep() {
	s.sendBack("\a")
}

func (s *MLState) eraseScreen() {
	s.sendBack("\x1b[H\x1b[2J")
}

func (s *MLState) moveUp(lines int) {
	s.sendBack(fmt.Sprintf("\x1b[%dA", lines))
}

func (s *MLState) moveDown(lines int) {
	s.sendBack(fmt.Sprintf("\x1b[%dB", lines))
}

func (s *MLState) emitNewLine() {
	s.sendBack("\n")
}

// MLState represents the state of a microliner terminal session
type MLState struct {
	needRefresh      bool
	next             <-chan KeyEvent
	sendBack         func(msg string)
	enterLine        func(line string) string
	history          []string
	historyMutex     sync.RWMutex
	columns          int
	inString         bool
	inString2        bool
	inBlock          bool
	lastLineString   bool
	lastLineBacktick bool
	prevLines        int
	prevCursorLine   int
	completer        WordCompleter
	lines            []string                                                       // For multiline behavior
	currline         int                                                            // Current line in multiline mode
	programState     *env.ProgramState                                              // For environment access during tab completion
	displayValue     func(*env.ProgramState, env.Object, bool) (env.Object, string) // Callback for displaying values
	onValueSelected  func(env.Object)                                               // Callback when user selects a value via Ctrl+x
	inTabCompletion  bool                                                           // Flag to track if we're in tab completion mode
	suggestionSpace  int                                                            // Number of lines reserved for suggestions (0 = none reserved)
	ctrlSMode        int                                                            // Ctrl+S cycles through modes: 1=context, 2=generics (0 is Tab-only)
	currentTabWord   string                                                         // The current word being tab-completed
	isWasmMode       bool                                                           // Flag to track if we're in WASM mode (xterm.js)
	promptFunc       func() string                                                  // Optional dynamic prompt function; called before each input line
	killRing         [][]rune                                                       // Kill ring for cut/paste operations
	killPos          int                                                            // Current position in kill ring for Alt+y
	lastYankPos      int                                                            // Position where last yank got inserted (for Alt+y replacement)
	lastYankLen      int                                                            // Length of last yanked text (for Alt+y replacement)
}

// NewMicroLiner initializes a new *MLState with the provided event channel,
// output function, and line handler function.
func NewMicroLiner(ch chan KeyEvent, sb func(msg string), el func(line string) string) *MLState {
	if ch == nil {
		panic("KeyEvent channel cannot be nil")
	}
	if sb == nil {
		panic("sendBack function cannot be nil")
	}
	if el == nil {
		panic("enterLine function cannot be nil")
	}

	var s MLState
	s.next = ch
	s.sendBack = sb
	s.enterLine = el
	s.columns = 80 // Default value, will be updated by getColumns()

	return &s
}

// SetProgramState sets the program state for environment access during tab completion
func (s *MLState) SetProgramState(ps *env.ProgramState) {
	s.programState = ps
}

// SetDisplayValueFunc sets the callback function used to display values
func (s *MLState) SetDisplayValueFunc(fn func(*env.ProgramState, env.Object, bool) (env.Object, string)) {
	s.displayValue = fn
}

// SetOnValueSelectedFunc sets the callback function called when user selects a value via Ctrl+x
func (s *MLState) SetOnValueSelectedFunc(fn func(env.Object)) {
	s.onValueSelected = fn
}

// SetPromptFunc sets an optional function that returns the prompt string.
// When set, it is called before each new input line so the prompt can
// reflect dynamic state (e.g. the current context kind).
func (s *MLState) SetPromptFunc(fn func() string) {
	s.promptFunc = fn
}

// resetYankTracking clears the yank position tracking to prevent
// accidental replacment by Alt+y after non-yank operations
func (s *MLState) resetYankTracking() {
	s.lastYankPos = 0
	s.lastYankLen = 0
}

// addToKillRing adds text to the kill ring for later yanking ..
// mode: 0 = normal (replace), 1 = append, 2 = prepend
func (s *MLState) addToKillRing(text []rune, mode int) {
	if len(text) == 0 {
		return
	}

	// Initialize kill ring if needed
	if s.killRing == nil {
		s.killRing = make([][]rune, 0, 10) // capacity of 10 entries
	}

	switch mode {
	case 1: // append to last entry
		if len(s.killRing) > 0 {
			s.killRing[len(s.killRing)-1] = append(s.killRing[len(s.killRing)-1], text...)
		} else {
			s.killRing = append(s.killRing, append([]rune(nil), text...))
		}
	case 2: // prepend to last entry
		if len(s.killRing) > 0 {
			s.killRing[len(s.killRing)-1] = append(append([]rune(nil), text...), s.killRing[len(s.killRing)-1]...)
		} else {
			s.killRing = append(s.killRing, append([]rune(nil), text...))
		}
	default: // normal mode (0) - add new entry
		s.killRing = append(s.killRing, append([]rune(nil), text...))
		// Keep kill ring size reasonable
		if len(s.killRing) > 10 {
			s.killRing = s.killRing[1:]
		}
	}
	s.killPos = 0 // Reset yank position for Alt+y
}

// yankFromKillRing returns text from kill ring for pasting.
// offset: 0 = most recent, 1 = second most recent, etc.
func (s *MLState) yankFromKillRing(offset int) []rune {
	if s.killRing == nil || len(s.killRing) == 0 {
		return nil
	}

	idx := len(s.killRing) - 1 - offset
	if idx < 0 || idx >= len(s.killRing) {
		return nil
	}

	return append([]rune(nil), s.killRing[idx]...) // return copy
}

// historyBrowse opens an inline history browser below the current input line.
// It reserves 4 lines using the same suggestion-space mechanism as tab completion.
// Up/Down arrows scroll through history entries; the selected entry is loaded into
// the input. Enter accepts, Escape cancels and restores the original input,
// Ctrl+R exits with the current selection, Ctrl+X deletes the selected entry
// from history, and any other key accepts and passes through.
// historySearch implements a two-stage Ctrl+R behavior:
// 1. Search mode: user types pattern, see incremental results
// 2. Browse mode: navigate through filtered results
func (s *MLState) historySearch(p []rune, line []rune, pos int) ([]rune, int, KeyEvent, error) {
	const numLines = 4

	s.historyMutex.RLock()
	hist := make([]string, len(s.history))
	copy(hist, s.history)
	s.historyMutex.RUnlock()

	if len(hist) == 0 {
		return line, pos, KeyEvent{Code: 27}, nil
	}

	// Hide cursor during search mode
	s.sendBack("\033[?25l") // Hide cursor

	// Stage 1: Search mode
	searchPattern := ""

	s.reserveSuggestionSpace(numLines)
	defer s.clearSuggestionSpace()

	maxW := s.columns - 4
	if maxW < 10 {
		maxW = 10
	}

	// renderSearchDisplay shows search prompt and current matches
	renderSearchDisplay := func() {
		matches, positions := s.getHistoryByPattern(searchPattern)
		content := make([]string, numLines)

		what := "history"
		if len(matches) > 0 {
			what = "search results"
		}

		// Top line shows search prompt
		patternRunes := []rune(searchPattern)
		prompt := fmt.Sprintf("🔍 search: \033[1m%s\033[0m\033[36m [tab] to browse %s", searchPattern, what)
		if utf8.RuneCountInString(prompt) > maxW {
			tail := patternRunes
			if len(tail) > maxW-4 {
				tail = tail[len(tail)-(maxW-4):]
			}
			prompt = "🔍 ***" + string(tail)
		}
		content[numLines-1] = "\033[36m" + prompt + "\033[0m"

		// Show up to 3 matches below the prompt
		for i := 0; i < 3 && i < len(matches); i++ {
			entry := matches[i]
			runes := []rune(entry)

			// Highlight the search pattern in the result
			if searchPattern != "" && i < len(positions) {
				matchPos := positions[i]
				before := string(runes[:matchPos])
				match := searchPattern
				after := ""
				if matchPos+len(patternRunes) < len(runes) {
					after = string(runes[matchPos+len(patternRunes):])
				}

				// Truncate if too long
				fullEntry := before + match + after
				if len([]rune(fullEntry)) > maxW {
					// Simple truncation - could be improved
					fullEntry = string([]rune(fullEntry)[:maxW-3]) + "..."
				}

				// Rebuild with highlighting
				if len([]rune(fullEntry)) <= maxW {
					highlighted := before + "\033[43;30m" + match + "\033[0m\033[90m" + after
					entry = highlighted
				}
			} else if len(runes) > maxW {
				entry = string(runes[:maxW-3]) + "..."
			}

			// Bottom is most recent (i=0), top is oldest visible (i=2)
			lineIdx := 2 - i // convert to content array index (2,1,0)
			if i == 0 {
				content[lineIdx] = "\033[38;5;37m▶ " + entry + "\033[0m"
			} else {
				content[lineIdx] = "\033[90m  " + entry + "\033[0m"
			}
		}

		s.updateSuggestionContent(content)
	}

	// Initial display
	renderSearchDisplay()

	for {
		next := <-s.next

		switch {
		case next.Code == 27: // Escape - cancel
			s.sendBack("\033[?25h") // Show cursor
			s.refresh(p, line, pos) //nolint:errcheck
			return line, pos, KeyEvent{Code: 27}, nil

		case next.Code == 9: // Tab - also go to browse mode
			matches, _ := s.getHistoryByPattern(searchPattern)
			if len(matches) > 0 {
				s.sendBack("\033[?25h") // Show cursor
				return s.historyBrowseFiltered(p, line, pos, matches)
			} else {
				s.sendBack("\033[?25h") // Show cursor
				return s.historyBrowse(p, line, pos)
			}
			// No matches, cancel
			s.sendBack("\033[?25h") // Show cursor
			s.refresh(p, line, pos) //nolint:errcheck
			return line, pos, KeyEvent{Code: 27}, nil

		case next.Ctrl && strings.ToLower(next.Key) == "r": // Ctrl+R - accept top result
			matches, _ := s.getHistoryByPattern(searchPattern)
			if len(matches) > 0 {
				selectedLine := []rune(matches[0])
				s.sendBack("\033[?25h") // Show cursor
				return selectedLine, len(selectedLine), KeyEvent{Code: 27}, nil
			}
			// No matches, cancel
			s.sendBack("\033[?25h") // Show cursor
			s.refresh(p, line, pos) //nolint:errcheck
			return line, pos, KeyEvent{Code: 27}, nil

		case next.Code == 8: // Backspace
			if runes := []rune(searchPattern); len(runes) > 0 {
				searchPattern = string(runes[:len(runes)-1])
				renderSearchDisplay()
			}

		case next.Key != "" && utf8.RuneCountInString(next.Key) == 1 && !next.Ctrl && !next.Alt: // Regular character
			searchPattern += next.Key
			renderSearchDisplay()

		default:
			// Any other key: if we have matches, accept top result and pass key through
			matches, _ := s.getHistoryByPattern(searchPattern)
			if len(matches) > 0 {
				selectedLine := []rune(matches[0])
				s.sendBack("\033[?25h") // Show cursor
				return selectedLine, len(selectedLine), next, nil
			}
			// No matches, cancel and pass key through
			s.sendBack("\033[?25h") // Show cursor
			return line, pos, next, nil
		}
	}
}

// determineAutoMode intelligently selects the best completion mode based on context
// Returns: 0=local context, 1=all words, 2=generic methods
func (s *MLState) determineAutoMode(line []rune) int {
	// Find the current word being typed
	lineStr := string(line)
	spacePos := strings.LastIndex(lineStr, " ")
	var wordpart string
	if spacePos < 0 {
		wordpart = lineStr
	} else {
		wordpart = strings.TrimSpace(lineStr[spacePos:])
	}

	// Check if typing ".word" or "|word" - potential method call
	hasOpPrefix := strings.HasPrefix(wordpart, ".") || strings.HasPrefix(wordpart, "|")

	// Also check for line starting with '|' to enter generic methods mode quickly
	if strings.HasPrefix(strings.TrimLeft(lineStr, " \t"), "|") && s.programState != nil && s.programState.Res != nil {
		kindIdx := s.programState.Res.GetKind()
		methods := s.programState.Gen.GetMethods(kindIdx)
		if len(methods) > 0 {
			return 2
		}
	}

	// If op-prefix and we have a result with methods, use mode 2 (generic methods)
	if hasOpPrefix && s.programState != nil && s.programState.Res != nil {
		kindIdx := s.programState.Res.GetKind()
		methods := s.programState.Gen.GetMethods(kindIdx)
		if len(methods) > 0 {
			return 2 // generic methods mode
		}
	}

	// If line is empty, show local context
	if len(strings.TrimSpace(lineStr)) == 0 {
		return 0 // local context
	}

	// Default to local context (more useful than all words in most cases)
	return 0
}

func (s *MLState) getColumns() bool {
	s.columns = GetTerminalColumns()
	return true
}

func (s *MLState) GetKeyChan() <-chan KeyEvent {
	return s.next
}

func (s *MLState) SetColumns(cols int) bool {
	s.columns = cols
	return true
}

// SetWasmMode enables WASM mode which avoids terminal operations that cause issues in xterm.js
func (s *MLState) SetWasmMode(enabled bool) {
	s.isWasmMode = enabled
}

// Redrawing input
// Called when it needs to redraw / refresh the current input, dispatches to single line and multiline

// refresh updates the display with the current input buffer.
// It returns any error encountered during the refresh operation.
func (s *MLState) refresh(prompt []rune, buf []rune, pos int) error {
	if prompt == nil {
		prompt = []rune{}
	}
	if buf == nil {
		buf = []rune{}
	}
	if pos < 0 {
		pos = 0
	}
	if pos > len(buf) {
		pos = len(buf)
	}

	s.needRefresh = false
	err := s.refreshSingleLine_NO_WRAP(prompt, buf, pos)
	if err != nil {
		return fmt.Errorf("refresh failed: %w", err)
	}
	return nil
}

// HISTORY

// AppendHistory appends an entry to the scrollback history. AppendHistory
// should be called iff Prompt returns a valid command.
func (s *MLState) AppendHistory(item string) {
	s.historyMutex.Lock()
	defer s.historyMutex.Unlock()
	if len(s.history) > 0 {
		if item == s.history[len(s.history)-1] {
			return
		}
	}
	s.history = append(s.history, item)
	if len(s.history) > HistoryLimit {
		s.history = s.history[1:]
	}
}

// ClearHistory clears the scrollback history.
func (s *MLState) ClearHistory() {
	s.historyMutex.Lock()
	defer s.historyMutex.Unlock()
	s.history = nil
}

// DeleteHistoryAt removes the entry at the given index from the scrollback history.
// It is a no-op when idx is out of bounds.
func (s *MLState) DeleteHistoryAt(idx int) {
	s.historyMutex.Lock()
	defer s.historyMutex.Unlock()
	if idx < 0 || idx >= len(s.history) {
		return
	}
	s.history = append(s.history[:idx], s.history[idx+1:]...)
}

// Returns the history lines starting with prefix
func (s *MLState) getHistoryByPrefix(prefix string) (ph []string) {
	for _, h := range s.history {
		if strings.HasPrefix(h, prefix) {
			ph = append(ph, h)
		}
	}
	return
}

// Returns the last N history lines
func (s *MLState) GetHistoryLast(n int) []string {
	s.historyMutex.RLock()
	defer s.historyMutex.RUnlock()

	if n <= 0 {
		return []string{}
	}
	if n > len(s.history) {
		n = len(s.history)
	}
	// Return last n entries
	return s.history[len(s.history)-n:]
}

// Returns the history lines matching the intelligent search
func (s *MLState) getHistoryByPattern(pattern string) (ph []string, pos []int) {
	if pattern == "" {
		return
	}
	for _, h := range s.history {
		if i := strings.Index(h, pattern); i >= 0 {
			ph = append(ph, h)
			// Convert the byte offset to a rune offset for display slicing.
			pos = append(pos, utf8.RuneCountInString(h[:i]))
		}
	}
	return
}

// END HISTORY

func traceTop(t any, n int) {
	if false {
		// Save cursor position
		fmt.Printf("\033[s")

		// Move cursor to top
		fmt.Printf("\033[H")
		// Move down
		if n > 0 {
			fmt.Printf("\033[%dB", n)
		}
		// Move cursor to top
		fmt.Printf("\033[K")

		// Print text
		fmt.Println(t)

		// Restore cursor position
		fmt.Printf("\033[u")
	}
}

func trace(t any) {
	if false {
		fmt.Println(t)
	}
}

func trace2(t any) {
	if false {
		fmt.Println(t)
	}
}

func splitText(text string, splitLength int) []string {
	result := []string{}
	current := bytes.NewBufferString("")
	for _, char := range text {
		if current.Len() == splitLength {
			result = append(result, current.String())
			current.Reset()
		}
		current.WriteRune(char)
	}
	if current.Len() > 0 {
		result = append(result, current.String())
	}
	return result
}

func splitText2(text string, splitLength int) []string {
	result := []string{}
	current := bytes.NewBufferString("")
	for _, char := range text {
		current.WriteRune(char)
		if current.Len() == splitLength {
			result = append(result, current.String())
			traceTop("appending", 3)
			current.Reset()
		}
	}
	//if current.Len() > 0 {
	result = append(result, current.String())
	//}
	return result
}

func (s *MLState) refreshSingleLine_WITH_WRAP_HALFMADE(prompt []rune, buf []rune, pos int) error {
	// traceTop(pos, 0)
	// s.sendBack("\033[?25l") // hide cursors
	/// s.cursorPos(0)
	/// s.sendBack("\033[K")
	/// s.cursorPos(0)
	// s.sendBack(string(prompt))

	pLen := countGlyphs(prompt)
	// bLen := countGlyphs(buf)
	// on some OS / terminals extra column is needed to place the cursor char
	///// pos = countGlyphs(buf[:pos])

	// bLen := countGlyphs(buf)
	// on some OS / terminals extra column is needed to place the cursor char
	/*	if cursorColumn {
		bLen++
	}*/
	cols := s.columns - 6
	text := string(buf)
	texts := splitText2(text, cols)

	// traceTop(len(texts), 0)

	// inString := false
	// text2 := wordwrap.String(text, 5)
	s.cursorPos(0)
	s.sendBack("\033[K") // delete line
	for i := 0; i < s.prevLines; i++ {
		//if i > 0 && len(texts[i]) > 1 {
		if i > 0 {
			s.cursorPos(0)
			s.sendBack("\033[A")
			s.sendBack("\033[K") // delete line
		}
	}
	// s.sendBack("\033[s")
	s.sendBack(string(prompt))
	for i, tt := range texts {
		if i > 0 {
			s.sendBack("\nx  ")
		}
		// tt2, inString := tt, false // RyeHighlight(tt, s.lastLineString, 6)
		tt2, inString, inString2 := RyeHighlight(tt, s.lastLineString, s.lastLineBacktick, cols)
		s.sendBack(tt2)
		s.inString = inString
		s.inString2 = inString2
	}

	s.prevLines = len(texts)

	/* text, inString := RyeHighlight(string(buf), s.lastLineString)
	s.sendBack(text)
	trace("*************** IN STRING: ******************++")dlk
	trace(inString)
	s.inString = inString
	trace(pLen + pos)
	trace("SETTING CURSOR POS AFER HIGHLIGHT") */
	curLineN := pos / cols
	curLines := len(text) / cols
	traceTop(curLineN, 1)
	traceTop(curLines, 2)
	curUp := curLineN - s.prevCursorLine
	curLeft := pLen + ((pos) % cols)
	// traceTop("---", 3)
	traceTop(curUp, 4)
	traceTop(curLeft, 5)
	// s.sendBack("\033[u")

	s.cursorPos2(curLeft, 0) // s.prevCursorLine-curLineN)
	s.prevCursorLine = curLineN
	//s.sendBack("\033[?25h") // show cursor
	return nil
}

// refreshSingleLineWithWrap updates the display for input that may wrap across multiple terminal lines.
// It properly detects line wrapping, clears all affected lines, and redraws content with correct cursor positioning.
func (s *MLState) refreshSingleLineWithWrap(prompt []rune, buf []rune, pos int) error {
	if s.columns <= 6 {
		return fmt.Errorf("terminal width too small: %d columns", s.columns)
	}

	pLen := countGlyphs(prompt)
	bLen := countGlyphs(buf)
	text := string(buf)

	// Calculate how many terminal lines the content will occupy
	totalWidth := pLen + bLen
	linesNeeded := (totalWidth + s.columns - 1) / s.columns // Ceiling division
	if linesNeeded < 1 {
		linesNeeded = 1
	}

	// Hide cursor before redrawing to prevent blinking
	s.sendBack("\033[?25l")

	// Move cursor to beginning of current line
	s.sendBack("\r")

	// Clear current line and any additional lines from previous wrapped content
	s.sendBack("\033[K") // Clear current line

	// Clear additional lines if content was previously wrapped
	// We need to clear MORE lines than we think we need, because the previous
	// content might have used more lines than the current content will use
	linesToClear := s.prevLines
	if linesToClear < linesNeeded {
		linesToClear = linesNeeded
	}

	// Clear down to eliminate any residual wrapped lines
	for i := 1; i < linesToClear; i++ {
		s.sendBack("\033[B") // Move down one line
		s.sendBack("\033[K") // Clear line
	}

	// Move back up to the original line position
	if linesToClear > 1 {
		s.sendBack(fmt.Sprintf("\033[%dA", linesToClear-1))
	}

	// Position cursor at start of line
	s.sendBack("\r")

	// Write prompt
	s.sendBack(string(prompt))

	// Apply syntax highlighting and write buffer
	tt2, inString, inString2 := RyeHighlight(text, s.lastLineString, s.lastLineBacktick, s.columns)
	s.sendBack(tt2)
	s.inString = inString
	s.inString2 = inString2

	// Calculate cursor position accounting for line wrapping
	cursorTotalPos := pLen + pos
	cursorLine := cursorTotalPos / s.columns
	cursorCol := cursorTotalPos % s.columns

	// Move cursor to correct position
	if cursorLine > 0 {
		// Move down to the correct line
		s.sendBack(fmt.Sprintf("\033[%dB", cursorLine))
	}

	// Move to correct column
	s.sendBack("\r")
	if cursorCol > 0 {
		s.sendBack(fmt.Sprintf("\033[%dC", cursorCol))
	}

	// Update state for next refresh
	s.prevLines = linesNeeded

	// Show cursor after redrawing is complete
	s.sendBack("\033[?25h")

	return nil
}

// refreshSingleLine_NO_WRAP updates the display for a single line input.
// It handles cursor positioning and syntax highlighting, with proper line wrap handling.
func (s *MLState) refreshSingleLine_NO_WRAP(prompt []rune, buf []rune, pos int) error {
	if s.columns <= 6 {
		return fmt.Errorf("terminal width too small: %d columns", s.columns)
	}

	pLen := countGlyphs(prompt)
	bLen := countGlyphs(buf)
	text := string(buf)

	// Calculate how many terminal lines the content will actually occupy
	// This accounts for terminal line wrapping behavior
	totalWidth := pLen + bLen
	linesNeeded := 1
	if totalWidth > s.columns {
		linesNeeded = (totalWidth + s.columns - 1) / s.columns // Ceiling division
	}

	// Hide cursor before redrawing to prevent blinking
	s.sendBack("\033[?25l")

	// Move cursor to beginning of current line
	s.sendBack("\r")

	// Calculate the actual number of terminal rows to clear
	// Use the maximum of previous lines and current lines needed, but be more conservative
	maxLinesToClear := s.prevLines
	if linesNeeded > maxLinesToClear {
		maxLinesToClear = linesNeeded
	}

	// Clear current line and all lines that might contain old content
	s.sendBack("\033[K") // Clear current line

	// In WASM mode (xterm.js), skip multi-line clearing as it causes scrolling issues
	// when the cursor is at the bottom of the terminal buffer
	if maxLinesToClear > 1 && !s.isWasmMode {
		if s.inTabCompletion {
			// During tab completion: Use the old method that prevents scrolling
			// This preserves the existing behavior for tab completion
			if maxLinesToClear < 3 {
				maxLinesToClear = 3 // Always clear at least 3 lines to be safe
			}

			// Clear additional lines by moving down and clearing each one
			for i := 1; i < maxLinesToClear; i++ {
				s.sendBack("\033[B") // Move down one line
				s.sendBack("\033[K") // Clear line
			}

			// Move back up to the original line position
			s.sendBack(fmt.Sprintf("\033[%dA", maxLinesToClear-1))
		} else {
			// During normal console operation: Use a more robust clearing approach
			// First, try to clear downward without creating new lines
			currentPos := 0
			for i := 1; i < maxLinesToClear && currentPos < 10; i++ { // Limit to prevent infinite scrolling
				s.sendBack("\033[B") // Move down one line
				s.sendBack("\033[K") // Clear line
				currentPos++
			}

			// Move back up to our starting position
			if currentPos > 0 {
				s.sendBack(fmt.Sprintf("\033[%dA", currentPos))
			}
		}
	}

	// Position cursor at start of line
	s.sendBack("\r")

	// Write prompt
	s.sendBack(string(prompt))

	// Apply syntax highlighting and write buffer
	tt2, inString, inString2 := RyeHighlight(text, s.lastLineString, s.lastLineBacktick, s.columns)
	s.sendBack(tt2)
	s.inString = inString
	s.inString2 = inString2

	// Calculate cursor position accounting for line wrapping
	cursorTotalPos := pLen + pos
	cursorLine := 0
	cursorCol := cursorTotalPos

	if s.columns > 0 && cursorTotalPos >= s.columns {
		cursorLine = cursorTotalPos / s.columns
		cursorCol = cursorTotalPos % s.columns
	}

	// Move cursor to correct position
	if cursorLine > 0 {
		// Move down to the correct line
		s.sendBack(fmt.Sprintf("\033[%dB", cursorLine))
	}

	// Move to correct column
	s.sendBack("\r")
	if cursorCol > 0 {
		s.sendBack(fmt.Sprintf("\033[%dC", cursorCol))
	}

	// Update state for next refresh - be more conservative about tracking lines
	s.prevLines = linesNeeded

	// Show cursor after redrawing is complete
	s.sendBack("\033[?25h")

	return nil
}

func getLengthOfLastLine(input string) (int, bool) {
	if !strings.Contains(input, "\n") {
		return utf8.RuneCountInString(input), false
	}

	lines := strings.Split(input, "\n")
	lastLine := lines[len(lines)-1]

	// Return a rune count because the prompt cursor position is a rune index.
	return utf8.RuneCountInString(lastLine), true
}

// checkIncompleteBlock checks if the accumulated text has unbalanced braces/brackets/parens
func (s *MLState) checkIncompleteBlock(text string) bool {
	openBraces := 0
	openBrackets := 0
	openParens := 0
	inString := false
	stringChar := ' '

	for _, char := range text {
		// Handle string literals to avoid counting brackets inside strings
		if (char == '"' || char == '`') && (stringChar == ' ' || stringChar == char) {
			if !inString {
				inString = true
				stringChar = char
			} else {
				inString = false
				stringChar = ' '
			}
			continue
		}

		if !inString {
			switch char {
			case '{':
				openBraces++
			case '}':
				openBraces--
			case '[':
				openBrackets++
			case ']':
				openBrackets--
			case '(':
				openParens++
			case ')':
				openParens--
			}
		}
	}

	// If any delimiters are unbalanced, consider it an incomplete block
	return openBraces > 0 || openBrackets > 0 || openParens > 0
}

// calculateIndentLevel calculates the indentation level based on open braces/brackets/parens
func (s *MLState) calculateIndentLevel(text string) int {
	openBraces := 0
	openBrackets := 0
	openParens := 0
	inString := false
	stringChar := ' '

	for _, char := range text {
		// Handle string literals to avoid counting brackets inside strings
		if (char == '"' || char == '`') && (stringChar == ' ' || stringChar == char) {
			if !inString {
				inString = true
				stringChar = char
			} else {
				inString = false
				stringChar = ' '
			}
			continue
		}

		if !inString {
			switch char {
			case '{':
				openBraces++
			case '}':
				openBraces--
			case '[':
				openBrackets++
			case ']':
				openBrackets--
			case '(':
				openParens++
			case ')':
				openParens--
			}
		}
	}

	// Return total nesting level (each level = 2 spaces)
	return (openBraces + openBrackets + openParens) * 2
}

// MicroPrompt displays a prompt and handles user input with editing capabilities.
// It returns the final input string or an error if the operation was canceled or failed.
// The prompt is displayed with the given text and cursor position.
// The context can be used to cancel the operation.
func (s *MLState) MicroPrompt(prompt string, text string, pos int, ctx1 context.Context) (string, error) {
	if ctx1 == nil {
		return "", fmt.Errorf("context cannot be nil")
	}
	lastIndentLevel := 0
	// history related
	refreshAllLines := false
	historyEnd := ""
	var historyPrefix []string
	historyPos := 0
	historyStale := true
	// historyAction := false // used to mark history related actions
	// killAction := 0        // used to mark kill related actions
	multiline := false
startOfHere:

	// If a dynamic prompt function is set and we're on the first line, use it
	if s.promptFunc != nil && s.currline == 0 {
		prompt = s.promptFunc()
	}

	var p []rune
	var line = []rune(text)

	if s.currline == 0 {
		p = []rune(prompt)
	} else {
		indent := strings.Repeat(" ", lastIndentLevel)
		p = []rune(indent + ".. ")
	}

	// defer s.stopPrompt()

	// if negative or past end put to the end
	if pos < 0 || len(line) < pos {
		pos = len(line)
	}
	// if len of line is > 0 then refresh
	// if len(line) > 0 {
	err := s.refresh(p, line, pos)
	if err != nil {
		return "", err
	}
	// }
	// var next string

	// LBL restart:
	//	s.startPrompt()
	//	s.getColumns()
	s.getColumns()
	// traceTop(strconv.Itoa(s.columns)+"**", 0)

	histPrev := func() {
		if historyStale {
			historyPrefix = s.getHistoryByPrefix(string(line))
			historyPos = len(historyPrefix)
			historyStale = false
		}
		if historyPos > 0 {
			if historyPos == len(historyPrefix) {
				historyEnd = string(line)
			}
			historyPos--
			line = []rune(historyPrefix[historyPos])
			pos, multiline = getLengthOfLastLine(string(line)) // TODO
			if multiline {
				s.lines = strings.Split(string(line), "\n")
				s.currline = len(s.lines) - 1
				line = []rune(s.lines[len(s.lines)-1])
				refreshAllLines = true
				s.inString = false
				s.inString2 = false
			}
			s.needRefresh = true
		} else {
			s.doBeep()
		}
	}

	histNext := func() {
		if historyStale {
			historyPrefix = s.getHistoryByPrefix(string(line))
			historyPos = len(historyPrefix)
			historyStale = false
		}
		if historyPos < len(historyPrefix) {
			historyPos++
			if historyPos == len(historyPrefix) {
				line = []rune(historyEnd)
			} else {
				line = []rune(historyPrefix[historyPos])
			}
			pos, multiline = getLengthOfLastLine(string(line))
			if multiline {
				s.lines = strings.Split(string(line), "\n")
				s.currline = len(s.lines) - 1
			}
			s.needRefresh = true
		} else {
			s.doBeep()
		}
	}

	// JM
	//	s_instr := 0

	// log.Println("MicroPrompt started")

	// mainLoop:
	for {
		select {
		case <-ctx1.Done():
			log.Println("Context canceled")
			fmt.Println("Exiting due to cancelation")
			return "", fmt.Errorf("operation canceled by context")
		case next, ok := <-s.next:
			if !ok {
				return "", fmt.Errorf("event channel closed")
			}
			if s.next == nil {
				return "", fmt.Errorf("event channel is nil")
			}

			// trace("POS: ")
			// trace(pos)
			// log.Printf("Received key event: Key='%s', Code=%d, Ctrl=%t, Alt=%t, Shift=%t", next.Key, next.Code, next.Ctrl, next.Alt, next.Shift)

			// Debug: Check for Ctrl+Z specifically
			if next.Ctrl && (strings.ToLower(next.Key) == "z" || next.Code == 26) {
				log.Println("Detected Ctrl+Z!")
			}

			// s.sendBack(next)
			// err := nil
			// LBL haveNext:
			/* if err != nil {
				if s.shouldRestart != nil && s.shouldRestart(err) {
					goto restart
				}
				return "", err
			}*/

			// historyAction = false
			//switch v := next.(type) {
			//case string:
			//}
			/* if pos == len(line) && !s.multiLineMode &&
			len(p)+len(line) < s.columns*4 && // Avoid countGlyphs on large lines
			countGlyphs(p)+countGlyphs(line) < s.columns-1 {*/
			///// pLen := countGlyphs(p)
		haveNext:
			// Keep the rune cursor position valid before handling any key. This
			// protects editing operations from stale positions after history
			// navigation or other line replacements.
			if pos < 0 {
				pos = 0
			} else if pos > len(line) {
				pos = len(line)
			}
			if next.Ctrl {
				switch strings.ToLower(next.Key) {
				// next line0,
				/* ctrl+n for newline ... we don't need this also case "n":
				historyStale = true
				s.lastLineString = false
				s.sendBack(fmt.Sprintf("%s\n%s", color_emph, reset)) // ⏎
				if s.inString {
					s.lastLineString = true
				}
				// DONT SEND LINE BACK BUT STORE IT
				// s.enterLine(string(line) + " ")
				s.currline += 1
				s.lines = append(s.lines, string(line))
				pos = 0
				multiline = true
				line = make([]rune, 0)
				trace(line)
				goto startOfHere */
				case "c":
					/* return "", ErrPromptAborted
					line = line[:0]
					pos = 0
					s.restartPrompt() */
					fmt.Println("[ Ctrl+C detected in Microliner , Use Ctrl+D to Exit ]")
					// return "", nil
				case "d":
					/* return "", ErrPromptAborted
					line = line[:0]
					pos = 0
					s.restartPrompt() */
					fmt.Println("Ctrl+D detected in Microliner")
					return "", fmt.Errorf("input canceled with Ctrl+D")
				case "a":
					pos = 0
					// s.needRefresh = true
				case "e":
					pos = len(line)
					// s.needRefresh = true
				case "b":
					if pos > 0 {
						pos -= len(getSuffixGlyphs(line[:pos], 1))
						//s.needRefresh = true
					} else {
						s.doBeep()
					}
				case "f": // right
					if pos < len(line) {
						pos += len(getPrefixGlyphs(line[pos:], 1))
						// s.needRefresh = true
					} else {
						s.doBeep()
					}
				case "k": // delete remainder of line
					if pos >= len(line) {
						s.doBeep()
					} else {
						cutText := line[pos:]
						s.addToKillRing(cutText, 0) // Add to kill ring in normal mode
						s.resetYankTracking()       // Reset since line content changed
						line = line[:pos]
						s.needRefresh = true
					}
				case "l":
					s.eraseScreen()
					s.needRefresh = true
				case "u": // delete to beginning of line
					if pos == 0 {
						s.doBeep()
					} else {
						cutText := line[:pos]
						s.addToKillRing(cutText, 0) // Add to kill ring in normal mode
						s.resetYankTracking()       // Reset since line content changed
						line = line[pos:]
						pos = 0
						s.needRefresh = true
					}
				case "w": // cut word before cursor
					if pos <= 0 {
						s.doBeep()
					} else {
						// Find start of current word
						newPos := pos
						// Skip trailing whitespace
						for newPos > 0 && unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Skip non-whitespace (the word itself)
						for newPos > 0 && !unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						if newPos < pos {
							cutText := line[newPos:pos]
							s.addToKillRing(cutText, 0) // Add to kill ring in normal mode
							s.resetYankTracking()       // Reset since line content changed
							line = append(line[:newPos], line[pos:]...)
							pos = newPos
							s.needRefresh = true
						}
					}
				case "y": // yank (paste) from kill ring
					if s.killRing != nil && len(s.killRing) > 0 {
						yankText := s.yankFromKillRing(0) // Get most recent
						if yankText != nil {
							line = append(line[:pos], append(yankText, line[pos:]...)...)
							s.lastYankPos = pos           // Track where we inserted
							s.lastYankLen = len(yankText) // Track what we inserted
							pos += len(yankText)
							s.needRefresh = true
							s.killPos = 0 // Reset for Alt+y cycling
						}
					} else {
						s.doBeep()
					}
				case "p": // previous line in history
					histPrev()
				case "n":
					histNext()
				case "r": // Ctrl+R → history search with browse
					line, pos, next, _ = s.historySearch(p, line, pos)
					goto haveNext
				case "s": // seek - cycles through modes: 0=context, 1=word index, 2=generics by Res kind
					// Check if generic methods mode is available (Res has kind with methods)
					hasGenericMethods := false
					if s.programState != nil && s.programState.Res != nil {
						kindIdx := s.programState.Res.GetKind()
						methods := s.programState.Gen.GetMethods(kindIdx)
						hasGenericMethods = len(methods) > 0
					}

					// Cycle through available modes: 0 → 1 → (2 if available) → 0
					s.ctrlSMode++
					if s.ctrlSMode == 2 && !hasGenericMethods {
						s.ctrlSMode = 0 // Skip methods mode if no methods available
					}
					if s.ctrlSMode > 2 {
						s.ctrlSMode = 0
					}
					// Mode indicator is shown in displayTabSuggestions, not here
					line, pos, next, _ = s.tabComplete(p, line, pos, s.ctrlSMode)
					goto haveNext
				case "x": // display last returned value interactively, or word info if in tab completion
					if s.inTabCompletion && s.currentTabWord != "" && s.programState != nil {
						// We're in tab completion mode - show word information
						s.sendBack("\n") // Move to a new line

						// Get word information
						wordInfo := FindWordInfo(s.programState, s.currentTabWord)
						if wordInfo != "" {
							fmt.Print(wordInfo)
						} else {
							fmt.Printf("No documentation found for '%s'\n", s.currentTabWord)
						}

						// Force refresh to redraw the prompt
						s.needRefresh = true

					} else if s.programState != nil && s.programState.Res != nil && s.displayValue != nil {
						// Move to a new line
						s.sendBack("\n")

						// Call displayValue with interactive=true to show the interactive display
						returnedObj, _ := s.displayValue(s.programState, s.programState.Res, true)

						// If a selection was made (not escaped), update the result
						if returnedObj != nil {
							s.programState.Res = returnedObj
							// Notify the REPL about the selection so it can update prevResult
							if s.onValueSelected != nil {
								s.onValueSelected(returnedObj)
							}
							p := ""
							if env.IsPointer(s.programState.Res) {
								p = "Ref"
							}
							resultStr := s.programState.Res.Inspect(*s.programState.Idx)
							fmt.Print("\033[38;5;37m" + p + resultStr + "\x1b[0m")
						} else {
							fmt.Println("NIL RETURNED")
						}

						// Force refresh to redraw the prompt
						s.needRefresh = true
					} else {
						s.doBeep() // No result to display
					}
				case "z": // suspend process (Ctrl+Z)
					if err := SuspendProcess(); err != nil {
						return "", err
					}
					// If we reach here, the process was resumed
					fmt.Println("Process is resumed")
					s.needRefresh = true
					// Add new case for Ctrl+Backspace
				case "backspace": // or check `next.Code == 8` if needed
					if pos <= 0 {
						s.doBeep()
					} else {
						// Find the start of the current word
						newPos := pos
						// Skip trailing whitespace
						for newPos > 0 && unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Skip non-whitespace (the word itself)
						for newPos > 0 && !unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Delete from newPos to pos
						line = append(line[:newPos], line[pos:]...)
						pos = newPos
						s.needRefresh = true
					}
				}
			} else if next.Alt {
				switch strings.ToLower(next.Key) {
				case "b":
					if pos > 0 {
						var spaceHere, spaceLeft, leftKnown bool
						for {
							pos--
							if pos == 0 {
								break
							}
							if leftKnown {
								spaceHere = spaceLeft
							} else {
								spaceHere = unicode.IsSpace(line[pos])
							}
							spaceLeft, leftKnown = unicode.IsSpace(line[pos-1]), true
							if !spaceHere && spaceLeft {
								break
							}
						}
					} else {
						s.doBeep()
					}
				case "f":
					if pos < len(line) {
						var spaceHere, spaceLeft, hereKnown bool
						for {
							pos++
							if pos == len(line) {
								break
							}
							if hereKnown {
								spaceLeft = spaceHere
							} else {
								spaceLeft = unicode.IsSpace(line[pos-1])
							}
							spaceHere, hereKnown = unicode.IsSpace(line[pos]), true
							if spaceHere && !spaceLeft {
								break
							}
						}
					} else {
						s.doBeep()
					}
				case "d": // Delete next word
					if pos == len(line) {
						s.doBeep()
						break
					}
					// Remove whitespace to the right
					var buf []rune // Store the deleted chars in a buffer
					for {
						if pos == len(line) || !unicode.IsSpace(line[pos]) {
							break
						}
						buf = append(buf, line[pos])
						line = append(line[:pos], line[pos+1:]...)
					}
					// Remove non-whitespace to the right
					for {
						if pos == len(line) || unicode.IsSpace(line[pos]) {
							break
						}
						buf = append(buf, line[pos])
						line = append(line[:pos], line[pos+1:]...)
					}
					s.addToKillRing(buf, 0) // Add to kill ring in normal mode
					s.resetYankTracking()   // Reset since line content changed
					s.needRefresh = true
				case "y": // yank previous (cycle through kill ring)
					if s.killRing != nil && len(s.killRing) > 1 && s.lastYankLen > 0 &&
						s.lastYankPos <= len(line) && s.lastYankPos+s.lastYankLen <= len(line) {
						// Only proceed if we can safely replace the last yank
						s.killPos++ // Move to next older entry
						if s.killPos >= len(s.killRing) {
							s.killPos = 0 // Wrap around
						}
						yankText := s.yankFromKillRing(s.killPos)
						if yankText != nil {
							// Remove the previously yanked text
							line = append(line[:s.lastYankPos], line[s.lastYankPos+s.lastYankLen:]...)
							// Insert the new yank at the same position
							line = append(line[:s.lastYankPos], append(yankText, line[s.lastYankPos:]...)...)
							// Update cursor position to end of new yank
							pos = s.lastYankPos + len(yankText)
							// Update tracking for potential next Alt+y
							s.lastYankLen = len(yankText)
							s.needRefresh = true
						}
					} else {
						s.doBeep()
					}
				case "n": // next line in history
					histNext()
					//			case "bs": // Erase word
					//				pos, line, killAction = s.eraseWord(pos, line, killAction)

				case string(0x7f): // or check `next.Code == 8` if needed
					if pos <= 0 {
						s.doBeep()
					} else {
						// Find the start of the current word
						newPos := pos
						// Skip trailing whitespace
						for newPos > 0 && unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Skip non-whitespace (the word itself)
						for newPos > 0 && !unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Delete from newPos to pos
						line = append(line[:newPos], line[pos:]...)
						pos = newPos
						s.needRefresh = true
					}
				}
			} else {
				// Check for Ctrl+Z by ASCII code (26) regardless of other flags
				if next.Code == 26 {
					log.Println("Detected Ctrl+Z by ASCII code 26!")
					if err := SuspendProcess(); err != nil {
						return "", err
					}
					// If we reach here, the process was resumed
					s.needRefresh = true
					continue
				}

				switch next.Code {
				case 13: // Enter Newline
					// When navigating within a history-loaded multiline block,
					// s.lines[s.currline] already holds the current line (Up arrow saves it).
					// Save any edits back and build allText without duplicating.
					if multiline && s.currline < len(s.lines) {
						s.lines[s.currline] = string(line)
					}
					var allText string
					if multiline && s.currline < len(s.lines) {
						allText = strings.Join(s.lines, "\n")
					} else {
						allText = strings.Join(s.lines, "\n") + string(line)
					}
					inIncompleteBlock := s.checkIncompleteBlock(allText)

					if s.inString || s.inString2 || inIncompleteBlock {
						historyStale = true
						s.lastLineString = false
						s.lastLineBacktick = false
						s.sendBack("\n") // Just send newline without color formatting
						if s.inString {
							s.lastLineString = true
						}
						if s.inString2 {
							s.lastLineBacktick = true
						}
						if multiline && s.currline < len(s.lines)-1 {
							// Within a history block with more lines below: move to next line
							s.currline += 1
							line = []rune(s.lines[s.currline])
							pos = len(line)
						} else {
							// At the end (fresh multiline or last line of history block): add blank line
							s.lines = append(s.lines, string(line))
							pos = 0
							multiline = true
							s.currline += 1
							line = make([]rune, 0)
						}
						trace(line)
						goto startOfHere
					}
					// Tab completion cleanup is handled automatically in defer
					historyStale = true
					s.lastLineString = false
					s.lastLineBacktick = false
					s.sendBack("\n")
					xx := ""
					if multiline {
						if s.currline > len(s.lines)-1 {
							s.lines = append(s.lines, string(line))
						} else {
							s.lines[s.currline] = string(line)
							if len(s.lines) > s.currline+1 {
								// Move cursor to the last displayed line, not past it
								CurDown(len(s.lines) - 1 - s.currline)
								fmt.Println("")
							}
						}
						xx = s.enterLine(strings.Join(s.lines, "\n"))
					} else {
						xx = s.enterLine(string(line))

					}
					pos = 0
					multiline = false
					if xx == "next line" {
						multiline = true
					} else {
						s.sendBack("") // WW?
					}
					s.currline = 0
					s.lines = make([]string, 0)
					line = make([]rune, 0)
					trace(line)
					goto startOfHere
				case 8: // Backspace
					if pos <= 0 {
						// In multiline mode: Backspace on an empty continuation line merges back
						// into the previous line (cursor moves up to end of previous line).
						if multiline && s.currline > 0 && len(line) == 0 {
							CurUp(1)
							s.currline--
							line = []rune(s.lines[s.currline])
							s.lines = s.lines[:s.currline] // drop the empty line we were on
							pos = len(line)
							if s.currline == 0 && len(s.lines) == 0 {
								multiline = false
							}
							s.resetYankTracking() // Line content changed
							s.needRefresh = true
						} else {
							s.doBeep()
						}
					} else {
						s.resetYankTracking() // Line content changed
						// pos += 1
						n := len(getSuffixGlyphs(line[:pos], 1))

						// Ensure we don't go negative with the slice bounds
						startPos := pos - n
						if startPos < 0 {
							startPos = 0
						}

						trace("<---line--->")
						trace(line[:startPos])
						trace(line[pos:])
						trace(n)
						trace(pos)
						trace(line)

						// Safely perform the slice operation
						line = append(line[:startPos], line[pos:]...)
						trace(line)
						pos = startPos
						s.needRefresh = true
					}
				case 127: // Alt+Backspace (Delete word)
					if pos <= 0 {
						s.doBeep()
					} else {
						// Find the start of the current word
						newPos := pos
						// Skip trailing whitespace
						for newPos > 0 && unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Skip non-whitespace (the word itself)
						for newPos > 0 && !unicode.IsSpace(line[newPos-1]) {
							newPos--
						}
						// Delete from newPos to pos
						line = append(line[:newPos], line[pos:]...)
						pos = newPos
						s.needRefresh = true
					}
				case 9: // Tab completion
					// Auto-detect best mode based on context:
					// - If typing ".word" or "|word" with Res that has methods → mode 2
					// - Otherwise → mode 0 (local context)
					tabMode := s.determineAutoMode(line)
					s.ctrlSMode = tabMode // Sync so Ctrl+S cycles from here
					line, pos, next, _ = s.tabComplete(p, line, pos, tabMode)
					goto haveNext
				case 46: // '.' key
					// If '.' is the first non-space on the line, trigger generic methods completion; otherwise treat as regular '.' insert
					ls := strings.TrimLeft(string(line), " \t")
					if len(ls) == 0 { // fresh line
						// Insert '.' then open completion (prefer methods mode)
						line = append(line[:pos], append([]rune{'.'}, line[pos:]...)...)
						pos++
						mode := 0
						if s.programState != nil && s.programState.Res != nil {
							kindIdx := s.programState.Res.GetKind()
							if len(s.programState.Gen.GetMethods(kindIdx)) > 0 {
								mode = 2
							}
						}
						s.ctrlSMode = mode
						line, pos, next, _ = s.tabComplete(p, line, pos, mode)
						goto haveNext
					} else {
						// Regular '.' insertion in the middle of text
						line = append(line[:pos], append([]rune{'.'}, line[pos:]...)...)
						pos++
						s.needRefresh = true
					}
				case 39: // Right
					if pos < len(line) {
						pos += len(getPrefixGlyphs(line[pos:], 1))
					} else {
						s.doBeep()
					}
				case 37: // Left
					if pos > 0 {
						pos -= len(getSuffixGlyphs(line[:pos], 1))
						traceTop(pos, 3)
					} else {
						s.doBeep()
					}
				case 38: // Up
					if multiline && s.currline > 0 {
						// Navigate upward within the multiline block
						CurUp(1)
						// append the last line -- only when in last line but ok for now
						if s.currline > len(s.lines)-1 {
							s.lines = append(s.lines, string(line))
						} else {
							s.lines[s.currline] = string(line)
						}
						s.currline -= 1                    // later increment
						line = []rune(s.lines[s.currline]) // + "⏎")
						if pos > len(line) {
							pos = len(line)
						}
					} else if multiline && s.currline == 0 {
						// At the top of a multiline history block: clear the continuation
						// lines below and resume normal (single-line) history navigation.
						numBelow := len(s.lines) - 1
						for i := 0; i < numBelow; i++ {
							s.sendBack("\033[B\r\033[K") // move down, clear line
						}
						if numBelow > 0 {
							s.sendBack(fmt.Sprintf("\033[%dA", numBelow))
						}
						multiline = false
						s.currline = 0
						s.lines = make([]string, 0)
						s.lastLineString = false
						s.lastLineBacktick = false
						s.inString = false
						s.inString2 = false
						lastIndentLevel = 0
						histPrev()
					} else {
						histPrev()
					}
				case 40: // Down
					if multiline {
						if s.currline < len(s.lines)-1 {
							CurDown(1)
							// append the last line -- only when in last line but ok for now
							s.lines[s.currline] = string(line)
							s.currline += 1                    // later increment
							line = []rune(s.lines[s.currline]) // + "⏎...")
							if pos > len(line) {
								pos = len(line)
							}
						}
					} else {
						histNext()
					}
				case 36: // Home
					pos = 0
				case 35: // End
					pos = len(line)
				case 27: // Escape
					if multiline {
						// Cancel multiline input: move cursor past all continuation lines,
						// emit a newline, then reset state and jump to a fresh prompt.
						linesToEnd := len(s.lines) - s.currline
						if linesToEnd > 0 {
							CurDown(linesToEnd)
						}
						s.sendBack("\n")
						multiline = false
						s.currline = 0
						s.lines = make([]string, 0)
						line = make([]rune, 0)
						pos = 0
						s.lastLineString = false
						s.lastLineBacktick = false
						s.inString = false
						s.inString2 = false
						lastIndentLevel = 0
						goto startOfHere
					}

				default:
					// Tab completion cleanup is handled automatically in tabComplete defer

					vs := []rune(next.Key)
					if len(vs) == 0 {
						break
					}
					v := vs[0]

					s.resetYankTracking() // Reset yank tracking since we're adding text

					if pos >= len(line) {
						line = append(line, v)
						//s.sendBack(fmt.Sprintf("%c", v))
						s.needRefresh = true // JM ---
						pos++
					} else {
						line = append(line[:pos], append([]rune{v}, line[pos:]...)...)
						pos++
						s.needRefresh = true
					}
				}
			}

			// Always refresh to keep display up to date
			// log.Println("MICROPROMPT 2")
			if refreshAllLines {
				// log.Println("REFRESH ALL LINES")
				for i, line1 := range s.lines {
					if i == 0 {
						p = []rune(prompt)
					} else {
						fmt.Println("") // turn to sendback
						// Check if we're in an incomplete block vs incomplete string
						allText := strings.Join(s.lines[:i+1], "\n")
						if s.checkIncompleteBlock(allText) {
							// Use distinctive prompt for incomplete blocks with indentation
							lastIndentLevel = s.calculateIndentLevel(allText)
							indent := strings.Repeat(" ", lastIndentLevel)
							p = []rune(indent + " > ")
							s.inBlock = true
						} else {
							// Use regular multiline prompt for strings etc
							p = []rune("-> ")
							s.inBlock = false
						}
					}
					err := s.refresh(p, []rune(line1), pos)
					if err != nil {
						fmt.Println("Exiting due to error at refreshAllLines")
						return "", err
					}
				}
				refreshAllLines = false
			} else {
				// log.Println("SINGLE LINE REFRESH")
				if s.currline == 0 {
					p = []rune(prompt)
				} else {
					// Check if we're in an incomplete block vs incomplete string
					allText := strings.Join(s.lines, "\n") + string(line)
					if s.checkIncompleteBlock(allText) {
						// Use distinctive prompt for incomplete blocks with indentation
						lastIndentLevel = s.calculateIndentLevel(allText)
						indent := strings.Repeat(" ", lastIndentLevel)
						p = []rune(indent + " > ")
						s.inBlock = true
					} else {
						// Use regular multiline prompt for strings etc
						p = []rune("-> ")
						s.inBlock = false
					}
				}
				err := s.refresh(p, line, pos)
				if err != nil {
					fmt.Println("Exiting due to error at refresh")
					return "", fmt.Errorf("refresh error: %w", err)
				}
			}
		}
	}
	// return string(line), nil
}

// extractCurrentWord extracts the word at the cursor position for tab completion
func (s *MLState) extractCurrentWord(line string, pos int) string {
	runes := []rune(line)
	if pos < 0 || pos > len(runes) {
		return ""
	}
	prefix := string(runes[:pos])

	// Parse word context similar to the REPL completer
	var wordpart string
	spacePos := strings.LastIndex(prefix, " ")

	if spacePos < 0 {
		wordpart = prefix
	} else {
		wordpart = strings.TrimSpace(prefix[spacePos:])
	}

	// Remove op-prefix ("." or "|") if present, but keep the prefix for context
	if strings.HasPrefix(wordpart, ".") || strings.HasPrefix(wordpart, "|") {
		return wordpart
	}

	return wordpart
}
