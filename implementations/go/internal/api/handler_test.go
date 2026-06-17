package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/config"
)

func setupTestHandler(t *testing.T) (*Handler, func()) {
	t.Helper()
	cfg := config.DefaultConfig()
	c := client.NewLocalClient(cfg)
	h := NewHandler(c)
	return h, func() { c.Close() }
}

// ---- Health ----

func TestHealthEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/v1/health", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if body["status"] != "ok" {
		t.Fatalf("expected status ok, got %q", body["status"])
	}
}

// ---- Ingest ----

func TestIngestEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(ingestRequest{
		Collection: "test-col",
		Documents: []jsonDocument{
			{ID: "doc-1", Content: "Hello world", Source: "test"},
			{ID: "doc-2", Content: "Vela is great", Source: "test"},
		},
		AutoEmbed: false,
		Upsert:    true,
	})

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}

	var result client.StoreResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if result.Ingested != 2 {
		t.Fatalf("expected 2 ingested, got %d", result.Ingested)
	}
}

func TestIngestMissingCollection(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(ingestRequest{
		Documents: []jsonDocument{{ID: "1", Content: "test"}},
	})

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestIngestMissingDocuments(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(ingestRequest{
		Collection: "test-col",
	})

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

func TestIngestInvalidJSON(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader([]byte("not json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", resp.StatusCode)
	}
}

// ---- Search ----

func TestSearchEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	// First ingest some documents
	ingestPayload, _ := json.Marshal(ingestRequest{
		Collection: "search-col",
		Documents: []jsonDocument{
			{ID: "s1", Content: "Vela compiles knowledge for retrieval agents", Source: "test"},
			{ID: "s2", Content: "Knowledge graphs enhance search quality", Source: "test"},
		},
	})
	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(ingestPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatal("ingest failed")
	}

	// Now search
	searchPayload, _ := json.Marshal(searchRequest{
		Query:      "knowledge agents",
		Collection: "search-col",
		Mode:       "bm25",
		TopK:       5,
	})

	req = httptest.NewRequest("POST", "/v1/search", bytes.NewReader(searchPayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}

	var result client.FindResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if result.Total < 1 {
		t.Fatalf("expected at least 1 result, got %d", result.Total)
	}
}

func TestSearchMissingQuery(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(searchRequest{
		Collection: "test-col",
	})

	req := httptest.NewRequest("POST", "/v1/search", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Result().StatusCode)
	}
}

func TestSearchWithFilters(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	// Ingest docs with metadata
	ingestPayload, _ := json.Marshal(ingestRequest{
		Collection: "filter-col",
		Documents: []jsonDocument{
			{ID: "f1", Content: "golang tutorial", Metadata: map[string]string{"lang": "go", "year": "2024"}},
			{ID: "f2", Content: "python tutorial", Metadata: map[string]string{"lang": "python", "year": "2023"}},
		},
	})
	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(ingestPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatal("ingest failed")
	}

	// Search with filter: lang=go
	searchPayload := `{"query":"tutorial","collection":"filter-col","mode":"bm25","filters":[{"field":"lang","op":"eq","value":"go"}]}`
	req = httptest.NewRequest("POST", "/v1/search", bytes.NewBufferString(searchPayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}

	var result map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}

	results, _ := result["results"].([]interface{})
	if len(results) != 1 {
		t.Fatalf("expected 1 filtered result, got %d", len(results))
	}
}

// ---- Compile ----

func TestCompileEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(compileRequest{
		Collection:       "compile-col",
		EnableEnrich:     boolPtr(false),
		ConflictStrategy: "merge",
	})

	req := httptest.NewRequest("POST", "/v1/compile", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusAccepted {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 202, got %d: %s", resp.StatusCode, body)
	}

	var result client.CompileResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if result.JobID == "" {
		t.Fatal("expected non-empty job_id")
	}
}

func TestCompileMissingCollection(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(compileRequest{})

	req := httptest.NewRequest("POST", "/v1/compile", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Result().StatusCode)
	}
}

