package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Embedder generates vector embeddings for text.
type Embedder interface {
	// Embed generates an embedding vector for the given text.
	Embed(ctx context.Context, text string) ([]float64, error)
	// EmbedBatch generates embeddings for multiple texts.
	EmbedBatch(ctx context.Context, texts []string) ([][]float64, error)
	// Dimension returns the embedding vector dimension.
	Dimension() int
}

// OpenAIEmbedder calls an OpenAI-compatible embedding API.
type OpenAIEmbedder struct {
	client   *http.Client
	baseURL  string
	apiKey   string
	model    string
	dim      int
}

// OpenAIConfig holds configuration for the OpenAI embedding client.
type OpenAIConfig struct {
	BaseURL   string
	APIKey    string
	Model     string
	Dimension int
}

// NewOpenAIEmbedder creates a new OpenAI-compatible embedding client.
func NewOpenAIEmbedder(cfg OpenAIConfig) *OpenAIEmbedder {
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	model := cfg.Model
	if model == "" {
		model = "text-embedding-3-small"
	}
	dim := cfg.Dimension
	if dim <= 0 {
		dim = 1024
	}
	return &OpenAIEmbedder{
		client:  &http.Client{Timeout: 60 * time.Second},
		baseURL: baseURL,
		apiKey:  cfg.APIKey,
		model:   model,
		dim:     dim,
	}
}

type embeddingRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embeddingResponse struct {
	Data []struct {
		Embedding []float64 `json:"embedding"`
		Index     int       `json:"index"`
	} `json:"data"`
	Model string `json:"model"`
	Usage struct {
		TotalTokens int `json:"total_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, text string) ([]float64, error) {
	vecs, err := e.EmbedBatch(ctx, []string{text})
	if err != nil {
		return nil, err
	}
	if len(vecs) == 0 {
		return nil, fmt.Errorf("no embedding returned")
	}
	return vecs[0], nil
}

func (e *OpenAIEmbedder) EmbedBatch(ctx context.Context, texts []string) ([][]float64, error) {
	reqBody := embeddingRequest{
		Model: e.model,
		Input: texts,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", e.baseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if e.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+e.apiKey)
	}

	resp, err := e.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	var embResp embeddingResponse
	if err := json.Unmarshal(data, &embResp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	if embResp.Error != nil {
		return nil, fmt.Errorf("embedding API error: %s", embResp.Error.Message)
	}

	// Sort by index to ensure correct order
	results := make([][]float64, len(embResp.Data))
	for _, d := range embResp.Data {
		results[d.Index] = d.Embedding
	}

	return results, nil
}

func (e *OpenAIEmbedder) Dimension() int {
	return e.dim
}

// NoopEmbedder returns zero vectors (for testing without an API key).
type NoopEmbedder struct {
	dim int
}

// NewNoopEmbedder creates an embedder that returns zero vectors.
func NewNoopEmbedder(dim int) *NoopEmbedder {
	if dim <= 0 {
		dim = 1024
	}
	return &NoopEmbedder{dim: dim}
}

func (e *NoopEmbedder) Embed(_ context.Context, _ string) ([]float64, error) {
	vec := make([]float64, e.dim)
	return vec, nil
}

func (e *NoopEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float64, error) {
	vecs := make([][]float64, len(texts))
	for i := range vecs {
		vecs[i] = make([]float64, e.dim)
	}
	return vecs, nil
}

func (e *NoopEmbedder) Dimension() int {
	return e.dim
}
