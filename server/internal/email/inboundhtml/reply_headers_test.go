package inboundhtml

import (
	"strings"
	"testing"
)

func TestProjectReplyBlocks(t *testing.T) {
	const delimiter = "-- Please type your reply above this line --"
	tests := []struct {
		name, history, header string
	}{
		{
			name: "dated sender with link and preview",
			history: `<div><div>On 5 May 2026, <a href="mailto:team@example.org">Team</a> wrote:<br></div>` +
				`<blockquote><div>Preview</div><p>` + delimiter + `</p><p>Old reply</p></blockquote></div>`,
			header: "wrote:",
		},
		{
			name: "dutch",
			history: `<div>Op di., 5 mei 2026 om 11:00, Team &lt;team@example.org&gt; schreef:</div>` +
				`<blockquote><p>Old reply</p></blockquote>`,
			header: "schreef:",
		},
		{
			name: "ios mail",
			history: `<p>On May 5, 2026, <span>team@example.org</span> wrote:</p>` +
				`<blockquote class="iosymail"><p>Old reply</p></blockquote>`,
			header: "wrote:",
		},
		{
			name: "extra break",
			history: `<div>Le 5 mai 2026, Support a écrit&nbsp;:</div><br>` +
				`<blockquote>Old reply</blockquote>`,
			header: "écrit",
		},
		{
			name: "single child wrapper",
			history: `<div>El 5 de mayo de 2026, Soporte escribió:</div>` +
				`<div><blockquote>Old reply</blockquote></div>`,
			header: "escribió:",
		},
		{
			name: "pre-marked citation",
			history: `<div class="moz-cite-prefix">On 5/5/2026 10:00, Team wrote:<br></div>` +
				`<blockquote data-helpin-quote="true">Old reply</blockquote>`,
			header: "wrote:",
		},
		{
			name: "apple citation",
			history: `<p>Am 5. Mai 2026 um 10:00 schrieb Team:</p>` +
				`<blockquote type="cite">Old reply</blockquote>`,
			header: "schrieb",
		},
		{
			name:    "italian",
			history: `<div>Il 5 maggio 2026, Supporto ha scritto:</div><blockquote>Old reply</blockquote>`,
			header:  "ha scritto:",
		},
		{
			name:    "portuguese",
			history: `<div>Em 5 de maio de 2026, Suporte escreveu:</div><blockquote>Old reply</blockquote>`,
			header:  "escreveu:",
		},
		{
			name: "plain header before a blockquote",
			history: `<div>From: Team &lt;team@example.org&gt;<br>To: Reader<br>Date: May 5, 2026<br>Subject: Update<br></div>` +
				`<div><br></div><blockquote>Old reply</blockquote>`,
			header: "Subject:",
		},
		{
			name: "localized original message with one following body",
			history: `<div>---- Origineel bericht ----<br>Van: team@example.org<br>Aan: reader@example.org<br>` +
				`Op: di., 5 mei 2026 10:00<br>Onderwerp: Update<br></div><br><br><div><p>Old reply</p></div>`,
			header: "Onderwerp:",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Project(ProjectionInput{
				HTML:              `<p>New answer</p>` + tt.history + `<p>Another answer</p>`,
				TextBody:          "New answer\nOld reply\nAnother answer",
				StrippedTextReply: "New answer",
			})
			if !got.HasQuotedContent || strings.Count(got.HTML, `data-helpin-quote="true"`) != 2 {
				t.Fatalf("expected collapsible header and body: %#v", got)
			}
			if strings.Join(strings.Fields(got.Markdown), " ") != "New answer Another answer" {
				t.Errorf("unexpected visible reply: %q", got.Markdown)
			}
			if !strings.Contains(got.QuotedMarkdown, tt.header) || strings.Count(got.QuotedMarkdown, "Old reply") != 1 ||
				strings.Contains(got.QuotedMarkdown, "answer") {
				t.Errorf("unexpected quoted history: %q", got.QuotedMarkdown)
			}
			again := Project(ProjectionInput{HTML: got.HTML})
			if got.Markdown != again.Markdown || got.QuotedMarkdown != again.QuotedMarkdown || got.HTML != again.HTML {
				t.Errorf("reprocessing changed the split: %#v", again)
			}
		})
	}
}

