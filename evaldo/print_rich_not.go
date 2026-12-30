//go:build no_markdown

package evaldo

func renderRichMarkdown(input string, _ bool) string { return terminalText(input) }
