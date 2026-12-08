package elasticsearch

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/chicogong/vela/internal/adapter"
)

// fakeESServer simulates Elasticsearch REST API for testing.
type fakeESServer struct {
	server      *httptest.Server
	indices     map[string]map[string]map[string]interface{} // index → id → doc source
	mappings    map[string]map[string]interface{}            // index → mapping properties
	nextSeq     int64
	bulkReqs    int64
	mappingReqs int64 // count of PUT _mapping requests
}

func newFakeESServer() *fakeESServer {
	f := &fakeESServer{
		indices:  make(map[string]map[string]map[string]interface{}),
		mappings: make(map[string]map[string]interface{}),
	}
	mux := http.NewServeMux()

	// PUT /{index} — create index
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		path := strings.Trim(r.URL.Path, "/")
		parts := strings.Split(path, "/")

		switch r.Method {
		case http.MethodPut:
			if len(parts) == 1 {
				// PUT /{index} — create index
				idx := parts[0]
				if _, ok := f.indices[idx]; ok {
					// Index already exists
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					json.NewEncoder(w).Encode(map[string]interface{}{
						"error": map[string]interface{}{
							"type": "resource_already_exists_exception",
						},
					})
					return
				}
				f.indices[idx] = make(map[string]map[string]interface{})
				// Parse mapping from request body
				var body map[string]interface{}
				if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
					if mappings, ok := body["mappings"].(map[string]interface{}); ok {
						if props, ok := mappings["properties"].(map[string]interface{}); ok {
							f.mappings[idx] = props
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{
					"acknowledged": true,
				})
			} else if len(parts) == 2 && parts[1] == "_mapping" {
				// PUT /{index}/_mapping — update mapping
				idx := parts[0]
				atomic.AddInt64(&f.mappingReqs, 1)
				var body map[string]interface{}
				if err := json.NewDecoder(r.Body).Decode(&body); err == nil {
					if props, ok := body["properties"].(map[string]interface{}); ok {
						if f.mappings[idx] == nil {
							f.mappings[idx] = make(map[string]interface{})
						}
						for k, v := range props {
							f.mappings[idx][k] = v
						}
					}
				}
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{
					"acknowledged": true,
				})
			} else {
				w.WriteHeader(404)
			}

		case http.MethodPost:
			path := r.URL.Path
			switch {
			case strings.HasSuffix(path, "/_bulk"):
				f.handleBulk(w, r)
			case strings.HasSuffix(path, "/_search"):
				f.handleSearch(w, r)
			case strings.HasSuffix(path, "/_search/scroll"):
				f.handleScroll(w, r)
			default:
				w.WriteHeader(404)
			}

		case http.MethodDelete:
			path := r.URL.Path
			if path == "/_search/scroll" {
				// Scroll cleanup — acknowledge
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{"succeeded": true})
				return
			}
			w.WriteHeader(200)

		case http.MethodGet:
			path := r.URL.Path
			if strings.Contains(path, "_cluster/health") {
				w.Header().Set("Content-Type", "application/json")
				json.NewEncoder(w).Encode(map[string]interface{}{
					"status": "green",
				})
				return
			}
			w.WriteHeader(404)

		default:
			w.WriteHeader(405)
		}
	})

	f.server = httptest.NewServer(mux)
	return f
}

func (f *fakeESServer) handleBulk(w http.ResponseWriter, r *http.Request) {
	atomic.AddInt64(&f.bulkReqs, 1)
	// Parse NDJSON
	body, err := io.ReadAll(r.Body)
	if err != nil {
		w.WriteHeader(500)
		return
	}

	lines := strings.Split(string(body), "\n")
	var items []map[string]interface{}

	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}

		var action map[string]interface{}
		if err := json.Unmarshal([]byte(line), &action); err != nil {
			continue
		}

		// Extract action type and metadata
		for actionType, meta := range action {
			metaMap, ok := meta.(map[string]interface{})
			if !ok {
				continue
			}
			idx, _ := metaMap["_index"].(string)
			docID, _ := metaMap["_id"].(string)

			if f.indices[idx] == nil {
				f.indices[idx] = make(map[string]map[string]interface{})
			}

			switch actionType {
			case "index":
				// Next line is the document body
				i++
				if i < len(lines) {
					var docBody map[string]interface{}
					if err := json.Unmarshal([]byte(strings.TrimSpace(lines[i])), &docBody); err != nil {
						continue
					}
					f.indices[idx][docID] = docBody
				}
				seq := atomic.AddInt64(&f.nextSeq, 1)
				items = append(items, map[string]interface{}{
					actionType: map[string]interface{}{
						"status":  201,
						"result":  "created",
						"_seq_no": seq,
					},
				})
			case "delete":
				_, existed := f.indices[idx][docID]
				if existed {
					delete(f.indices[idx], docID)
				}
				status := 200
				result := "deleted"
				if !existed {
					status = 404
					result = "not_found"
				}
				items = append(items, map[string]interface{}{
					actionType: map[string]interface{}{
						"status": status,
						"result": result,
					},
				})
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"items": items,
	})
}

