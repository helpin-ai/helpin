package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestOpenRouterStrictSchemaTemperatureSupport(t *testing.T) {
	provider := NewOpenAIProvider("test-key", "https://example.invalid", "")
	for _, tt := range []struct {
		model           string
		temperature     float64
		wantTemperature bool
	}{
		{model: "openai/gpt-6.2-sol"},
		{model: "openai/gpt-6.3-astra", temperature: 0.1},
		{model: "openai/gpt-6-luna", temperature: 0.1},
		{model: "deepseek/deepseek-v4.1-flash-1214:nitro", temperature: 0.1, wantTemperature: true},
	} {
		t.Run(tt.model, func(t *testing.T) {
			body := provider.buildChatCompletionBody(tt.model, nil, 3200, tt.temperature, true,
				map[string]any{"type": "object"}, true, nil, json.RawMessage(`{"require_parameters":true}`))
			_, temperature := body["temperature"]
			if temperature != tt.wantTemperature || body["max_tokens"] != 3200 || body["response_format"] == nil || body["provider"] == nil {
				t.Fatalf("unexpected request controls: %v", body)
			}
		})
	}
}

func TestOpenAIProviderBuildChatCompletionBodyOmitsTemperatureForReasoningModels(t *testing.T) {
	models := []string{"gpt-5.6-luna", "gpt-5.6-terra", "gpt-6.3-astra", "gpt-6.2-sol"}
	schema := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"route"},
		"properties": map[string]any{
			"route": map[string]any{"type": "string"},
		},
	}

	for _, modelName := range models {
		t.Run(modelName, func(t *testing.T) {
			provider := NewOpenAIProvider("test-key", "https://api.openai.com/v1", "")
			body := provider.buildChatCompletionBody(
				modelName,
				[]map[string]any{{"role": "user", "content": "hello"}},
				123,
				0.1,
				true,
				schema,
				true,
				nil,
				nil,
			)

			if _, ok := body["max_completion_tokens"]; !ok {
				t.Fatalf("expected max_completion_tokens in request body, got %#v", body)
			}
			if _, ok := body["max_tokens"]; ok {
				t.Fatalf("did not expect max_tokens for GPT-5 request body, got %#v", body)
			}
			if _, ok := body["temperature"]; ok {
				t.Fatalf("did not expect temperature for GPT-5 request body, got %#v", body)
			}
			responseFormat, ok := body["response_format"].(map[string]any)
			if !ok || responseFormat["type"] != "json_schema" {
				t.Fatalf("expected structured output response_format in request body, got %#v", body)
			}
			structuredFormat, ok := responseFormat["json_schema"].(map[string]any)
			if !ok {
				t.Fatalf("expected json_schema configuration, got %#v", responseFormat)
			}
			if structuredFormat["name"] != "helpin_structured_response" || structuredFormat["strict"] != true {
				t.Fatalf("expected named strict json schema, got %#v", structuredFormat)
			}
			if !reflect.DeepEqual(structuredFormat["schema"], schema) {
				t.Fatalf("expected request schema to be preserved, got %#v", structuredFormat["schema"])
			}
		})
	}
}

func TestOpenAIProviderBuildChatCompletionBodyKeepsGenericJSONModeWithoutStrictSchema(t *testing.T) {
	provider := NewOpenAIProvider("test-key", "https://api.openai.com/v1", "")
	body := provider.buildChatCompletionBody(
		"gpt-5.6-luna",
		[]map[string]any{{"role": "user", "content": "hello"}},
		123,
		0.1,
		true,
		map[string]any{"type": "object"},
		false,
		nil,
		nil,
	)

	responseFormat, ok := body["response_format"].(map[string]string)
	if !ok || responseFormat["type"] != "json_object" {
		t.Fatalf("expected generic JSON mode response_format, got %#v", body)
	}
}

