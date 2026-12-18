package model

import "strings"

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
	var b strings.Builder
	b.Grow(len(markdown))
	start, i, lineStart := 0, 0, true
	keepCode := func(from, to int) {
		b.WriteString(fn(markdown[start:from]))
		b.WriteString(markdown[from:to])
		start, i = to, to
	}
	for i < len(markdown) {
		if lineStart {
			if end, ok := fencedCodeEnd(markdown, i); ok {
				keepCode(i, end)
				continue
			}
		}
		switch markdown[i] {
		case '\\':
			if i+1 < len(markdown) && markdown[i+1] == '`' {
				i += 2
				lineStart = false
				continue
			}
		case '`':
			run := backtickRunLength(markdown, i)
			if end := codeSpanEnd(markdown, i+run, run); end >= 0 {
				keepCode(i, end)
			} else {
				i += run
			}
			lineStart = false
			continue
		}
		lineStart = markdown[i] == '\n'
		i++
	}
	b.WriteString(fn(markdown[start:]))
	return b.String()
}

func backtickRunLength(s string, at int) int {
	n := 0
	for at+n < len(s) && s[at+n] == '`' {
		n++
	}
	return n
}

// codeSpanEnd finds the closing run of exactly run backticks before the end
// of the paragraph and returns the index after it, or -1.
func codeSpanEnd(s string, from, run int) int {
	limit := len(s)
	if blank := strings.Index(s[from:], "\n\n"); blank >= 0 {
		limit = from + blank
	}
	for i := from; i < limit; {
		if s[i] != '`' {
			i++
			continue
		}
		n := backtickRunLength(s, i)
		if n == run {
			return i + n
		}
		i += n
	}
	return -1
}

// fencedCodeEnd reports whether a ``` or ~~~ fence opens at the line starting
// at lineStart, and returns the index after its closing fence line (or the
// end of the text when the fence is never closed).
func fencedCodeEnd(s string, lineStart int) (int, bool) {
	line, next := markdownLine(s, lineStart)
	trimmed := strings.TrimLeft(line, " \t")
	if len(trimmed) < 3 || (trimmed[0] != '`' && trimmed[0] != '~') {
		return 0, false
	}
	fence := trimmed[0]
	width := 0
	for width < len(trimmed) && trimmed[width] == fence {
		width++
	}
	if width < 3 || (fence == '`' && strings.ContainsRune(trimmed[width:], '`')) {
		return 0, false
	}
	for at := next; at < len(s); {
		line, after := markdownLine(s, at)
		closing := strings.TrimSpace(line)
		if len(closing) >= width && strings.Trim(closing, string(fence)) == "" {
			return after, true
		}
		at = after
	}
	return len(s), true
}

// markdownLine returns the line starting at start, without its newline, and
// the index where the next line starts.
func markdownLine(s string, start int) (string, int) {
	end := strings.IndexByte(s[start:], '\n')
	if end < 0 {
		return s[start:], len(s)
	}
	return s[start : start+end], start + end + 1
}
