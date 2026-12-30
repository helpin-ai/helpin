package service

import (
	"bytes"
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// emailMarkdown renders agent-authored markdown into safe HTML for outbound email.
// Hard breaks are enabled so single newlines in the editor become <br>, matching
// what the agent sees in the composer preview.
var emailMarkdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		gmhtml.WithHardWraps(),
		gmhtml.WithXHTML(),
	),
)

// The reply composer writes two HTML tags: <u> for underline and <br> for a
// line break inside a table cell. They are swapped for private-use runes
// before rendering, so the renderer never sees raw HTML, and swapped back
// afterwards. Any other HTML stays text.
const (
	_emailUnderlineOpen  = "\uE000"
	_emailUnderlineClose = "\uE001"
	_emailLineBreak      = "\uE002"
)

var (
	_emailUnderlinePair = regexp.MustCompile(`(?s)<u>(.*?)</u>`)
	_emailLineBreakTag  = regexp.MustCompile(`<br\s*/?>`)
	_emailSentinels     = strings.NewReplacer(_emailUnderlineOpen, "", _emailUnderlineClose, "", _emailLineBreak, "")
	_emailStyledTag     = regexp.MustCompile(`<(table|th|td|blockquote|code|hr)((?:\s[^<>]*?)?)\s*(/?)>`)
	_emailPreCode       = regexp.MustCompile(`<pre><code([^<>]*)>`)
)

// Email clients drop <style> blocks, so table, quote and code styling is inline.
var _emailInlineStyles = map[string]string{
	"table":      "border-collapse:collapse;margin:0 0 16px;font-size:14px;line-height:20px;",
	"th":         "border:1px solid #d0d7de;padding:6px 12px;background-color:#f6f8fa;font-weight:600;text-align:left;",
	"td":         "border:1px solid #d0d7de;padding:6px 12px;",
	"blockquote": "margin:0 0 16px;padding:0 0 0 12px;border-left:3px solid #d0d7de;color:#57606a;",
	"code":       "background-color:#f6f8fa;border-radius:4px;padding:1px 4px;font-family:SFMono-Regular,Consolas,Menlo,monospace;font-size:13px;",
	"hr":         "border:0;border-top:1px solid #d0d7de;margin:16px 0;",
}

const (
	_emailPreStyle     = "background-color:#f6f8fa;border-radius:6px;padding:12px;margin:0 0 16px;overflow-x:auto;font-size:13px;line-height:20px;"
	_emailPreCodeStyle = "font-family:SFMono-Regular,Consolas,Menlo,monospace;font-size:13px;"
)

func renderMessageMarkdownToHTML(content string) string {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return ""
	}
	source := markUnderlinePairs(trimmed)
	var buf bytes.Buffer
	if err := emailMarkdown.Convert([]byte(source), &buf); err != nil {
		return plainEmailParagraph(trimmed)
	}
	rendered := strings.TrimSpace(buf.String())
	if rendered == "" {
		return plainEmailParagraph(trimmed)
	}
	rendered = strings.NewReplacer(_emailUnderlineOpen, "<u>", _emailUnderlineClose, "</u>", _emailLineBreak, "<br />").Replace(rendered)
	return styleEmailHTML(rendered)
}

func plainEmailParagraph(content string) string {
	escaped := html.EscapeString(model.StripComposerMarkup(content))
	return "<p>" + strings.ReplaceAll(escaped, "\n", "<br>") + "</p>"
}

// markUnderlinePairs replaces <br> and balanced <u>…</u> pairs inside one
// block with sentinels. Pairs that span a blank line, and tags inside code,
// are left as typed.
func markUnderlinePairs(content string) string {
	content = _emailSentinels.Replace(content)
	if !strings.Contains(content, "<u>") && !strings.Contains(content, "<br") {
		return content
	}
	return model.MapOutsideMarkdownCode(content, func(part string) string {
		part = _emailLineBreakTag.ReplaceAllString(part, _emailLineBreak)
		return _emailUnderlinePair.ReplaceAllStringFunc(part, func(match string) string {
			inner := match[len("<u>") : len(match)-len("</u>")]
			if strings.Contains(inner, "\n\n") || strings.Contains(inner, "<u>") {
				return match
			}
			return _emailUnderlineOpen + inner + _emailUnderlineClose
		})
	})
}

// styleEmailHTML adds inline styles to the tags goldmark writes. The input is
// renderer output, which never contains raw HTML from the message.
func styleEmailHTML(rendered string) string {
	rendered = _emailPreCode.ReplaceAllString(rendered,
		`<pre style="`+_emailPreStyle+`"><code$1 style="`+_emailPreCodeStyle+`">`)
	return _emailStyledTag.ReplaceAllStringFunc(rendered, func(tag string) string {
		parts := _emailStyledTag.FindStringSubmatch(tag)
		name, attrs, selfClose := parts[1], strings.TrimRight(parts[2], " \t\n"), parts[3]
		if strings.Contains(attrs, "style=") {
			return tag
		}
		closer := ">"
		if selfClose != "" {
			closer = " />"
		}
		return "<" + name + attrs + ` style="` + _emailInlineStyles[name] + `"` + closer
	})
}

