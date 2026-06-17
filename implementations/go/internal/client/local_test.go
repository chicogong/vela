package client

import (
	"context"
	"testing"
	"time"

	"github.com/chicogong/vela/internal/config"
	"github.com/chicogong/vela/internal/entity"
)

func newTestLocalClient() *LocalClient {
	cfg := config.DefaultConfig()
	cfg.Storage.Type = "memory"
	cfg.Embedding.Enabled = false
	cfg.EntityGraph.Persist = false
	return NewLocalClient(cfg)
}

func TestLocalClientStore(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	result, err := client.Store(context.Background(), &StoreParams{
		Collection: "test-col",
		Documents: []Document{
			{ID: "d1", Content: "Hello world", Source: "test"},
			{ID: "d2", Content: "Goodbye world", Source: "test"},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Ingested != 2 {
		t.Fatalf("expected 2 ingested, got %d", result.Ingested)
	}
	if len(result.IDs) != 2 {
		t.Fatalf("expected 2 IDs, got %d", len(result.IDs))
	}
}

func TestLocalClientStoreUpsert(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	// First insert
	client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "v1"}},
	})

	// Upsert (overwrite)
	result, err := client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "v2"}},
		Upsert:     true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Ingested != 1 {
		t.Fatalf("expected 1 ingested on upsert, got %d", result.Ingested)
	}
}

func TestLocalClientFind(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents: []Document{
			{ID: "d1", Content: "golang programming language"},
			{ID: "d2", Content: "python data science"},
		},
	})

	result, err := client.Find(context.Background(), &FindParams{
		Query:      "golang",
		Collection: "test",
		Mode:       "bm25",
		TopK:       10,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("expected results from find")
	}
}

func TestLocalClientFindDefaultMode(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "hello world"}},
	})

	// Mode="" should default to "hybrid"
	result, err := client.Find(context.Background(), &FindParams{
		Query:      "hello",
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("expected results with default mode")
	}
}

func TestLocalClientFindDefaultTopK(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "test content"}},
	})

	// TopK=0 should default to 10
	result, err := client.Find(context.Background(), &FindParams{
		Query:      "test",
		Collection: "test",
		Mode:       "bm25",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = result // just verify no panic
}

func TestLocalClientFindWithEntityExpansion(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	// Manually add entities to the graph
	client.graph.AddEntity(&entity.Entity{ID: "d1", Name: "TestEntity", Type: "concept"})

	client.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "test content"}},
	})

	result, err := client.Find(context.Background(), &FindParams{
		Query:          "test",
		Collection:     "test",
		Mode:           "bm25",
		ExpandEntities: true,
		RelationDepth:  2,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total == 0 {
		t.Fatal("expected results")
	}
}

func TestLocalClientGetEntity(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.graph.AddEntity(&entity.Entity{
		ID: "e1", Name: "Go", Type: "technology",
		Confidence: 0.95, SourceCount: 5, Collection: "lang",
	})

	result, err := client.GetEntity(context.Background(), &GetEntityParams{
		ID:               "e1",
		IncludeRelations: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Entity.Name != "Go" {
		t.Fatalf("expected entity name 'Go', got %q", result.Entity.Name)
	}
	if result.Entity.Type != "technology" {
		t.Fatalf("expected entity type 'technology', got %q", result.Entity.Type)
	}
}

func TestLocalClientGetEntityNotFound(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	_, err := client.GetEntity(context.Background(), &GetEntityParams{ID: "nonexistent"})
	if err == nil {
		t.Fatal("expected error for nonexistent entity")
	}
}

func TestLocalClientGetEntityWithRelations(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.graph.AddEntity(&entity.Entity{ID: "a", Name: "A", Type: "person"})
	client.graph.AddEntity(&entity.Entity{ID: "b", Name: "B", Type: "person"})
	client.graph.AddRelation(&entity.Relation{SourceID: "a", TargetID: "b", RelationType: "knows", Confidence: 0.8})

	result, err := client.GetEntity(context.Background(), &GetEntityParams{
		ID:               "a",
		IncludeRelations: true,
		RelationDepth:    2,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Outgoing) != 1 {
		t.Fatalf("expected 1 outgoing relation, got %d", len(result.Outgoing))
	}
	if result.Outgoing[0].RelationType != "knows" {
		t.Fatalf("expected 'knows' relation, got %q", result.Outgoing[0].RelationType)
	}
}

func TestLocalClientQueryEntities(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.graph.AddEntity(&entity.Entity{ID: "e1", Name: "Go", Type: "technology", Confidence: 0.95, Collection: "lang"})
	client.graph.AddEntity(&entity.Entity{ID: "e2", Name: "Python", Type: "technology", Confidence: 0.90, Collection: "lang"})
	client.graph.AddEntity(&entity.Entity{ID: "e3", Name: "Alice", Type: "person", Confidence: 0.80, Collection: "people"})

	result, err := client.QueryEntities(context.Background(), &QueryEntitiesParams{
		Collection: "lang",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total != 2 {
		t.Fatalf("expected 2 entities in 'lang', got %d", result.Total)
	}
}

func TestLocalClientQueryEntitiesWithFilters(t *testing.T) {
	client := newTestLocalClient()
	defer client.Close()

	client.graph.AddEntity(&entity.Entity{ID: "e1", Name: "Go", Type: "technology", Confidence: 0.95, SourceCount: 5, Collection: "lang"})
	client.graph.AddEntity(&entity.Entity{ID: "e2", Name: "Low", Type: "technology", Confidence: 0.3, SourceCount: 1, Collection: "lang"})

	result, err := client.QueryEntities(context.Background(), &QueryEntitiesParams{
		Collection:    "lang",
		EntityType:    "technology",
		MinConfidence: 0.5,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Total != 1 {
		t.Fatalf("expected 1 entity with confidence >= 0.5, got %d", result.Total)
	}
}

func TestLocalClientCompileWithoutEnrich(t *testing.T) {
	c := newTestLocalClient()
	defer c.Close()

	c.Store(context.Background(), &StoreParams{
		Collection: "test",
		Documents:  []Document{{ID: "d1", Content: "Hello world", Source: "test"}},
	})

	result, err := c.Compile(context.Background(), &CompileParams{
		Collection:   "test",
		EnableEnrich: false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.JobID == "" {
		t.Fatal("expected job_id to be set")
	}

	// Poll until compile completes (async)
	var status *CompileStatusResult
	for i := 0; i < 20; i++ {
		status, err = c.CompileStatus(context.Background(), &CompileStatusParams{JobID: result.JobID})
		if err != nil {
			t.Fatalf("compile status error: %v", err)
		}
		if status.Status == "completed" || status.Status == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if status.Status != "completed" {
		t.Fatalf("expected completed, got %s (error: %s)", status.Status, status.Error)
	}
	if status.Processed == 0 {
		t.Fatal("expected processed > 0")
	}
	if status.Enriched != false {
		t.Fatal("expected enriched=false")
	}
}

func TestLocalClientClose(t *testing.T) {
	client := newTestLocalClient()
	if err := client.Close(); err != nil {
		t.Fatalf("unexpected error on close: %v", err)
	}
}

// Ensure LocalClient implements Client interface at compile time.
var _ Client = (*LocalClient)(nil)
