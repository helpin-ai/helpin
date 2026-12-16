package service

import (
	"strings"
	"unicode"
)

// improvementPassage selects one continuous passage. Long tickets often
// start with setup details and end with the actual question. A help article
// can likewise contain the relevant instructions well after its introduction.
// Redact before selection, leave word boundaries intact and signal truncation.
func improvementPassage(raw, request string, limit int) string {
	body := []rune(improvementExcerpt(normalizeCoverageTranscriptContent(raw), 0))
	if limit <= 0 || len(body) <= limit {
		return string(body)
	}
	if limit < 4 {
		return string(body[:limit])
	}
	focus := coverageSearchObjectTokens(request).strong
	left, best, bestQuestions := 0, 0, 0
	// Score overlapping windows, preferring specific terms and a complete
	// question. Keep the introduction when there is no support for moving.
	width := limit - 2
	for start := 0; start < len(body); {
		end := min(len(body), start+width)
		passage := string(body[start:end])
		hits := 0
		for word := range coverageSearchObjectTokens(passage).strong {
			if focus[word] {
				hits++
			}
		}
		questions := 0
		if strings.ContainsAny(passage, "?？") {
			questions = 1
		}
		if hits >= 2 && (hits > best || hits == best && questions > bestQuestions) {
			left, best, bestQuestions = start, hits, questions
		} else if start == 0 {
			best, bestQuestions = hits, questions
		}
		if end == len(body) {
			break
		}
		start = min(len(body)-width, start+max(1, width/3))
	}
	right := min(len(body), left+width)
	isEdge := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune("。！？，", r) }
	if left > 0 {
		for i := left; i < min(right, left+36); i++ {
			if isEdge(body[i-1]) {
				left = i
				break
			}
		}
	}
	if right < len(body) {
		for i := right; i > max(left, right-36); i-- {
			if isEdge(body[i]) {
				right = i
				break
			}
		}
	}
	snippet := strings.TrimSpace(string(body[left:right]))
	if left > 0 {
		snippet = "…" + snippet
	}
	if right < len(body) {
		snippet += "…"
	}
	return snippet
}