func TestProjectHelpinDelimiterInsideBlockquote(t *testing.T) {
	got := Project(ProjectionInput{
		HTML: `<p>New answer</p><blockquote><div><div>Preview</div>` +
			`<p><span><span>-- Please type your reply above this line --</span></span><br></p>` +
			`<p>Original reply</p></div></blockquote><p>Follow-up</p>`,
	})
	if !got.HasQuotedContent || got.ProjectionConfidence != ProjectionConfidenceHigh ||
		!strings.Contains(got.HTML, `<blockquote data-helpin-quote="true">`) {
		t.Fatalf("expected entire quoted block to be collapsible: %#v", got)
	}
	if strings.Join(strings.Fields(got.Markdown), " ") != "New answer Follow-up" ||
		!strings.Contains(got.QuotedMarkdown, "Preview") || !strings.Contains(got.QuotedMarkdown, "Original reply") {
		t.Errorf("incorrectly split reply: %#v", got)
	}
}

func TestProjectKeepsAmbiguousCitationsVisible(t *testing.T) {
	tests := []struct{ name, html string }{
		{name: "manual quotation", html: `<p>The dialog said:</p><blockquote>Example</blockquote>`},
		{name: "undated prose", html: `<p>New reply</p><p>On the last page the author wrote:</p><blockquote>Example</blockquote>`},
		{name: "page number", html: `<p>New reply</p><p>On page 2026 the author wrote:</p><blockquote>Example</blockquote>`},
		{name: "unrelated text between", html: `<p>New reply</p><div>On 5 May 2026 Team wrote:</div>My comments<blockquote>Example</blockquote>`},
		{name: "unrelated text within", html: `<p>New reply</p><div>My comments<br>On 5 May 2026 Team wrote:</div><blockquote>Example</blockquote>`},
		{name: "only a quote", html: `<div>On 5 May 2026 Team wrote:</div><blockquote>Example</blockquote>`},
		{name: "only a signature", html: `<div class="gmail_signature">Name</div><div>On 5 May 2026 Team wrote:</div><blockquote>Example</blockquote>`},
		{name: "code sample", html: `<p>New reply</p><blockquote><pre>-- Please type your reply above this line --</pre>Example</blockquote>`},
		{name: "delimiter in prose", html: `<p>New reply</p><blockquote><p>Example: -- Please type your reply above this line --</p></blockquote>`},
		{name: "nested citation", html: `<p>New reply</p><blockquote>Example<blockquote><p>-- Please type your reply above this line --</p></blockquote></blockquote>`},
		{name: "partial header", html: `<p>New reply</p><div>From: t@example.org<br>Subject: A</div><blockquote>Example</blockquote>`},
		{name: "forwarded request", html: `<p>New reply</p><div>---------- Forwarded message ---------</div>` +
			`<div>From: t@example.org<br>To: Support<br>Date: May 5, 2026<br>Subject: Request</div><blockquote>Example</blockquote>`},
		{name: "incomplete original message", html: `<p>New reply</p><div>---- Origineel bericht ----<br>Van: t@example.org</div><div>Example</div>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Project(ProjectionInput{HTML: tt.html})
			if got.HasQuotedContent || strings.Contains(got.HTML, "data-helpin-quote") || !strings.Contains(got.Markdown, "Example") {
				t.Errorf("unexpectedly hidden content: %#v", got)
			}
		})
	}
}

func TestProjectPreservesInterleavedAnswers(t *testing.T) {
	got := Project(ProjectionInput{HTML: `First answer<div>On May 5, 2026, Team wrote:</div>` +
		`<blockquote>First question</blockquote>Second answer` +
		`<blockquote>-- Please type your reply above this line --<br>Second question</blockquote>` +
		`<p>Final note</p>`})
	for _, answer := range []string{"First answer", "Second answer", "Final note"} {
		if !strings.Contains(got.Markdown, answer) || strings.Contains(got.QuotedMarkdown, answer) {
			t.Errorf("lost %q: %#v", answer, got)
		}
	}
	for _, question := range []string{"First question", "Second question"} {
		if strings.Contains(got.Markdown, question) || !strings.Contains(got.QuotedMarkdown, question) {
			t.Errorf("failed to collapse %q: %#v", question, got)
		}
	}
}

func TestProjectAdjacentReplyBlocks(t *testing.T) {
	got := Project(ProjectionInput{HTML: `<p>New reply</p>` +
		`<div>On 5 May 2026 Team wrote:</div><blockquote>First question</blockquote>` +
		`<div>On 4 May 2026 Team wrote:</div><blockquote>Second question</blockquote>`})
	if got.Markdown != "New reply" || !strings.Contains(got.QuotedMarkdown, "First question") ||
		!strings.Contains(got.QuotedMarkdown, "Second question") {
		t.Errorf("incorrectly separated adjacent quotes: %#v", got)
	}
}
