package search

import (
	"context"
	"math"

	"github.com/vela-search/vela/internal/adapter"
)

// Strategy is a search strategy interface.
// Implement this to add a new retrieval strategy (BM25, kNN, custom).
//
// Each Strategy fetches candidates from the adapter independently.
// The Engine then fuses results with RRF.
type Strategy interface {
	// Name returns the strategy identifier (e.g. "bm25", "knn").
	Name() string

	// Execute runs the strategy and returns scored candidates.
	Execute(ctx context.Context, adapter adapter.Adapter, req *adapter.SearchRequest) ([]adapter.ScoredDoc, error)
}

// ---- BM25 Strategy ----

// BM25Strategy performs keyword-based sparse retrieval.
type BM25Strategy struct{}

func (s *BM25Strategy) Name() string { return "bm25" }

func (s *BM25Strategy) Execute(ctx context.Context, a adapter.Adapter, req *adapter.SearchRequest) ([]adapter.ScoredDoc, error) {
	bm25Req := &adapter.SearchRequest{
		Query:    req.Query,
		Collection: req.Collection,
		Mode:     "bm25",
		TopK:     req.CandidatesPerStrategy,
		Filters:  req.Filters,
	}
	resp, err := a.Search(ctx, bm25Req)
	if err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// ---- kNN Strategy ----

// KNNStrategy performs dense vector retrieval.
type KNNStrategy struct{}

func (s *KNNStrategy) Name() string { return "knn" }

func (s *KNNStrategy) Execute(ctx context.Context, a adapter.Adapter, req *adapter.SearchRequest) ([]adapter.ScoredDoc, error) {
	if len(req.QueryEmbedding) == 0 {
		// No embedding available — skip kNN.
		return nil, nil
	}
	knnReq := &adapter.SearchRequest{
		QueryEmbedding: req.QueryEmbedding,
		Collection:     req.Collection,
		Mode:           "knn",
		TopK:           req.CandidatesPerStrategy,
		Filters:        req.Filters,
	}
	resp, err := a.Search(ctx, knnReq)
	if err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// ---- RRF Fusion ----

// RRFFuse combines results from multiple strategies using Reciprocal Rank Fusion.
//
// RRF(d) = Σ 1/(k + rank_i(d))
//
// where k is the rank constant (default 60) and rank_i(d) is the rank
// of document d in strategy i's result list.
func RRFFuse(strategyResults map[string][]adapter.ScoredDoc, k int) []adapter.ScoredDoc {
	scores := make(map[string]float64)
	docs := make(map[string]adapter.ScoredDoc)

	for strategyName, results := range strategyResults {
		for rank, doc := range results {
			scores[doc.ID] += 1.0 / float64(k+rank+1) // rank is 0-indexed
			docs[doc.ID] = doc
		}
	}

	// Sort by RRF score (descending).
	type rrfResult struct {
		adapter.ScoredDoc
		RRFScore float64
	}

	var ranked []rrfResult
	for id, score := range scores {
		ranked = append(ranked, rrfResult{
			ScoredDoc: docs[id],
			RRFScore:  score,
		})
	}

	// Simple insertion sort (good enough for typical top-k sizes).
	for i := 1; i < len(ranked); i++ {
		for j := i; j > 0 && ranked[j].RRFScore > ranked[j-1].RRFScore; j-- {
			ranked[j], ranked[j-1] = ranked[j-1], ranked[j]
		}
	}

	result := make([]adapter.ScoredDoc, len(ranked))
	for i, r := range ranked {
		r.Score = r.RRFScore
		result[i] = r.ScoredDoc
	}
	return result
}

// ---- Engine ----

// Engine orchestrates multiple search strategies and fuses results.
type Engine struct {
	strategies []Strategy
	reranker   Reranker
}

// NewEngine creates a search engine with the given strategies and optional reranker.
func NewEngine(strategies []Strategy, reranker Reranker) *Engine {
	return &Engine{
		strategies: strategies,
		reranker:   reranker,
	}
}

// NewHybridEngine creates a default hybrid engine (BM25 + kNN).
func NewHybridEngine(reranker Reranker) *Engine {
	return NewEngine([]Strategy{&BM25Strategy{}, &KNNStrategy{}}, reranker)
}

// Search executes the query through strategies selected by mode and fuses results.
func (e *Engine) Search(ctx context.Context, a adapter.Adapter, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	// 1. Select strategies based on mode.
	strategies := e.selectStrategies(req.Mode)

	// 2. Execute each strategy (conceptually concurrent; can be made concurrent with errgroup).
	strategyResults := make(map[string][]adapter.ScoredDoc)

	for _, s := range strategies {
		results, err := s.Execute(ctx, a, req)
		if err != nil {
			// Log error but continue with other strategies.
			continue
		}
		if len(results) > 0 {
			strategyResults[s.Name()] = results
		}
	}

	// 3. Fuse results with RRF (skip if only one strategy produced results).
	var fused []adapter.ScoredDoc
	if len(strategyResults) == 1 {
		// Single strategy — no fusion needed.
		for _, results := range strategyResults {
			fused = results
		}
	} else if len(strategyResults) > 1 {
		rrfK := req.RRFK
		if rrfK == 0 {
			rrfK = 60 // default rank constant
		}
		fused = RRFFuse(strategyResults, rrfK)
	}

	// 4. Apply reranker if configured.
	var rerankerApplied string
	if e.reranker != nil && len(fused) > 0 {
		var err error
		fused, err = e.reranker.Rerank(ctx, req.Query, fused)
		if err == nil {
			rerankerApplied = e.reranker.Name()
		}
	}

	// 5. Trim to top-k.
	topK := req.TopK
	if topK <= 0 {
		topK = 10
	}
	if len(fused) > topK {
		fused = fused[:topK]
	}

	return &adapter.SearchResponse{
		Results: fused,
		Total:   int64(len(fused)),
	}, nil
}

// selectStrategies filters strategies based on the requested search mode.
// - "bm25": only keyword strategies
// - "knn": only vector strategies
// - "hybrid" or "": all registered strategies
func (e *Engine) selectStrategies(mode string) []Strategy {
	switch mode {
	case "bm25":
		return e.filterStrategies("bm25")
	case "knn":
		return e.filterStrategies("knn")
	default:
		// "hybrid" or unspecified — run all strategies.
		return e.strategies
	}
}

// filterStrategies returns strategies whose name matches the given mode.
func (e *Engine) filterStrategies(name string) []Strategy {
	var filtered []Strategy
	for _, s := range e.strategies {
		if s.Name() == name {
			filtered = append(filtered, s)
		}
	}
	if len(filtered) == 0 {
		// Fallback to all if no matching strategy found.
		return e.strategies
	}
	return filtered
}

// Reranker reorders candidates for better relevance.
type Reranker interface {
	Name() string
	Rerank(ctx context.Context, query string, docs []adapter.ScoredDoc) ([]adapter.ScoredDoc, error)
}

// NoopReranker is a reranker that does nothing.
type NoopReranker struct{}

func (r *NoopReranker) Name() string { return "none" }

func (r *NoopReranker) Rerank(_ context.Context, _ string, docs []adapter.ScoredDoc) ([]adapter.ScoredDoc, error) {
	return docs, nil
}

// CrossEncoderReranker calls a cross-encoder model for reranking.
// (Placeholder — implement with your specific reranker API.)
type CrossEncoderReranker struct {
	Endpoint string
	Model    string
}

func (r *CrossEncoderReranker) Name() string { return "cross_encoder:" + r.Model }

func (r *CrossEncoderReranker) Rerank(ctx context.Context, query string, docs []adapter.ScoredDoc) ([]adapter.ScoredDoc, error) {
	// TODO: Call cross-encoder API.
	// For now, return docs as-is.
	_ = math.Float64bits(0) // suppress unused import
	return docs, nil
}
