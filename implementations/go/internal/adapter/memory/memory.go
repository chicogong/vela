package memory

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/chicogong/vela/internal/adapter"
	"github.com/chicogong/vela/internal/search"
)

// Adapter is an in-memory storage adapter for testing.
// NOT for production use — uses substring matching instead of real BM25.
type Adapter struct {
	mu   sync.RWMutex
	docs map[string]map[string]*adapter.Document // collection → id → doc
}

// New creates a new in-memory adapter.
func New() *Adapter {
	return &Adapter{
		docs: make(map[string]map[string]*adapter.Document),
	}
}

func (a *Adapter) Search(_ context.Context, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	collection, ok := a.docs[req.Collection]
	if !ok {
		return &adapter.SearchResponse{}, nil
	}

	var results []adapter.ScoredDoc

	switch req.Mode {
	case "bm25":
		results = a.bm25Search(collection, req)
	case "knn":
		results = a.knnSearch(collection, req)
	case "hybrid":
		// Use Engine-level RRF fusion via search.RRFFuse
		bm25Results := a.bm25Search(collection, req)
		knnResults := a.knnSearch(collection, req)
		strategyResults := map[string][]adapter.ScoredDoc{
			"bm25": bm25Results,
			"knn":  knnResults,
		}
		results = search.RRFFuse(strategyResults, 60)
	default:
		results = a.bm25Search(collection, req)
	}

	// Trim to top-k.
	topK := req.TopK
	if topK <= 0 {
		topK = 10
	}

	// Sort by score descending.
	sort.Slice(results, func(i, j int) bool {
		return results[i].Score > results[j].Score
	})

	if len(results) > topK {
		results = results[:topK]
	}

	return &adapter.SearchResponse{
		Results: results,
		Total:   int64(len(results)),
	}, nil
}

func (a *Adapter) bm25Search(collection map[string]*adapter.Document, req *adapter.SearchRequest) []adapter.ScoredDoc {
	// Simple substring matching for testing.
	// Real BM25 scoring happens in the Elasticsearch adapter.
	var results []adapter.ScoredDoc
	queryTerms := strings.Fields(strings.ToLower(req.Query))

	for _, doc := range collection {
		content := strings.ToLower(doc.Content)
		score := 0.0
		for _, term := range queryTerms {
			if strings.Contains(content, term) {
				score += 1.0
			}
		}
		if score > 0 {
			results = append(results, adapter.ScoredDoc{
				ID:       doc.ID,
				Content:  doc.Content,
				Score:    score,
				Metadata: doc.Metadata,
				Source:   doc.Source,
			})
		}
	}
	return results
}

func (a *Adapter) knnSearch(collection map[string]*adapter.Document, req *adapter.SearchRequest) []adapter.ScoredDoc {
	if len(req.QueryEmbedding) == 0 {
		return nil
	}

	var results []adapter.ScoredDoc
	for _, doc := range collection {
		if len(doc.Embedding) > 0 {
			sim := cosineSimilarity(req.QueryEmbedding, doc.Embedding)
			if sim > 0.5 {
				results = append(results, adapter.ScoredDoc{
					ID:       doc.ID,
					Content:  doc.Content,
					Score:    sim,
					Metadata: doc.Metadata,
					Source:   doc.Source,
				})
			}
		}
	}
	return results
}

func cosineSimilarity(a, b []float64) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		dot += a[i] * b[i]
		normA += a[i] * a[i]
		normB += b[i] * b[i]
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}

func (a *Adapter) Ingest(_ context.Context, req *adapter.IngestRequest) (*adapter.IngestResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.docs[req.Collection] == nil {
		a.docs[req.Collection] = make(map[string]*adapter.Document)
	}

	var ids []string
	ingested := 0

	for _, doc := range req.Documents {
		if req.Upsert || a.docs[req.Collection][doc.ID] == nil {
			a.docs[req.Collection][doc.ID] = &doc
			ids = append(ids, doc.ID)
			ingested++
		}
	}

	return &adapter.IngestResponse{
		Ingested: ingested,
		IDs:      ids,
	}, nil
}

func (a *Adapter) Delete(_ context.Context, req *adapter.DeleteRequest) (*adapter.DeleteResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()

	collection, ok := a.docs[req.Collection]
	if !ok {
		return &adapter.DeleteResponse{}, nil
	}

	deleted := 0
	for _, id := range req.IDs {
		if _, exists := collection[id]; exists {
			delete(collection, id)
			deleted++
		}
	}

	return &adapter.DeleteResponse{Deleted: deleted}, nil
}

func (a *Adapter) Close() error {
	return nil
}

// ListDocuments returns all documents in a collection.
func (a *Adapter) ListDocuments(_ context.Context, collection string, limit int) ([]adapter.Document, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	coll, ok := a.docs[collection]
	if !ok {
		return nil, nil
	}

	docs := make([]adapter.Document, 0, len(coll))
	for _, doc := range coll {
		docs = append(docs, *doc)
		if limit > 0 && len(docs) >= limit {
			break
		}
	}
	return docs, nil
}

// Stats returns collection stats for testing.
func (a *Adapter) Stats() map[string]int {
	a.mu.RLock()
	defer a.mu.RUnlock()

	stats := make(map[string]int)
	for name, collection := range a.docs {
		stats[name] = len(collection)
	}
	return stats
}

// Ensure Adapter implements adapter.Adapter interface.
var _ adapter.Adapter = (*Adapter)(nil)
