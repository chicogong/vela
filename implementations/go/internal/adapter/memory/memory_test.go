package memory

import (
	"context"
	"testing"

	"github.com/chicogong/vela/internal/adapter"
)

func TestIngestAndSearch(t *testing.T) {
	a := New()
	defer a.Close()

	ctx := context.Background()

	// Ingest documents
	resp, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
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

	// BM25 search
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "test",
		Query:      "programming language",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total == 0 {
		t.Fatal("expected results for 'programming language'")
	}
	// d1 and d2 should match (both contain "programming" and "language")
	if sr.Total < 2 {
		t.Fatalf("expected at least 2 results, got %d", sr.Total)
	}
}

func TestBM25RealScoring(t *testing.T) {
	// Test that real BM25 scoring produces meaningful ranking:
	// - Documents with more term occurrences should score higher (TF saturation)
	// - Rare terms should contribute more to the score (IDF)
	// - Longer documents should be penalized slightly (length normalization)
	a := New()
	defer a.Close()

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "bm25test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "machine learning machine learning machine learning algorithms"},
			{ID: "d2", Content: "machine learning"},
			{ID: "d3", Content: "machine"}, // only one term, but no "learning"
			{ID: "d4", Content: "unrelated document about cooking recipes"},
		},
	})

	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "bm25test",
		Query:      "machine learning",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	// d4 should not appear at all (no matching terms)
	for _, r := range sr.Results {
		if r.ID == "d4" {
			t.Fatal("d4 (unrelated) should not appear in results")
		}
	}

	// d1 and d2 both contain both query terms; d3 only has "machine"
	// d1 has more occurrences, but BM25 saturation means it may not score much higher
	// Just verify d3 scores lower than d1 and d2
	var d1Score, d2Score, d3Score float64
	for _, r := range sr.Results {
		switch r.ID {
		case "d1":
			d1Score = r.Score
		case "d2":
			d2Score = r.Score
		case "d3":
			d3Score = r.Score
		}
	}

	if d3Score == 0 {
		t.Fatal("d3 should match 'machine' term")
	}
	if d1Score <= d3Score {
		t.Errorf("d1 (both terms, multiple occurrences) should score higher than d3 (one term), got d1=%.4f d3=%.4f", d1Score, d3Score)
	}
	if d2Score <= d3Score {
		t.Errorf("d2 (both terms) should score higher than d3 (one term), got d2=%.4f d3=%.4f", d2Score, d3Score)
	}
}

func TestBM25IDF(t *testing.T) {
	// Test IDF behavior: a term that appears in fewer documents should have
	// higher IDF, so matching that term contributes more to the score.
	a := New()
	defer a.Close()

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "idf",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang programming"},
			{ID: "d2", Content: "python programming"},
			{ID: "d3", Content: "rust programming"},
			{ID: "d4", Content: "golang programming"}, // duplicate "golang"
		},
	})

	// "golang" appears in 2 of 4 docs (IDF lower), "rust" in 1 of 4 (IDF higher)
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "idf",
		Query:      "golang",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	// Should return 2 docs containing "golang"
	if sr.Total != 2 {
		t.Fatalf("expected 2 results for 'golang', got %d", sr.Total)
	}

	sr2, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "idf",
		Query:      "rust",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	// Should return 1 doc containing "rust"
	if sr2.Total != 1 {
		t.Fatalf("expected 1 result for 'rust', got %d", sr2.Total)
	}

	// "rust" has higher IDF (rarer term), so its single-doc score should be
	// higher than the score of a "golang" match (more common term).
	rustScore := sr2.Results[0].Score
	golangScore := sr.Results[0].Score
	if rustScore <= golangScore {
		t.Errorf("rare term 'rust' (IDF higher) should score higher than common term 'golang', got rust=%.4f golang=%.4f", rustScore, golangScore)
	}
}

func TestBM25DocLengthNormalization(t *testing.T) {
	// Longer documents should be slightly penalized for the same term frequency.
	a := New()
	defer a.Close()

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "len",
		Documents: []adapter.Document{
			{ID: "short", Content: "golang"},
			{ID: "long", Content: "golang is a statically typed compiled programming language designed at Google by Robert Griesemer Rob Pike and Ken Thompson"},
		},
	})

	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "len",
		Query:      "golang",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 2 {
		t.Fatalf("expected 2 results, got %d", sr.Total)
	}

	// Short doc has TF=1 in a 1-token doc, long doc has TF=1 in a ~18-token doc.
	// BM25 with b=0.75 should favor the short doc.
	var shortScore, longScore float64
	for _, r := range sr.Results {
		if r.ID == "short" {
			shortScore = r.Score
		}
		if r.ID == "long" {
			longScore = r.Score
		}
	}
	if shortScore <= longScore {
		t.Errorf("short doc should score higher due to length normalization, got short=%.4f long=%.4f", shortScore, longScore)
	}
}

