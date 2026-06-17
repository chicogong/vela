package compile

import (
	"context"
	"strings"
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
		Documents: []Document{{ID: "d1", Content: "test"}},
		Entities:  []Entity{{ID: "e1", Name: "Go"}},
		Relations: []Relation{{SourceID: "e1", TargetID: "e2", RelationType: "rel"}},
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

// --- Chunking tests ---

func TestChunkNoChunkingWhenSizeFits(t *testing.T) {
	pass := &IngestPass{ChunkSize: 100, ChunkOverlap: 10}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: "short document", Source: "test"},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(output.Documents) != 1 {
		t.Fatalf("expected 1 document (no chunking needed), got %d", len(output.Documents))
	}
	if output.Documents[0].ID != "d1" {
		t.Fatalf("expected original ID 'd1', got %q", output.Documents[0].ID)
	}
}

func TestChunkSplitsLongDocument(t *testing.T) {
	pass := &IngestPass{ChunkSize: 10, ChunkOverlap: 2}

	longContent := "abcdefghijklmnop" // 16 chars
	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "doc1", Content: longContent, Source: "test", Metadata: map[string]string{"lang": "en"}},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// chunkSize=10, overlap=2, step=8
	// chunk 1: [0:10]  = "abcdefghij"
	// chunk 2: [8:16]  = "ijklmnop"
	if len(output.Documents) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(output.Documents))
	}

	// Verify chunk IDs
	if output.Documents[0].ID != "doc1-chunk-001" {
		t.Errorf("expected chunk ID 'doc1-chunk-001', got %q", output.Documents[0].ID)
	}
	if output.Documents[1].ID != "doc1-chunk-002" {
		t.Errorf("expected chunk ID 'doc1-chunk-002', got %q", output.Documents[1].ID)
	}

	// Verify content
	if output.Documents[0].Content != "abcdefghij" {
		t.Errorf("expected chunk 1 content 'abcdefghij', got %q", output.Documents[0].Content)
	}
	if output.Documents[1].Content != "ijklmnop" {
		t.Errorf("expected chunk 2 content 'ijklmnop', got %q", output.Documents[1].Content)
	}

	// Verify metadata: original preserved + chunk metadata added
	if output.Documents[0].Metadata["lang"] != "en" {
		t.Errorf("expected original metadata preserved, got %v", output.Documents[0].Metadata)
	}
	if output.Documents[0].Metadata["_parent_id"] != "doc1" {
		t.Errorf("expected _parent_id=doc1, got %q", output.Documents[0].Metadata["_parent_id"])
	}
	if output.Documents[0].Metadata["_chunk_index"] != "1" {
		t.Errorf("expected _chunk_index=1, got %q", output.Documents[0].Metadata["_chunk_index"])
	}
	if output.Documents[0].Metadata["_chunk_size"] != "10" {
		t.Errorf("expected _chunk_size=10, got %q", output.Documents[0].Metadata["_chunk_size"])
	}
	if output.Documents[0].Metadata["_chunk_offset"] != "0" {
		t.Errorf("expected _chunk_offset=0, got %q", output.Documents[0].Metadata["_chunk_offset"])
	}
}

func TestChunkMultipleDocuments(t *testing.T) {
	pass := &IngestPass{ChunkSize: 5, ChunkOverlap: 1}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "a", Content: "abcde"},     // exactly fits, no chunking
			{ID: "b", Content: "abcdefghij"}, // 10 chars, needs chunking
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// "abcde" fits in 5 → 1 doc (unchunked)
	// "abcdefghij" (10 chars): chunkSize=5, overlap=1, step=4
	//   chunk 1: [0:5]  = "abcde"
	//   chunk 2: [4:9]  = "efghi"
	//   chunk 3: [8:10] = "ij"
	if len(output.Documents) != 4 {
		t.Fatalf("expected 4 documents (1 unchunked + 3 chunks), got %d", len(output.Documents))
	}

	// First doc should not be chunked
	if output.Documents[0].ID != "a" {
		t.Errorf("expected doc 'a' unchunked, got %q", output.Documents[0].ID)
	}
	// Second doc chunks
	if output.Documents[1].ID != "b-chunk-001" {
		t.Errorf("expected first chunk of 'b', got %q", output.Documents[1].ID)
	}
	if output.Documents[2].Content != "efghi" {
		t.Errorf("expected chunk 2 'efghi', got %q", output.Documents[2].Content)
	}
	if output.Documents[3].Content != "ij" {
		t.Errorf("expected chunk 3 'ij', got %q", output.Documents[3].Content)
	}
}

