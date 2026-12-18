package service

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/decision"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/observability"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type jevProductTestProvider struct {
	calls       int
	choices     map[string]string
	probability float64
	malformed   bool
	err         error
	states      []string
}

func (p *jevProductTestProvider) DecideMany(_ context.Context, state string, questions map[string]decision.Question) (*decision.Result, error) {
	return p.DecideManyVersion(context.Background(), decision.Model, state, questions)
}
func (p *jevProductTestProvider) DecideManyVersion(_ context.Context, version, state string, questions map[string]decision.Question) (*decision.Result, error) {
	p.calls++
	p.states = append(p.states, state)
	if p.err != nil {
		return nil, p.err
	}
	result := &decision.Result{Model: version, InputTokens: 12, Answers: map[string]decision.Answer{}}
	for key, q := range questions {
		choice := p.choices[key]
		if choice == "" {
			choice = "yes"
		}
		probabilities := map[string]float64{}
		for id := range q.Choices {
			probabilities[id] = (1 - p.probability) / float64(len(q.Choices)-1)
		}
		probabilities[choice] = p.probability
		result.Answers[key] = decision.Answer{Choice: choice, Probabilities: probabilities}
	}
	if p.malformed {
		result.Model = "unexpected-model"
	}
	return result, nil
}
func setupJevDecisionTest(t *testing.T, mode string) (*JevDecisionService, *jevProductTestProvider, *pmTriageTestUsage, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:jev_product_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := sqlDB.Close(); err != nil {
			t.Error(err)
		}
	})
	for _, sql := range []string{
		`CREATE TABLE workspaces(id TEXT PRIMARY KEY)`,
		`INSERT INTO workspaces VALUES ('workspace'),('other')`,
		`CREATE TABLE jev_decision_attempts(id TEXT PRIMARY KEY,workspace_id TEXT,feature TEXT,source_id TEXT,input_hash TEXT,mode TEXT,status TEXT,outcome TEXT,created_at DATETIME,updated_at DATETIME)`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	provider := &jevProductTestProvider{probability: .99, choices: map[string]string{}}
	usage := &pmTriageTestUsage{}
	policies := map[string]decision.Policy{}
	for _, feature := range []string{JevMeetingRouting, JevCoverageClassification, JevCoverageTopicMatching, JevAutomationCondition, JevAnswerEvidence} {
		policies[feature] = decision.Policy{Mode: mode, Threshold: .95, DailyLimit: 10}
	}
	svc, err := NewJevDecisionService(provider, repository.NewJevDecisionRepository(db), usage, policies, nil, []string{"workspace"})
	if err != nil {
		t.Fatal(err)
	}
	return svc, provider, usage, db
}
func jevTestRequest() JevDecisionRequest {
	return JevDecisionRequest{WorkspaceID: "workspace", Feature: JevAnswerEvidence, SourceID: "source", Version: "v1", State: "Private evidence for classification", Questions: map[string]decision.Question{"supported": {Instructions: "Is the answer supported?", Choices: map[string]string{"yes": "Supported", "no": "Unsupported"}}}}
}
func TestJevProductDecisionCacheAndUsage(t *testing.T) {
	svc, provider, usage, db := setupJevDecisionTest(t, "primary")
	for range 2 {
		result, err := svc.Decide(context.Background(), jevTestRequest())
		if err != nil {
			t.Fatal(err)
		}
		choice, _, accepted := result.Selected("supported")
		if choice != "yes" || !accepted {
			t.Fatalf("unexpected result %+v", result)
		}
	}
	if provider.calls != 1 || len(usage.entries) != 1 || usage.entries[0].FeatureKey != "jev_answer_evidence" {
		t.Fatal("cache repeated provider/usage")
	}
	var attempt model.JevDecisionAttempt
	if err := db.First(&attempt).Error; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprint(attempt.Outcome), "Private evidence") {
		t.Fatal("raw source stored in audit")
	}
	request := jevTestRequest()
	request.Version = "v2"
	if _, err := svc.Decide(context.Background(), request); err != nil {
		t.Fatal(err)
	}
	if provider.calls != 2 {
		t.Fatal("policy version did not invalidate cache")
	}
}

