package service

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestCoverageVectorRoundTripAndInvalidValues(t *testing.T) {
	v := coverageTestVector(0, 1, -1, .12345678, math.SmallestNonzeroFloat32, math.MaxFloat32, 1e-8, -2.31e-12)
	if !slices.Equal(coverageParseVectorLiteral(coverageVectorLiteral(v)), v) {
		t.Fatal("float32 values changed during pgvector round trip")
	}
	if !slices.Equal(coverageParseVectorLiteral(" [ 0.1, -3E-2, 1 ] "), []float32{0.1, -.03, 1}) {
		t.Fatal("valid vector rejected")
	}
	for _, bad := range []string{"", "[]", "[1,2", "1,2]", "[1,,2]", "[1f,2]", "[NaN]", "[-Inf]", "[1e50]"} {
		if coverageParseVectorLiteral(bad) != nil {
			t.Errorf("accepted malformed vector %q", bad)
		}
	}
}

func TestCoverageGapEmbeddingTextUsesStableSemanticFields(t *testing.T) {
	item := model.SupportCoverageGapListItem{
		SupportCoverageGap: model.SupportCoverageGap{
			Title:        "Password reset email never arrives",
			GapKind:      "content",
			GapCategory:  "knowledge",
			FailureMode:  "weak_retrieval",
			SourceSignal: "daily_conversation_analysis",
		},
		CanonicalTitle:   "Password reset email delivery failure",
		CustomerNeedText: "Customers need to recover access when reset emails do not arrive.",
		EvidenceText:     "thanks regards unrelated transcript boilerplate",
	}

	text := coverageGapEmbeddingText(item)

	if !strings.Contains(text, "Customers need to recover access") {
		t.Fatalf("embedding text omitted customer need: %q", text)
	}
	if !strings.Contains(text, "Password reset email delivery failure") {
		t.Fatalf("embedding text omitted canonical title: %q", text)
	}
	for _, noisy := range []string{"thanks regards", "weak_retrieval", "daily_conversation_analysis", "knowledge"} {
		if strings.Contains(text, noisy) {
			t.Fatalf("embedding text included noisy field %q: %q", noisy, text)
		}
	}
}

func TestCoverageEmbeddingTextHashNormalizesWhitespace(t *testing.T) {
	base := coverageEmbeddingTextHash("customers need refunds")
	if base == "" {
		t.Fatal("expected non-empty hash")
	}
	if got := coverageEmbeddingTextHash(" customers   need refunds "); got != base {
		t.Fatalf("hash did not normalize whitespace: got %q want %q", got, base)
	}
	if got := coverageEmbeddingTextHash("customers need invoice exports"); got == base {
		t.Fatalf("hash did not change for different semantic text: got %q", got)
	}
}