func (f *fakeESServer) handleSearch(w http.ResponseWriter, r *http.Request) {
	// Extract index from path: /{index}/_search
	path := strings.Trim(r.URL.Path, "/")
	parts := strings.Split(path, "/")
	idx := parts[0]

	docs, ok := f.indices[idx]
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"hits": map[string]interface{}{
				"total": map[string]interface{}{"value": 0},
				"hits":  []interface{}{},
			},
			"took": 1,
		})
		return
	}

	// Parse request body to extract query for scoring
	var reqBody map[string]interface{}
	if err := json.NewDecoder(r.Body).Decode(&reqBody); err != nil {
		reqBody = map[string]interface{}{}
	}

	// Simple scoring: check if content contains query terms
	queryTerms := extractQueryTerms(reqBody)

	var hits []map[string]interface{}
	for id, source := range docs {
		score := 1.0
		if len(queryTerms) > 0 {
			content, _ := source["content"].(string)
			score = 0
			lowerContent := strings.ToLower(content)
			for _, term := range queryTerms {
				if strings.Contains(lowerContent, strings.ToLower(term)) {
					score += 1.0
				}
			}
			if score == 0 {
				continue
			}
		}
		hits = append(hits, map[string]interface{}{
			"_id":     id,
			"_score":  score,
			"_source": source,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"hits": map[string]interface{}{
			"total": map[string]interface{}{"value": len(hits)},
			"hits":  hits,
		},
		"took": 1,
	})
}

func (f *fakeESServer) handleScroll(w http.ResponseWriter, r *http.Request) {
	// For simplicity, return empty — ListDocuments uses scroll
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"_scroll_id": "test-scroll-id",
		"hits": map[string]interface{}{
			"total": map[string]interface{}{"value": 0},
			"hits":  []interface{}{},
		},
	})
}

func extractQueryTerms(body map[string]interface{}) []string {
	// Try to extract "query.multi_match.query" or "retriever.rrf.retrievers[0].standard.query.multi_match.query"
	if q, ok := body["query"].(map[string]interface{}); ok {
		if mm, ok := q["multi_match"].(map[string]interface{}); ok {
			if query, ok := mm["query"].(string); ok {
				return strings.Fields(strings.ToLower(query))
			}
		}
	}
	// Try retriever path
	if ret, ok := body["retriever"].(map[string]interface{}); ok {
		if rrf, ok := ret["rrf"].(map[string]interface{}); ok {
			if retrievers, ok := rrf["retrievers"].([]interface{}); ok && len(retrievers) > 0 {
				if r0, ok := retrievers[0].(map[string]interface{}); ok {
					if std, ok := r0["standard"].(map[string]interface{}); ok {
						if q, ok := std["query"].(map[string]interface{}); ok {
							if mm, ok := q["multi_match"].(map[string]interface{}); ok {
								if query, ok := mm["query"].(string); ok {
									return strings.Fields(strings.ToLower(query))
								}
							}
						}
					}
				}
			}
		}
	}
	return nil
}

func (f *fakeESServer) close() {
	f.server.Close()
}

func (f *fakeESServer) url() string {
	return f.server.URL
}

// --- Tests ---

