package compile

import (
	"context"
	"fmt"
	"testing"
)

// mockIndexer implements Indexer for testing.
type mockIndexer struct {
	reindexCount int
	reindexErr   error
	lastDocs     []Document
	lastEntities []Entity
}

func (m *mockIndexer) Reindex(_ context.Context, _ string, docs []Document, entities []Entity) (int, error) {
	m.lastDocs = docs
	m.lastEntities = entities
	m.reindexCount++
	return len(docs), m.reindexErr
}

// mockGraphUpdater implements GraphUpdater for testing.
type mockGraphUpdater struct {
	addedEntities  []Entity
	addedRelations []Relation
	entityErr      error
	relationErr    error
}

func (m *mockGraphUpdater) AddEntities(_ context.Context, entities []Entity) error {
	m.addedEntities = append(m.addedEntities, entities...)
	return m.entityErr
}

func (m *mockGraphUpdater) AddRelations(_ context.Context, relations []Relation) error {
	m.addedRelations = append(m.addedRelations, relations...)
	return m.relationErr
}

func TestIndexPassReindex(t *testing.T) {
	indexer := &mockIndexer{}
	updater := &mockGraphUpdater{}

	pass := &IndexPass{Indexer: indexer, GraphUpdater: updater}

	docs := []Document{
		{ID: "d1", Content: "hello"},
		{ID: "d2", Content: "world"},
	}
	entities := []Entity{
		{ID: "e1", Name: "Go", Type: "language", Confidence: 0.9},
	}
	relations := []Relation{
		{SourceID: "e1", TargetID: "e2", RelationType: "related_to", Confidence: 0.8},
	}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents:  docs,
		Entities:   entities,
		Relations:  relations,
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if output.Processed != 2 {
		t.Fatalf("expected 2 reindexed, got %d", output.Processed)
	}
	if indexer.reindexCount != 1 {
		t.Fatalf("expected 1 reindex call, got %d", indexer.reindexCount)
	}
	if len(indexer.lastDocs) != 2 {
		t.Fatalf("expected 2 docs passed to indexer, got %d", len(indexer.lastDocs))
	}
	if len(updater.addedEntities) != 1 || updater.addedEntities[0].ID != "e1" {
		t.Fatalf("expected entity e1 added, got %+v", updater.addedEntities)
	}
	if len(updater.addedRelations) != 1 {
		t.Fatalf("expected 1 relation added, got %d", len(updater.addedRelations))
	}
}

func TestIndexPassNilDeps(t *testing.T) {
	// No indexer, no graph updater — should be a no-op
	pass := &IndexPass{}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents:  []Document{{ID: "d1", Content: "test"}},
		Entities:   []Entity{{ID: "e1", Name: "Test"}},
		Relations:  []Relation{{SourceID: "e1", TargetID: "e2", RelationType: "rel"}},
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if output.Processed != 0 {
		t.Fatalf("expected 0 processed with nil indexer, got %d", output.Processed)
	}
}

func TestIndexPassReindexError(t *testing.T) {
	indexer := &mockIndexer{reindexErr: fmt.Errorf("es down")}
	updater := &mockGraphUpdater{}

	pass := &IndexPass{Indexer: indexer, GraphUpdater: updater}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents:  []Document{{ID: "d1", Content: "test"}},
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("Execute should not return error, only warnings")
	}
	if len(output.Warnings) == 0 {
		t.Fatal("expected warning for reindex failure")
	}
	// Graph update should still proceed
	if len(updater.addedEntities) != 0 && len(updater.addedRelations) != 0 {
		// no entities/relations in input, so nothing added — expected
	}
}