// ---- Compile Status ----

func TestCompileStatusEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	// First, trigger a compile to get a real job ID
	// Ingest a document first
	ingestBody := `{"collection":"status-test","documents":[{"id":"d1","content":"test content"}]}`
	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewBufferString(ingestBody))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatalf("ingest failed: %d", w.Result().StatusCode)
	}

	// Trigger compile
	compileBody := `{"collection":"status-test","enable_enrich":false}`
	req = httptest.NewRequest("POST", "/v1/compile", bytes.NewBufferString(compileBody))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("expected 202, got %d", resp.StatusCode)
	}

	var compileResult map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&compileResult)
	jobID, _ := compileResult["job_id"].(string)
	if jobID == "" {
		t.Fatal("expected job_id in compile response")
	}

	// Wait for async compile to complete
	time.Sleep(200 * time.Millisecond)

	// Now check status
	req = httptest.NewRequest("GET", "/v1/compile/"+jobID, nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp = w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	var body map[string]interface{}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("failed to decode: %v", err)
	}
	if body["status"] != "completed" {
		t.Fatalf("expected status=completed, got %v", body["status"])
	}
}

// ---- Get Entity ----

func TestGetEntityNotFound(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	req := httptest.NewRequest("GET", "/v1/entities/nonexistent-entity", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", resp.StatusCode)
	}
}

// ---- Query Entities ----

func TestQueryEntitiesEndpoint(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(queryEntitiesRequest{
		Collection: "entity-col",
		Limit:      10,
	})

	req := httptest.NewRequest("POST", "/v1/entities/query", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		t.Fatalf("expected 200, got %d: %s", resp.StatusCode, body)
	}
}

func TestQueryEntitiesMissingCollection(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	payload, _ := json.Marshal(queryEntitiesRequest{})

	req := httptest.NewRequest("POST", "/v1/entities/query", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Result().StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", w.Result().StatusCode)
	}
}

// ---- Full Round-Trip: Ingest → Search → Compile ----

func TestFullRoundTrip(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()
	ctx := context.Background()

	// 1. Ingest
	ingestPayload, _ := json.Marshal(ingestRequest{
		Collection: "roundtrip",
		Documents: []jsonDocument{
			{ID: "r1", Content: "Vela is an AI-native retrieval engine", Source: "docs"},
			{ID: "r2", Content: "The ANRP protocol defines compile and search", Source: "docs"},
			{ID: "r3", Content: "Hybrid search combines BM25 and KNN strategies", Source: "docs"},
		},
		Upsert: true,
	})

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader(ingestPayload))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var storeResult client.StoreResult
	if err := json.NewDecoder(w.Result().Body).Decode(&storeResult); err != nil {
		t.Fatalf("ingest decode error: %v", err)
	}
	if storeResult.Ingested != 3 {
		t.Fatalf("expected 3 ingested, got %d", storeResult.Ingested)
	}

	// 2. Search
	searchPayload, _ := json.Marshal(searchRequest{
		Query:      "retrieval engine",
		Collection: "roundtrip",
		Mode:       "bm25",
		TopK:       3,
	})

	req = httptest.NewRequest("POST", "/v1/search", bytes.NewReader(searchPayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var findResult client.FindResult
	if err := json.NewDecoder(w.Result().Body).Decode(&findResult); err != nil {
		t.Fatalf("search decode error: %v", err)
	}
	if findResult.Total < 1 {
		t.Fatalf("expected search results, got total=%d", findResult.Total)
	}

	// 3. Compile
	compilePayload, _ := json.Marshal(compileRequest{
		Collection:       "roundtrip",
		EnableEnrich:     boolPtr(false),
		ConflictStrategy: "merge",
	})

	req = httptest.NewRequest("POST", "/v1/compile", bytes.NewReader(compilePayload))
	req.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, req)

	var compileResult client.CompileResult
	if err := json.NewDecoder(w.Result().Body).Decode(&compileResult); err != nil {
		t.Fatalf("compile decode error: %v", err)
	}
	if compileResult.JobID == "" {
		t.Fatal("expected compile job_id")
	}

	_ = ctx // used for context propagation in production
}