func TestIngestAndSearch(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:    []string{fake.url()},
		IndexPrefix:  "test_",
		EmbeddingDim: 3,
	})

	ctx := context.Background()

	// Ingest
	resp, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "Go is a programming language"},
			{ID: "d2", Content: "Rust is a systems programming language"},
			{ID: "d3", Content: "Python is great for data science"},
		},
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if resp.Ingested != 3 {
		t.Fatalf("expected 3 ingested, got %d", resp.Ingested)
	}

	// Verify docs were stored in fake ES
	idx := a.indexName("docs")
	if len(fake.indices[idx]) != 3 {
		t.Fatalf("expected 3 docs in fake ES, got %d", len(fake.indices[idx]))
	}

	// BM25 search
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "docs",
		Query:      "programming language",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total < 2 {
		t.Fatalf("expected at least 2 results for 'programming language', got %d", sr.Total)
	}
}

func TestBuildBM25Query(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})
	req := &adapter.SearchRequest{
		Query:      "test query",
		Collection: "test",
		TopK:       5,
	}

	q := a.buildBM25Query(req, 5)

	if q["size"] != 5 {
		t.Errorf("expected size=5, got %v", q["size"])
	}

	queryMap, ok := q["query"].(map[string]interface{})
	if !ok {
		t.Fatal("expected query to be a map")
	}

	mm, ok := queryMap["multi_match"].(map[string]interface{})
	if !ok {
		t.Fatal("expected multi_match query")
	}
	if mm["query"] != "test query" {
		t.Errorf("expected query='test query', got %v", mm["query"])
	}
	if mm["type"] != "best_fields" {
		t.Errorf("expected type=best_fields, got %v", mm["type"])
	}
}

func TestBuildKNNQuery(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})
	req := &adapter.SearchRequest{
		QueryEmbedding: []float64{0.1, 0.2, 0.3},
		Collection:     "test",
		TopK:           3,
	}

	q := a.buildKNNQuery(req, 3)

	if q["size"] != 3 {
		t.Errorf("expected size=3, got %v", q["size"])
	}

	queryMap, ok := q["query"].(map[string]interface{})
	if !ok {
		t.Fatal("expected query to be a map")
	}

	ss, ok := queryMap["script_score"].(map[string]interface{})
	if !ok {
		t.Fatal("expected script_score query")
	}

	script, ok := ss["script"].(map[string]interface{})
	if !ok {
		t.Fatal("expected script")
	}
	if script["source"] != "cosineSimilarity(params.query_vector, 'embedding') + 1.0" {
		t.Errorf("unexpected script source: %v", script["source"])
	}
}

func TestBuildHybridQuery(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})
	req := &adapter.SearchRequest{
		Query:          "test query",
		QueryEmbedding: []float64{0.1, 0.2, 0.3},
		Collection:     "test",
		TopK:           10,
		RRFK:           60,
	}

	q := a.buildHybridQuery(req, 10, 100)

	if q["size"] != 10 {
		t.Errorf("expected size=10, got %v", q["size"])
	}

	retrieverMap, ok := q["retriever"].(map[string]interface{})
	if !ok {
		t.Fatal("expected retriever")
	}

	rrfMap, ok := retrieverMap["rrf"].(map[string]interface{})
	if !ok {
		t.Fatal("expected rrf")
	}

	retrievers, ok := rrfMap["retrievers"].([]interface{})
	if !ok || len(retrievers) != 2 {
		t.Fatalf("expected 2 retrievers, got %v", retrievers)
	}

	if rrfMap["rank_constant"] != 60 {
		t.Errorf("expected rank_constant=60, got %v", rrfMap["rank_constant"])
	}
}

