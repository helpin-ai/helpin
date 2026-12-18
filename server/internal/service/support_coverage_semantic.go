package service

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/helpin-ai/helpin/server/internal/model"
)

const (
	coverageEmbeddingProviderName   = "openai"
	coverageGapEmbeddingVersion     = "coverage-gap-canonical-v1"
	coverageFindingEmbeddingVersion = "coverage-finding-canonical-v1"
	coverageEmbeddingDimensions     = 1536
	coverageDefaultEmbeddingModel   = "text-embedding-3-small"
	coverageEvidenceSourceKeyPrefix = "coverage_analysis:"
	coverageEventEvidenceKeyPrefix  = "support_event:"

	coverageSemanticSuggestThreshold = 0.78
)

func coverageGapEmbeddingText(item model.SupportCoverageGapListItem) string {
	return coverageJoinEmbeddingParts(
		item.CustomerNeedText,
		item.CanonicalTitle,
		item.TopicTitle,
		item.Title,
	)
}

func coverageFindingEmbeddingText(analysis model.SupportCoverageConversationAnalysis) string {
	return coverageJoinEmbeddingParts(
		analysis.CustomerNeed,
		analysis.CanonicalTitle,
	)
}

func coverageClusterCompatible(a, b model.SupportCoverageGapListItem) bool {
	if coverageGapSemanticFamily(a.GapKind, a.GapCategory) != coverageGapSemanticFamily(b.GapKind, b.GapCategory) {
		return false
	}
	if a.RelatedArticleID != nil && b.RelatedArticleID != nil && *a.RelatedArticleID != *b.RelatedArticleID {
		return false
	}
	aObject, aIsNoSearch := coverageNoSearchResultObject(a.Title)
	bObject, bIsNoSearch := coverageNoSearchResultObject(b.Title)
	if aIsNoSearch || bIsNoSearch {
		return aIsNoSearch && bIsNoSearch && coverageSearchObjectsCompatible(aObject, bObject)
	}
	return true
}

func coverageGapKindFamily(kind string) string {
	switch strings.TrimSpace(kind) {
	case "action", "policy":
		return "action"
	case "data":
		return "data"
	default:
		return "content"
	}
}

func coverageGapCategoryFamily(category string) string {
	switch strings.TrimSpace(category) {
	case model.SupportCoverageGapCategoryBug:
		return "bug"
	case model.SupportCoverageGapCategoryActionFailed, model.SupportCoverageGapCategoryAction, model.SupportCoverageGapCategoryPolicy, model.SupportCoverageGapCategoryWorkflow:
		return "action"
	case model.SupportCoverageGapCategoryContext, model.SupportCoverageGapCategoryIncorrectData:
		return "data"
	case "", model.SupportCoverageGapCategoryUnknown:
		return ""
	default:
		return "content"
	}
}

func coverageGapSemanticFamily(kind, category string) string {
	kindFamily := coverageGapKindFamily(kind)
	categoryFamily := coverageGapCategoryFamily(category)
	if categoryFamily == "" {
		return kindFamily
	}
	if kindFamily == "content" {
		return categoryFamily
	}
	if categoryFamily == "content" || categoryFamily == kindFamily {
		return kindFamily
	}
	// Conflicting non-content classifications should only match another gap
	// with the same conflict; they are not safe automatic attachments.
	return kindFamily + ":" + categoryFamily
}

func coverageJoinEmbeddingParts(parts ...string) string {
	seen := map[string]bool{}
	values := make([]string, 0, len(parts))
	for _, part := range parts {
		part = coverageLimitRunes(strings.Join(strings.Fields(part), " "), 400)
		if part == "" {
			continue
		}
		key := strings.ToLower(part)
		if seen[key] {
			continue
		}
		seen[key] = true
		values = append(values, part)
	}
	return strings.Join(values, "\n")
}

func IsMeaningfulCoverageSearchQuery(query string) bool {
	return MeaningfulCoverageSearchTokens(query) >= 1
}

func IsEligibleCoverageWidgetSignal(query string) bool {
	return MeaningfulCoverageSearchTokens(query) >= 3
}

func MeaningfulCoverageSearchTokens(query string) int {
	query = normalizeForCluster(query)
	if utf8.RuneCountInString(query) < 3 {
		return 0
	}
	tokens := strings.Fields(query)
	if len(tokens) == 0 {
		return 0
	}
	meaningful := 0
	for _, token := range tokens {
		if utf8.RuneCountInString(token) >= 3 && !coverageSearchObjectStopword(token) {
			meaningful++
		}
	}
	return meaningful
}

func coverageNoSearchResultObject(title string) (string, bool) {
	const prefix = "no search results:"
	normalized := strings.ToLower(strings.Join(strings.Fields(title), " "))
	if !strings.HasPrefix(normalized, prefix) {
		return "", false
	}
	object := strings.TrimSpace(strings.TrimPrefix(normalized, prefix))
	if !IsMeaningfulCoverageSearchQuery(object) {
		return "", true
	}
	return object, true
}

