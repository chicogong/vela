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