func TestDelete(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// First ingest some docs
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "hello"},
			{ID: "d2", Content: "world"},
		},
	})

	// Delete
	resp, err := a.Delete(ctx, &adapter.DeleteRequest{
		Collection: "docs",
		IDs:        []string{"d1"},
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if resp.Deleted != 1 {
		t.Fatalf("expected 1 deleted, got %d", resp.Deleted)
	}

	// Verify doc was removed from fake ES
	idx := a.indexName("docs")
	if _, ok := fake.indices[idx]["d1"]; ok {
		t.Fatal("d1 should have been deleted")
	}
	if _, ok := fake.indices[idx]["d2"]; !ok {
		t.Fatal("d2 should still exist")
	}
}

func TestDeleteNonExistent(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// First ingest
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "hello"},
		},
	})

	// Delete non-existent doc
	resp, err := a.Delete(ctx, &adapter.DeleteRequest{
		Collection: "docs",
		IDs:        []string{"nonexistent"},
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	// Should report 0 actually deleted (404 = not_found)
	if resp.Deleted != 0 {
		t.Fatalf("expected 0 deleted for nonexistent doc, got %d", resp.Deleted)
	}
}

func TestSearchBM25Mode(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang programming"},
			{ID: "d2", Content: "python data science"},
		},
	})

	// BM25 search
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "docs",
		Query:      "golang",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result for 'golang', got %d", sr.Total)
	}
	if sr.Results[0].ID != "d1" {
		t.Fatalf("expected d1, got %s", sr.Results[0].ID)
	}
}

func TestSearchKNNNoEmbedding(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test"},
		},
	})

	// kNN search without query embedding should return empty
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "docs",
		Mode:       "knn",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 0 {
		t.Fatalf("expected 0 results for kNN without embedding, got %d", sr.Total)
	}
}

func TestSearchHybridFallbackToBM25(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang programming"},
		},
	})

	// Hybrid search without query embedding should fall back to BM25
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "docs",
		Query:      "golang",
		Mode:       "hybrid",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result for hybrid fallback to BM25, got %d", sr.Total)
	}
}

func TestIndexNameWithPrefix(t *testing.T) {
	a := New(Config{IndexPrefix: "vela_"})
	if a.indexName("test") != "vela_test" {
		t.Errorf("expected 'vela_test', got '%s'", a.indexName("test"))
	}
}

func TestIndexNameDefault(t *testing.T) {
	a := New(Config{})
	if a.indexName("test") != "vela_test" {
		t.Errorf("expected default 'vela_test', got '%s'", a.indexName("test"))
	}
}

func TestParseSearchResponse(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})

	jsonData := []byte(`{
		"hits": {
			"total": {"value": 2},
			"hits": [
				{
					"_id": "d1",
					"_score": 1.5,
					"_source": {
						"content": "test doc",
						"source": "web",
						"metadata": {"key": "value"}
					}
				},
				{
					"_id": "d2",
					"_score": 0.8,
					"_source": {
						"content": "another doc",
						"source": "file"
					}
				}
			]
		},
		"took": 5
	}`)

	resp, err := a.parseSearchResponse(jsonData)
	if err != nil {
		t.Fatalf("parseSearchResponse: %v", err)
	}
	if resp.Total != 2 {
		t.Errorf("expected total=2, got %d", resp.Total)
	}
	if resp.TookMs != 5 {
		t.Errorf("expected took=5, got %d", resp.TookMs)
	}
	if len(resp.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(resp.Results))
	}
	if resp.Results[0].ID != "d1" {
		t.Errorf("expected first result id=d1, got %s", resp.Results[0].ID)
	}
	if resp.Results[0].Score != 1.5 {
		t.Errorf("expected first result score=1.5, got %f", resp.Results[0].Score)
	}
	if resp.Results[0].Content != "test doc" {
		t.Errorf("expected content='test doc', got '%s'", resp.Results[0].Content)
	}
	if resp.Results[0].Metadata["key"] != "value" {
		t.Errorf("expected metadata key=value, got %v", resp.Results[0].Metadata)
	}
	// d2 has no metadata
	if resp.Results[1].Metadata != nil {
		t.Errorf("expected nil metadata for d2, got %v", resp.Results[1].Metadata)
	}
}

func TestParseSearchResponseEmpty(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})

	jsonData := []byte(`{
		"hits": {
			"total": {"value": 0},
			"hits": []
		},
		"took": 1
	}`)

	resp, err := a.parseSearchResponse(jsonData)
	if err != nil {
		t.Fatalf("parseSearchResponse: %v", err)
	}
	if resp.Total != 0 {
		t.Errorf("expected total=0, got %d", resp.Total)
	}
	if len(resp.Results) != 0 {
		t.Errorf("expected 0 results, got %d", len(resp.Results))
	}
}

