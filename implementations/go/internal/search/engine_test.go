package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/chicogong/vela/internal/adapter"
)

// mockAdapter implements adapter.Adapter for testing.
type mockAdapter struct {
	docs       map[string][]adapter.Document // collection → docs
	embeddings map[string][]float64          // doc ID → embedding
}

func newMockAdapter() *mockAdapter {
	return &mockAdapter{
		docs:       make(map[string][]adapter.Document),
		embeddings: make(map[string][]float64),
	}
}

func (m *mockAdapter) Ingest(_ context.Context, req *adapter.IngestRequest) (*adapter.IngestResponse, error) {
	col := req.Documents
	ids := make([]string, len(col))
	for i, d := range col {
		m.docs[req.Collection] = append(m.docs[req.Collection], d)
		m.embeddings[d.ID] = d.Embedding
		ids[i] = d.ID
	}
	return &adapter.IngestResponse{Ingested: len(col), IDs: ids}, nil
}

func (m *mockAdapter) Search(_ context.Context, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	docs, ok := m.docs[req.Collection]
	if !ok {
		return &adapter.SearchResponse{}, nil
	}

	var results []adapter.ScoredDoc
	switch req.Mode {
	case "bm25":
		for _, d := range docs {
			if req.Query != "" && contains(d.Content, req.Query) {
				results = append(results, adapter.ScoredDoc{
					ID: d.ID, Content: d.Content, Score: 1.0, Metadata: d.Metadata, Source: d.Source,
				})
			}
		}
	case "knn":
		for _, d := range docs {
			if emb, ok := m.embeddings[d.ID]; ok && len(emb) > 0 {
				results = append(results, adapter.ScoredDoc{
					ID: d.ID, Content: d.Content, Score: 0.9, Metadata: d.Metadata, Source: d.Source,
				})
			}
		}
	case "hybrid":
		for _, d := range docs {
			score := 0.5
			if req.Query != "" && contains(d.Content, req.Query) {
				score += 0.3
			}
			if emb, ok := m.embeddings[d.ID]; ok && len(emb) > 0 {
				score += 0.2
			}
			results = append(results, adapter.ScoredDoc{
				ID: d.ID, Content: d.Content, Score: score, Metadata: d.Metadata, Source: d.Source,
			})
		}
	}

	if req.TopK > 0 && len(results) > req.TopK {
		results = results[:req.TopK]
	}
	return &adapter.SearchResponse{Results: results, Total: int64(len(results))}, nil
}

func (m *mockAdapter) Delete(_ context.Context, req *adapter.DeleteRequest) (*adapter.DeleteResponse, error) {
	return &adapter.DeleteResponse{Deleted: len(req.IDs)}, nil
}

func (m *mockAdapter) ListDocuments(_ context.Context, collection string, limit int) ([]adapter.Document, error) {
	docs := m.docs[collection]
	if limit > 0 && len(docs) > limit {
		docs = docs[:limit]
	}
	return docs, nil
}

func (m *mockAdapter) Close() error { return nil }

func contains(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || len(s) > 0 && containsSubstr(s, substr))
}

func containsSubstr(s, substr string) bool {
	for i := 0; i <= len(s)-len(substr); i++ {
		if s[i:i+len(substr)] == substr {
			return true
		}
	}
	return false
}

// ---- Strategy Tests ----

func TestBM25StrategyName(t *testing.T) {
	s := &BM25Strategy{}
	if s.Name() != "bm25" {
		t.Fatalf("expected name 'bm25', got %q", s.Name())
	}
}

func TestBM25StrategyExecute(t *testing.T) {
	a := newMockAdapter()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang programming language"},
			{ID: "d2", Content: "python data science"},
		},
	})

	s := &BM25Strategy{}
	req := &adapter.SearchRequest{
		Query:                 "golang",
		Collection:            "test",
		CandidatesPerStrategy: 10,
	}
	results, err := s.Execute(context.Background(), a, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) == 0 {
		t.Fatal("expected results from BM25 strategy")
	}
}

func TestKNNStrategyNoEmbedding(t *testing.T) {
	s := &KNNStrategy{}
	req := &adapter.SearchRequest{
		Query:      "test",
		Collection: "test",
		// No QueryEmbedding — should return nil
	}
	results, err := s.Execute(context.Background(), newMockAdapter(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if results != nil {
		t.Fatalf("expected nil results when no embedding, got %v", results)
	}
}

func TestKNNStrategyWithEmbedding(t *testing.T) {
	a := newMockAdapter()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Embedding: make([]float64, 128)},
		},
	})

	s := &KNNStrategy{}
	req := &adapter.SearchRequest{
		QueryEmbedding:        make([]float64, 128),
		Collection:            "test",
		CandidatesPerStrategy: 10,
	}
	results, err := s.Execute(context.Background(), a, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(results))
	}
}