func TestOpenAIProviderBuildChatCompletionBodyUsesMaxTokensForNonGPT5(t *testing.T) {
	provider := NewOpenAIProvider("test-key", "https://api.openai.com/v1", "")
	body := provider.buildChatCompletionBody(
		"gpt-4o-mini",
		[]map[string]any{{"role": "user", "content": "hello"}},
		123,
		0.1,
		false,
		nil,
		false,
		nil,
		nil,
	)

	if _, ok := body["max_tokens"]; !ok {
		t.Fatalf("expected max_tokens in request body, got %#v", body)
	}
	if _, ok := body["max_completion_tokens"]; ok {
		t.Fatalf("did not expect max_completion_tokens for non-GPT-5 request body, got %#v", body)
	}
	if temperature, ok := body["temperature"].(float64); !ok || temperature != 0.1 {
		t.Fatalf("expected temperature 0.1 for non-GPT-5 request body, got %#v", body)
	}
	if _, ok := body["response_format"]; ok {
		t.Fatalf("did not expect response_format when JSON mode is off, got %#v", body)
	}
}

func TestOpenAIProviderBuildChatCompletionBodyIncludesProviderOptions(t *testing.T) {
	provider := NewOpenAIProvider("test-key", "https://openrouter.ai/api/v1", "")
	body := provider.buildChatCompletionBody(
		"openai/gpt-5.5",
		[]map[string]any{{"role": "user", "content": "hello"}},
		123,
		0.1,
		false,
		nil,
		false,
		&ReasoningConfig{Effort: "low"},
		[]byte(`{"order":["openai"],"allow_fallbacks":false}`),
	)

	raw, ok := body["provider"].(json.RawMessage)
	if !ok {
		t.Fatalf("expected provider options raw json, got %#v", body["provider"])
	}
	if string(raw) != `{"order":["openai"],"allow_fallbacks":false}` {
		t.Fatalf("unexpected provider options: %s", string(raw))
	}
	reasoning, ok := body["reasoning"].(*ReasoningConfig)
	if !ok {
		t.Fatalf("expected reasoning configuration, got %#v", body["reasoning"])
	}
	if reasoning.Effort != "low" {
		t.Fatalf("unexpected reasoning configuration: %#v", reasoning)
	}
}

func TestBuildOpenAIMessageUsesContentParts(t *testing.T) {
	message := buildOpenAIMessage(Message{
		Role: "user",
		ContentParts: []ContentPart{
			{Type: "text", Text: "Inspect this screenshot"},
			{Type: "image_url", ImageURL: &ImageURLPart{URL: "https://assets.example.com/example.png", Detail: "auto"}},
			{Type: "video_url", Text: "data:video/mp4;base64,AAAA"},
			{Type: "file", File: &FilePart{Filename: "scan.pdf", URL: "https://assets.example.com/scan.pdf"}},
		},
	})

	content, ok := message["content"].([]map[string]any)
	if !ok {
		t.Fatalf("expected content parts array, got %#v", message["content"])
	}
	if len(content) != 4 {
		t.Fatalf("expected 4 content parts, got %#v", content)
	}
	if content[0]["type"] != "text" {
		t.Fatalf("expected first part text, got %#v", content[0])
	}
	if content[1]["type"] != "image_url" {
		t.Fatalf("expected second part image_url, got %#v", content[1])
	}
	if content[2]["type"] != "video_url" {
		t.Fatalf("expected third part video_url, got %#v", content[2])
	}
	video, ok := content[2]["video_url"].(map[string]any)
	if !ok || video["url"] != "data:video/mp4;base64,AAAA" {
		t.Fatalf("expected video URL payload, got %#v", content[2])
	}
	file, ok := content[3]["file"].(map[string]any)
	if !ok || content[3]["type"] != "file" || file["filename"] != "scan.pdf" || file["file_data"] != "https://assets.example.com/scan.pdf" {
		t.Fatalf("unexpected PDF payload: %#v", content[3])
	}
}

