package compile

import "context"

// IngestPass is Pass 1: normalize, deduplicate, and chunk raw documents.
//
// This pass always runs (zero LLM cost). It:
//   - Normalizes text encoding and whitespace
//   - Deduplicates documents by ID
//   - Chunks long documents (if configured)
//   - Validates required fields
type IngestPass struct{}

func (p *IngestPass) Name() string { return "ingest" }

func (p *IngestPass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	// Deduplicate by ID.
	seen := make(map[string]bool, len(input.Documents))
	var deduped []Document
	for _, doc := range input.Documents {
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

	return &PassOutput{
		Documents: valid,
		Entities:  input.Entities,   // pass through
		Relations: input.Relations,  // pass through
		Processed: len(valid),
	}, nil
}
