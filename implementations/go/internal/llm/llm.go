package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/chicogong/vela/internal/compile"
)

// Client is the interface for LLM calls.
type Client interface {
	// Chat sends a prompt and returns the completion text.
	Chat(ctx context.Context, prompt string) (string, error)
	// ChatWithSystem sends a prompt with system instruction and returns the completion.
	ChatWithSystem(ctx context.Context, system, prompt string) (string, error)
}

// OpenAIClient calls an OpenAI-compatible chat completions API.
type OpenAIClient struct {
	client  *http.Client
	baseURL string
	apiKey  string
	model   string
}

// OpenAIConfig holds configuration for the OpenAI client.
type OpenAIConfig struct {
	BaseURL string
	APIKey  string
	Model   string
}

// NewOpenAIClient creates a new OpenAI-compatible LLM client.
func NewOpenAIClient(cfg OpenAIConfig) *OpenAIClient {
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := cfg.Model
	if model == "" {
		model = "gpt-4"
	}
	return &OpenAIClient{
		client:  &http.Client{Timeout: 120 * time.Second},
		baseURL: baseURL,
		apiKey:  cfg.APIKey,
		model:   model,
	}
}

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *OpenAIClient) Chat(ctx context.Context, prompt string) (string, error) {
	return c.ChatWithSystem(ctx, "", prompt)
}

