//go:build !b_norepl && !wasm && !js

package console

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	// "github.com/eiannone/keyboard"
	"github.com/refaktor/keyboard"

	"github.com/refaktor/rye/baseio"
	"github.com/refaktor/rye/env"
	"github.com/refaktor/rye/evaldo"
	"github.com/refaktor/rye/loader"
	"github.com/refaktor/rye/term"
)

var (
	history_fn = filepath.Join(os.TempDir(), ".rye_console_history")
	names      = []string{"add", "join", "return", "fn", "fail", "if"}
)

type ShellEd struct {
	CurrObj env.Function
	Pause   bool
	Askfor  []string
	Mode    string
	Return  env.Object
}

// completeContextPath resolves the parent of the segment being typed and offers
// only words bound in that context. A trailing slash matches every local word.
func completeContextPath(es *env.ProgramState, linePrefix, opPrefix, filterPart string) []string {
	path := strings.Split(filterPart, "/")
	if len(path) < 2 {
		return nil
	}
	ctx := es.Ctx
	for _, segment := range path[:len(path)-1] {
		if ctx == nil || segment == "" {
			return nil
		}
		if segment == "_@" {
			ctx = ctx.Parent
			continue
		}
		index, ok := es.Idx.GetIndex(segment)
		if !ok {
			return nil
		}
		value, ok := ctx.Get(index)
		if !ok {
			return nil
		}
		ctx, ok = value.(*env.RyeCtx)
		if !ok {
			return nil
		}
	}
	if ctx == nil {
		return nil
	}
	prefix := strings.ToLower(path[len(path)-1])
	base := linePrefix + opPrefix + strings.Join(path[:len(path)-1], "/") + "/"
	var completions []string
	for key := range ctx.GetState() {
		word := es.Idx.GetWord(key)
		if strings.HasPrefix(strings.ToLower(word), prefix) {
			completions = append(completions, base+word)
		}
	}
	return completions
}

func genPrompt(shellEd *ShellEd, line string, multiline bool) (string, string) {
	if shellEd != nil && shellEd.Mode != "" {
		a := shellEd.Askfor
		if len(a) > 0 {
			x := a[0]
			a = a[1:]
			shellEd.Askfor = a
			return "{ Rye - value of " + x + " } ", x
		} else if shellEd.Return == nil {
			return "{ Rye - expected return value } ", "<-return->"
		}
		return "{ Rye " + shellEd.Mode + "} ", ""
	} else {
		if len(line) > 0 {
			return "        ", ""
		} else {
			if multiline {
				return " > ", ""
			} else {
				return "×> ", ""
			}
		}
	}
}

func maybeDoShedCommands(line string, es *env.ProgramState, shellEd *ShellEd) {
	//fmt.Println(shellEd)
	line1 := strings.Split(line, " ")
	block := shellEd.CurrObj.Body
	switch line1[0] {
	case "#ra":
		//es.Res.Trace("ADD1")
		block.Series.Append(es.Res)
		//es.Res.Trace("ADD2")
	case "#in":
		//fmt.Println("in")
		//es.Res.Trace("*es.Idx")
		//b := es.Res.(env.Block)
		//fmt.Println(es.Res)
		shellEd.Mode = "fn"
		fn := es.Res.(env.Function)
		words := fn.Spec.Series.GetAll()
		for _, x := range words {
			shellEd.Askfor = append(shellEd.Askfor, es.Idx.GetWord(x.(env.Word).Index))
		}
		shellEd.CurrObj = es.Res.(env.Function)
		//fmt.Println(shellEd)
	case "#ls":
		fmt.Println(shellEd.CurrObj.Inspect(*es.Idx))
	case "#s":
		i := es.Idx.IndexWord(line1[1])
		es.Ctx.Set(i, shellEd.CurrObj)
	case "#.":
		shellEd.Pause = true
	case "#>":
		shellEd.Pause = false
	case "#out":
		shellEd.Mode = ""
	}
}

func maybeDoShedCommandsBlk(line string, es *env.ProgramState, block *env.Block, shed_pause *bool) {
	//if block != nil {
	//block.Trace("TOP")
	//}
	line1 := strings.Split(line, " ")
	switch line1[0] {
	case "#in":
		//fmt.Println("in")
		//es.Res.Trace("*es.Idx")
		//b := es.Res.(env.Block)
		*block = es.Res.(env.Block)
		//block.Trace("*es.Idx")
	case "#ls":
		fmt.Println(block.Inspect(*es.Idx))
	case "#ra":
		//es.Res.Trace("ADD1")
		block.Series.Append(es.Res)
		//es.Res.Trace("ADD2")
	case "#s":
		i := es.Idx.IndexWord(line1[1])
		es.Ctx.Set(i, *block)
	case "#,":
		*shed_pause = true
	case "#>":
		*shed_pause = false
	case "#out":
		block = nil
	}
}

