package service

import (
	"encoding/json"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/helpin-ai/helpin/server/internal/model"
)

// Retrieval scores combine ranks. A top result can refer to an earlier,
// already answered question. Require independent evidence for the missing
// answer before showing a document as related work.
func coverageArticleRelevant(focus string, c CoverageKnowledgeCandidate) bool {
	if c.DocumentID == "" || c.TargetType != "docs" || c.CombinedScore < coverageKnowledgeMinRelevanceScore {
		return false
	}
	if title := coverageNormalizeEmbeddingText(c.Title); title != "" && title == coverageNormalizeEmbeddingText(focus) {
		return true
	}
	terms := func(text string) map[string]bool {
		out := map[string]bool{}
		for word := range coverageSearchObjectTokens(text).strong {
			switch word {
			case "missing", "information", "guidance", "about", "need", "needs", "support", "answer", "customer", "customers", "provide", "explain", "update", "create", "add", "document", "user", "users", "question", "steps", "instructions", "issue", "incorrect", "outdated":
				continue
			}
			if strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") && utf8.RuneCountInString(word) > 4 {
				word = strings.TrimSuffix(word, "s")
			}
			out[word] = true
		}
		return out
	}
	missing := terms(focus)
	title := terms(c.Title)
	content := terms(c.Title + " " + c.Excerpt)
	var shared, named int
	for term := range missing {
		if title[term] {
			named++
		}
		if content[term] {
			shared++
		}
	}
	return shared >= 2 && shared*2 >= len(missing) && (named > 0 || shared >= 3)
}

func coverageArticleFocus(result CoverageConversationAnalysisResult) string {
	return firstNonEmptyCoverageString(result.CanonicalTitle, result.SearchQuery, result.AIFailure, result.CustomerNeed)
}

func coverageArticleUpdate(fixes []CoverageRecommendedFix) *CoverageRecommendedFix {
	var selected *CoverageRecommendedFix
	for i := range fixes {
		if fixes[i].Type == model.SupportCoverageFixUpdateArticle {
			if fixes[i].Priority == model.SupportCoverageRecommendationPriorityPrimary {
				return &fixes[i]
			}
			if selected == nil {
				selected = &fixes[i]
			}
		}
	}
	return selected
}

// Never substitute a different high-ranking document for an explicit edit.
// A title can identify a candidate only if it resolves unambiguously.
func coverageArticleTarget(focus string, fix *CoverageRecommendedFix, candidates []CoverageKnowledgeCandidate) *CoverageKnowledgeCandidate {
	var match *CoverageKnowledgeCandidate
	for i := range candidates {
		c := &candidates[i]
		if !coverageArticleRelevant(focus, *c) {
			continue
		}
		if fix.TargetID != "" {
			if fix.TargetID != c.DocumentID {
				continue
			}
		} else if fix.TargetTitle == "" || coverageNormalizeEmbeddingText(fix.TargetTitle) != coverageNormalizeEmbeddingText(c.Title) {
			continue
		}
		if match != nil && match.DocumentID != c.DocumentID {
			return nil
		}
		match = c
	}
	return match
}

func groundCoverageArticles(result *CoverageConversationAnalysisResult, candidates []CoverageKnowledgeCandidate) {
	for i := range result.RecommendedFixes {
		fix := &result.RecommendedFixes[i]
		switch fix.Type {
		case model.SupportCoverageFixCreateArticle:
			fix.TargetID, fix.TargetURL = "", ""
		case model.SupportCoverageFixUpdateArticle:
			c := coverageArticleTarget(coverageArticleFocus(*result), fix, candidates)
			fix.TargetType = "docs"
			fix.TargetID, fix.TargetURL, fix.TargetTitle = "", "", ""
			if c != nil {
				fix.TargetID, fix.TargetTitle = c.DocumentID, c.Title
			}
		}
	}
}

func relevantCoverageCandidates(result CoverageConversationAnalysisResult, candidates []CoverageKnowledgeCandidate) []CoverageKnowledgeCandidate {
	focus := coverageArticleFocus(result)
	return slices.DeleteFunc(candidates, func(c CoverageKnowledgeCandidate) bool {
		return c.CombinedScore < coverageKnowledgeMinRelevanceScore || (c.TargetType == "docs" && !coverageArticleRelevant(focus, c))
	})
}

func coverageKnowledgeTarget(a model.SupportCoverageConversationAnalysis, candidates []CoverageKnowledgeCandidate) *CoverageKnowledgeCandidate {
	var output CoverageConversationAnalysisResult
	if len(a.RawOutput) > 0 && json.Unmarshal(a.RawOutput, &output) != nil {
		return nil
	}
	fix := coverageArticleUpdate(output.RecommendedFixes)
	focus := firstNonEmptyCoverageString(a.CanonicalTitle, output.SearchQuery, a.AIFailure, a.CustomerNeed)
	if fix != nil {
		return coverageArticleTarget(focus, fix, candidates)
	}
	for i := range candidates {
		c := &candidates[i]
		if c.CombinedScore < coverageKnowledgeMinRelevanceScore {
			continue
		}
		if c.TargetType == "website_page" && (a.PrimaryRecommendationType == model.SupportCoverageFixUpdateWebsitePage || len(output.RecommendedFixes) == 0) {
			return c
		}
		if len(output.RecommendedFixes) == 0 && a.GapKind == "content" && coverageArticleRelevant(focus, *c) {
			return c
		}
	}
	return nil
}
