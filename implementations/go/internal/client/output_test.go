package client

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestOutputWriterJSON(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputJSON, out: &buf}

	result := &FindResult{
		Results: []ScoredDoc{
			{ID: "doc1", Content: "test content", Score: 0.95, Source: "test"},
		},
		Total: 1,
	}

	if err := w.WriteFind(result); err != nil {
		t.Fatalf("WriteFind failed: %v", err)
	}

	var decoded FindResult
	if err := json.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatalf("failed to decode JSON output: %v", err)
	}
	if decoded.Total != 1 {
		t.Fatalf("expected total=1, got %d", decoded.Total)
	}
	if len(decoded.Results) != 1 || decoded.Results[0].ID != "doc1" {
		t.Fatalf("unexpected results: %+v", decoded.Results)
	}
}

func TestOutputWriterTable(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputTable, out: &buf}

	result := &FindResult{
		Results: []ScoredDoc{
			{ID: "doc1", Content: "test content", Score: 0.95, Source: "test"},
		},
		Total:           1,
		RelatedEntities: []string{"entity1"},
	}

	if err := w.WriteFind(result); err != nil {
		t.Fatalf("WriteFind failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "doc1") {
		t.Fatalf("expected output to contain doc1, got: %s", output)
	}
	if !strings.Contains(output, "1 results") {
		t.Fatalf("expected output to contain result count, got: %s", output)
	}
	if !strings.Contains(output, "1 related entities") {
		t.Fatalf("expected output to contain related entities, got: %s", output)
	}
}

func TestOutputWriterStoreJSON(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputJSON, out: &buf}

	result := &StoreResult{Ingested: 3, IDs: []string{"a", "b", "c"}}
	if err := w.WriteStore(result, "test-col"); err != nil {
		t.Fatalf("WriteStore failed: %v", err)
	}

	var decoded StoreResult
	if err := json.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
	if decoded.Ingested != 3 {
		t.Fatalf("expected ingested=3, got %d", decoded.Ingested)
	}
}

func TestOutputWriterStoreTable(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputTable, out: &buf}

	result := &StoreResult{Ingested: 2, IDs: []string{"x", "y"}}
	if err := w.WriteStore(result, "my-col"); err != nil {
		t.Fatalf("WriteStore failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "2 documents") {
		t.Fatalf("expected count in output, got: %s", output)
	}
	if !strings.Contains(output, "my-col") {
		t.Fatalf("expected collection name in output, got: %s", output)
	}
}

func TestOutputWriterCompileJSON(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputJSON, out: &buf}

	result := &CompileResult{
		JobID:     "job-1",
		Processed: 10,
		Entities:  5,
		Relations: 3,
		Enriched:  true,
	}
	if err := w.WriteCompile(result); err != nil {
		t.Fatalf("WriteCompile failed: %v", err)
	}

	var decoded CompileResult
	if err := json.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
	if decoded.JobID != "job-1" {
		t.Fatalf("expected job_id=job-1, got %s", decoded.JobID)
	}
}

func TestOutputWriterCompileTable(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputTable, out: &buf}

	result := &CompileResult{
		JobID:     "job-42",
		Processed: 100,
		Entities:  20,
		Relations: 15,
		Enriched:  false,
	}
	if err := w.WriteCompile(result); err != nil {
		t.Fatalf("WriteCompile failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "job-42") {
		t.Fatalf("expected job_id in output, got: %s", output)
	}
	if !strings.Contains(output, "100 documents") {
		t.Fatalf("expected processed count in output, got: %s", output)
	}
}

func TestOutputWriterEntityJSON(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputJSON, out: &buf}

	result := &GetEntityResult{
		Entity: EntityInfo{
			ID: "e1", Name: "TestEntity", Type: "PERSON",
			Confidence: 0.9, SourceCount: 3, Collection: "col",
		},
		Outgoing: []RelationInfo{
			{SourceID: "e1", TargetID: "e2", RelationType: "KNOWS", Confidence: 0.8},
		},
	}
	if err := w.WriteEntity(result); err != nil {
		t.Fatalf("WriteEntity failed: %v", err)
	}

	var decoded GetEntityResult
	if err := json.NewDecoder(&buf).Decode(&decoded); err != nil {
		t.Fatalf("failed to decode JSON: %v", err)
	}
	if decoded.Entity.Name != "TestEntity" {
		t.Fatalf("expected entity name=TestEntity, got %s", decoded.Entity.Name)
	}
}

func TestOutputWriterQueryEntitiesTable(t *testing.T) {
	var buf bytes.Buffer
	w := &OutputWriter{format: OutputTable, out: &buf}

	result := &QueryEntitiesResult{
		Total: 2,
		Entities: []EntityInfo{
			{ID: "e1", Name: "Foo", Type: "ORG", Confidence: 0.85, Collection: "c1"},
			{ID: "e2", Name: "Bar", Type: "PERSON", Confidence: 0.72, Collection: "c1"},
		},
	}
	if err := w.WriteQueryEntities(result); err != nil {
		t.Fatalf("WriteQueryEntities failed: %v", err)
	}

	output := buf.String()
	if !strings.Contains(output, "2 entities") {
		t.Fatalf("expected entity count, got: %s", output)
	}
	if !strings.Contains(output, "Foo") || !strings.Contains(output, "Bar") {
		t.Fatalf("expected entity names in output, got: %s", output)
	}
}

func TestTruncate(t *testing.T) {
	tests := []struct {
		input   string
		maxLen  int
		wantEnd string
	}{
		{"short", 10, "short"},
		{"this is a very long string that should be truncated", 20, "this is a very lo..."},
	}
	for _, tt := range tests {
		got := truncate(tt.input, tt.maxLen)
		if tt.maxLen < len(tt.input) {
			if !strings.HasSuffix(got, "...") {
				t.Fatalf("expected truncation with ..., got: %q", got)
			}
		}
		if len(got) > tt.maxLen+3 {
			t.Fatalf("result too long: %q (maxLen=%d)", got, tt.maxLen)
		}
	}
}

func TestJoinStrings(t *testing.T) {
	if got := joinStrings([]string{"a", "b", "c"}, ", "); got != "a, b, c" {
		t.Fatalf("expected 'a, b, c', got %q", got)
	}
	if got := joinStrings(nil, ", "); got != "" {
		t.Fatalf("expected empty, got %q", got)
	}
}
