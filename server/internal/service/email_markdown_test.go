package service

import (
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestRenderMessageMarkdownToHTML_Underline(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		notWant string
	}{
		{name: "pair becomes underline", input: "Please <u>read this</u> first", want: "<p>Please <u>read this</u> first</p>"},
		{name: "underline inside bold", input: "**<u>both</u>**", want: "<strong><u>both</u></strong>"},
		{name: "typed tag stays escaped", input: "Type &lt;u&gt; in the field", want: "Type &lt;u&gt; in the field", notWant: "<u>"},
		{name: "lone open tag is not rendered", input: "a <u> b", notWant: "<u>"},
		{name: "other raw html is not rendered", input: "<b>x</b> <script>alert(1)</script>", notWant: "<script>"},
		{name: "pair across paragraphs is not rendered", input: "<u>one\n\ntwo</u>", notWant: "<u>"},
		{name: "sentinel runes in input are removed", input: "a\uE000b\uE001c\uE002d", want: "<p>abcd</p>"},
		{name: "table cell line break", input: "| Notes |\n| --- |\n| one<br>two |", want: "<td style=\"border:1px solid #d0d7de;padding:6px 12px;\">one<br />two</td>"},
		{name: "tags in inline code stay text", input: "Add `<br>` or `<u>x</u>`", want: "&lt;br&gt;</code>", notWant: "<br />"},
		{name: "tags in a code block stay text", input: "```html\n<u>a</u><br>\n```", want: "&lt;u&gt;a&lt;/u&gt;&lt;br&gt;", notWant: "<u>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderMessageMarkdownToHTML(tt.input)
			if tt.want != "" && !strings.Contains(got, tt.want) {
				t.Errorf("renderMessageMarkdownToHTML(%q) = %q, want it to contain %q", tt.input, got, tt.want)
			}
			if tt.notWant != "" && strings.Contains(got, tt.notWant) {
				t.Errorf("renderMessageMarkdownToHTML(%q) = %q, must not contain %q", tt.input, got, tt.notWant)
			}
		})
	}
}

func TestRenderMessageMarkdownToHTML_InlineStyles(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "table has borders and padding",
			input: "| Plan | Price |\n| --- | :---: |\n| Pro | $10 |",
			want: []string{
				`<table style="border-collapse:collapse;`,
				`<th style="border:1px solid #d0d7de;padding:6px 12px;background-color:#f6f8fa;`,
				`<td align="center" style="border:1px solid #d0d7de;padding:6px 12px;">$10</td>`,
			},
		},
		{name: "quote has left border", input: "> quoted", want: []string{`<blockquote style="margin:0 0 16px;padding:0 0 0 12px;border-left:3px solid #d0d7de;`}},
		{name: "inline code has background", input: "Run `make`", want: []string{`<code style="background-color:#f6f8fa;border-radius:4px;`}},
		{name: "code block is styled once", input: "```go\nfmt.Println()\n```", want: []string{`<pre style="background-color:#f6f8fa;`, `<code class="language-go" style="font-family:`}},
		{name: "divider is a thin line", input: "a\n\n---\n\nb", want: []string{`<hr style="border:0;border-top:1px solid #d0d7de;margin:16px 0;" />`}},
		{name: "strikethrough", input: "~~old~~", want: []string{"<del>old</del>"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := renderMessageMarkdownToHTML(tt.input)
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("renderMessageMarkdownToHTML(%q) = %q, want it to contain %q", tt.input, got, want)
				}
			}
			if strings.Contains(got, "<style") {
				t.Errorf("renderMessageMarkdownToHTML(%q) uses a <style> block: %q", tt.input, got)
			}
		})
	}
}

func TestMarkdownPlainText(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{name: "marks removed", input: "**Bold**, *italic*, ~~gone~~ and <u>under</u>", want: "Bold, italic, gone and under"},
		{name: "entities decoded", input: "Use &lt;div&gt; &amp; more", want: "Use <div> & more"},
		{name: "escaped punctuation", input: `1\. not a list \*star\*`, want: "1. not a list *star*"},
		{name: "link keeps url", input: "See [the guide](https://example.com/guide)", want: "See the guide (https://example.com/guide)"},
		{name: "bare link not repeated", input: "Visit https://example.com today", want: "Visit https://example.com today"},
		{name: "heading", input: "## Steps\n\nDo it", want: "Steps\n\nDo it"},
		{name: "bullet list", input: "- one\n- two", want: "- one\n- two"},
		{name: "ordered list", input: "3. three\n4. four", want: "3. three\n4. four"},
		{name: "nested list", input: "- one\n  - inner\n- two", want: "- one\n  - inner\n- two"},
		{name: "table rows", input: "| A | B |\n| --- | --- |\n| 1 | 2 |", want: "A | B\n1 | 2"},
		{name: "table cell line break", input: "| A |\n| --- |\n| one<br>two |", want: "A\none two"},
		{name: "quote", input: "> hello\n> there", want: "> hello\n> there"},
		{name: "code span", input: "Run `a*b`", want: "Run a*b"},
		{name: "divider", input: "a\n\n---\n\nb", want: "a\n\n---\n\nb"},
		{name: "hard break", input: "line one\nline two", want: "line one\nline two"},
		{name: "empty", input: "   ", want: ""},
		{name: "tags in code are kept", input: "Use `<br>` here", want: "Use <br> here"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := markdownPlainText(tt.input); got != tt.want {
				t.Errorf("markdownPlainText(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

func TestSupportEmailPreviewText_UsesPlainText(t *testing.T) {
	messages := []model.SupportMessage{{Content: "**Hi** there, see [docs](https://d.example) &amp; <u>this</u>"}}
	want := "Hi there, see docs (https://d.example) & this"
	if got := supportEmailPreviewText(messages, "Acme"); got != want {
		t.Errorf("supportEmailPreviewText() = %q, want %q", got, want)
	}
}

func TestRenderBodies_TextPartHasNoMarkdown(t *testing.T) {
	svc := &EmailFallbackService{}
	messages := []model.SupportMessage{{Content: "**Steps**\n\n| A | B |\n| --- | --- |\n| 1 | 2 |"}}
	htmlBody, textBody := svc.renderBodies(messages, "Sam", "Acme", "", "")
	if strings.Contains(textBody, "**") || strings.Contains(textBody, "| --- |") {
		t.Errorf("text body still has markdown: %q", textBody)
	}
	if !strings.Contains(textBody, "Steps\n\nA | B\n1 | 2") {
		t.Errorf("text body = %q, want readable table rows", textBody)
	}
	if !strings.Contains(htmlBody, `<td style="border:1px solid #d0d7de;`) {
		t.Errorf("html body = %q, want styled table cells", htmlBody)
	}
}
