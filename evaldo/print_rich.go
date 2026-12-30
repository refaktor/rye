//go:build !no_markdown

package evaldo

import (
	"html"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

// Render links as labels with visible destinations, not terminal hyperlink commands.
func renderRichMarkdown(input string, color bool) string {
	source := []byte(input)
	root := goldmark.DefaultParser().Parse(text.NewReader(source))
	var out strings.Builder
	var styles []string
	// returns the outer part of ANSI escape code
	style := func(code string) {
		if color {
			out.WriteString("\x1b[" + code + "m")
		}
	}
	write := func(s string) { out.WriteString(terminalText(s)) }
	// returns inner / code part of ANSI escape code
	codeFor := func(n ast.Node) string {
		switch n := n.(type) {
		case *ast.Heading:
			return "1;36"
		case *ast.Emphasis:
			if n.Level == 2 {
				return "1"
			}
			return "3"
		case *ast.Link, *ast.AutoLink:
			return "4;34"
		case *ast.CodeSpan, *ast.CodeBlock, *ast.FencedCodeBlock:
			return "30;47"
		}
		return ""
	}
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		code := codeFor(n)
		if entering {
			if code != "" {
				styles = append(styles, code)
				style(code)
			}
			switch n := n.(type) {
			case *ast.Heading:
				if n.Level == 2 {
					out.WriteString("## ")
				}
			case *ast.Text:
				content := string(n.Value(source))
				if _, literal := n.Parent().(*ast.CodeSpan); literal {
					write(strings.ReplaceAll(content, "\n", " "))
				} else {
					write(html.UnescapeString(content))
					if n.HardLineBreak() {
						out.WriteByte('\n')
					} else if n.SoftLineBreak() {
						out.WriteByte(' ')
					}
				}
			case *ast.String:
				write(string(n.Value))
			case *ast.AutoLink:
				write(string(n.Label(source)))
			case *ast.ListItem:
				out.WriteString("• ")
			case *ast.ThematicBreak:
				out.WriteString("---\n")
			case *ast.CodeBlock, *ast.FencedCodeBlock:
				for i := 0; i < n.Lines().Len(); i++ {
					line := n.Lines().At(i)
					write(string(line.Value(source)))
				}
			}
		} else {
			if code != "" {
				styles = styles[:len(styles)-1]
				style("0")
				for _, active := range styles {
					style(active)
				}
			}
			switch n := n.(type) {
			case *ast.Link:
				out.WriteString(" (")
				write(string(n.Destination))
				out.WriteByte(')')
			case *ast.Heading, *ast.Paragraph, *ast.TextBlock:
				out.WriteByte('\n')
			case *ast.CodeBlock, *ast.FencedCodeBlock:
				if !color && out.Len() == 0 {
					break
				}
				out.WriteByte('\n')
			}
		}
		return ast.WalkContinue, nil
	})
	rendered := strings.TrimRight(out.String(), "\n")
	// if we just print the headings we add a newline (padding) above and below
	if heading, ok := root.FirstChild().(*ast.Heading); ok && heading.Level <= 3 && heading.NextSibling() == nil {
		// printRich adds the final newline; keep one more for the blank line below.
		return "\n" + rendered + "\n"
	}
	return rendered
}