func TestEnsureIndexIdempotent(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// First call should create the index
	err := a.ensureIndex(ctx, "test")
	if err != nil {
		t.Fatalf("first ensureIndex: %v", err)
	}

	// Second call should be idempotent (index already exists → 400 → OK)
	err = a.ensureIndex(ctx, "test")
	if err != nil {
		t.Fatalf("second ensureIndex: %v", err)
	}
}

func TestHealth(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{Addresses: []string{fake.url()}})

	ctx := context.Background()
	if err := a.Health(ctx); err != nil {
		t.Fatalf("Health check failed: %v", err)
	}
}

func TestHealthFailure(t *testing.T) {
	// Use a non-existent server
	a := New(Config{Addresses: []string{"http://localhost:1"}})

	ctx := context.Background()
	err := a.Health(ctx)
	if err == nil {
		t.Fatal("expected health check to fail for non-existent server")
	}
}

func TestBulkIngestWithEmbedding(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// Ingest with embeddings
	_, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "doc1", Embedding: []float64{1.0, 0.0, 0.0}},
			{ID: "d2", Content: "doc2"}, // no embedding
		},
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}

	idx := a.indexName("docs")
	// Verify d1 has embedding
	d1 := fake.indices[idx]["d1"]
	if _, ok := d1["embedding"]; !ok {
		t.Error("d1 should have embedding field")
	}
	// Verify d2 does NOT have embedding
	d2 := fake.indices[idx]["d2"]
	if _, ok := d2["embedding"]; ok {
		t.Error("d2 should not have embedding field")
	}
}

func TestUpsert(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// Initial ingest
	resp, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents:  []adapter.Document{{ID: "d1", Content: "version 1"}},
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if resp.Ingested != 1 {
		t.Fatalf("expected 1 ingested, got %d", resp.Ingested)
	}

	// Upsert (overwrite)
	resp, err = a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Upsert:     true,
		Documents:  []adapter.Document{{ID: "d1", Content: "version 2"}},
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if resp.Ingested != 1 {
		t.Fatalf("expected 1 upserted, got %d", resp.Ingested)
	}

	idx := a.indexName("docs")
	content, _ := fake.indices[idx]["d1"]["content"].(string)
	if content != "version 2" {
		t.Errorf("expected updated content 'version 2', got '%s'", content)
	}
}

func TestClose(t *testing.T) {
	a := New(Config{})
	if err := a.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}

func TestDefaultEmbeddingDim(t *testing.T) {
	a := New(Config{})
	if a.embeddingDim != 1024 {
		t.Errorf("expected default embedding dim 1024, got %d", a.embeddingDim)
	}
}

func TestCustomEmbeddingDim(t *testing.T) {
	a := New(Config{EmbeddingDim: 768})
	if a.embeddingDim != 768 {
		t.Errorf("expected embedding dim 768, got %d", a.embeddingDim)
	}
}

func TestSearchTopKDefault(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents:  []adapter.Document{{ID: "d1", Content: "test"}},
	})

	// TopK=0 should default to 10
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "docs",
		Query:      "test",
		Mode:       "bm25",
		TopK:       0,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	// Just verify no error and results returned
	if sr.Total < 1 {
		t.Fatalf("expected results, got %d", sr.Total)
	}
}

func TestScrollCleanup(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// Ingest some docs
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test1"},
			{ID: "d2", Content: "test2"},
		},
	})

	// ListDocuments — our fake ES returns empty scroll results,
	// but the scroll cleanup DELETE should still be called without error
	docs, err := a.ListDocuments(ctx, "docs", 0)
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	// Fake ES returns empty hits via scroll, so docs will be 0
	// The important thing is no error during scroll cleanup
	_ = docs
}

func TestBulkRequestCount(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// Ingest 5 docs
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "1"},
			{ID: "d2", Content: "2"},
			{ID: "d3", Content: "3"},
			{ID: "d4", Content: "4"},
			{ID: "d5", Content: "5"},
		},
	})

	// Should have made exactly 1 bulk request
	if atomic.LoadInt64(&fake.bulkReqs) != 1 {
		t.Errorf("expected 1 bulk request, got %d", atomic.LoadInt64(&fake.bulkReqs))
	}
}

func TestSearchServerError(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// Search on non-existent collection (no index in fake ES)
	// The fake returns empty results — not an error
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "nonexistent",
		Query:      "test",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search on empty index: %v", err)
	}
	if sr.Total != 0 {
		t.Errorf("expected 0 results on empty index, got %d", sr.Total)
	}
}

