package compile

import (
	"context"
	"testing"
)

// mockLLMClient implements LLMClient for testing.
type mockLLMClient struct {
	extractResult    []Entity
	extractRelations []Relation
	extractErr       error
	conflictDecision string
	conflictErr      error
	// Track which entities were sent to ResolveConflict
	conflictInput [][]Entity
}

func (m *mockLLMClient) ExtractEntities(_ context.Context, _ string) ([]Entity, []Relation, error) {
	return m.extractResult, m.extractRelations, m.extractErr
}

func (m *mockLLMClient) ResolveConflict(_ context.Context, entities []Entity) (string, error) {
	m.conflictInput = append(m.conflictInput, entities)
	return m.conflictDecision, m.conflictErr
}

func TestEnrichPassConflictMerge(t *testing.T) {
	// Two documents extract the same entity with different info
	mock := &mockLLMClient{
		conflictDecision: "merge",
	}

	pass := &EnrichPass{
		llm: mock,
		opts: Options{
			EnableEnrich:              true,
			EntityConfidenceThreshold: 0.5,
			ConflictStrategy:          "merge",
		},
	}

	// Simulate two entities with same ID but different sources
	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "doc1", Content: "text1"},
			{ID: "doc2", Content: "text2"},
		},
		Entities: []Entity{
			{ID: "go-lang", Name: "Go", Type: "language", Confidence: 0.9, SourceIDs: []string{"doc1"}, Collection: "tech"},
			{ID: "go-lang", Name: "Golang", Type: "language", Confidence: 0.8, SourceIDs: []string{"doc2"}, Aliases: []string{"Go"}, Collection: "tech"},
		},
		Collection: "tech",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Should have merged into one entity
	if len(output.Entities) != 1 {
		t.Fatalf("expected 1 merged entity, got %d: %+v", len(output.Entities), output.Entities)
	}

	merged := output.Entities[0]
	if merged.ID != "go-lang" {
		t.Fatalf("wrong entity ID: %s", merged.ID)
	}
	if merged.SourceCount != 2 {
		t.Fatalf("expected SourceCount=2, got %d", merged.SourceCount)
	}
	if len(merged.SourceIDs) != 2 {
		t.Fatalf("expected 2 SourceIDs, got %d: %+v", len(merged.SourceIDs), merged.SourceIDs)
	}
	if merged.Confidence != 0.9 {
		t.Fatalf("expected max confidence 0.9, got %f", merged.Confidence)
	}
	// Should have aliases from second variant
	if len(merged.Aliases) < 1 {
		t.Fatalf("expected aliases, got %v", merged.Aliases)
	}
}

func TestEnrichPassConflictFlag(t *testing.T) {
	mock := &mockLLMClient{
		conflictDecision: "flag",
	}

	pass := &EnrichPass{
		llm: mock,
		opts: Options{
			EnableEnrich:              true,
			EntityConfidenceThreshold: 0.5,
			ConflictStrategy:          "flag",
		},
	}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{{ID: "doc1", Content: "text1"}},
		Entities: []Entity{
			{ID: "rust", Name: "Rust", Type: "language", Confidence: 0.95, SourceIDs: []string{"d1"}, Collection: "tech"},
			{ID: "rust", Name: "Rust-lang", Type: "language", Confidence: 0.8, SourceIDs: []string{"d2"}, Collection: "tech"},
		},
		Collection: "tech",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Entity should still exist (not removed by flag)
	if len(output.Entities) != 2 {
		t.Fatalf("expected 2 entities (flag keeps both), got %d", len(output.Entities))
	}

	// Should have a warning about the flag
	if len(output.Warnings) == 0 {
		t.Fatal("expected at least one warning for flagged conflict")
	}
}

func TestEnrichPassConflictKeepBoth(t *testing.T) {
	mock := &mockLLMClient{
		conflictDecision: "keep_both",
	}

	pass := &EnrichPass{
		llm: mock,
		opts: Options{
			EnableEnrich:              true,
			EntityConfidenceThreshold: 0.5,
			ConflictStrategy:          "keep_both",
		},
	}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{{ID: "doc1", Content: "text1"}},
		Entities: []Entity{
			{ID: "ts", Name: "TypeScript", Type: "language", Confidence: 0.9, SourceIDs: []string{"d1", "d2"}, Collection: "tech"},
		},
		Collection: "tech",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Entity should remain as-is
	if len(output.Entities) != 1 {
		t.Fatalf("expected 1 entity, got %d", len(output.Entities))
	}
}

func TestEnrichPassNoConflict(t *testing.T) {
	mock := &mockLLMClient{
		extractResult: []Entity{
			{ID: "python", Name: "Python", Type: "language", Confidence: 0.95},
		},
		conflictDecision: "merge",
	}

	pass := &EnrichPass{
		llm: mock,
		opts: Options{
			EnableEnrich:              true,
			EntityConfidenceThreshold: 0.5,
			ConflictStrategy:          "merge",
		},
	}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents:  []Document{{ID: "doc1", Content: "Python is great"}},
		Collection: "tech",
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// Single-source entity — no conflict, no ResolveConflict call
	if len(mock.conflictInput) != 0 {
		t.Fatalf("expected no conflict resolution calls, got %d", len(mock.conflictInput))
	}
	if len(output.Entities) != 1 {
		t.Fatalf("expected 1 entity, got %d", len(output.Entities))
	}
}