// markdownPlainText turns reply markdown into readable plain text for the
// text/plain part and the inbox preview line: no markup characters, decoded
// entities, links as "text (url)" and tables as one line per row.
func markdownPlainText(markdown string) string {
	trimmed := strings.TrimSpace(model.StripComposerMarkup(markdown))
	if trimmed == "" {
		return ""
	}
	source := []byte(trimmed)
	doc := emailMarkdown.Parser().Parse(text.NewReader(source))
	return strings.TrimSpace(plainTextBlocks(doc, source, "\n\n"))
}

func plainTextBlocks(parent ast.Node, source []byte, separator string) string {
	var blocks []string
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		if block := plainTextBlock(child, source); strings.TrimSpace(block) != "" {
			blocks = append(blocks, block)
		}
	}
	return strings.Join(blocks, separator)
}

func plainTextBlock(node ast.Node, source []byte) string {
	switch n := node.(type) {
	case *ast.Paragraph, *ast.TextBlock, *ast.Heading:
		return plainTextInline(n, source)
	case *ast.ThematicBreak:
		return "---"
	case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.HTMLBlock:
		return strings.TrimRight(plainTextLines(n, source), "\n")
	case *ast.Blockquote:
		return prefixPlainTextLines(plainTextBlocks(n, source, "\n\n"), "> ", "> ")
	case *ast.List:
		return plainTextList(n, source)
	case *east.Table:
		rows := make([]string, 0, n.ChildCount())
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			cells := make([]string, 0, row.ChildCount())
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cells = append(cells, strings.ReplaceAll(plainTextInline(cell, source), "\n", " "))
			}
			rows = append(rows, strings.Join(cells, " | "))
		}
		return strings.Join(rows, "\n")
	default:
		return plainTextBlocks(n, source, "\n\n")
	}
}

func plainTextList(list *ast.List, source []byte) string {
	separator := "\n\n"
	if list.IsTight {
		separator = "\n"
	}
	items := make([]string, 0, list.ChildCount())
	number := list.Start
	for item := list.FirstChild(); item != nil; item = item.NextSibling() {
		marker := "- "
		if list.IsOrdered() {
			marker = strconv.Itoa(number) + ". "
			number++
		}
		body := plainTextBlocks(item, source, separator)
		items = append(items, prefixPlainTextLines(body, marker, strings.Repeat(" ", len(marker))))
	}
	return strings.Join(items, separator)
}

func prefixPlainTextLines(body, first, rest string) string {
	lines := strings.Split(body, "\n")
	for i, line := range lines {
		prefix := rest
		if i == 0 {
			prefix = first
		}
		if line == "" {
			lines[i] = strings.TrimRight(prefix, " ")
			continue
		}
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

func plainTextLines(node ast.Node, source []byte) string {
	var b strings.Builder
	lines := node.Lines()
	for i := 0; i < lines.Len(); i++ {
		segment := lines.At(i)
		b.Write(segment.Value(source))
	}
	return b.String()
}

func plainTextInline(parent ast.Node, source []byte) string {
	var b strings.Builder
	for child := parent.FirstChild(); child != nil; child = child.NextSibling() {
		writePlainTextInline(&b, child, source)
	}
	return strings.TrimSpace(b.String())
}

func writePlainTextInline(b *strings.Builder, node ast.Node, source []byte) {
	switch n := node.(type) {
	case *ast.Text:
		value := n.Value(source)
		if n.IsRaw() {
			b.Write(value)
		} else {
			b.WriteString(decodeMarkdownText(value))
		}
		if n.HardLineBreak() || n.SoftLineBreak() {
			b.WriteByte('\n')
		}
	case *ast.String:
		b.WriteString(decodeMarkdownText(n.Value))
	case *ast.CodeSpan:
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			if t, ok := child.(*ast.Text); ok {
				b.Write(t.Value(source))
			}
		}
	case *ast.Link:
		label := plainTextInline(n, source)
		destination := string(n.Destination)
		b.WriteString(label)
		if destination != "" && destination != label && destination != "mailto:"+label {
			b.WriteString(" (" + destination + ")")
		}
	case *ast.AutoLink:
		b.Write(n.Label(source))
	case *ast.Image:
		b.WriteString(plainTextInline(n, source))
	case *ast.RawHTML:
		for i := 0; i < n.Segments.Len(); i++ {
			segment := n.Segments.At(i)
			b.Write(segment.Value(source))
		}
	case *east.TaskCheckBox:
		if n.IsChecked {
			b.WriteString("[x] ")
		} else {
			b.WriteString("[ ] ")
		}
	default:
		for child := n.FirstChild(); child != nil; child = child.NextSibling() {
			writePlainTextInline(b, child, source)
		}
	}
}

func decodeMarkdownText(value []byte) string {
	value = util.UnescapePunctuations(value)
	return html.UnescapeString(string(value))
}