// terminal commands from buger/goterm

// Clear screen
func Clear() {
	fmt.Print("\033[2J")
}

// Move cursor to given position
func MoveCursor(x int, y int) {
	fmt.Printf("\033[%d;%dH", y, x)
}

// Move cursor up relative the current position
func MoveCursorUp(bias int) {
	fmt.Printf("\033[%dA", bias)
}

// Move cursor down relative the current position
func MoveCursorDown(bias int) {
	fmt.Printf("\033[%dB", bias)
}

// Move cursor forward relative the current position
func MoveCursorForward(bias int) {
	fmt.Printf("\033[%dC", bias)
}

// Move cursor backward relative the current position
func MoveCursorBackward(bias int) {
	fmt.Printf("\033[%dD", bias)
}

type Repl struct {
	ps *env.ProgramState
	ml *term.MLState

	dialect     string
	showResults bool

	fullCode string

	stack         *env.EyrStack // part of PS no ... move there, remove here
	prevResult    env.Object
	captureStdout bool
	replaying     bool
}

func (r *Repl) recieveMessage(message string) {
	fmt.Print(message)
}

func (r *Repl) recieveLine(line string) string {
	// Use fmt.Println for terminal output, log.Println for debugging
	// This ensures log messages go to the browser console in WASM mode
	// and don't interfere with terminal output
	// log.Println("RECV LINE: " + line)
	res := r.evalLine(r.ps, line)

	if r.showResults && len(res) > 0 {
		fmt.Print(res)
		fmt.Println() // Add newline after result
	}
	return res
}

func (r *Repl) replayHistory(commands []string) {
	r.replaying = true
	defer func() { r.replaying = false }()
	for _, command := range commands {
		trimmed := strings.TrimSpace(command)
		if trimmed == "" || strings.HasPrefix(trimmed, ";#") {
			continue
		}
		r.recieveLine(command)
	}
}

