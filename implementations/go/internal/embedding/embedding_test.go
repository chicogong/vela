package embedding

import (
	"context"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestOpenAIEmbedderDefaults(t *testing.T) {
	e := NewOpenAIEmbedder(OpenAIConfig{})
	if e.baseURL != "https://api.openai.com/v1" {
		t.Errorf("expected default baseURL, got %q", e.baseURL)
	}
	if e.model != "text-embedding-3-small" {
		t.Errorf("expected default model, got %q", e.model)
	}
	if e.dim != 1024 {
		t.Errorf("expected default dim 1024, got %d", e.dim)
	}
}

func TestOpenAIEmbedderCustomConfig(t *testing.T) {
	e := NewOpenAIEmbedder(OpenAIConfig{
		BaseURL:   "http://custom:8080",
		APIKey:    "key-123",
		Model:     "custom-model",
		Dimension: 768,
	})
	if e.baseURL != "http://custom:8080" {
		t.Errorf("expected custom baseURL, got %q", e.baseURL)
	}
	if e.dim != 768 {
		t.Errorf("expected dim 768, got %d", e.dim)
	}
}

func TestOpenAIEmbedderWithMockServer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Verify auth header
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Errorf("expected Bearer auth, got %q", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected JSON content type")
		}

		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"data": [
				{"embedding": [0.1, 0.2, 0.3], "index": 0},
				{"embedding": [0.4, 0.5, 0.6], "index": 1}
			],
			"model": "test-model",
			"usage": {"total_tokens": 10}
		}`))
	}))
	defer server.Close()

	e := NewOpenAIEmbedder(OpenAIConfig{
		BaseURL:   server.URL,
		APIKey:    "test-key",
		Model:     "test-model",
		Dimension: 3,
	})

	vecs, err := e.EmbedBatch(context.Background(), []string{"hello", "world"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vecs) != 2 {
		t.Fatalf("expected 2 vectors, got %d", len(vecs))
	}
	if len(vecs[0]) != 3 || vecs[0][0] != 0.1 {
		t.Fatalf("unexpected first vector: %v", vecs[0])
	}
	if len(vecs[1]) != 3 || vecs[1][0] != 0.4 {
		t.Fatalf("unexpected second vector: %v", vecs[1])
	}
}

func TestOpenAIEmbedderSingleEmbed(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"data": [{"embedding": [1.0, 2.0], "index": 0}],
			"model": "m",
			"usage": {"total_tokens": 5}
		}`))
	}))
	defer server.Close()

	e := NewOpenAIEmbedder(OpenAIConfig{BaseURL: server.URL, Dimension: 2})
	vec, err := e.Embed(context.Background(), "test")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vec) != 2 || vec[0] != 1.0 {
		t.Fatalf("unexpected vector: %v", vec)
	}
}

func TestOpenAIEmbedderAPIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"error": {"message": "invalid API key"}}`))
	}))
	defer server.Close()

	e := NewOpenAIEmbedder(OpenAIConfig{BaseURL: server.URL, APIKey: "bad-key"})
	_, err := e.Embed(context.Background(), "test")
	if err == nil {
		t.Fatal("expected error from API error response")
	}
}

func TestOpenAIEmbedderDimension(t *testing.T) {
	e := NewOpenAIEmbedder(OpenAIConfig{Dimension: 512})
	if e.Dimension() != 512 {
		t.Fatalf("expected dimension 512, got %d", e.Dimension())
	}
}

func TestNoopEmbedder(t *testing.T) {
	e := NewNoopEmbedder(128)

	if e.Dimension() != 128 {
		t.Errorf("expected dimension 128, got %d", e.Dimension())
	}

	vec, err := e.Embed(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vec) != 128 {
		t.Errorf("expected vector length 128, got %d", len(vec))
	}
	for _, v := range vec {
		if v != 0.0 {
			t.Errorf("expected zero vector, got %f", v)
			break
		}
	}
}

func TestNoopEmbedderBatch(t *testing.T) {
	e := NewNoopEmbedder(64)

	vecs, err := e.EmbedBatch(context.Background(), []string{"a", "b", "c"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vecs) != 3 {
		t.Errorf("expected 3 vectors, got %d", len(vecs))
	}
	for i, vec := range vecs {
		if len(vec) != 64 {
			t.Errorf("vector %d: expected length 64, got %d", i, len(vec))
		}
	}
}

func TestNoopEmbedderDefaultDim(t *testing.T) {
	e := NewNoopEmbedder(0)
	if e.Dimension() != 1024 {
		t.Errorf("expected default dimension 1024, got %d", e.Dimension())
	}
}

// --- HashEmbedder tests ---

func TestHashEmbedderDeterministic(t *testing.T) {
	e := NewHashEmbedder(128)

	vec1, err := e.Embed(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	vec2, err := e.Embed(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Same text must produce identical vectors
	for i := range vec1 {
		if vec1[i] != vec2[i] {
			t.Errorf("vectors differ at index %d: %f vs %f", i, vec1[i], vec2[i])
			break
		}
	}
}

func TestHashEmbedderDifferentTexts(t *testing.T) {
	e := NewHashEmbedder(128)

	vec1, _ := e.Embed(context.Background(), "machine learning")
	vec2, _ := e.Embed(context.Background(), "deep learning")

	// Different texts must produce different vectors
	different := false
	for i := range vec1 {
		if vec1[i] != vec2[i] {
			different = true
			break
		}
	}
	if !different {
		t.Error("different texts produced identical vectors")
	}
}

func TestHashEmbedderUnitNorm(t *testing.T) {
	e := NewHashEmbedder(256)

	vec, err := e.Embed(context.Background(), "test normalization")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Compute L2 norm
	var norm float64
	for _, v := range vec {
		norm += v * v
	}
	norm = math.Sqrt(norm)

	// Should be approximately 1.0
	if norm < 0.99 || norm > 1.01 {
		t.Errorf("vector norm = %f, want ~1.0", norm)
	}
}

func TestHashEmbedderDimension(t *testing.T) {
	e := NewHashEmbedder(512)
	if e.Dimension() != 512 {
		t.Errorf("expected dimension 512, got %d", e.Dimension())
	}

	vec, _ := e.Embed(context.Background(), "test")
	if len(vec) != 512 {
		t.Errorf("expected vector length 512, got %d", len(vec))
	}
}

func TestHashEmbedderDefaultDim(t *testing.T) {
	e := NewHashEmbedder(0)
	if e.Dimension() != 256 {
		t.Errorf("expected default dimension 256, got %d", e.Dimension())
	}
}

func TestHashEmbedderBatch(t *testing.T) {
	e := NewHashEmbedder(64)

	texts := []string{"alpha", "beta", "gamma"}
	vecs, err := e.EmbedBatch(context.Background(), texts)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vecs) != 3 {
		t.Fatalf("expected 3 vectors, got %d", len(vecs))
	}

	// All vectors should be different
	for i := 0; i < len(vecs); i++ {
		for j := i + 1; j < len(vecs); j++ {
			same := true
			for k := range vecs[i] {
				if vecs[i][k] != vecs[j][k] {
					same = false
					break
				}
			}
			if same {
				t.Errorf("vectors for %q and %q are identical", texts[i], texts[j])
			}
		}
	}
}

func TestHashEmbedderNonZero(t *testing.T) {
	e := NewHashEmbedder(64)

	vec, _ := e.Embed(context.Background(), "non-zero test")

	allZero := true
	for _, v := range vec {
		if v != 0.0 {
			allZero = false
			break
		}
	}
	if allZero {
		t.Error("HashEmbedder produced an all-zero vector")
	}
}

func TestHashEmbedderEmptyString(t *testing.T) {
	e := NewHashEmbedder(64)

	vec, err := e.Embed(context.Background(), "")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(vec) != 64 {
		t.Errorf("expected vector length 64, got %d", len(vec))
	}
	// Empty string should still produce a valid vector (not crash)
}

func TestHashEmbedderSimilarTextsDiffer(t *testing.T) {
	e := NewHashEmbedder(128)

	// Very similar texts should still produce different vectors
	// (hash-based, not semantic, but at least not identical)
	vec1, _ := e.Embed(context.Background(), "cat")
	vec2, _ := e.Embed(context.Background(), "cats")

	same := true
	for i := range vec1 {
		if vec1[i] != vec2[i] {
			same = false
			break
		}
	}
	if same {
		t.Error("'cat' and 'cats' produced identical vectors")
	}
}

func TestFNV1aHash(t *testing.T) {
	// Basic sanity check: different strings → different hashes
	h1 := fnv1aHash("hello")
	h2 := fnv1aHash("world")
	if h1 == h2 {
		t.Error("different strings produced same hash")
	}

	// Same string → same hash
	h3 := fnv1aHash("hello")
	if h1 != h3 {
		t.Error("same string produced different hashes")
	}

	// Empty string should produce a valid hash
	h4 := fnv1aHash("")
	if h4 == 0 {
		t.Error("empty string produced zero hash")
	}
}