// Test that the adapter satisfies the interface
func TestAdapterImplementsInterface(t *testing.T) {
	var _ adapter.Adapter = (*Adapter)(nil)
}

// Test strVal helper
func TestStrVal(t *testing.T) {
	tests := []struct {
		input    interface{}
		expected string
	}{
		{nil, ""},
		{"hello", "hello"},
		{42, "42"},
		{3.14, "3.14"},
		{true, "true"},
	}
	for _, tt := range tests {
		got := strVal(tt.input)
		if got != tt.expected {
			t.Errorf("strVal(%v) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

// Test SearchRequest with Filters (buildBM25Query should not include filters — ES uses post_filter or query bool)
func TestBuildBM25QueryIgnoresFilters(t *testing.T) {
	a := New(Config{EmbeddingDim: 128})
	req := &adapter.SearchRequest{
		Query:      "test",
		Collection: "test",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "status", Op: "eq", Value: "published"}},
	}

	q := a.buildBM25Query(req, 10)
	// Current implementation doesn't add filters to BM25 query
	// This test documents current behavior and should be updated when filters are added
	queryMap, ok := q["query"].(map[string]interface{})
	if !ok {
		t.Fatal("expected query map")
	}
	// Should have multi_match but not post_filter (filters not yet implemented in ES query builder)
	if _, ok := queryMap["multi_match"]; !ok {
		t.Error("expected multi_match in query")
	}
	if _, ok := q["post_filter"]; ok {
		t.Error("did not expect post_filter in current implementation")
	}
}

// Test Hybrid search with embedding
func TestSearchHybridWithEmbedding(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test document", Embedding: []float64{1.0, 0.0, 0.0}},
		},
	})

	// Hybrid search with embedding
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection:     "docs",
		Query:          "test",
		QueryEmbedding: []float64{1.0, 0.0, 0.0},
		Mode:           "hybrid",
		TopK:           10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total < 1 {
		t.Fatalf("expected at least 1 result, got %d", sr.Total)
	}
}

// --- Mapping Dynamic Management Tests ---

func TestEnsureIndexCreatesWithMapping(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:    []string{fake.url()},
		IndexPrefix:  "test_",
		EmbeddingDim: 768,
	})

	ctx := context.Background()
	err := a.ensureIndex(ctx, "mycol")
	if err != nil {
		t.Fatalf("ensureIndex: %v", err)
	}

	idx := a.indexName("mycol")
	if _, ok := fake.indices[idx]; !ok {
		t.Fatal("expected index to be created in fake ES")
	}

	// Verify mapping was set with correct properties
	mapping, ok := fake.mappings[idx]
	if !ok {
		t.Fatal("expected mapping to be set on index creation")
	}

	// Check embedding dims
	emb, ok := mapping["embedding"].(map[string]interface{})
	if !ok {
		t.Fatal("expected embedding in mapping")
	}
	if emb["dims"] != float64(768) {
		t.Errorf("expected embedding dims=768, got %v", emb["dims"])
	}

	// Check metadata has sub-field mappings
	md, ok := mapping["metadata"].(map[string]interface{})
	if !ok {
		t.Fatal("expected metadata in mapping")
	}
	mdProps, ok := md["properties"].(map[string]interface{})
	if !ok {
		t.Fatal("expected metadata.properties in mapping")
	}
	if _, ok := mdProps["_chunk_strategy"]; !ok {
		t.Error("expected _chunk_strategy in metadata mapping")
	}
	if _, ok := mdProps["_parent_id"]; !ok {
		t.Error("expected _parent_id in metadata mapping")
	}
}

func TestEnsureIndexExistingUpdatesMapping(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:    []string{fake.url()},
		IndexPrefix:  "test_",
		EmbeddingDim: 512,
	})

	ctx := context.Background()

	// First ingest creates the index
	err := a.ensureIndex(ctx, "col1")
	if err != nil {
		t.Fatalf("first ensureIndex: %v", err)
	}

	// Clear the mapping cache to simulate a second process encountering existing index
	a.mappingCache = make(map[string]bool)

	// Second ensureIndex should detect existing index and call updateMapping
	err = a.ensureIndex(ctx, "col1")
	if err != nil {
		t.Fatalf("second ensureIndex (existing index): %v", err)
	}

	// Should have made a PUT _mapping request
	if atomic.LoadInt64(&fake.mappingReqs) < 1 {
		t.Error("expected at least 1 PUT _mapping request for existing index")
	}
}