// ---- HTTPClient → REST API round-trip ----

func TestHTTPClientRoundTrip(t *testing.T) {
	cfg := config.DefaultConfig()
	localClient := client.NewLocalClient(cfg)
	defer localClient.Close()

	handler := NewHandler(localClient)
	server := httptest.NewServer(handler)
	defer server.Close()

	httpClient := client.NewHTTPClient(server.URL)
	defer httpClient.Close()

	ctx := context.Background()

	// Ingest via HTTPClient
	storeResult, err := httpClient.Store(ctx, &client.StoreParams{
		Collection: "http-test",
		Documents: []client.Document{
			{ID: "h1", Content: "HTTP client test document", Source: "test"},
		},
		AutoEmbed: false,
		Upsert:    true,
	})
	if err != nil {
		t.Fatalf("HTTPClient Store failed: %v", err)
	}
	if storeResult.Ingested != 1 {
		t.Fatalf("expected 1 ingested, got %d", storeResult.Ingested)
	}

	// Find via HTTPClient
	findResult, err := httpClient.Find(ctx, &client.FindParams{
		Query:      "test document",
		Collection: "http-test",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("HTTPClient Find failed: %v", err)
	}
	if findResult.Total < 1 {
		t.Fatalf("expected search results, got total=%d", findResult.Total)
	}

	// Compile via HTTPClient
	compileResult, err := httpClient.Compile(ctx, &client.CompileParams{
		Collection:       "http-test",
		EnableEnrich:     false,
		ConflictStrategy: "merge",
	})
	if err != nil {
		t.Fatalf("HTTPClient Compile failed: %v", err)
	}
	if compileResult.JobID == "" {
		t.Fatal("expected compile job_id")
	}
}

func TestHTTPClientQueryEntities(t *testing.T) {
	cfg := config.DefaultConfig()
	localClient := client.NewLocalClient(cfg)
	defer localClient.Close()

	handler := NewHandler(localClient)
	server := httptest.NewServer(handler)
	defer server.Close()

	httpClient := client.NewHTTPClient(server.URL)
	defer httpClient.Close()

	ctx := context.Background()

	result, err := httpClient.QueryEntities(ctx, &client.QueryEntitiesParams{
		Collection: "qe-test",
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("HTTPClient QueryEntities failed: %v", err)
	}
	// No entities in empty collection, but should not error
	if result == nil {
		t.Fatal("expected non-nil result")
	}
}

func TestHTTPClientGetEntityNotFound(t *testing.T) {
	cfg := config.DefaultConfig()
	localClient := client.NewLocalClient(cfg)
	defer localClient.Close()

	handler := NewHandler(localClient)
	server := httptest.NewServer(handler)
	defer server.Close()

	httpClient := client.NewHTTPClient(server.URL)
	defer httpClient.Close()

	ctx := context.Background()

	_, err := httpClient.GetEntity(ctx, &client.GetEntityParams{
		ID:            "nonexistent",
		RelationDepth: 2,
	})
	if err == nil {
		t.Fatal("expected error for nonexistent entity")
	}
}

// ---- Error format consistency ----

func TestErrorFormatConsistency(t *testing.T) {
	h, cleanup := setupTestHandler(t)
	defer cleanup()

	req := httptest.NewRequest("POST", "/v1/ingest", bytes.NewReader([]byte("bad json")))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	resp := w.Result()
	defer resp.Body.Close()

	var errResp struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&errResp); err != nil {
		t.Fatalf("failed to decode error: %v", err)
	}
	if errResp.Error.Code == "" {
		t.Fatal("expected non-empty error code")
	}
	if errResp.Error.Message == "" {
		t.Fatal("expected non-empty error message")
	}
}

// ---- Helper ----

func boolPtr(b bool) *bool {
	return &b
}