func TestOpenRouterPDFUsesNativeParsing(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Plugins []struct {
				ID  string
				PDF struct{ Engine string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if len(body.Plugins) != 1 || body.Plugins[0].ID != "file-parser" || body.Plugins[0].PDF.Engine != "native" {
			t.Errorf("unexpected file parser: %+v", body.Plugins)
		}
		w.Write([]byte(`{"choices":[{"message":{"content":"Friday"}}]}`))
	}))
	defer server.Close()
	provider := NewOpenAICompatibleProvider("", server.URL)
	file := ContentPart{Type: "file", File: &FilePart{Filename: "scan.pdf", URL: "https://storage.example/scan.pdf"}}
	_, err := provider.ChatCompletion(context.Background(), ChatRequest{Provider: "openrouter", Messages: []Message{{Role: "user", ContentParts: []ContentPart{file}}}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestOpenAIProviderChatCompletionNilReceiver(t *testing.T) {
	var provider *OpenAIProvider

	_, err := provider.ChatCompletion(context.Background(), ChatRequest{})
	if err == nil {
		t.Fatal("expected nil provider error")
	}
}

func TestTokenUsageFromOpenAIIncludesCacheAndReasoningBreakdown(t *testing.T) {
	usage := tokenUsageFromOpenAI(openAIUsage{
		PromptTokens:     1200,
		CompletionTokens: 300,
		PromptTokensDetails: openAIPromptTokenDetails{
			CachedTokens:     800,
			CacheWriteTokens: 200,
		},
		CompletionTokensDetails: openAICompletionTokenDetails{ReasoningTokens: 100},
	})

	if usage.InputTokens != 1200 || usage.CachedInputTokens != 800 || usage.CacheWriteTokens != 200 {
		t.Fatalf("input usage = %#v", usage)
	}
	if usage.OutputTokens != 200 || usage.ReasoningTokens != 100 {
		t.Fatalf("output usage = %#v", usage)
	}
	if usage.InputTokensTotal != 1200 || usage.CacheReadTokens != 800 || usage.CompletionTokensTotal != 300 || !usage.CompletionIncludesReasoning {
		t.Fatalf("exact metering usage = %#v", usage)
	}
}

func TestOpenAIProviderCreateEmbeddingsNilReceiver(t *testing.T) {
	var provider *OpenAIProvider

	_, err := provider.CreateEmbeddings(context.Background(), EmbeddingRequest{
		Inputs: []string{"hello"},
	})
	if err == nil {
		t.Fatal("expected nil provider error")
	}
}

func TestOpenAIProviderCreateEmbeddingsAcceptsResponseLargerThanLegacyLimit(t *testing.T) {
	responseBody := `{"data":[],"padding":"` + strings.Repeat("x", (4<<20)+1024) + `"}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(server.Close)

	provider := NewOpenAIProvider("test-key", server.URL, "")
	response, err := provider.CreateEmbeddings(context.Background(), EmbeddingRequest{Inputs: []string{"hello"}})
	if err != nil {
		t.Fatalf("CreateEmbeddings returned error for valid large response: %v", err)
	}
	if response == nil || len(response.Vectors) != 0 {
		t.Fatalf("unexpected embeddings response: %#v", response)
	}
}

func TestOpenAIProviderCreateEmbeddingsRejectsEmptySuccessResponse(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(server.Close)

	provider := NewOpenAIProvider("test-key", server.URL, "")
	_, err := provider.CreateEmbeddings(context.Background(), EmbeddingRequest{Inputs: []string{"hello"}})
	if err == nil || !strings.Contains(err.Error(), "empty response") {
		t.Fatalf("error = %v, want explicit empty response error", err)
	}
}

func TestNewSupportRouterReturnsNilEmbeddingProviderWithoutOpenAIKey(t *testing.T) {
	router, embedder := NewSupportRouter("", "", "", "", "")

	if router != nil {
		t.Fatalf("expected nil router when no providers are configured, got %#v", router)
	}
	if embedder != nil {
		t.Fatalf("expected nil embedding provider when OpenAI is not configured, got %#v", embedder)
	}
}

func TestRouterConfiguredChatProvidersReturnsStableInventory(t *testing.T) {
	router := NewRouter("openrouter", map[string]Provider{
		"openrouter": &OpenAIProvider{},
		"anthropic":  &ClaudeProvider{},
	}, "", nil)
	providers := router.ConfiguredChatProviders()
	if len(providers) != 2 || providers[0] != "anthropic" || providers[1] != "openrouter" {
		t.Fatalf("ConfiguredChatProviders() = %#v", providers)
	}
	if !router.HasChatProvider("openrouter-responses") {
		t.Fatal("openrouter-responses alias should resolve to configured OpenRouter provider")
	}
}