// ---- RRFFuse Tests ----

func TestRRFFuseEmpty(t *testing.T) {
	results := RRFFuse(map[string][]adapter.ScoredDoc{}, 60)
	if len(results) != 0 {
		t.Fatalf("expected 0 results, got %d", len(results))
	}
}

func TestRRFFuseSingleStrategy(t *testing.T) {
	results := RRFFuse(map[string][]adapter.ScoredDoc{
		"bm25": {{ID: "a", Score: 1.0}, {ID: "b", Score: 0.5}},
	}, 60)
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
}

func TestRRFFuseRankOrder(t *testing.T) {
	// Document appearing at rank 0 in both strategies should have highest score
	results := RRFFuse(map[string][]adapter.ScoredDoc{
		"bm25": {{ID: "top", Score: 1.0}, {ID: "mid", Score: 0.5}},
		"knn":  {{ID: "top", Score: 1.0}, {ID: "low", Score: 0.3}},
	}, 60)
	if results[0].ID != "top" {
		t.Fatalf("expected 'top' to rank first, got %q", results[0].ID)
	}
	if results[0].Score <= 0 {
		t.Fatalf("expected positive RRF score, got %f", results[0].Score)
	}
}

// ---- Engine Tests ----

func TestEngineSearchBM25Only(t *testing.T) {
	a := newMockAdapter()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "hello world"},
			{ID: "d2", Content: "goodbye world"},
		},
	})

	engine := NewHybridEngine(nil) // no reranker
	resp, err := engine.Search(context.Background(), a, &adapter.SearchRequest{
		Query:      "hello",
		Collection: "test",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Total == 0 {
		t.Fatal("expected results from BM25-only search")
	}
}

func TestEngineSearchHybrid(t *testing.T) {
	a := newMockAdapter()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "hello world", Embedding: make([]float64, 128)},
		},
	})

	engine := NewHybridEngine(nil)
	resp, err := engine.Search(context.Background(), a, &adapter.SearchRequest{
		Query:          "hello",
		Collection:     "test",
		Mode:           "hybrid",
		TopK:           10,
		QueryEmbedding: make([]float64, 128),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp.Total == 0 {
		t.Fatal("expected results from hybrid search")
	}
}

func TestEngineSearchTopKLimit(t *testing.T) {
	a := newMockAdapter()
	docs := make([]adapter.Document, 20)
	for i := range docs {
		docs[i] = adapter.Document{ID: string(rune('a' + i)), Content: "test content"}
	}
	a.Ingest(context.Background(), &adapter.IngestRequest{Collection: "test", Documents: docs})

	engine := NewHybridEngine(nil)
	resp, err := engine.Search(context.Background(), a, &adapter.SearchRequest{
		Query:      "test",
		Collection: "test",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Results) > 5 {
		t.Fatalf("expected at most 5 results, got %d", len(resp.Results))
	}
}

func TestEngineSelectStrategies(t *testing.T) {
	engine := NewHybridEngine(nil)

	bm25Only := engine.selectStrategies("bm25")
	if len(bm25Only) == 0 {
		t.Fatal("expected at least 1 BM25 strategy")
	}
	for _, s := range bm25Only {
		if s.Name() != "bm25" {
			t.Fatalf("expected only bm25 strategy, got %q", s.Name())
		}
	}

	knnOnly := engine.selectStrategies("knn")
	if len(knnOnly) == 0 {
		t.Fatal("expected at least 1 kNN strategy")
	}

	all := engine.selectStrategies("hybrid")
	if len(all) != 2 {
		t.Fatalf("expected 2 strategies in hybrid mode, got %d", len(all))
	}
}

func TestEngineSearchDefaultTopK(t *testing.T) {
	a := newMockAdapter()
	engine := NewHybridEngine(nil)

	resp, err := engine.Search(context.Background(), a, &adapter.SearchRequest{
		Collection: "empty",
		TopK:       0, // should default to 10
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = resp // just ensure no panic with TopK=0
}

// ---- NoopReranker Test ----

func TestNoopReranker(t *testing.T) {
	r := &NoopReranker{}
	if r.Name() != "none" {
		t.Fatalf("expected name 'none', got %q", r.Name())
	}
	docs := []adapter.ScoredDoc{{ID: "a", Score: 1.0}}
	result, err := r.Rerank(context.Background(), "query", docs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 || result[0].ID != "a" {
		t.Fatalf("expected passthrough, got %v", result)
	}
}

// ---- Reranker HTTP Tests ----

func TestCrossEncoderRerankerWithMockServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"results": [
				{"index": 1, "relevance_score": 0.95, "document": {"text": "doc2"}},
				{"index": 0, "relevance_score": 0.8, "document": {"text": "doc1"}}
			]
		}`))
	}))
	defer server.Close()

	reranker := NewCrossEncoderReranker(RerankerConfig{
		Endpoint: server.URL,
		Model:    "test-model",
		TopN:     10,
	})

	docs := []adapter.ScoredDoc{
		{ID: "doc1", Content: "first document", Score: 0.5},
		{ID: "doc2", Content: "second document", Score: 0.5},
	}

	result, err := reranker.Rerank(context.Background(), "test query", docs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 results, got %d", len(result))
	}
	// doc2 should rank first (higher relevance_score)
	if result[0].ID != "doc2" {
		t.Fatalf("expected doc2 first after reranking, got %q", result[0].ID)
	}
	if result[0].Score != 0.95 {
		t.Fatalf("expected score 0.95, got %f", result[0].Score)
	}
}

func TestCrossEncoderRerankerEmpty(t *testing.T) {
	reranker := NewCrossEncoderReranker(RerankerConfig{Endpoint: "http://localhost", Model: "test"})
	result, err := reranker.Rerank(context.Background(), "query", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Fatalf("expected nil for empty input, got %v", result)
	}
}

func TestCrossEncoderRerankerAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error": {"message": "model not found"}}`))
	}))
	defer server.Close()

	reranker := NewCrossEncoderReranker(RerankerConfig{
		Endpoint: server.URL,
		Model:    "bad-model",
	})

	_, err := reranker.Rerank(context.Background(), "query", []adapter.ScoredDoc{
		{ID: "d1", Content: "test"},
	})
	if err == nil {
		t.Fatal("expected error from API error response")
	}
}

