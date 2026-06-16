package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenAIClientDefaults(t *testing.T) {
	c := NewOpenAIClient(OpenAIConfig{})
	if c.baseURL != "https://api.openai.com/v1" {
		t.Errorf("expected default baseURL, got %q", c.baseURL)
	}
	if c.model != "gpt-4" {
		t.Errorf("expected default model, got %q", c.model)
	}
}

func TestOpenAIClientChatWithMockServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("expected Bearer auth, got %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected JSON content type")
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "Hello! How can I help?"}}],
			"error": null
		}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{
		BaseURL: server.URL,
		APIKey:  "test-key",
		Model:   "test-model",
	})

	result, err := client.Chat(context.Background(), "Hi there")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != "Hello! How can I help?" {
		t.Fatalf("unexpected response: %q", result)
	}
}

func TestOpenAIClientChatWithSystem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "  System response  "}}],
			"error": null
		}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	result, err := client.ChatWithSystem(context.Background(), "You are a bot", "Hello")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should trim whitespace
	if result != "System response" {
		t.Fatalf("expected trimmed response, got %q", result)
	}
}

func TestOpenAIClientAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error": {"message": "rate limit exceeded"}}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	_, err := client.Chat(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error from API error response")
	}
}

func TestOpenAIClientNoChoices(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices": []}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	_, err := client.Chat(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error when no choices in response")
	}
}

func TestOpenAIClientConnectionError(t *testing.T) {
	client := NewOpenAIClient(OpenAIConfig{
		BaseURL: "http://127.0.0.1:1", // unreachable
	})
	_, err := client.Chat(context.Background(), "test")
	if err == nil {
		t.Fatal("expected connection error")
	}
}

func TestExtractJSON(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			"raw JSON",
			`{"entities": [], "relations": []}`,
			`{"entities": [], "relations": []}`,
		},
		{
			"markdown code block",
			"```json\n{\"entities\": []}\n```",
			`{"entities": []}`,
		},
		{
			"plain code block",
			"```\n{\"entities\": []}\n```",
			`{"entities": []}`,
		},
		{
			"JSON in text",
			"Here are the results:\n{\"entities\": [{\"id\": \"e1\"}]}\nDone.",
			`{"entities": [{"id": "e1"}]}`,
		},
		{
			"nested JSON",
			`{"a": {"b": 1}, "c": [1, 2]}`,
			`{"a": {"b": 1}, "c": [1, 2]}`,
		},
		{
			"no JSON",
			"just plain text",
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := extractJSON(tt.input)
			if got != tt.expected {
				t.Errorf("extractJSON() = %q, want %q", got, tt.expected)
			}
		})
	}
}

// ---- CompileLLMClient Tests ----

func TestCompileLLMClientExtractEntities(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		content := "```json\n" + `{"entities": [{"id": "go-lang", "name": "Go", "type": "technology", "confidence": 0.95, "aliases": ["Golang"]}], "relations": [{"source_id": "go-lang", "target_id": "google", "relation_type": "created_by", "confidence": 0.8}]}` + "\n```"
		resp := `{"choices": [{"message": {"content": "` + strings.ReplaceAll(strings.ReplaceAll(content, `"`, `\"`), "\n", `\n`) + `"}}], "error": null}`
		w.Write([]byte(resp))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL, Model: "test"})
	compileClient := NewCompileLLMClient(client)

	entities, relations, err := compileClient.ExtractEntities(context.Background(), "Go is a programming language created at Google")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(entities) != 1 {
		t.Fatalf("expected 1 entity, got %d", len(entities))
	}
	if entities[0].Name != "Go" {
		t.Fatalf("expected entity name 'Go', got %q", entities[0].Name)
	}
	if len(relations) != 1 {
		t.Fatalf("expected 1 relation, got %d", len(relations))
	}
	if relations[0].RelationType != "created_by" {
		t.Fatalf("expected relation type 'created_by', got %q", relations[0].RelationType)
	}
}

func TestCompileLLMClientExtractEntitiesNoJSON(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "I cannot extract entities from this text."}}],
			"error": null
		}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	compileClient := NewCompileLLMClient(client)

	_, _, err := compileClient.ExtractEntities(context.Background(), "some text")
	if err == nil {
		t.Fatal("expected error when no JSON in response")
	}
}

func TestCompileLLMClientResolveConflict(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "{\"decision\": \"merge\", \"reason\": \"Information is complementary\"}"}}],
			"error": null
		}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	compileClient := NewCompileLLMClient(client)

	decision, err := compileClient.ResolveConflict(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision != "merge" {
		t.Fatalf("expected decision 'merge', got %q", decision)
	}
}

func TestCompileLLMClientResolveConflictFallback(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"choices": [{"message": {"content": "I cannot determine a resolution."}}],
			"error": null
		}`))
	}))
	defer server.Close()

	client := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL})
	compileClient := NewCompileLLMClient(client)

	// When LLM returns unparseable response, should default to "flag"
	decision, err := compileClient.ResolveConflict(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision != "flag" {
		t.Fatalf("expected fallback decision 'flag', got %q", decision)
	}
}

func TestMin(t *testing.T) {
	if min(3, 5) != 3 {
		t.Fatalf("expected 3, got %d", min(3, 5))
	}
	if min(5, 3) != 3 {
		t.Fatalf("expected 3, got %d", min(5, 3))
	}
	if min(0, 0) != 0 {
		t.Fatalf("expected 0, got %d", min(0, 0))
	}
}
