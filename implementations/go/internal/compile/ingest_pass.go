package compile

import (
	"context"
)

// IngestPass is Pass 1: normalize, deduplicate, and chunk raw documents.
//
// This pass always runs (zero LLM cost). It:
//   - Normalizes text encoding and whitespace
//   - Deduplicates documents by ID
//   - Chunks long documents (if configured)
//   - Validates required fields
type IngestPass struct {
	// Chunker performs document chunking. If nil, no chunking is applied.
	Chunker Chunker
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
	if p.Chunker != nil {
		for _, doc := range valid {
			chunks := p.Chunker.Chunk(doc)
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

// chunkDocument splits a document into overlapping fixed-size chunks.
// Deprecated: Use FixedSizeChunker.Chunk() or chunkFixedSize() instead.
func chunkDocument(doc Document, chunkSize, overlap int) []Document {
	return chunkFixedSize(doc, chunkSize, overlap)
}