func TestCrossEncoderRerankerWithAPIKey(t *testing.T) {
	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Write([]byte(`{"results": [{"index": 0, "relevance_score": 0.9, "document": {"text": "x"}}]}`))
	}))
	defer server.Close()

	reranker := NewCrossEncoderReranker(RerankerConfig{
		Endpoint: server.URL,
		APIKey:   "test-key-123",
		Model:    "m",
	})

	_, err := reranker.Rerank(context.Background(), "q", []adapter.ScoredDoc{{ID: "d1", Content: "x"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if authHeader != "Bearer test-key-123" {
		t.Fatalf("expected auth header, got %q", authHeader)
	}
}

func TestCrossEncoderRerankerDefaultTopN(t *testing.T) {
	r := NewCrossEncoderReranker(RerankerConfig{Endpoint: "http://localhost", Model: "m", TopN: 0})
	if r.topN != 100 {
		t.Fatalf("expected default topN=100, got %d", r.topN)
	}
}

func TestTEIRerankerWithMockServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`[
			{"index": 1, "score": 0.92, "text": "second"},
			{"index": 0, "score": 0.78, "text": "first"}
		]`))
	}))
	defer server.Close()

	reranker := NewTEIReranker(server.URL)

	docs := []adapter.ScoredDoc{
		{ID: "d1", Content: "first", Score: 0.5},
		{ID: "d2", Content: "second", Score: 0.5},
	}

	result, err := reranker.Rerank(context.Background(), "query", docs)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 results, got %d", len(result))
	}
	if result[0].ID != "d2" {
		t.Fatalf("expected d2 first (higher score), got %q", result[0].ID)
	}
}

func TestTEIRerankerEmpty(t *testing.T) {
	reranker := NewTEIReranker("http://localhost")
	result, err := reranker.Rerank(context.Background(), "query", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Fatalf("expected nil for empty input, got %v", result)
	}
}

func TestJinaRerankerName(t *testing.T) {
	r := NewJinaReranker("test-key")
	if r.Name() != "cross_encoder:jina-reranker-v2-base-multilingual" {
		t.Fatalf("unexpected name: %q", r.Name())
	}
}

// ---- Engine with Reranker Test ----

func TestEngineSearchWithReranker(t *testing.T) {
	rerankCalled := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rerankCalled = true
		w.Write([]byte(`{"results": [{"index": 0, "relevance_score": 0.99, "document": {"text": "x"}}]}`))
	}))
	defer server.Close()

	a := newMockAdapter()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "test",
		Documents:  []adapter.Document{{ID: "d1", Content: "test doc"}},
	})

	reranker := NewCrossEncoderReranker(RerankerConfig{Endpoint: server.URL, Model: "m"})
	engine := NewHybridEngine(reranker)

	resp, err := engine.Search(context.Background(), a, &adapter.SearchRequest{
		Query: "test", Collection: "test", Mode: "bm25", TopK: 10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !rerankCalled {
		t.Fatal("expected reranker to be called")
	}
	if resp.Total == 0 {
		t.Fatal("expected results")
	}
}