func TestEnsureIndexCachedSkipsMapping(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:   []string{fake.url()},
		IndexPrefix: "test_",
	})

	ctx := context.Background()

	// First call
	err := a.ensureIndex(ctx, "cached")
	if err != nil {
		t.Fatalf("first ensureIndex: %v", err)
	}

	// Second call should skip (cached)
	err = a.ensureIndex(ctx, "cached")
	if err != nil {
		t.Fatalf("cached ensureIndex: %v", err)
	}

	// Only 1 index creation should have happened (no _mapping update needed)
	if len(fake.indices) != 1 {
		t.Errorf("expected 1 index created, got %d", len(fake.indices))
	}
}

func TestBuildMappingProperties(t *testing.T) {
	a := New(Config{EmbeddingDim: 1024})
	props := a.buildMappingProperties()

	// Check base fields
	if _, ok := props["content"]; !ok {
		t.Error("expected content in mapping properties")
	}
	if _, ok := props["source"]; !ok {
		t.Error("expected source in mapping properties")
	}
	if _, ok := props["embedding"]; !ok {
		t.Error("expected embedding in mapping properties")
	}
	if _, ok := props["metadata"]; !ok {
		t.Error("expected metadata in mapping properties")
	}

	// Check embedding dims
	emb := props["embedding"].(map[string]interface{})
	if emb["dims"] != 1024 {
		t.Errorf("expected dims=1024, got %v", emb["dims"])
	}
	if emb["type"] != "dense_vector" {
		t.Errorf("expected type=dense_vector, got %v", emb["type"])
	}
	if emb["similarity"] != "cosine" {
		t.Errorf("expected similarity=cosine, got %v", emb["similarity"])
	}

	// Check metadata sub-field mappings
	md := props["metadata"].(map[string]interface{})
	mdProps := md["properties"].(map[string]interface{})

	chunkFields := []string{"_parent_id", "_chunk_index", "_chunk_strategy", "_chunk_size", "_chunk_offset"}
	for _, field := range chunkFields {
		f, ok := mdProps[field].(map[string]interface{})
		if !ok {
			t.Errorf("expected %s in metadata.properties", field)
			continue
		}
		if f["type"] != "keyword" {
			t.Errorf("expected %s type=keyword, got %v", field, f["type"])
		}
	}
}

func TestUpdateMappingOnExistingIndex(t *testing.T) {
	fake := newFakeESServer()
	defer fake.close()

	a := New(Config{
		Addresses:    []string{fake.url()},
		IndexPrefix:  "test_",
		EmbeddingDim: 256,
	})

	ctx := context.Background()

	// Manually create index (simulating pre-existing index)
	idx := a.indexName("existing")
	fake.indices[idx] = make(map[string]map[string]interface{})
	fake.mappings[idx] = map[string]interface{}{
		"content":   map[string]interface{}{"type": "text"},
		"source":    map[string]interface{}{"type": "keyword"},
		"metadata":  map[string]interface{}{"type": "object", "enabled": true},
		"embedding": map[string]interface{}{"type": "dense_vector", "dims": 128}, // old dims
	}

	// ensureIndex should detect existing index and update mapping
	err := a.ensureIndex(ctx, "existing")
	if err != nil {
		t.Fatalf("ensureIndex on existing: %v", err)
	}

	// Mapping should now have metadata sub-fields
	mapping := fake.mappings[idx]
	md, ok := mapping["metadata"].(map[string]interface{})
	if !ok {
		t.Fatal("expected metadata mapping after updateMapping")
	}
	mdProps, ok := md["properties"].(map[string]interface{})
	if !ok {
		t.Fatal("expected metadata.properties after updateMapping")
	}
	if _, ok := mdProps["_chunk_strategy"]; !ok {
		t.Error("expected _chunk_strategy in metadata after updateMapping")
	}
}