func TestUpsert(t *testing.T) {
	a := New()
	defer a.Close()

	ctx := context.Background()

	// Initial ingest
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
		Documents:  []adapter.Document{{ID: "d1", Content: "version 1"}},
	})

	// Upsert: update existing doc
	resp, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
		Documents:  []adapter.Document{{ID: "d1", Content: "version 2"}},
		Upsert:     true,
	})
	if err != nil {
		t.Fatalf("Upsert: %v", err)
	}
	if resp.Ingested != 1 {
		t.Fatalf("expected 1 upserted, got %d", resp.Ingested)
	}

	// Verify content updated
	docs, _ := a.ListDocuments(ctx, "test", 0)
	if len(docs) != 1 || docs[0].Content != "version 2" {
		t.Fatalf("expected updated content, got %v", docs)
	}
}

func TestDelete(t *testing.T) {
	a := New()
	defer a.Close()

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "hello"},
			{ID: "d2", Content: "world"},
		},
	})

	resp, err := a.Delete(ctx, &adapter.DeleteRequest{
		Collection: "test",
		IDs:        []string{"d1"},
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if resp.Deleted != 1 {
		t.Fatalf("expected 1 deleted, got %d", resp.Deleted)
	}

	docs, _ := a.ListDocuments(ctx, "test", 0)
	if len(docs) != 1 || docs[0].ID != "d2" {
		t.Fatalf("expected only d2 remaining, got %v", docs)
	}
}

func TestListDocuments(t *testing.T) {
	a := New()
	defer a.Close()

	ctx := context.Background()

	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "a"},
			{ID: "d2", Content: "b"},
			{ID: "d3", Content: "c"},
		},
	})

	// List with limit
	docs, err := a.ListDocuments(ctx, "test", 2)
	if err != nil {
		t.Fatalf("ListDocuments: %v", err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 docs with limit, got %d", len(docs))
	}

	// List without limit
	allDocs, _ := a.ListDocuments(ctx, "test", 0)
	if len(allDocs) != 3 {
		t.Fatalf("expected 3 docs without limit, got %d", len(allDocs))
	}

	// Non-existent collection
	empty, _ := a.ListDocuments(ctx, "nonexistent", 0)
	if len(empty) != 0 {
		t.Fatalf("expected 0 for nonexistent collection, got %d", len(empty))
	}
}

func TestKNNSearch(t *testing.T) {
	a := New()
	defer a.Close()

	ctx := context.Background()

	// Ingest docs with embeddings
	a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "test",
		Documents: []adapter.Document{
			{ID: "d1", Content: "doc1", Embedding: []float64{1.0, 0.0, 0.0}},
			{ID: "d2", Content: "doc2", Embedding: []float64{0.0, 1.0, 0.0}},
			{ID: "d3", Content: "doc3", Embedding: []float64{0.9, 0.1, 0.0}}, // close to d1
		},
	})

	// kNN search: query vector close to d1
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection:     "test",
		Mode:           "knn",
		QueryEmbedding: []float64{1.0, 0.0, 0.0},
		TopK:           2,
	})
	if err != nil {
		t.Fatalf("kNN Search: %v", err)
	}
	if sr.Total == 0 {
		t.Fatal("expected kNN results")
	}
	// d1 should be first (cosine=1.0), d3 second (cosine~0.995)
	if sr.Results[0].ID != "d1" {
		t.Fatalf("expected d1 first, got %s", sr.Results[0].ID)
	}
}

func TestStats(t *testing.T) {
	a := New()

	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "c1",
		Documents:  []adapter.Document{{ID: "d1", Content: "a"}, {ID: "d2", Content: "b"}},
	})
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "c2",
		Documents:  []adapter.Document{{ID: "d3", Content: "c"}},
	})

	stats := a.Stats()
	if stats["c1"] != 2 {
		t.Fatalf("expected c1=2, got %d", stats["c1"])
	}
	if stats["c2"] != 1 {
		t.Fatalf("expected c2=1, got %d", stats["c2"])
	}
}

