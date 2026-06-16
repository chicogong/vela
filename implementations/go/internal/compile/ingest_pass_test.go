package compile

import (
	"context"
	"testing"
)

func TestIngestPassDedup(t *testing.T) {
	pass := &IngestPass{}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: "first"},
			{ID: "d2", Content: "second"},
			{ID: "d1", Content: "duplicate"},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if output.Processed != 2 {
		t.Fatalf("expected 2 after dedup, got %d", output.Processed)
	}
	if len(output.Documents) != 2 {
		t.Fatalf("expected 2 documents, got %d", len(output.Documents))
	}
	// First occurrence should win
	if output.Documents[0].Content != "first" {
		t.Fatalf("expected first occurrence content, got %s", output.Documents[0].Content)
	}
}

func TestIngestPassValidation(t *testing.T) {
	pass := &IngestPass{}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: "valid"},
			{ID: "", Content: "no id"},
			{ID: "d3", Content: ""},
			{ID: "d4", Content: "also valid"},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if output.Processed != 2 {
		t.Fatalf("expected 2 valid docs, got %d", output.Processed)
	}
}

func TestIngestPassPassthrough(t *testing.T) {
	pass := &IngestPass{}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents:  []Document{{ID: "d1", Content: "test"}},
		Entities:   []Entity{{ID: "e1", Name: "Go"}},
		Relations:  []Relation{{SourceID: "e1", TargetID: "e2", RelationType: "rel"}},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(output.Entities) != 1 {
		t.Fatalf("expected entities passed through, got %d", len(output.Entities))
	}
	if len(output.Relations) != 1 {
		t.Fatalf("expected relations passed through, got %d", len(output.Relations))
	}
}