func (r *Repl) evalLine(es *env.ProgramState, code string) string {
	// No extra newline needed here - proper spacing handled by recieveLine

	if es.LiveObj != nil {
		es.LiveObj.PsMutex.Lock()
		for _, update := range es.LiveObj.Updates {
			fmt.Println("\033[35m((Reloading " + update + "))\033[0m")
			block_, script_ := evaldo.LoadScriptLocalFile(es, *env.NewUri1(es.Idx, "file://"+update))
			es.Res = evaldo.EvaluateLoadedValue(es, block_, script_, true)
		}
		es.LiveObj.ClearUpdates()
		es.LiveObj.PsMutex.Unlock()
	}

	// No need to strip comments here - the loader handles them properly
	// and respects string boundaries (semicolons in strings are not comments)
	lineReal := strings.Trim(code, "\t")

	// More robust multiline input detection
	// Check for explicit multiline indicators or incomplete syntax
	multiline := false

	// 1. Check for explicit continuation character at the end (backslash)
	if len(lineReal) > 0 && strings.HasSuffix(strings.TrimSpace(lineReal), "\\") {
		multiline = true
		// Remove the continuation character for processing
		lineReal = strings.TrimSuffix(strings.TrimSpace(lineReal), "\\")
	}

	// 2. Check for unbalanced brackets/braces/parentheses
	if !multiline {
		// Check the accumulated code (existing + current line) for balanced delimiters
		accumulatedCode := r.fullCode + lineReal

		openBraces := 0
		openBrackets := 0
		openParens := 0
		inString := false
		stringChar := ' '

		for _, char := range accumulatedCode {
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

		// If any delimiters are unbalanced, consider it multiline
		multiline = openBraces > 0 || openBrackets > 0 || openParens > 0
	}

	// 3. Check for incomplete block definitions that end with a colon
	if !multiline && strings.HasSuffix(strings.TrimSpace(lineReal), ":") {
		multiline = true
	}

	output := ""
	if multiline {
		r.fullCode += lineReal + "\n"
	} else {
		r.fullCode += lineReal

		block, genv := loader.LoadStringNoPEG(r.fullCode, false)

		// Check if the result is an error
		if err, isError := block.(env.Error); isError {
			fmt.Println("\033[31mParsing error: " + err.Message + "\033[0m")
			r.fullCode = ""
			return ""
		}

		block1 := block.(env.Block)
		es = env.AddToProgramStateNEWWithLocation(es, &block1, genv)
		// STDIO CAPTURE START

		// Define variables outside if statement
		var r1 *os.File
		var w *os.File
		var err error
		var oldStdout *os.File
		var stdoutCh chan string

		if r.captureStdout {
			// Create a pipe to capture stdout
			r1, w, err = os.Pipe()
			if err != nil {
				log.Printf("Failed to create pipe: %v", err)
				// resultCh <- "Error: Failed to capture output"
				// continue
			}

			// Save the original stdout
			oldStdout = os.Stdout
			// Replace stdout with our pipe writer
			os.Stdout = w

			// Create a channel for the captured output
			stdoutCh = make(chan string)

			// Start a goroutine to read from the pipe
			go func() {
				var buf bytes.Buffer
				_, err := io.Copy(&buf, r1)
				if err != nil {
					log.Printf("Error reading from pipe: %v", err)
				}
				stdoutCh <- buf.String()
			}()
		}

		// EVAL THE DO DIALECT
		if r.dialect == "rye" {
			// Use InErrHandler=true so failures at top level are NOT auto-elevated
			// to errors - the REPL handles the three outcomes below explicitly:
			//   (a) ErrorFlag=true  → real error, display red banner
			//   (b) FailureFlag=true → soft failure, display yellow warning, keep as prevResult
			//   (c) neither         → success, display result
			es.InErrHandler = true
			evaldo.EvalBlockInj(es, r.prevResult, true)
			es.InErrHandler = false
		} else if r.dialect == "eyr" {
			es.Dialect = env.EyrDialect
			evaldo.BatteryEyrEvalBlockHook(es, true)
		} else if r.dialect == "math" {
			idxx, _ := es.Idx.GetIndex("math")
			s1, ok := es.Ctx.Get(idxx)
			if ok {
				switch ss := s1.(type) {
				case *env.RyeCtx: /*  */
					es.Ctx = ss
					// return s1
				}
			}
			res := evaldo.BatteryDialectMathHook(es, block1)
			switch block := res.(type) {
			case env.Block:
				//stack := env.NewEyrStack()
				es.ResetStack()
				ser := es.Ser
				es.Ser = block.Series
				evaldo.BatteryEyrEvalBlockHook(es, false)
				es.Ser = ser
			}
		} else {
			fmt.Println("Unknown dialect: " + r.dialect)
		}

		// Three-way outcome handler:
		// (a) ErrorFlag=true  - real error: show red banner, prevResult NOT updated
		// (b) FailureFlag=true, no error - soft failure: show yellow warning,
		//     store error as prevResult so user can handle it on the next REPL line
		//     with e.g. "|fix { fallback }" or "|check "wrap""
		// (c) neither - success: display result and update prevResult normally
		if es.ErrorFlag {
			evaldo.MaybeDisplayFailureOrError2(es, genv, "console line", true, false)
		} else if es.FailureFlag {
			displayReplFailureWarning(es, genv)
			r.prevResult = es.Res // keep error object so next line can |fix / |check it
		} else {
			if es.Res != nil && es.Res.Type() != env.VoidType {
				r.prevResult = es.Res
				p := ""
				if env.IsPointer(es.Res) {
					p = "Ref"
				}
				resultStr := es.Res.Inspect(*genv)
				if r.dialect == "eyr" {
					resultStr = strings.Replace(resultStr, "Block:", "Stack:", 1) // TODO --- temp / hackish way ... make stack display itself or another approach
				}
				output = fmt.Sprint("\033[38;5;37m" + p + resultStr + "\x1b[0m")
			}
		}

		es.SkipFlag = false // So that errors will again display in full

		if r.captureStdout {
			// STDOUT CAPTURE
			// Close the pipe writer to signal EOF to the reader
			w.Close()

			// Restore the original stdout
			os.Stdout = oldStdout

			// Get the captured stdout
			capturedOutput := <-stdoutCh

			log.Println("CAPTURED STDOUT")
			log.Println(capturedOutput)

			// Close the pipe reader
			r1.Close()
			// STDOUT CAPTURE END
			output = capturedOutput + output
		}
		if !r.replaying {
			r.ml.AppendHistory(code)
		}

		es.ReturnFlag = false
		es.ErrorFlag = false
		es.FailureFlag = false

		// Update both microliner's and REPL's program state references to ensure they're always current
		r.ml.SetProgramState(es)
		r.ps = es

		r.fullCode = ""
		return output
	}

	if !r.replaying {
		r.ml.AppendHistory(code)
	}
	return output
}

// constructKeyEvent maps a rune and keyboard.Key to a util.KeyEvent, which uses javascript key event codes
// only keys used in microliner are mapped
func constructKeyEvent(r rune, k keyboard.Key) term.KeyEvent {
	// fmt.Println(r)
	// fmt.Println(k)
	var ctrl bool
	alt := k == keyboard.KeyEsc
	var code int
	ch := string(r)

	// Check for Ctrl modifier with Backspace
	if k == keyboard.KeyBackspace || k == keyboard.KeyBackspace2 {
		code = 8
		// Ctrl+Backspace might send a different rune (e.g., \x17) or require modifier detection
		if r == '\x17' { // ETB character, common for Ctrl+Backspace in some terminals
			fmt.Println("*")
			ctrl = true
			ch = "backspace"
		}
	}

	switch k {
	case keyboard.KeyCtrlA:
		ch = "a"
		ctrl = true
	case keyboard.KeyCtrlR:
		ch = "r"
		ctrl = true
	case keyboard.KeyCtrlS:
		ch = "s"
		ctrl = true
	case keyboard.KeyCtrlC:
		ch = "c"
		ctrl = true
	case keyboard.KeyCtrlB:
		ch = "b"
		ctrl = true
	case keyboard.KeyCtrlD:
		ch = "d"
		ctrl = true
	case keyboard.KeyCtrlE:
		ch = "e"
		ctrl = true
	case keyboard.KeyCtrlF:
		ch = "f"
		ctrl = true
	case keyboard.KeyCtrlK:
		ch = "k"
		ctrl = true
	case keyboard.KeyCtrlL:
		ch = "l"
		ctrl = true
	case keyboard.KeyCtrlN:
		ch = "n"
		ctrl = true
	case keyboard.KeyCtrlP:
		ch = "p"
		ctrl = true
	case keyboard.KeyCtrlU:
		ch = "u"
		ctrl = true
	case keyboard.KeyCtrlX:
		ch = "x"
		ctrl = true
	case keyboard.KeyCtrlZ:
		ch = "z"
		ctrl = true
	case keyboard.KeyCtrlW:
		ch = "w"
		ctrl = true
	case keyboard.KeyCtrlY:
		ch = "y"
		ctrl = true

	case keyboard.KeyEnter:
		code = 13
	case keyboard.KeyTab:
		code = 9
	case keyboard.KeyBackspace:
		// For Ctrl+Backspace, we need to set a different code
		// to distinguish it from regular backspace
		ch = "backspace"
		ctrl = true
		code = 8 // Use regular backspace code
	case keyboard.KeyBackspace2:
		code = 8
	// Add special handling for Alt+Backspace
	// In many terminals, Alt+key combinations are sent as Escape followed by the key
	// or they might be detected in a platform-specific way
	// We'll add a special case to detect when Alt is pressed with Backspace
	// and map it to the correct event for word deletion
	case keyboard.KeyDelete:
		code = 46
	case keyboard.KeyArrowRight:
		code = 39
	case keyboard.KeyArrowLeft:
		code = 37
	case keyboard.KeyArrowUp:
		code = 38
	case keyboard.KeyArrowDown:
		code = 40
	case keyboard.KeyHome:
		code = 36
	case keyboard.KeyEnd:
		code = 35
	case keyboard.KeySpace:
		ch = " "
		code = 20
		//case keyboard.KeyCtrlBackspace:
		//	ch = "backspace"
		//	ctrl = true
		//	code = 8 // Consistent with plain Backspace
	}
	return term.NewKeyEvent(ch, code, ctrl, alt, false)
}

// displayReplFailureWarning prints a yellow "⚠ FAILURE:" notice for failures that
// ended a REPL line without being handled.  It is intentionally lighter than the
// red RUNTIME ERROR banner - the failure is stored as prevResult so the user can
// recover it on the very next line with e.g. "|fix { fallback }" or "|check "msg"".
func displayReplFailureWarning(es *env.ProgramState, genv *env.Idxs) {
	fmt.Print("\x1b[33m⚠ FAILURE:\x1b[0m ")
	if es.Res != nil {
		fmt.Println(es.Res.Print(*genv))
	} else {
		fmt.Println("(unknown failure)")
	}
}

func isCursorAtBottom() bool { // TODO --- doesn't seem to work and probably don't need it ... test and remove if doesn't work
	// Implement a more robust check for the cursor's position if needed
	// For a simple approximation, you can check if the terminal height matches the current cursor position
	return true || os.Getenv("TERM_LINES") != "" && os.Getenv("TERM_LINES") == os.Getenv("TERM_ROW")
}

func DoRyeRepl(es *env.ProgramState, dialect string, showResults bool, localHist bool, histFile string, initial ...env.Object) {
	DoRyeReplWithOptions(es, dialect, showResults, localHist, histFile, false, initial...)
}

// DoRyeReplWithOptions starts the console. When replayHist is true (and
// localHist is enabled), all entries loaded from the local history file are
// evaluated in order before the interactive prompt starts.
func DoRyeReplWithOptions(es *env.ProgramState, dialect string, showResults bool, localHist bool, histFile string, replayHist bool, initial ...env.Object) { // here because of some odd options we were experimentally adding
	// Configure log to not include date/time prefix for cleaner output
	log.SetFlags(0)

	// Improved error handling for keyboard initialization with terminal fallback
	err := keyboard.Open()
	if err != nil {
		// Check if this is a terminfo/termbox unsupported terminal error
		if strings.Contains(err.Error(), "terminfo") || strings.Contains(err.Error(), "unsupported terminal") {
			// Try falling back to a known-supported terminal type
			originalTerm := os.Getenv("TERM")
			fallbackTerms := []string{"xterm-256color", "xterm", "ansi"}

			var fallbackErr error
			for _, fallbackTerm := range fallbackTerms {
				os.Setenv("TERM", fallbackTerm)
				fallbackErr = keyboard.Open()
				if fallbackErr == nil {
					log.Printf("Warning: TERM=%s not supported by termbox, using %s fallback", originalTerm, fallbackTerm)
					break
				}
			}

			if fallbackErr != nil {
				// Restore original TERM and fail
				os.Setenv("TERM", originalTerm)
				log.Printf("Failed to initialize keyboard: %v (also tried fallback terminals)", err)
				return
			}
		} else {
			log.Printf("Failed to initialize keyboard: %v", err)
			return
		}
	}

	// Register terminal restoration function for suspend/resume
	term.SetTerminalRestoreFunc(func() error {
		// Close the keyboard to reset its state
		if err := keyboard.Close(); err != nil {
			log.Printf("Error closing keyboard during restoration: %v", err)
		}

		// Small delay to allow terminal to settle
		// time.Sleep(50 * time.Millisecond)

		// Reopen the keyboard in raw mode
		if err := keyboard.Open(); err != nil {
			return fmt.Errorf("failed to reinitialize keyboard: %w", err)
		}

		return nil
	})

	// Ensure keyboard is closed when function exits
	defer func() {
		fmt.Println("Closing keyboard...")
		// Clear the restoration function
		term.SetTerminalRestoreFunc(nil)
		if err := keyboard.Close(); err != nil {
			log.Printf("Error closing keyboard: %v", err)
		}
	}()

	c := make(chan term.KeyEvent)
	r := Repl{
		ps:            es,
		dialect:       dialect,
		showResults:   showResults,
		stack:         env.NewEyrStack(),
		captureStdout: false,
	}
	if len(initial) > 0 {
		r.prevResult = initial[0]
	}
	ml := term.NewMicroLiner(c, r.recieveMessage, r.recieveLine)
	r.ml = ml
	ml.SetProgramState(es)
	ml.SetDisplayValueFunc(baseio.DisplayRyeValue)
	ml.SetOnValueSelectedFunc(func(obj env.Object) {
		r.prevResult = obj // Update prevResult when user selects a value via Ctrl+x
	})
	// Dynamic prompt: show context kind when inside a named context (e.g. "os×> ")
	ml.SetPromptFunc(func() string {
		if r.ps.Ctx != nil && r.ps.Ctx.GetKind() > 0 {
			kindName := r.ps.Idx.GetWord(r.ps.Ctx.GetKind())
			return kindName + "×> "
		}
		return "×> "
	})

	// Set the history getter function on ProgramState so builtins can access history
	es.GetHistoryLast = ml.GetHistoryLast

	// Improved error handling for history file operations
	histFn := history_fn
	if histFile != "" {
		histFn = histFile
		log.Printf("Using custom history file: %s", histFn)
	} else if localHist {
		histFn = "local_rye_history"
		log.Printf("Using local history file: %s", histFn)
	} else {
		log.Printf("Using default history file: %s", histFn)
	}

	f, err := os.Open(histFn)
	if err != nil {
		if !localHist || !os.IsNotExist(err) {
			log.Printf("Could not open history file: %v", err)
		}
	} else {
		defer f.Close() // Ensure file is closed even if ReadHistory panics

		if count, err := ml.ReadHistory(f); err != nil {
			log.Printf("Error reading history file: %v", err)
		} else {
			fmt.Printf("Read %d history entries\n", count)
		}
	}

	var replayCommands []string
	if replayHist && localHist {
		replayCommands = ml.GetHistoryLast(term.HistoryLimit)
	}

	// Add timestamp and CWD comment to history start
	if wd, err := os.Getwd(); err == nil {
		ml.AppendHistory(fmt.Sprintf(";# Started: %s in %s", time.Now().Format("2006-01-02 15:04:05"), wd))
	} else {
		ml.AppendHistory(fmt.Sprintf(";# Started: %s", time.Now().Format("2006-01-02 15:04:05")))
	}

	ml.SetCompleter(func(line string, mode int) (c []string) {
		// Tab completion modes:
		// mode=0: Context only (local words)
		// mode=1: Word index (all words from global index)
		// mode=2: Generic methods for es.Res kind

		// Parse word context: extract prefix ("." or "|"), filter part, and line prefix
		var wordpart, linePrefix, opPrefix, filterPart string
		spacePos := strings.LastIndex(line, " ")

		if spacePos < 0 {
			wordpart = line
			linePrefix = ""
		} else {
			wordpart = strings.TrimSpace(line[spacePos:])
			linePrefix = line[0:spacePos] + " "
		}

		// Detect and strip op-prefix ("." or "|")
		if strings.HasPrefix(wordpart, ".") {
			opPrefix = "."
			filterPart = wordpart[1:]
		} else if strings.HasPrefix(wordpart, "|") {
			opPrefix = "|"
			filterPart = wordpart[1:]
		} else {
			opPrefix = ""
			filterPart = wordpart
		}

		// Helper to add a word with appropriate prefix handling
		// Filtering is case-insensitive
		filterLower := strings.ToLower(filterPart)
		addWord := func(word string) {
			wordLower := strings.ToLower(word)
			if opPrefix != "" {
				// User typed "." or "|" - add with that prefix
				if filterPart == "" || strings.HasPrefix(wordLower, filterLower) {
					c = append(c, linePrefix+opPrefix+word)
				}
			} else {
				// No op-prefix - match word directly
				if filterPart == "" || strings.HasPrefix(wordLower, filterLower) {
					c = append(c, linePrefix+word)
				}
			}
		}

		// Check if wordpart starts with % for file path completion
		if strings.HasPrefix(wordpart, "%") {
			pathPart := wordpart[1:] // Remove the % prefix

			var searchDir, filePrefix string
			if pathPart == "" {
				searchDir = "."
				filePrefix = ""
			} else if strings.Contains(pathPart, "/") {
				lastSlash := strings.LastIndex(pathPart, "/")
				searchDir = pathPart[:lastSlash]
				if searchDir == "" {
					searchDir = "/"
				}
				filePrefix = pathPart[lastSlash+1:]
			} else {
				searchDir = "."
				filePrefix = pathPart
			}

			if files, err := os.ReadDir(searchDir); err == nil {
				for _, file := range files {
					fileName := file.Name()

					// Skip hidden files unless explicitly requested
					if strings.HasPrefix(fileName, ".") && !strings.HasPrefix(filePrefix, ".") {
						continue
					}

					if filePrefix == "" || strings.HasPrefix(strings.ToLower(fileName), strings.ToLower(filePrefix)) {
						var suggestion string
						if searchDir == "." {
							suggestion = linePrefix + "%" + fileName
						} else if searchDir == "/" {
							suggestion = linePrefix + "%" + "/" + fileName
						} else {
							suggestion = linePrefix + "%" + searchDir + "/" + fileName
						}

						if file.IsDir() {
							suggestion += "/"
						}
						c = append(c, suggestion)
					}
				}
			}
			return
		}

		// For context paths, resolve every segment before the last one. Complete
		// only words bound in the resulting context (including when the prefix
		// ends in '/', so Tab can list all of its words).
		if strings.Contains(filterPart, "/") {
			return completeContextPath(es, linePrefix, opPrefix, filterPart)
		}

		// Word completion based on mode
		switch mode {
		case 0: // Context only (local words)
			for key := range es.Ctx.GetState() {
				addWord(es.Idx.GetWord(key))
			}
			// Fallback: if no matches and user typed something, try all words (mode 1)
			if len(c) == 0 && filterPart != "" {
				for i := 0; i < es.Idx.GetWordCount(); i++ {
					addWord(es.Idx.GetWord(i))
				}
			}
		case 1: // Word index (all words)
			for i := 0; i < es.Idx.GetWordCount(); i++ {
				addWord(es.Idx.GetWord(i))
			}
		case 2: // Generic methods for es.Res kind
			if es.Res != nil {
				kindIdx := es.Res.GetKind()
				for _, methodIdx := range es.Gen.GetMethods(kindIdx) {
					addWord(es.Idx.GetWord(methodIdx))
				}
			}
		}

		return
	})

	// Replay loaded local history commands before starting the interactive prompt.
	if len(replayCommands) > 0 {
		r.replayHistory(replayCommands)
	}

	// Create context with timeout to prevent potential deadlocks
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Hour)
	defer cancel()

	// Improved error handling for keyboard events
	go func(ctx context.Context) {
		for {
			select {
			case <-ctx.Done():
				fmt.Println("Context done, keyboard handler exiting")
				return
			default:
				r, k, keyErr := keyboard.GetKey()
				if keyErr != nil {
					log.Printf("Keyboard error: %v", keyErr)
					// Don't break on transient errors, just continue
					continue
				}

				if k == keyboard.KeyCtrlC {
					// Handle Ctrl+C properly
					fmt.Println("\nKeyboard Ctrl+C in REPL detected. Use Ctrl-D to Exit.")
					// cancel()

					// Try to kill the process gracefully
					// err := util.KillProcess(os.Getpid())
					// if err != nil {
					//	log.Printf("Error killing process: %v", err)
					// }
					//return
				}

				// Send the key event to the channel
				select {
				case c <- constructKeyEvent(r, k):
					// Key event sent successfully
				case <-ctx.Done():
					// Context was cancelled while trying to send
					return
				}
			}
		}
	}(ctx)

	// Improved error handling for saving history
	defer func() {
		f, err := os.Create(histFn)
		if err != nil {
			log.Printf("Error creating history file: %v", err)
			return
		}
		defer f.Close() // Ensure file is closed even if WriteHistory panics

		count, err := ml.WriteHistory(f)
		if err != nil {
			log.Printf("Error writing history file: %v", err)
		} else {
			fmt.Printf("Wrote %d history entries\n", count)
		}
	}()

	// Run the REPL with improved error handling
	_, err = ml.MicroPrompt("x> ", "", 0, ctx)
	if err != nil {
		log.Printf("MicroPrompt error: %v", err)
	}

	fmt.Println("End of Function in REPL...")
}

