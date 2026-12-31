package service

import (
	"strings"
	"unicode/utf8"

	"github.com/helpin-ai/helpin/server/internal/commandtools"
)

// The overview is presentation only. The command's reason determines the
// outcome. Workspaces can describe new kinds of cases without a topic catalog.
type supportNoteOverview struct {
	Headline string `json:"headline"`
	NextStep string `json:"next_step,omitempty"`
	Warning  bool   `json:"warning,omitempty"`
}

// Avoid truncating a safety instruction or rejecting the handoff for a long
// line. Older callers and automatic handoffs may omit the overview entirely.
func (o *supportNoteOverview) normalized() *supportNoteOverview {
	if o == nil {
		return nil
	}
	headline := supportNoteLine(o.Headline, commandtools.SupportHeadlineLimit)
	if headline == "" {
		return nil
	}
	step := supportNoteLine(o.NextStep, commandtools.SupportStepLimit)
	if strings.EqualFold(step, headline) {
		step = ""
	}
	return &supportNoteOverview{Headline: headline, NextStep: step, Warning: o.Warning}
}

func supportNoteLine(value string, limit int) string {
	line := strings.Join(strings.Fields(value), " ")
	if utf8.RuneCountInString(line) > limit || strings.Contains(line, "://") || strings.ContainsAny(line, "<>@") || stripPII(line) != line {
		return ""
	}
	return line
}

func (o *supportNoteOverview) text(summary string) string {
	parts := []string{o.Headline}
	if summary != "" && !strings.EqualFold(summary, o.Headline) {
		parts = append(parts, summary)
	}
	if o.NextStep != "" {
		parts = append(parts, o.NextStep)
	}
	return strings.Join(parts, "\n\n")
}
