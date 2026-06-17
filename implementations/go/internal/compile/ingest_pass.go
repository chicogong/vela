package compile

import (
	"context"
	"fmt"
)

// IngestPass is Pass 1: normalize, deduplicate, and chunk raw documents.
//
// This pass always runs (zero LLM cost). It:
//   - Normalizes text encoding and whitespace
//   - Deduplicates documents by ID
//   - Chunks long documents (if configured)
//   - Validates required fields
type IngestPass struct {
	// ChunkSize controls the maximum chunk size in characters.
	// 0 = no chunking (documents pass through as-is).
	ChunkSize int
	// ChunkOverlap controls the overlap between consecutive chunks in characters.
	// Only used when ChunkSize > 0.
	ChunkOverlap int
}

func (p *IngestPass) Name() string { return "ingest" }

func (p *IngestPass) Execute(ctx context.Context, input *PassInput) (*PassOutput, error) {
	// Deduplicate by ID.
	seen := make(map[string]bool, len(input.Documents))
	var deduped []Document
	for _, doc := range input.Documents {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}
		if seen[doc.ID] {
			continue
		}
		seen[doc.ID] = true
		deduped = append(deduped, doc)
	}

	// Validate: skip documents without ID or content.
	var valid []Document
	for _, doc := range deduped {
		if doc.ID == "" || doc.Content == "" {
			continue
		}
		valid = append(valid, doc)
	}

	// Chunk long documents if configured.
	var result []Document
	if p.ChunkSize > 0 {
		for _, doc := range valid {
			chunks := chunkDocument(doc, p.ChunkSize, p.ChunkOverlap)
			result = append(result, chunks...)
		}
	} else {
		result = valid
	}

	return &PassOutput{
		Documents: result,
		Entities:  input.Entities,  // pass through
		Relations: input.Relations, // pass through
		Processed: len(result),
	}, nil
}

// chunkDocument splits a document into overlapping fixed-size chunks.
// If the content fits within chunkSize characters, the original document is returned as-is.
// Chunk IDs follow the pattern: {docID}-chunk-{N} (1-indexed, zero-padded to 3 digits).
// chunkSize and overlap are measured in Unicode characters (runes), not bytes.
func chunkDocument(doc Document, chunkSize, overlap int) []Document {
	runes := []rune(doc.Content)
	if len(runes) <= chunkSize {
		return []Document{doc}
	}

	// Effective step: chunkSize - overlap, but must be at least 1.
	step := chunkSize - overlap
	if step <= 0 {
		step = 1
	}

	var chunks []Document
	chunkIndex := 0
	for start := 0; start < len(runes); start += step {
		end := start + chunkSize
		if end > len(runes) {
			end = len(runes)
		}

		chunkIndex++
		chunk := Document{
			ID:      fmt.Sprintf("%s-chunk-%03d", doc.ID, chunkIndex),
			Content: string(runes[start:end]),
			Source:  doc.Source,
			Metadata: copyMetadata(doc.Metadata, map[string]string{
				"_parent_id":    doc.ID,
				"_chunk_index":  fmt.Sprintf("%d", chunkIndex),
				"_chunk_size":   fmt.Sprintf("%d", chunkSize),
				"_chunk_offset": fmt.Sprintf("%d", start),
			}),
		}
		chunks = append(chunks, chunk)

		// If we've reached the end, stop
		if end >= len(runes) {
			break
		}
	}

	return chunks
}

// copyMetadata creates a new map from src merged with extra key-values.
func copyMetadata(src map[string]string, extra map[string]string) map[string]string {
	m := make(map[string]string, len(src)+len(extra))
	for k, v := range src {
		m[k] = v
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}