func TestSearchWithFilterEq(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang tutorial", Metadata: map[string]string{"lang": "go", "year": "2024"}},
			{ID: "d2", Content: "python tutorial", Metadata: map[string]string{"lang": "python", "year": "2023"}},
			{ID: "d3", Content: "golang advanced", Metadata: map[string]string{"lang": "go", "year": "2025"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "tutorial",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "lang", Op: "eq", Value: "go"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result with lang=go filter, got %d", sr.Total)
	}
	if sr.Results[0].ID != "d1" {
		t.Fatalf("expected d1, got %s", sr.Results[0].ID)
	}
}

func TestSearchWithFilterNeq(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "golang tutorial", Metadata: map[string]string{"lang": "go"}},
			{ID: "d2", Content: "python tutorial", Metadata: map[string]string{"lang": "python"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "tutorial",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "lang", Op: "neq", Value: "go"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result with lang!=go, got %d", sr.Total)
	}
	if sr.Results[0].ID != "d2" {
		t.Fatalf("expected d2, got %s", sr.Results[0].ID)
	}
}

func TestSearchWithFilterContains(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test document", Metadata: map[string]string{"tags": "golang,tutorial,beginner"}},
			{ID: "d2", Content: "test document", Metadata: map[string]string{"tags": "python,advanced"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "tags", Op: "contains", Value: "golang"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result, got %d", sr.Total)
	}
}

func TestSearchWithFilterIn(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"status": "published"}},
			{ID: "d2", Content: "test", Metadata: map[string]string{"status": "draft"}},
			{ID: "d3", Content: "test", Metadata: map[string]string{"status": "archived"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "status", Op: "in", Value: "published,draft"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 2 {
		t.Fatalf("expected 2 results, got %d", sr.Total)
	}
}

func TestSearchWithFilterGte(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"year": "2023"}},
			{ID: "d2", Content: "test", Metadata: map[string]string{"year": "2024"}},
			{ID: "d3", Content: "test", Metadata: map[string]string{"year": "2025"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "year", Op: "gte", Value: "2024"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 2 {
		t.Fatalf("expected 2 results with year>=2024, got %d", sr.Total)
	}
}

func TestSearchWithMultipleFilters(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"lang": "go", "year": "2024"}},
			{ID: "d2", Content: "test", Metadata: map[string]string{"lang": "go", "year": "2023"}},
			{ID: "d3", Content: "test", Metadata: map[string]string{"lang": "python", "year": "2024"}},
		},
	})

	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters: []adapter.Filter{
			{Field: "lang", Op: "eq", Value: "go"},
			{Field: "year", Op: "gte", Value: "2024"},
		},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result with lang=go AND year>=2024, got %d", sr.Total)
	}
	if sr.Results[0].ID != "d1" {
		t.Fatalf("expected d1, got %s", sr.Results[0].ID)
	}
}

func TestSearchWithFilterMissingField(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"lang": "go"}},
			{ID: "d2", Content: "test"}, // no metadata
		},
	})

	// eq on missing field → doc filtered out
	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "lang", Op: "eq", Value: "go"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result, got %d", sr.Total)
	}

	// neq on missing field → doc included
	sr, err = a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "lang", Op: "neq", Value: "go"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result (d2 with missing field), got %d", sr.Total)
	}
}

func TestSearchWithFilterLtLte(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"score": "10"}},
			{ID: "d2", Content: "test", Metadata: map[string]string{"score": "20"}},
			{ID: "d3", Content: "test", Metadata: map[string]string{"score": "30"}},
		},
	})

	// lt: score < 20
	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "score", Op: "lt", Value: "20"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result with score<20, got %d", sr.Total)
	}

	// lte: score <= 20
	sr, err = a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "score", Op: "lte", Value: "20"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 2 {
		t.Fatalf("expected 2 results with score<=20, got %d", sr.Total)
	}
}

func TestSearchWithFilterGtString(t *testing.T) {
	a := New()
	a.Ingest(context.Background(), &adapter.IngestRequest{
		Collection: "docs",
		Documents: []adapter.Document{
			{ID: "d1", Content: "test", Metadata: map[string]string{"level": "alpha"}},
			{ID: "d2", Content: "test", Metadata: map[string]string{"level": "beta"}},
			{ID: "d3", Content: "test", Metadata: map[string]string{"level": "gamma"}},
		},
	})

	// gt with string comparison: level > "beta"
	sr, err := a.Search(context.Background(), &adapter.SearchRequest{
		Query:      "test",
		Collection: "docs",
		Mode:       "bm25",
		TopK:       10,
		Filters:    []adapter.Filter{{Field: "level", Op: "gt", Value: "beta"}},
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sr.Total != 1 {
		t.Fatalf("expected 1 result with level>beta, got %d", sr.Total)
	}
	if sr.Results[0].ID != "d3" {
		t.Fatalf("expected d3, got %s", sr.Results[0].ID)
	}
}