func coverageSearchObjectsCompatible(a, b string) bool {
	aTokens := coverageSearchObjectTokens(a)
	bTokens := coverageSearchObjectTokens(b)
	if len(aTokens.all) == 0 || len(bTokens.all) == 0 {
		return false
	}
	for token := range aTokens.strong {
		if bTokens.strong[token] {
			return true
		}
	}
	if len(aTokens.strong) > 0 || len(bTokens.strong) > 0 {
		return false
	}
	for token := range aTokens.all {
		if bTokens.all[token] {
			return true
		}
	}
	return false
}

type coverageSearchObjectTokenSet struct {
	all    map[string]bool
	strong map[string]bool
}

func coverageSearchObjectTokens(value string) coverageSearchObjectTokenSet {
	tokens := coverageSearchObjectTokenSet{
		all:    map[string]bool{},
		strong: map[string]bool{},
	}
	for _, token := range strings.Fields(normalizeForCluster(value)) {
		if utf8.RuneCountInString(token) < 3 || coverageSearchObjectStopword(token) {
			continue
		}
		tokens.all[token] = true
		if !coverageWeakSearchObjectToken(token) {
			tokens.strong[token] = true
		}
	}
	return tokens
}

func coverageSearchObjectStopword(token string) bool {
	// Search-object stopwords are intentionally narrower than global cluster
	// stopwords: they only filter no-search query objects, not all coverage
	// gap normalization.
	switch token {
	case "the", "and", "for", "with", "how", "what", "why", "can", "use", "using", "into", "do", "does", "did", "you", "your", "our", "my":
		return true
	default:
		return false
	}
}

func coverageWeakSearchObjectToken(token string) bool {
	switch token {
	case "page", "article", "doc", "docs", "help":
		return true
	default:
		return false
	}
}

func coverageEmbeddingTextHash(text string) string {
	normalized := coverageNormalizeEmbeddingText(text)
	if normalized == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

func coverageNormalizeEmbeddingText(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

func coverageCosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for idx := range a {
		av := float64(a[idx])
		bv := float64(b[idx])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	score := dot / (math.Sqrt(normA) * math.Sqrt(normB))
	if score < 0 {
		return 0
	}
	if score > 1 {
		return 1
	}
	return score
}

func coverageEvidenceSourceKey(analysisID string) string {
	analysisID = strings.TrimSpace(analysisID)
	if analysisID == "" {
		return ""
	}
	return coverageEvidenceSourceKeyPrefix + analysisID
}

func coverageEventEvidenceSourceKey(eventID string) string {
	eventID = strings.TrimSpace(eventID)
	if eventID == "" {
		return ""
	}
	return coverageEventEvidenceKeyPrefix + eventID
}

func coverageEmbeddingModel(configured string) string {
	configured = strings.TrimSpace(configured)
	if configured != "" {
		return configured
	}
	return coverageDefaultEmbeddingModel
}

func coverageLimitRunes(value string, maxRunes int) string {
	if maxRunes <= 0 || value == "" {
		return value
	}
	count := 0
	for idx := range value {
		if count == maxRunes {
			return strings.TrimSpace(value[:idx])
		}
		count++
	}
	return value
}

// Both coverage embedding columns are vector(1536). Invalid provider
// output must never reach pgvector, and a zero vector has no cosine.
func validCoverageEmbedding(vector []float32) bool {
	if len(vector) != coverageEmbeddingDimensions {
		return false
	}
	nonzero := false
	for _, v := range vector {
		if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
			return false
		}
		nonzero = nonzero || v != 0
	}
	return nonzero
}

func coverageVectorLiteral(vector []float32) string {
	if len(vector) == 0 {
		// Repositories use an empty string to skip vector searches and
		// omit NULL embeddings on insert. pgvector rejects '[]'.
		return ""
	}
	b := make([]byte, 0, len(vector)*12+2)
	b = append(b, '[')
	for idx, value := range vector {
		if idx > 0 {
			b = append(b, ',')
		}
		b = strconv.AppendFloat(b, float64(value), 'g', -1, 32)
	}
	return string(append(b, ']'))
}

func coverageParseVectorLiteral(value string) []float32 {
	value = strings.TrimSpace(value)
	if len(value) < 3 || value[0] != '[' || value[len(value)-1] != ']' {
		return nil
	}
	value = value[1 : len(value)-1]
	vector := make([]float32, 0, strings.Count(value, ",")+1)
	for part := range strings.SplitSeq(value, ",") {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(part), 32)
		if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
			return nil
		}
		vector = append(vector, float32(parsed))
	}
	return vector
}