func (c *OpenAIClient) ChatWithSystem(ctx context.Context, system, prompt string) (string, error) {
	messages := []chatMessage{
		{Role: "user", Content: prompt},
	}
	if system != "" {
		messages = append([]chatMessage{{Role: "system", Content: system}}, messages...)
	}

	reqBody := chatRequest{
		Model:    c.model,
		Messages: messages,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", c.baseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.client.Do(req)
	if err != nil {
		return "", fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("LLM API returned HTTP %d: %s", resp.StatusCode, string(data))
	}

	var chatResp chatResponse
	if err := json.Unmarshal(data, &chatResp); err != nil {
		return "", fmt.Errorf("parse response: %w", err)
	}

	if chatResp.Error != nil {
		return "", fmt.Errorf("LLM API error: %s", chatResp.Error.Message)
	}

	if len(chatResp.Choices) == 0 {
		return "", fmt.Errorf("no choices in response")
	}

	return strings.TrimSpace(chatResp.Choices[0].Message.Content), nil
}

// CompileLLMClient adapts llm.Client to compile.LLMClient.
// It implements ExtractEntities and ResolveConflict using structured prompts.
type CompileLLMClient struct {
	client Client
}

// NewCompileLLMClient wraps an LLM client for use in the compile pipeline.
func NewCompileLLMClient(client Client) *CompileLLMClient {
	return &CompileLLMClient{client: client}
}

const extractSystemPrompt = `You are a knowledge extraction engine. Extract entities and relations from the given text.
Return a JSON object with exactly this format:
{
  "entities": [
    {"id": "entity-<slug>", "name": "<entity name>", "type": "<person|concept|event|location|organization|technology>", "confidence": <0.0-1.0>, "aliases": []}
  ],
  "relations": [
    {"source_id": "<entity id>", "target_id": "<entity id>", "relation_type": "<relation>", "confidence": <0.0-1.0>}
  ]
}
Only extract entities and relations that are explicitly stated in the text. Do not infer.
Use deterministic IDs: lowercase the name, replace spaces with hyphens, prefix with the type.`

func (c *CompileLLMClient) ExtractEntities(ctx context.Context, text string) ([]compile.Entity, []compile.Relation, error) {
	result, err := c.client.ChatWithSystem(ctx, extractSystemPrompt, text)
	if err != nil {
		return nil, nil, fmt.Errorf("LLM extract: %w", err)
	}

	// Extract JSON from response (may be wrapped in markdown code block)
	jsonStr := extractJSON(result)
	if jsonStr == "" {
		return nil, nil, fmt.Errorf("no JSON found in LLM response")
	}

	var extracted struct {
		Entities []struct {
			ID         string   `json:"id"`
			Name       string   `json:"name"`
			Type       string   `json:"type"`
			Confidence float64  `json:"confidence"`
			Aliases    []string `json:"aliases"`
		} `json:"entities"`
		Relations []struct {
			SourceID     string  `json:"source_id"`
			TargetID     string  `json:"target_id"`
			RelationType string  `json:"relation_type"`
			Confidence   float64 `json:"confidence"`
		} `json:"relations"`
	}

	if err := json.Unmarshal([]byte(jsonStr), &extracted); err != nil {
		return nil, nil, fmt.Errorf("parse extraction result: %w (input: %s)", err, jsonStr[:min(len(jsonStr), 200)])
	}

	entities := make([]compile.Entity, 0, len(extracted.Entities))
	for _, e := range extracted.Entities {
		entities = append(entities, compile.Entity{
			ID:         e.ID,
			Name:       e.Name,
			Type:       e.Type,
			Confidence: e.Confidence,
			Aliases:    e.Aliases,
		})
	}

	relations := make([]compile.Relation, 0, len(extracted.Relations))
	for _, r := range extracted.Relations {
		relations = append(relations, compile.Relation{
			SourceID:     r.SourceID,
			TargetID:     r.TargetID,
			RelationType: r.RelationType,
			Confidence:   r.Confidence,
		})
	}

	return entities, relations, nil
}

const conflictSystemPrompt = `You are a knowledge conflict resolver. Given multiple sources reporting information about the same entity, determine the resolution.
Return one of:
- "merge" — the information is complementary or identical, merge them
- "keep_both" — the information is different but not contradictory, keep both
- "flag" — the information is contradictory, flag for human review
Also provide a "reason" field explaining your decision.
Return JSON: {"decision": "<merge|keep_both|flag>", "reason": "<explanation>"}`

func (c *CompileLLMClient) ResolveConflict(ctx context.Context, entities []compile.Entity) (string, error) {
	entityDescs := make([]string, len(entities))
	for i, e := range entities {
		entityDescs[i] = fmt.Sprintf("- %s (type: %s, confidence: %.2f, sources: %d)", e.Name, e.Type, e.Confidence, e.SourceCount)
	}
	prompt := "Entities with potential conflicts:\n" + strings.Join(entityDescs, "\n")

	result, err := c.client.ChatWithSystem(ctx, conflictSystemPrompt, prompt)
	if err != nil {
		return "", fmt.Errorf("LLM conflict resolution: %w", err)
	}

	jsonStr := extractJSON(result)
	if jsonStr == "" {
		return "flag", nil // default to flag if can't parse
	}

	var decision struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &decision); err != nil {
		return "flag", nil
	}

	return decision.Decision, nil
}

// extractJSON tries to extract a JSON object from text, handling markdown code blocks.
func extractJSON(s string) string {
	// Try to find JSON in markdown code block
	if idx := strings.Index(s, "```json"); idx != -1 {
		start := idx + 7
		end := strings.Index(s[start:], "```")
		if end != -1 {
			return strings.TrimSpace(s[start : start+end])
		}
	}
	if idx := strings.Index(s, "```"); idx != -1 {
		start := idx + 3
		end := strings.Index(s[start:], "```")
		if end != -1 {
			return strings.TrimSpace(s[start : start+end])
		}
	}

	// Try to find raw JSON object using json.Decoder for robust parsing.
	start := strings.Index(s, "{")
	if start == -1 {
		return ""
	}
	decoder := json.NewDecoder(strings.NewReader(s[start:]))
	var raw json.RawMessage
	if err := decoder.Decode(&raw); err == nil {
		return string(raw)
	}
	// Fallback: depth-based brace matching (less robust but handles truncated JSON)
	depth := 0
	for i := start; i < len(s); i++ {
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return s[start : i+1]
			}
		}
	}
	return s[start:]
}

// Ensure CompileLLMClient implements compile.LLMClient.
var _ compile.LLMClient = (*CompileLLMClient)(nil)