func TestChunkZeroSizeNoChunking(t *testing.T) {
	pass := &IngestPass{ChunkSize: 0}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: strings.Repeat("x", 10000)},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(output.Documents) != 1 {
		t.Fatalf("expected 1 document (chunking disabled), got %d", len(output.Documents))
	}
	if output.Documents[0].ID != "d1" {
		t.Fatalf("expected original ID, got %q", output.Documents[0].ID)
	}
}

func TestChunkOverlapGreaterThanSize(t *testing.T) {
	// overlap >= chunkSize should degrade to step=1
	pass := &IngestPass{ChunkSize: 5, ChunkOverlap: 10}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: "abcdefghij"}, // 10 chars
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	// chunkSize=5, overlap=10 → step = max(5-10, 1) = 1
	// This creates character-by-character chunks, which is extreme but valid.
	// chunk 1: [0:5]  = "abcde"
	// chunk 2: [1:6]  = "bcdef"
	// ... up to chunk 6: [5:10] = "fghij"
	if len(output.Documents) != 6 {
		t.Fatalf("expected 6 chunks (step=1), got %d", len(output.Documents))
	}
}

func TestChunkIDFormat(t *testing.T) {
	// 16 chars, chunkSize=5, overlap=0 → step=5
	// chunk 1: [0:5] = "abcde"
	// chunk 2: [5:10] = "fghij"
	// chunk 3: [10:15] = "klmno"
	// chunk 4: [15:16] = "p"
	chunks := chunkDocument(Document{ID: "my-doc", Content: "abcdefghijklmnop"}, 5, 0)

	if len(chunks) != 4 {
		t.Fatalf("expected 4 chunks, got %d", len(chunks))
	}

	expected := "my-doc-chunk-001"
	if chunks[0].ID != expected {
		t.Errorf("expected chunk ID %q, got %q", expected, chunks[0].ID)
	}
	if chunks[3].ID != "my-doc-chunk-004" {
		t.Errorf("expected last chunk ID 'my-doc-chunk-004', got %q", chunks[3].ID)
	}
	if chunks[3].Content != "p" {
		t.Errorf("expected last chunk content 'p', got %q", chunks[3].Content)
	}
}

func TestChunkExactMultiple(t *testing.T) {
	pass := &IngestPass{ChunkSize: 5, ChunkOverlap: 0}

	content := "abcdefghij" // 10 chars = exactly 2 chunks of 5
	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{ID: "d1", Content: content},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	if len(output.Documents) != 2 {
		t.Fatalf("expected 2 chunks, got %d", len(output.Documents))
	}
	if output.Documents[0].Content != "abcde" {
		t.Errorf("expected 'abcde', got %q", output.Documents[0].Content)
	}
	if output.Documents[1].Content != "fghij" {
		t.Errorf("expected 'fghij', got %q", output.Documents[1].Content)
	}
}

func TestChunkPreservesSourceAndMetadata(t *testing.T) {
	pass := &IngestPass{ChunkSize: 5, ChunkOverlap: 0}

	output, err := pass.Execute(context.Background(), &PassInput{
		Documents: []Document{
			{
				ID:       "d1",
				Content:  "abcdefghij",
				Source:   "wiki",
				Metadata: map[string]string{"author": "test"},
			},
		},
	})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}

	for _, chunk := range output.Documents {
		if chunk.Source != "wiki" {
			t.Errorf("expected Source='wiki', got %q", chunk.Source)
		}
		if chunk.Metadata["author"] != "test" {
			t.Errorf("expected original metadata 'author=test', got %v", chunk.Metadata)
		}
	}
}

func TestChunkEmptyInput(t *testing.T) {
	pass := &IngestPass{ChunkSize: 100, ChunkOverlap: 10}

	output, err := pass.Execute(context.Background(), &PassInput{})
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	if len(output.Documents) != 0 {
		t.Fatalf("expected 0 documents, got %d", len(output.Documents))
	}
	if output.Processed != 0 {
		t.Fatalf("expected Processed=0, got %d", output.Processed)
	}
}
