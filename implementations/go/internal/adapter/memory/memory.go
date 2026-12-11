package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/chicogong/vela/internal/adapter"
	"github.com/chicogong/vela/internal/search"
)

// Adapter is an in-memory storage adapter for local development, testing,
// and lightweight embedded deployments.
// Implements real Okapi BM25 scoring with IDF, TF saturation, document length
// normalization, and bilingual (Latin + CJK unigram/bigram) tokenization,
// with optional atomic JSON file persistence.
type Adapter struct {
	mu          sync.RWMutex
	docs        map[string]map[string]*adapter.Document // collection → id → doc
	persistPath string

	// BM25 parameters (same defaults as Elasticsearch/Lucene)
	bm25K1 float64 // term frequency saturation (default 1.2)
	bm25B  float64 // document length normalization (default 0.75)
}

// New creates a new in-memory adapter with real BM25 scoring.
func New() *Adapter {
	return &Adapter{
		docs:   make(map[string]map[string]*adapter.Document),
		bm25K1: 1.2,
		bm25B:  0.75,
	}
}

// NewWithPersistence creates an Adapter backed by an atomic JSON snapshot file.
// If path already exists, existing collections and documents are hydrated on startup.
func NewWithPersistence(path string) (*Adapter, error) {
	a := New()
	a.persistPath = path
	if err := a.Load(path); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return a, nil
}

// Save atomically persists all collections and documents to path as JSON.
func (a *Adapter) Save(path string) error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.saveLocked(path)
}

func (a *Adapter) saveLocked(path string) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return fmt.Errorf("create persistence dir: %w", err)
	}
	data, err := json.MarshalIndent(a.docs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal memory store: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d", path, os.Getpid())
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("write temp store: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit store file: %w", err)
	}
	return nil
}

// Load hydrates collections and documents from a JSON file created by Save.
func (a *Adapter) Load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	loaded := make(map[string]map[string]*adapter.Document)
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &loaded); err != nil {
			return fmt.Errorf("unmarshal memory store %s: %w", path, err)
		}
	}
	a.mu.Lock()
	a.docs = loaded
	a.mu.Unlock()
	return nil
}

func (a *Adapter) Search(_ context.Context, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	a.mu.RLock()
	defer a.mu.RUnlock()

	collection, ok := a.docs[req.Collection]
	if !ok {
		return &adapter.SearchResponse{}, nil
	}

	// Apply filters first to narrow the candidate set.
	collection = a.applyFilters(collection, req.Filters)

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
	// Real Okapi BM25 scoring with IDF, TF saturation, and document length normalization.
	// This closely matches Elasticsearch/Lucene BM25 behavior.
	queryTerms := tokenize(req.Query)
	if len(queryTerms) == 0 {
		return nil
	}

	N := float64(len(collection)) // total documents in collection
	if N == 0 {
		return nil
	}

	// Compute average document length (in tokens) across the collection.
	var totalLen float64
	docTokens := make(map[string][]string, len(collection))
	for id, doc := range collection {
		tokens := tokenize(doc.Content)
		docTokens[id] = tokens
		totalLen += float64(len(tokens))
	}
	avgDL := totalLen / N
	if avgDL == 0 {
		avgDL = 1
	}

	// Pre-compute IDF for each query term: IDF(t) = ln(1 + (N - n + 0.5) / (n + 0.5))
	// where n = number of documents containing term t.
	df := make(map[string]int) // document frequency per term
	for _, terms := range docTokens {
		seen := make(map[string]bool, len(terms))
		for _, t := range terms {
			if !seen[t] {
				seen[t] = true
				df[t]++
			}
		}
	}
	idf := make(map[string]float64, len(queryTerms))
	for _, t := range queryTerms {
		n := float64(df[t])
		idf[t] = math.Log(1 + (N-n+0.5)/(n+0.5))
	}

	// Score each document using BM25:
	// score(D, Q) = Σ IDF(qi) * (f(qi, D) * (k1 + 1)) / (f(qi, D) + k1 * (1 - b + b * |D| / avgDL))
	var results []adapter.ScoredDoc
	for id, doc := range collection {
		tokens := docTokens[id]
		dl := float64(len(tokens))

		// Count term frequencies for this document.
		tf := make(map[string]int, len(tokens))
		for _, t := range tokens {
			tf[t]++
		}

		score := 0.0
		for _, qTerm := range queryTerms {
			f := float64(tf[qTerm]) // term frequency in this document
			if f == 0 {
				continue
			}
			idfVal := idf[qTerm]
			tfNorm := (f * (a.bm25K1 + 1)) / (f + a.bm25K1*(1-a.bm25B+a.bm25B*dl/avgDL))
			score += idfVal * tfNorm
		}

		if score > 0 {
			results = append(results, adapter.ScoredDoc{
				ID:       doc.ID,
				Content:  doc.Content,
				Score:    score,
				Metadata: cloneMetadata(doc.Metadata),
				Source:   doc.Source,
			})
		}
	}
	return results
}

