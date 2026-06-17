package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"

	"github.com/chicogong/vela/internal/adapter"
)

// CrossEncoderReranker calls a cross-encoder / reranker API for second-stage scoring.
// Compatible with: bge-reranker-v2-m3, Jina Reranker, Cohere Rerank, or any
// API that accepts {model, query, documents} and returns ranked scores.
type CrossEncoderReranker struct {
	client   *http.Client
	endpoint string
	apiKey   string
	model    string
	topN     int
}

// RerankerConfig holds configuration for the reranker.
type RerankerConfig struct {
	Endpoint string // e.g. "http://localhost:8188/rerank"
	APIKey   string
	Model    string // e.g. "BAAI/bge-reranker-v2-m3"
	TopN     int    // max documents to return after reranking (0 = return all)
}

// NewCrossEncoderReranker creates a new reranker client.
func NewCrossEncoderReranker(cfg RerankerConfig) *CrossEncoderReranker {
	topN := cfg.TopN
	if topN <= 0 {
		topN = 100
	}
	return &CrossEncoderReranker{
		client:   &http.Client{Timeout: 30 * time.Second},
		endpoint: cfg.Endpoint,
		apiKey:   cfg.APIKey,
		model:    cfg.Model,
		topN:     topN,
	}
}

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      int      `json:"top_n,omitempty"`
}

type rerankResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
		Document       struct {
			Text string `json:"text"`
		} `json:"document"`
	} `json:"results"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (r *CrossEncoderReranker) Name() string {
	return "cross_encoder:" + r.model
}

func (r *CrossEncoderReranker) Rerank(ctx context.Context, query string, docs []adapter.ScoredDoc) ([]adapter.ScoredDoc, error) {
	if len(docs) == 0 {
		return docs, nil
	}

	// Build document texts for reranking
	docTexts := make([]string, len(docs))
	for i, d := range docs {
		docTexts[i] = d.Content
	}

	reqBody := rerankRequest{
		Model:     r.model,
		Query:     query,
		Documents: docTexts,
		TopN:      r.topN,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal rerank request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", r.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create rerank request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if r.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+r.apiKey)
	}

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute rerank request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("read rerank response: %w", err)
	}

	var rrResp rerankResponse
	if err := json.Unmarshal(data, &rrResp); err != nil {
		return nil, fmt.Errorf("parse rerank response: %w", err)
	}

	if rrResp.Error != nil {
		return nil, fmt.Errorf("rerank API error: %s", rrResp.Error.Message)
	}

	// Reorder documents based on reranker scores
	type scored struct {
		doc   adapter.ScoredDoc
		score float64
	}
	var ranked []scored
	for _, result := range rrResp.Results {
		if result.Index < len(docs) {
			ranked = append(ranked, scored{
				doc:   docs[result.Index],
				score: result.RelevanceScore,
			})
		}
	}

	// Sort by relevance score descending
	sort.Slice(ranked, func(i, j int) bool {
		return ranked[i].score > ranked[j].score
	})

	results := make([]adapter.ScoredDoc, len(ranked))
	for i, r := range ranked {
		results[i] = r.doc
		results[i].Score = r.score
	}

	return results, nil
}

// Ensure CrossEncoderReranker implements Reranker interface.
var _ Reranker = (*CrossEncoderReranker)(nil)

// ---- Jina-compatible reranker ----

// JinaReranker is a convenience wrapper for Jina Reranker API.
// It's the same as CrossEncoderReranker but with Jina-specific defaults.
type JinaReranker struct {
	*CrossEncoderReranker
}

// NewJinaReranker creates a reranker that calls Jina's rerank API.
func NewJinaReranker(apiKey string) *JinaReranker {
	return &JinaReranker{
		CrossEncoderReranker: NewCrossEncoderReranker(RerankerConfig{
			Endpoint: "https://api.jina.ai/v1/rerank",
			APIKey:   apiKey,
			Model:    "jina-reranker-v2-base-multilingual",
		}),
	}
}

// ---- TEI (Text Embeddings Inference) reranker ----

// TEIReranker calls a HuggingFace TEI reranker endpoint.
// This is the recommended way to deploy bge-reranker-v2-m3 locally.
type TEIReranker struct {
	client   *http.Client
	endpoint string
}

// NewTEIReranker creates a reranker that calls a TEI rerank endpoint.
// e.g. "http://localhost:8188/rerank"
func NewTEIReranker(endpoint string) *TEIReranker {
	return &TEIReranker{
		client:   &http.Client{Timeout: 30 * time.Second},
		endpoint: endpoint,
	}
}

type teiRerankRequest struct {
	Query string   `json:"query"`
	Texts []string `json:"texts"`
}

type teiRerankResponse struct {
	Index int     `json:"index"`
	Score float64 `json:"score"`
	Text  string  `json:"text"`
}

func (r *TEIReranker) Name() string {
	return "tei_reranker"
}

func (r *TEIReranker) Rerank(ctx context.Context, query string, docs []adapter.ScoredDoc) ([]adapter.ScoredDoc, error) {
	if len(docs) == 0 {
		return docs, nil
	}

	texts := make([]string, len(docs))
	for i, d := range docs {
		texts[i] = d.Content
	}

	reqBody := teiRerankRequest{
		Query: query,
		Texts: texts,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal TEI rerank request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", r.endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create TEI rerank request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("execute TEI rerank request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return nil, fmt.Errorf("read TEI rerank response: %w", err)
	}

	var results []teiRerankResponse
	if err := json.Unmarshal(data, &results); err != nil {
		return nil, fmt.Errorf("parse TEI rerank response: %w", err)
	}

	// Sort by score descending
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	reranked := make([]adapter.ScoredDoc, 0, len(results))
	for _, r := range results {
		if r.Index < len(docs) {
			doc := docs[r.Index]
			doc.Score = r.Score
			reranked = append(reranked, doc)
		}
	}

	return reranked, nil
}

// Ensure TEIReranker implements Reranker interface.
var _ Reranker = (*TEIReranker)(nil)
