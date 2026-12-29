package model

import (
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

var _composerParser = goldmark.DefaultParser()

// _composerMarkup is the HTML the reply composer writes: <u> for underline
// and <br> for a line break inside a table cell.
var _composerMarkup = strings.NewReplacer("<u>", "", "</u>", "", "<br>", " ", "<br/>", " ", "<br />", " ")

// StripComposerMarkup removes the composer's <u> tags and turns its <br> tags
// into spaces. Email keeps both; chat, portal, Slack and Telegram renderers
// would otherwise show the tags as text. Code is shown as typed, so tags
// inside code spans and fenced code blocks stay.
func StripComposerMarkup(content string) string {
	if !strings.Contains(content, "<u>") && !strings.Contains(content, "</u>") && !strings.Contains(content, "<br") {
		return content
	}
	return MapOutsideMarkdownCode(content, _composerMarkup.Replace)
}

// CustomerChatContent is a team or AI reply as chat surfaces show it.
// Customer-written text is returned unchanged.
func CustomerChatContent(senderType, content string) string {
	if senderType == "customer" {
		return content
	}
	return StripComposerMarkup(content)
}

// MapOutsideMarkdownCode applies fn to the parts of markdown that are not
// inside a code span or a fenced code block, and keeps the code as it is.
func MapOutsideMarkdownCode(markdown string, fn func(string) string) string {
	if !strings.ContainsAny(markdown, "`~\t") && !strings.Contains(markdown, "    ") {
		return fn(markdown)
	}
	// Keep the source verbatim, including list and quote prefixes. Goldmark
	// supplies the ranges of code that must not undergo tag conversion.
	doc := _composerParser.Parse(text.NewReader([]byte(markdown)))
	var b strings.Builder
	b.Grow(len(markdown))
	start := 0
	keep := func(from, to int) {
		b.WriteString(fn(markdown[start:from]))
		b.WriteString(markdown[from:to])
		start = to
	}
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := node.(type) {
		case *ast.CodeBlock, *ast.FencedCodeBlock:
			if lines := n.Lines(); lines.Len() > 0 {
				keep(lines.At(0).Start, lines.At(lines.Len()-1).Stop)
			}
		case *ast.CodeSpan:
			first, firstOK := n.FirstChild().(*ast.Text)
			last, lastOK := n.LastChild().(*ast.Text)
			if firstOK && lastOK {
				keep(first.Segment.Start, last.Segment.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	b.WriteString(fn(markdown[start:]))
	return b.String()
}
