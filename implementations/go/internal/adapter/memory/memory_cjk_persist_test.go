package memory

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/chicogong/vela/internal/adapter"
)

func TestBM25CJKAndBilingualSearch(t *testing.T) {
	a := New()
	defer a.Close()
	ctx := context.Background()

	_, err := a.Ingest(ctx, &adapter.IngestRequest{
		Collection: "zh",
		Documents: []adapter.Document{
			{ID: "d1", Content: "Vela 是一个支持混合检索与知识编译的 Go 引擎。"},
			{ID: "d2", Content: "今天天气不错，适合去公园散步。"},
			{ID: "d3", Content: "混合检索结合了 BM25 与向量 kNN 召回。"},
		},
	})
	if err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}

	// Query pure Chinese phrase that does not have spaces
	sr, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "zh",
		Query:      "知识编译",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("Search failed: %v", err)
	}
	if len(sr.Results) == 0 || sr.Results[0].ID != "d1" {
		t.Fatalf("expected d1 ranked first for '知识编译', got %+v", sr.Results)
	}

	// Query mixed bilingual terms
	sr2, err := a.Search(ctx, &adapter.SearchRequest{
		Collection: "zh",
		Query:      "BM25 混合检索",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil {
		t.Fatalf("bilingual Search failed: %v", err)
	}
	if len(sr2.Results) < 2 || sr2.Results[0].ID != "d3" {
		t.Fatalf("expected d3 ranked first for 'BM25 混合检索', got %+v", sr2.Results)
	}
}

func TestMemoryAdapterPersistenceRoundTrip(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "vela-memory.json")
	ctx := context.Background()

	a1, err := NewWithPersistence(storePath)
	if err != nil {
		t.Fatalf("NewWithPersistence create failed: %v", err)
	}
	_, err = a1.Ingest(ctx, &adapter.IngestRequest{
		Collection: "notes",
		Documents: []adapter.Document{
			{ID: "n1", Content: "local embedded retrieval", Metadata: map[string]string{"tag": "core"}, Embedding: []float64{1, 0}},
			{ID: "n2", Content: "temporary draft", Metadata: map[string]string{"tag": "tmp"}},
		},
	})
	if err != nil {
		t.Fatalf("Ingest failed: %v", err)
	}
	if _, err := a1.Delete(ctx, &adapter.DeleteRequest{Collection: "notes", IDs: []string{"n2"}}); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	if err := a1.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}

	// Reload from disk in a fresh Adapter instance
	a2, err := NewWithPersistence(storePath)
	if err != nil {
		t.Fatalf("NewWithPersistence reload failed: %v", err)
	}
	defer a2.Close()

	docs, err := a2.ListDocuments(ctx, "notes", 0)
	if err != nil {
		t.Fatalf("ListDocuments failed: %v", err)
	}
	if len(docs) != 1 || docs[0].ID != "n1" || docs[0].Metadata["tag"] != "core" {
		t.Fatalf("unexpected hydrated docs: %+v", docs)
	}

	sr, err := a2.Search(ctx, &adapter.SearchRequest{
		Collection: "notes",
		Query:      "embedded retrieval",
		Mode:       "bm25",
		TopK:       5,
	})
	if err != nil || len(sr.Results) != 1 || sr.Results[0].ID != "n1" {
		t.Fatalf("search after reload failed: %+v (err=%v)", sr, err)
	}
}
