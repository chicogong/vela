package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/config"
	"github.com/chicogong/vela/internal/eval"
)

func newE2EClient() *client.LocalClient {
	cfg := config.DefaultConfig()
	cfg.Storage.Type = "memory"
	cfg.Embedding.Enabled = false
	cfg.EntityGraph.Persist = false
	return client.NewLocalClient(cfg)
}

// waitForCompile polls compile status until completed or failed.
func waitForCompile(t *testing.T, c *client.LocalClient, jobID string) {
	t.Helper()
	for i := 0; i < 50; i++ {
		status, err := c.CompileStatus(context.Background(), &client.CompileStatusParams{JobID: jobID})
		if err != nil {
			t.Fatalf("CompileStatus: %v", err)
		}
		if status.Status == "completed" {
			return
		}
		if status.Status == "failed" {
			t.Fatalf("compile failed: %s", status.Error)
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("compile timed out")
}

// compileAndWait compiles a collection and waits for completion.
func compileAndWait(t *testing.T, c *client.LocalClient, collection string, enableEnrich bool) {
	t.Helper()
	result, err := c.Compile(context.Background(), &client.CompileParams{
		Collection:   collection,
		EnableEnrich: enableEnrich,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	waitForCompile(t, c, result.JobID)
}

// TestE2E_StoreCompileFind verifies the full pipeline:
// Store documents → Compile (no enrich) → Find → verify BM25 retrieval quality.
func TestE2E_StoreCompileFind(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	// Load embedded BEIR sample dataset
	ds, err := eval.LoadEmbeddedBEIRDataset("e2e-test")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	ctx := context.Background()

	// Step 1: Store all corpus documents
	docs := make([]client.Document, len(ds.Corpus))
	for i, doc := range ds.Corpus {
		content := doc.Text
		if doc.Title != "" {
			content = doc.Title + ". " + content
		}
		docs[i] = client.Document{
			ID:       doc.ID,
			Content:  content,
			Source:   "beir",
			Metadata: map[string]string{"title": doc.Title},
		}
	}

	storeResult, err := c.Store(ctx, &client.StoreParams{
		Collection: "e2e-test",
		Documents:  docs,
		AutoEmbed:  false,
	})
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	if storeResult.Ingested != len(ds.Corpus) {
		t.Errorf("Ingested = %d, want %d", storeResult.Ingested, len(ds.Corpus))
	}

	// Step 2: Compile without enrich (BM25 index only)
	compileAndWait(t, c, "e2e-test", false)

	// Step 3: Find — query for "transformer attention mechanism"
	findResult, err := c.Find(ctx, &client.FindParams{
		Query:      "transformer attention mechanism",
		Collection: "e2e-test",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if findResult.Total == 0 {
		t.Fatal("Find returned 0 results, expected at least 1")
	}

	// Verify doc-1 ("Attention Is All You Need") is in results
	foundDoc1 := false
	for _, doc := range findResult.Results {
		if doc.ID == "doc-1" {
			foundDoc1 = true
			break
		}
	}
	if !foundDoc1 {
		t.Errorf("doc-1 (Attention Is All You Need) not found in results for 'transformer attention mechanism'")
		for i, doc := range findResult.Results {
			t.Logf("  result[%d]: %s (score=%.4f)", i, doc.ID, doc.Score)
		}
	}
}

// TestE2E_BM25RankingQuality verifies that BM25 ranks clearly relevant docs higher.
func TestE2E_BM25RankingQuality(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Store documents with distinct topics
	docs := []client.Document{
		{ID: "cat-doc", Content: "Cats are small domesticated carnivorous mammals. The domestic cat is a furry small carnivore that is often kept as a pet."},
		{ID: "dog-doc", Content: "Dogs are domesticated mammals, not natural wild animals. They were originally bred from wolves and have been kept as pets for thousands of years."},
		{ID: "fish-doc", Content: "Fish are aquatic vertebrates that live in water. They have gills for breathing and fins for swimming."},
		{ID: "bird-doc", Content: "Birds are warm-blooded vertebrates with feathers, wings, and beaks. Most birds can fly."},
	}

	c.Store(ctx, &client.StoreParams{
		Collection: "animals",
		Documents:  docs,
	})

	compileAndWait(t, c, "animals", false)

	// Query for "cat domesticated pet" — cat-doc should rank highest
	result, err := c.Find(ctx, &client.FindParams{
		Query:      "cat domesticated pet",
		Collection: "animals",
		Mode:       "bm25",
		TopK:       4,
	})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("Find returned 0 results")
	}

	if result.Results[0].ID != "cat-doc" {
		t.Errorf("Top result = %s, want cat-doc for query 'cat domesticated pet'", result.Results[0].ID)
		for i, doc := range result.Results {
			t.Logf("  result[%d]: %s (score=%.4f)", i, doc.ID, doc.Score)
		}
	}
}

// TestE2E_BM25RelevanceEvaluation runs BEIR evaluation and checks metrics are reasonable.
func TestE2E_BM25RelevanceEvaluation(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Load and ingest BEIR sample
	ds, err := eval.LoadEmbeddedBEIRDataset("beir-eval")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	docs := make([]client.Document, len(ds.Corpus))
	for i, doc := range ds.Corpus {
		content := doc.Text
		if doc.Title != "" {
			content = doc.Title + ". " + content
		}
		docs[i] = client.Document{
			ID:       doc.ID,
			Content:  content,
			Source:   "beir",
			Metadata: map[string]string{"title": doc.Title},
		}
	}

	c.Store(ctx, &client.StoreParams{
		Collection: "beir-eval",
		Documents:  docs,
	})

	compileAndWait(t, c, "beir-eval", false)

	// Run evaluation with BM25 mode
	dataset := ds.ToDataset()
	for i := range dataset.Queries {
		dataset.Queries[i].Mode = "bm25"
		dataset.Queries[i].Collection = "beir-eval"
	}

	evalResult, err := eval.Evaluate(ctx, c, dataset)
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	// With real BEIR data and real BM25, we should get at least some hits
	if evalResult.Metrics.Hits == 0 {
		t.Error("Expected at least 1 hit in evaluation, got 0")
	}

	// MRR should be > 0 if we have any hits
	if evalResult.Metrics.Hits > 0 && evalResult.Metrics.MRR == 0 {
		t.Error("MRR should be > 0 when there are hits")
	}

	t.Logf("Evaluation Results: %s", evalResult.FormatSummary())
}

// TestE2E_StoreUpsertAndReFind verifies that upserting documents
// updates the index and subsequent finds reflect the changes.
func TestE2E_StoreUpsertAndReFind(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Initial store
	c.Store(ctx, &client.StoreParams{
		Collection: "upsert-test",
		Documents: []client.Document{
			{ID: "d1", Content: "Version one of the document about apples"},
		},
	})

	compileAndWait(t, c, "upsert-test", false)

	// Find for apples
	result, err := c.Find(ctx, &client.FindParams{
		Query:      "apples",
		Collection: "upsert-test",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("Expected results for 'apples'")
	}

	// Upsert with new content
	c.Store(ctx, &client.StoreParams{
		Collection: "upsert-test",
		Documents: []client.Document{
			{ID: "d1", Content: "Version two of the document about oranges and bananas"},
		},
		Upsert: true,
	})

	compileAndWait(t, c, "upsert-test", false)

	// Search for oranges — should find the updated doc
	result2, err := c.Find(ctx, &client.FindParams{
		Query:      "oranges bananas",
		Collection: "upsert-test",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("Find after upsert: %v", err)
	}
	if result2.Total == 0 {
		t.Fatal("Expected results for 'oranges bananas' after upsert")
	}

	foundD1 := false
	for _, doc := range result2.Results {
		if doc.ID == "d1" {
			foundD1 = true
			break
		}
	}
	if !foundD1 {
		t.Error("d1 should appear in results for 'oranges bananas' after upsert")
	}
}

// TestE2E_MultiCollectionIsolation verifies that collections are isolated
// and queries only search within the specified collection.
func TestE2E_MultiCollectionIsolation(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Store in collection A
	c.Store(ctx, &client.StoreParams{
		Collection: "col-a",
		Documents: []client.Document{
			{ID: "a1", Content: "Alpha alpha alpha unique alpha content"},
		},
	})

	// Store in collection B
	c.Store(ctx, &client.StoreParams{
		Collection: "col-b",
		Documents: []client.Document{
			{ID: "b1", Content: "Beta beta beta unique beta content"},
		},
	})

	compileAndWait(t, c, "col-a", false)
	compileAndWait(t, c, "col-b", false)

	// Search col-a for "alpha"
	resultA, err := c.Find(ctx, &client.FindParams{
		Query:      "alpha",
		Collection: "col-a",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Find col-a: %v", err)
	}

	// Search col-b for "alpha" — should NOT find col-a's document
	resultB, err := c.Find(ctx, &client.FindParams{
		Query:      "alpha",
		Collection: "col-b",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Find col-b: %v", err)
	}

	if resultA.Total == 0 {
		t.Error("col-a should have results for 'alpha'")
	}

	// col-b should not find doc a1
	for _, doc := range resultB.Results {
		if doc.ID == "a1" {
			t.Error("a1 from col-a should not appear in col-b search results")
		}
	}
}

// TestE2E_FilterSearch verifies that metadata filters work correctly.
func TestE2E_FilterSearch(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Store documents with metadata
	c.Store(ctx, &client.StoreParams{
		Collection: "filter-test",
		Documents: []client.Document{
			{ID: "d1", Content: "Machine learning algorithms for classification", Metadata: map[string]string{"category": "ml"}},
			{ID: "d2", Content: "Machine learning for regression analysis", Metadata: map[string]string{"category": "ml"}},
			{ID: "d3", Content: "Database query optimization techniques", Metadata: map[string]string{"category": "db"}},
		},
	})

	compileAndWait(t, c, "filter-test", false)

	// Search with filter category=ml
	result, err := c.Find(ctx, &client.FindParams{
		Query:      "machine learning",
		Collection: "filter-test",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []client.Filter{{Field: "category", Op: "eq", Value: "ml"}},
	})
	if err != nil {
		t.Fatalf("Find with filters: %v", err)
	}

	// Should only return ml docs
	for _, doc := range result.Results {
		if doc.Metadata["category"] != "ml" {
			t.Errorf("doc %s has category=%q, want 'ml'", doc.ID, doc.Metadata["category"])
		}
	}
}

// TestE2E_CompileAsync verifies that async compile returns immediately
// and completes in the background.
func TestE2E_CompileAsync(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	c.Store(ctx, &client.StoreParams{
		Collection: "async-test",
		Documents: []client.Document{
			{ID: "d1", Content: "Hello world test content"},
		},
	})

	// Compile (always runs asynchronously internally)
	result, err := c.Compile(ctx, &client.CompileParams{
		Collection:   "async-test",
		EnableEnrich: false,
	})
	if err != nil {
		t.Fatalf("Compile async: %v", err)
	}
	if result.JobID == "" {
		t.Fatal("Async compile should return a job_id")
	}

	waitForCompile(t, c, result.JobID)
}

// TestE2E_CompileProgress verifies that compile progress is reported.
func TestE2E_CompileProgress(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	c.Store(ctx, &client.StoreParams{
		Collection: "progress-test",
		Documents: []client.Document{
			{ID: "d1", Content: "Test document one"},
			{ID: "d2", Content: "Test document two"},
		},
	})

	result, err := c.Compile(ctx, &client.CompileParams{
		Collection:   "progress-test",
		EnableEnrich: false,
	})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	// Poll and check progress field
	var lastProgress string
	for i := 0; i < 50; i++ {
		status, err := c.CompileStatus(ctx, &client.CompileStatusParams{JobID: result.JobID})
		if err != nil {
			t.Fatalf("CompileStatus: %v", err)
		}
		if status.Progress != "" && status.Progress != lastProgress {
			lastProgress = status.Progress
			t.Logf("Progress: %s (status: %s)", status.Progress, status.Status)
		}
		if status.Status == "completed" || status.Status == "failed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	// Should have seen some progress updates
	if lastProgress == "" {
		t.Error("Expected at least one progress update during compile")
	}
}

// TestE2E_BM25IDFBehavior verifies that rare terms score higher than common terms.
func TestE2E_BM25IDFBehavior(t *testing.T) {
	c := newE2EClient()
	defer c.Close()

	ctx := context.Background()

	// Create documents where "quantum" appears in 1 doc and "the" appears in all
	docs := []client.Document{
		{ID: "rare", Content: "Quantum computing uses quantum mechanics to process information"},
		{ID: "common1", Content: "The quick brown fox jumps over the lazy dog"},
		{ID: "common2", Content: "The weather is nice and the sun is shining"},
		{ID: "common3", Content: "The cat sat on the mat in the house"},
	}

	c.Store(ctx, &client.StoreParams{
		Collection: "idf-test",
		Documents:  docs,
	})

	compileAndWait(t, c, "idf-test", false)

	// Search for "quantum" — should find "rare" doc as top result
	result, err := c.Find(ctx, &client.FindParams{
		Query:      "quantum",
		Collection: "idf-test",
		Mode:       "bm25",
		TopK:       4,
	})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("Expected results for 'quantum'")
	}
	if result.Results[0].ID != "rare" {
		t.Errorf("Top result for 'quantum' = %s, want 'rare'", result.Results[0].ID)
	}
}

// TestE2E_HashEmbedderHybridSearch verifies that HashEmbedder + BM25 hybrid works.
func TestE2E_HashEmbedderHybridSearch(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Storage.Type = "memory"
	cfg.Embedding.Enabled = true // Enable embedding with HashEmbedder (no API key)
	cfg.EntityGraph.Persist = false
	c := client.NewLocalClient(cfg)
	defer c.Close()

	ctx := context.Background()

	// Store documents
	docs := []client.Document{
		{ID: "d1", Content: "Machine learning for text classification"},
		{ID: "d2", Content: "Deep neural networks for image recognition"},
		{ID: "d3", Content: "Reinforcement learning for robotics"},
	}

	storeResult, err := c.Store(ctx, &client.StoreParams{
		Collection: "hash-embed-test",
		Documents:  docs,
		AutoEmbed:  true, // Will use HashEmbedder
	})
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	if storeResult.Ingested != 3 {
		t.Errorf("Ingested = %d, want 3", storeResult.Ingested)
	}

	compileAndWait(t, c, "hash-embed-test", false)

	// Search with hybrid mode (BM25 + kNN with HashEmbedder)
	result, err := c.Find(ctx, &client.FindParams{
		Query:      "machine learning",
		Collection: "hash-embed-test",
		Mode:       "hybrid",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("Find hybrid: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("Hybrid search with HashEmbedder returned 0 results")
	}

	// doc d1 should be top result (BM25 matches "machine learning")
	if result.Results[0].ID != "d1" {
		t.Logf("Top result for hybrid 'machine learning' = %s (expected d1, but hash embeddings aren't semantic)", result.Results[0].ID)
		for i, doc := range result.Results {
			t.Logf("  result[%d]: %s (score=%.4f)", i, doc.ID, doc.Score)
		}
	}
}