// tokenize splits text into lowercase tokens for both Latin/alphanumeric words
// and CJK characters (emitting CJK unigrams and contiguous bigrams for strong
// recall and phrase precision without external segmentation dictionaries).
func tokenize(text string) []string {
	var tokens []string
	var latinBuf []rune
	var cjkBuf []rune

	flushLatin := func() {
		if len(latinBuf) > 0 {
			tokens = append(tokens, strings.ToLower(string(latinBuf)))
			latinBuf = latinBuf[:0]
		}
	}
	flushCJK := func() {
		if len(cjkBuf) == 0 {
			return
		}
		for _, r := range cjkBuf {
			tokens = append(tokens, string(r))
		}
		for i := 0; i+1 < len(cjkBuf); i++ {
			tokens = append(tokens, string(cjkBuf[i:i+2]))
		}
		cjkBuf = cjkBuf[:0]
	}

	for _, r := range text {
		switch {
		case isCJKRune(r):
			flushLatin()
			cjkBuf = append(cjkBuf, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			latinBuf = append(latinBuf, r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return tokens
}

func isCJKRune(r rune) bool {
	return unicode.Is(unicode.Han, r) ||
		unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) ||
		unicode.Is(unicode.Hangul, r)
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
					Metadata: cloneMetadata(doc.Metadata),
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
			a.docs[req.Collection][doc.ID] = cloneDocument(doc)
			ids = append(ids, doc.ID)
			ingested++
		}
	}

	if ingested > 0 && a.persistPath != "" {
		if err := a.saveLocked(a.persistPath); err != nil {
			return nil, fmt.Errorf("persist after ingest: %w", err)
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

	if deleted > 0 && a.persistPath != "" {
		if err := a.saveLocked(a.persistPath); err != nil {
			return nil, fmt.Errorf("persist after delete: %w", err)
		}
	}

	return &adapter.DeleteResponse{Deleted: deleted}, nil
}

func (a *Adapter) Close() error {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.persistPath != "" {
		return a.saveLocked(a.persistPath)
	}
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
		docs = append(docs, *cloneDocument(*doc))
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

func cloneDocument(doc adapter.Document) *adapter.Document {
	cp := doc
	cp.Metadata = cloneMetadata(doc.Metadata)
	if len(doc.Embedding) > 0 {
		cp.Embedding = make([]float64, len(doc.Embedding))
		copy(cp.Embedding, doc.Embedding)
	}
	return &cp
}

func cloneMetadata(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	cp := make(map[string]string, len(m))
	for k, v := range m {
		cp[k] = v
	}
	return cp
}

// applyFilters returns a filtered copy of the collection that matches all filters.
func (a *Adapter) applyFilters(collection map[string]*adapter.Document, filters []adapter.Filter) map[string]*adapter.Document {
	if len(filters) == 0 {
		return collection
	}

	result := make(map[string]*adapter.Document, len(collection))
	for id, doc := range collection {
		if matchAllFilters(doc, filters) {
			result[id] = doc
		}
	}
	return result
}

// matchAllFilters returns true if the document matches all filters.
func matchAllFilters(doc *adapter.Document, filters []adapter.Filter) bool {
	for _, f := range filters {
		if !matchFilter(doc, f) {
			return false
		}
	}
	return true
}

// matchFilter returns true if the document matches a single filter.
// Supports metadata field filtering with operators: eq, neq, gt, gte, lt, lte, in, contains.
func matchFilter(doc *adapter.Document, f adapter.Filter) bool {
	// Get the value from metadata
	val, ok := doc.Metadata[f.Field]
	if !ok {
		// Field not found — only neq returns true
		return f.Op == "neq"
	}

	switch f.Op {
	case "eq":
		return val == f.Value
	case "neq":
		return val != f.Value
	case "contains":
		return strings.Contains(strings.ToLower(val), strings.ToLower(f.Value))
	case "in":
		// f.Value is a comma-separated list
		for _, item := range strings.Split(f.Value, ",") {
			if val == strings.TrimSpace(item) {
				return true
			}
		}
		return false
	case "gt", "gte", "lt", "lte":
		// Numeric comparison
		docVal, err1 := parseFloat(val)
		filterVal, err2 := parseFloat(f.Value)
		if err1 != nil || err2 != nil {
			// Fall back to string comparison
			return compareStrings(f.Op, val, f.Value)
		}
		return compareFloats(f.Op, docVal, filterVal)
	default:
		return val == f.Value // default to eq
	}
}

func parseFloat(s string) (float64, error) {
	var f float64
	_, err := fmt.Sscanf(s, "%f", &f)
	return f, err
}

func compareFloats(op string, a, b float64) bool {
	switch op {
	case "gt":
		return a > b
	case "gte":
		return a >= b
	case "lt":
		return a < b
	case "lte":
		return a <= b
	default:
		return false
	}
}

func compareStrings(op string, a, b string) bool {
	switch op {
	case "gt":
		return a > b
	case "gte":
		return a >= b
	case "lt":
		return a < b
	case "lte":
		return a <= b
	default:
		return false
	}
}
