package decision

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestJevMappingAndConfidence(t *testing.T) {
	c, err := NewJev("secret", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// This fits the context window even though JSON escaping expands it
	// past the previous transport byte cap.
	state := strings.Repeat("<", 22_000)
	calls := 0
	c.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodPost || r.URL.String() != "https://api.typesafe.ai/v1/systemone" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Fatal("invalid request destination/auth")
		}
		var request struct {
			State     string `json:"state"`
			Model     string `json:"model"`
			Questions map[string]struct {
				Criteria map[string]string `json:"criteria"`
			} `json:"questions"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Fatal(err)
		}
		if request.Model != "jev-1.16.0" {
			t.Fatalf("unexpected TypeSafe model %q", request.Model)
		}
		if request.State != state {
			t.Fatal("provider received incomplete evidence")
		}
		if len(request.Questions) != 2 || request.Questions["route"].Criteria["option_000"] != "Payments" {
			t.Fatal("dynamic descriptions missing")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"model":"` + request.Model + `","answers":{"route":{"type":"choice","choice":"option_000","probabilities":{"option_000":0.8,"option_001":0.2},"confidence":0.4},"other":{"type":"choice","choice":"option_001","probabilities":{"option_000":0.1,"option_001":0.9},"confidence":0.7}},"usage":{"input_tokens":50,"output_tokens":20}}`))}, nil
	})
	q := Question{Instructions: "Route", Choices: map[string]string{"billing": "Payments", "support": "Bugs"}}
	result, err := c.DecideMany(context.Background(), state, map[string]Question{"route": q, "other": q})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 || result.Answers["route"].Choice != "billing" || result.Answers["route"].ProviderConfidence != .4 || result.Answers["route"].Probabilities["billing"] != .8 {
		t.Fatalf("incorrect mapped result: %+v", result)
	}
}
func TestJevRejectsInvalidResponses(t *testing.T) {
	valid := `{"model":"` + Model + `","answers":{"q":{"type":"choice","choice":"option_000","probabilities":{"option_000":0.8,"option_001":0.2},"confidence":0.4}},"usage":{"input_tokens":50,"output_tokens":20}}`
	cases := []struct {
		name, body string
		status     int
	}{
		{name: "auth", body: "secret customer content", status: 401},
		{name: "rate limit", body: "private", status: 429},
		{name: "redirect", body: "private", status: 302},
		{name: "unknown choice", body: strings.Replace(valid, `"choice":"option_000"`, `"choice":"unexpected"`, 1), status: 200},
		{name: "sum", body: strings.Replace(valid, `0.8`, `0.1`, 1), status: 200},
		{name: "null", body: strings.Replace(valid, `0.8`, `null`, 1), status: 200},
		{name: "previous model", body: strings.Replace(valid, Model, "jev-1.13.0", 1), status: 200},
		{name: "previous coverage model", body: strings.Replace(valid, Model, "jev-1.14.0", 1), status: 200},
		{name: "moving alias", body: strings.Replace(valid, Model, "jev-latest", 1), status: 200},
		{name: "missing usage", body: strings.Replace(valid, `"input_tokens":50,`, "", 1), status: 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c, err := NewJev("secret", time.Second)
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			c.http.Transport = transportFunc(func(*http.Request) (*http.Response, error) {
				calls++
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			_, err = c.DecideMany(context.Background(), "private", map[string]Question{"q": {Instructions: "route", Choices: map[string]string{"a": "A", "b": "B"}}})
			if err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") || calls != 1 {
				t.Fatalf("unsafe result: %v calls %d", err, calls)
			}
		})
	}
}
func TestJevTimeout(t *testing.T) {
	c, err := NewJev("secret", 10*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	c.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) { <-r.Context().Done(); return nil, r.Context().Err() })
	start := time.Now()
	_, err = c.DecideMany(context.Background(), "test", map[string]Question{"q": {Instructions: "test", Choices: map[string]string{"a": "A", "b": "B"}}})
	if err == nil || time.Since(start) > time.Second {
		t.Fatal("deadline not bounded")
	}
}

func TestJevCoverageVersionIsIsolatedAndVerified(t *testing.T) {
	client, err := NewJev("test-only", time.Second)
	if err != nil {
		t.Fatal(err)
	}
	versions := []string{CoverageModel, CoverageModel, Model}
	calls := 0
	client.http.Transport = transportFunc(func(r *http.Request) (*http.Response, error) {
		var body struct {
			Model string `json:"model"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || calls >= len(versions) || body.Model != versions[calls] {
			t.Fatalf("request %d model %q / %v", calls, body.Model, err)
		}
		calls++
		if calls == 2 {
			body.Model = "jev-1.14.0"
		}
		payload := `{"model":"` + body.Model + `","answers":{"category":{"type":"choice","choice":"option_000","probabilities":{"option_000":0.95,"option_001":0.05},"confidence":0.95}},"usage":{"input_tokens":44,"output_tokens":5}}`
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(payload))}, nil
	})
	questions := map[string]Question{"category": {Instructions: "Identify the problem", Choices: map[string]string{"action": "Action", "policy": "Policy"}}}
	ctx := context.Background()
	got, err := client.DecideManyVersion(ctx, CoverageModel, "example", questions)
	if err != nil || got.Model != "jev-1.16.0" || got.InputTokens != 44 || got.OutputTokens != 5 {
		t.Fatalf("invalid result: %+v %v", got, err)
	}
	if _, err := client.DecideManyVersion(ctx, CoverageModel, "example", questions); err == nil {
		t.Fatal("wrong version was accepted")
	}
	got, err = client.DecideMany(ctx, "other", questions)
	if err != nil || got.Model != "jev-1.16.0" || calls != 3 {
		t.Fatalf("unrelated version changed: %+v %v", got, err)
	}
}