func TestJevProductDecisionRejectsPreviousModelInCache(t *testing.T) {
	for _, tc := range []struct {
		feature, previous string
	}{
		{feature: JevAnswerEvidence, previous: "jev-1.13.0"},
		{feature: JevCoverageClassification, previous: "jev-1.14.0"},
	} {
		t.Run(tc.feature, func(t *testing.T) {
			svc, provider, usage, db := setupJevDecisionTest(t, "primary")
			req := jevTestRequest()
			req.Feature = tc.feature
			fresh, err := svc.Decide(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			if fresh == nil || fresh.Result == nil {
				t.Fatal("missing initial Jev result")
			}
			if len(usage.entries) != 1 || usage.entries[0].Provider != "typesafe" || usage.entries[0].Model != "jev-1.16.0" {
				t.Fatalf("unexpected Jev usage: %+v", usage.entries)
			}
			// A stale result must be rejected even if it is found under the new key.
			fresh.Result.Model = tc.previous
			if err := db.Model(&model.JevDecisionAttempt{}).Where("id = ?", fresh.ID).
				Update("outcome", model.JSONB{"result": fresh.Result}).Error; err != nil {
				t.Fatal(err)
			}
			if got, err := svc.Decide(t.Context(), req); err == nil || got != nil {
				t.Fatalf("accepted cached result for %s: %+v", tc.previous, got)
			}
			if provider.calls != 1 || len(usage.entries) != 1 {
				t.Fatal("invalid cache entry triggered another provider call or usage charge")
			}
		})
	}
}

func TestJevProductBudgetsBeforeAdmission(t *testing.T) {
	svc, provider, usage, db := setupJevDecisionTest(t, "primary")
	req := jevTestRequest()
	req.State = strings.Repeat("abc", 18_000)
	for _, feature := range []string{JevAnswerEvidence, JevAutomationCondition, JevCoverageClassification, JevCoverageTopicMatching} {
		req.Feature = feature
		result, err := svc.Decide(t.Context(), req)
		if err != nil {
			t.Fatal(err)
		}
		want := "input_limit"
		if feature == JevCoverageClassification || feature == JevCoverageTopicMatching {
			want = "ready"
		}
		if result.Status != want {
			t.Fatalf("%s status = %s, want %s", feature, result.Status, want)
		}
	}
	// A smaller limit also applies to previously cached evidence.
	svc.budgets = decision.ContextBudgets{JevCoverageTopicMatching: 12_000}
	if result, err := svc.Decide(t.Context(), req); err != nil || result.Status != "input_limit" {
		t.Fatalf("override ignored: %+v, %v", result, err)
	}
	var attempts int64
	if err := db.Model(&model.JevDecisionAttempt{}).Count(&attempts).Error; err != nil {
		t.Fatal(err)
	}
	if attempts != 2 || provider.calls != 2 || len(usage.entries) != 2 || usage.entries[0].InputTokens != 12 {
		t.Fatalf("expected only two admitted calls with provider-reported usage, got %d attempts, %d calls, %d records", attempts, provider.calls, len(usage.entries))
	}
}

func TestJevProductDecisionModesAndBounds(t *testing.T) {
	for _, scenario := range []string{"off", "shadow", "workspace", "oversize", "low probability"} {
		t.Run(scenario, func(t *testing.T) {
			mode := "primary"
			if scenario == "off" || scenario == "shadow" {
				mode = scenario
			}
			svc, p, _, _ := setupJevDecisionTest(t, mode)
			request := jevTestRequest()
			switch scenario {
			case "workspace":
				request.WorkspaceID = "other"
			case "oversize":
				request.State = strings.Repeat("x", 24_001)
			case "low probability":
				p.probability = .7
			}
			result, err := svc.Decide(context.Background(), request)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, accepted := result.Selected("supported"); accepted {
				t.Fatal("non-actionable decision accepted")
			}
			wantCalls := 0
			if scenario == "shadow" || scenario == "low probability" {
				wantCalls = 1
			}
			if p.calls != wantCalls {
				t.Fatalf("calls=%d want=%d", p.calls, wantCalls)
			}
		})
	}
}
func TestJevProductDecisionFailuresSettleAndConsumeCap(t *testing.T) {
	for _, scenario := range []string{"provider", "usage", "malformed"} {
		t.Run(scenario, func(t *testing.T) {
			svc, p, usage, db := setupJevDecisionTest(t, "primary")
			svc.policies[JevAnswerEvidence] = decision.Policy{Mode: "primary", Threshold: .95, DailyLimit: 1}
			switch scenario {
			case "provider":
				p.err = errors.New("provider unavailable")
			case "usage":
				usage.err = errors.New("usage unavailable")
			case "malformed":
				p.malformed = true
			}
			if result, err := svc.Decide(context.Background(), jevTestRequest()); err == nil || result != nil {
				t.Fatal("failed decision exposed a result")
			}
			var attempt model.JevDecisionAttempt
			if err := db.First(&attempt).Error; err != nil {
				t.Fatal(err)
			}
			if attempt.Status != "failed" {
				t.Fatal("failed attempt left pending")
			}
			request := jevTestRequest()
			request.SourceID = "other-source"
			result, err := svc.Decide(context.Background(), request)
			if err != nil || result.Status != "daily_limit" || p.calls != 1 {
				t.Fatalf("failed attempt escaped cap: %+v %v", result, err)
			}
		})
	}
}

func TestJevProductDecisionMetrics(t *testing.T) {
	svc, _, _, _ := setupJevDecisionTest(t, "primary")
	m := observability.NewMetrics()
	svc.SetMetrics(m)
	for range 2 {
		if _, err := svc.Decide(context.Background(), jevTestRequest()); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	m.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/metrics", nil))
	for _, outcome := range []string{"ready", "cached"} {
		if !strings.Contains(w.Body.String(), `helpin_ai_decisions_total{operation="answer_evidence",outcome="`+outcome+`"} 1`) {
			t.Fatalf("missing answer evidence %s metric", outcome)
		}
	}
}
