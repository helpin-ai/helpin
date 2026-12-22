package service

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Stable error codes and version identifiers often survive a paraphrase even
// when the customer requests, article titles and workarounds are different.
// Never use a bare number (often an order, timestamp or ticket reference).
var coverageIncidentPattern = regexp.MustCompile(`(?i)\b(?:(?:version|revision|error|code|http)\s*[:#-]?\s*\d{3,10}(?:\.\d+)*|[a-z]{2,18}[_-][a-z0-9_-]*\d[a-z0-9_-]*|[A-Z]{2,8}\d{3,8})\b`)

func specificCoverageIncident(key string) bool {
	if len(key) < 5 {
		return false
	}
	for _, prefix := range []string{"http", "account", "order", "ticket", "customer", "invoice", "user", "case"} {
		if strings.HasPrefix(key, prefix) {
			return false
		}
	}
	// Generic statuses like "error 500" carry no product-specific meaning.
	return !((strings.HasPrefix(key, "error") && len(key) == 8) || (strings.HasPrefix(key, "code") && len(key) == 7))
}

func coverageIncidentKeys(text string) []string {
	var keys []string
	for _, code := range coverageIncidentPattern.FindAllString(text, 8) {
		key := strings.Map(func(r rune) rune {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '.' {
				return unicode.ToLower(r)
			}
			return -1
		}, code)
		keys = append(keys, key)
	}
	return keys
}

// Bound the number and size of hints stored on each open proposal. These
// are candidate retrieval keys only. A matching judge still needs to agree.
func coverageFixHints(a model.SupportCoverageConversationAnalysis) []string {
	fix := primaryCoverageCorrection(a)
	if fix.Change == "" {
		return nil
	}
	var hints []string
	add := func(value string) {
		key := coverageEmbeddingTextHash(fix.Type + "\x00" + value)[:24]
		if !slices.Contains(hints, key) {
			hints = append(hints, key)
		}
	}
	for _, code := range coverageIncidentKeys(strings.Join([]string{a.CanonicalTitle, fix.Change, a.AIFailure, a.CustomerNeed}, " ")) {
		if !specificCoverageIncident(code) {
			continue
		}
		add("code:" + code)
		if len(hints) >= 4 {
			break
		}
	}
	for _, text := range []string{a.CanonicalTitle, fix.Change} {
		for _, phrase := range coveragePhrases(text) {
			add("words:" + phrase)
		}
	}
	return hints
}

func coveragePhrases(text string) []string {
	var phrases []string
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var significant []string
	for _, word := range words {
		switch word {
		case "the", "for", "and", "that", "with", "this", "from", "when", "how", "can", "should",
			"user", "users", "customer", "customers", "please", "update", "add", "explain", "article", "document", "create":
			continue
		}
		if len(word) >= 3 {
			significant = append(significant, word)
		}
	}
	for i := 0; i < 4 && i+3 <= len(significant); i++ {
		phrase := slices.Clone(significant[i : i+3])
		slices.Sort(phrase)
		phrases = append(phrases, strings.Join(phrase, " "))
	}
	return phrases
}

func sharesCoverageFixHint(hints []string, metadata json.RawMessage) bool {
	var data struct {
		Hints []string `json:"fix_hints"`
	}
	return len(hints) != 0 && json.Unmarshal(metadata, &data) == nil &&
		slices.ContainsFunc(hints, func(h string) bool { return slices.Contains(data.Hints, h) })
}