/*  THIS WAS DISABLED TEMP FOR WASM MODE .. 20250116 func DoGeneralInput(es *env.ProgramState, prompt string) {
	line := liner.NewLiner()
	defer line.Close()
	if code, err := line.SimplePrompt(prompt); err == nil {
		es.Res = *env.NewString(code)
	} else {
		log.Print("Error reading line: ", err)
	}
}

func DoGeneralInputField(es *env.ProgramState, prompt string) {
	line := liner.NewLiner()
	defer line.Close()
	if code, err := line.SimpleTextField(prompt, 5); err == nil {
		es.Res = *env.NewString(code)
	} else {
		log.Print("Error reading line: ", err)
	}
}
*/

/* func DoRyeRepl_OLD(es *env.ProgramState, showResults bool) { // here because of some odd options we were experimentally adding
codestr := "a: 100\nb: \"jim\"\nprint 10 + 20 + b"
codelines := strings.Split(codestr, ",\n")

line := liner.NewLiner()
defer line.Close()

line.SetCtrlCAborts(true)

line.SetCompleter(func(line string) (c []string) {
	for i := 0; i < es.Idx.GetWordCount(); i++ {
		if strings.HasPrefix(es.Idx.GetWord(i), strings.ToLower(line)) {
			c = append(c, es.Idx.GetWord(i))
		}
	}
	return
})

if f, err := os.Open(history_fn); err == nil {
	if _, err := line.ReadHistory(f); err != nil {
		log.Print("Error reading history file: ", err)
	}
	f.Close()
}
//const PROMPT = "\x1b[6;30;42m Rye \033[m "

shellEd := ShellEd{env.Function{}, false, make([]string, 0), "", nil}

// nek variable bo z listo wordow bo ki jih želi setirat v tem okolju in dokler ne pride čez bo repl spraševal za njih
// name funkcije pa bo prikazal v promptu dokler smo noter , spet en state var
// isti potek bi lahko uporabili za kreirat live validation dialekte npr daš primer podatka Dict npr za input in potem pišeš dialekt
// in preverjaš rezultat ... tako z hitrim reset in ponovi workflowon in prikazom rezultata
// to s funkcijo se bo dalo čist dobro naredit ... potem pa tudi s kontekstom ne vidim kaj bi bil problem

line2 := ""

var prevResult env.Object

multiline := false

for {
	prompt, arg := genPrompt(&shellEd, line2, multiline)

	if code, err := line.Prompt(prompt); err == nil {
		// strip comment

		es.LiveObj.PsMutex.Lock()
		for _, update := range es.LiveObj.Updates {
			fmt.Println("\033[35m((Reloading " + update + "))\033[0m")
			block_, script_ := evaldo.LoadScriptLocalFile(es, *env.NewUri1(es.Idx, "file://"+update))
			es.Res = evaldo.EvaluateLoadedValue(es, block_, script_, true)
		}
		es.LiveObj.ClearUpdates()
		es.LiveObj.PsMutex.Unlock()

		multiline = len(code) > 1 && code[len(code)-1:] == " "

		comment := regexp.MustCompile(`\s*;`)
		line1 := comment.Split(code, 2) //--- just very temporary solution for some comments in repl. Later should probably be part of loader ... maybe?
		//fmt.Println(line1)
		lineReal := strings.Trim(line1[0], "\t")

		// fmt.Println("*" + lineReal + "*")

		// JM20201008
		if lineReal == "111" {
			for _, c := range codelines {
				fmt.Println(c)
			}
		}

		// check for #shed commands
		maybeDoShedCommands(lineReal, es, &shellEd)

		///fmt.Println(lineReal[len(lineReal)-3 : len(lineReal)])

		if multiline {
			line2 += lineReal + "\n"
		} else {
			line2 += lineReal

			if strings.Trim(line2, " \t\n\r") == "" {
				// ignore
			} else if strings.Compare("((show-results))", line2) == 0 {
				showResults = true
			} else if strings.Compare("((hide-results))", line2) == 0 {
				showResults = false
			} else if strings.Compare("((return))", line2) == 0 {
				// es.Ser = ser
				// fmt.Println("")
				return
			} else {
				//fmt.Println(lineReal)
				block, genv := loader.LoadString(line2, false)
				block1 := block.(env.Block)
				es = env.AddToProgramState(es, block1.Series, genv)

				// EVAL THE DO DIALECT
				evaldo.EvalBlockInj(es, prevResult, true)

				if arg != "" {
					if arg == "<-return->" {
						shellEd.Return = es.Res
					} else {
						es.Ctx.Set(es.Idx.IndexWord(arg), es.Res)
					}
				} else {
					if shellEd.Mode != "" {
						if !shellEd.Pause {
							shellEd.CurrObj.Body.Series.AppendMul(block1.Series.GetAll())
						}
					}

					evaldo.MaybeDisplayFailureOrError(es, genv)

					if !es.ErrorFlag && es.Res != nil {
						prevResult = es.Res
						// TEMP - make conditional
						// print the result
						if showResults {
							fmt.Println("\033[38;5;37m" + es.Res.Inspect(*genv) + "\x1b
					es.ErrorFlag = false
					es.FailureFlag = false
				}
			}

			line2 = ""
		}

		line.AppendHistory(code)
	} else if err == liner.ErrPromptAborted {
		// log.Print("Aborted")
		break
		//		} else if err == liner.ErrJMCodeUp {
		/* } else if err == liner.ErrCodeUp { ... REMOVED 04.01.2022 for cleaning , figure out why I added it and if it still makes sense
		fmt.Println("")
		for _, c := range codelines {
			fmt.Println(c)
		}
		MoveCursorUp(len(codelines))
		} else {
			log.Print("Error reading line: ", err)
			break
		}
	}

	 if f, err := os.Create(history_fn); err != nil {
		log.Print("Error writing history file: ", err)
	} else {
		if _, err := line.WriteHistory(f); err != nil {
			log.Print("Error writing history file: ", err)
		}
		f.Close()
	}
}
*/

// DoRyeDualRepl is a placeholder for the dual-pane REPL (full implementation in repl_dual.go.TODO).
// Falls back to a single REPL on the left ProgramState.
func DoRyeDualRepl(leftPs *env.ProgramState, rightPs *env.ProgramState, dialect string, showResults bool) {
	DoRyeRepl(leftPs, dialect, showResults, false, "")
}
