package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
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
	client  *http.Client
	baseURL string
	apiKey  string
	model   string
	dim     int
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

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("embedding API returned HTTP %d: %s", resp.StatusCode, string(data))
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
		if d.Index < 0 || d.Index >= len(results) {
			continue
		}
		results[d.Index] = d.Embedding
	}

	return results, nil
}

func (e *OpenAIEmbedder) Dimension() int {
	return e.dim
}

// NoopEmbedder returns zero vectors (for testing without an API key).
// DEPRECATED: Use HashEmbedder instead — it produces deterministic, non-zero
// vectors that actually support kNN/hybrid search.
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

// HashEmbedder generates deterministic pseudo-random vectors from text content.
// It uses FNV-1a hash as a seed for a simple PRNG, producing unit-normalized
// vectors that are: (a) deterministic — same text always produces the same vector,
// (b) distinct — different texts produce different vectors with high probability,
// (c) zero-dependency — no external API or ML runtime needed.
//
// While not semantically meaningful like a real embedding model, HashEmbedder
// enables kNN and hybrid search to function without an API key, which is
// critical for Vela's "5-minute experience" goal.
type HashEmbedder struct {
	dim int
}

// NewHashEmbedder creates a hash-based embedder with the given vector dimension.
func NewHashEmbedder(dim int) *HashEmbedder {
	if dim <= 0 {
		dim = 256 // smaller default since these aren't real embeddings
	}
	return &HashEmbedder{dim: dim}
}

func (e *HashEmbedder) Embed(_ context.Context, text string) ([]float64, error) {
	return hashVector(text, e.dim), nil
}

func (e *HashEmbedder) EmbedBatch(_ context.Context, texts []string) ([][]float64, error) {
	vecs := make([][]float64, len(texts))
	for i, text := range texts {
		vecs[i] = hashVector(text, e.dim)
	}
	return vecs, nil
}

func (e *HashEmbedder) Dimension() int {
	return e.dim
}

// hashVector generates a deterministic pseudo-random vector from text.
// Uses FNV-1a hash to seed a simple xorshift PRNG, then normalizes to unit length.
func hashVector(text string, dim int) []float64 {
	// FNV-1a hash to get a 64-bit seed
	h := fnv1aHash(text)

	// xorshift64 PRNG seeded from the hash
	state := h
	next := func() uint64 {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return state
	}

	// Generate vector components
	vec := make([]float64, dim)
	var norm float64
	for i := range vec {
		// Map uint64 to float64 in [-1, 1]
		v := float64(int64(next())) / float64(1<<63)
		vec[i] = v
		norm += v * v
	}

	// Normalize to unit length (required for cosine similarity)
	if norm > 0 {
		invNorm := 1.0 / math.Sqrt(norm)
		for i := range vec {
			vec[i] *= invNorm
		}
	}

	return vec
}

// fnv1aHash computes the FNV-1a 64-bit hash of a string.
func fnv1aHash(s string) uint64 {
	const (
		offsetBasis = 14695981039346656037
		prime       = 1099511628211
	)
	h := uint64(offsetBasis)
	for i := 0; i < len(s); i++ {
		h ^= uint64(s[i])
		h *= prime
	}
	return h
}
