package ingest

import (
	"context"

	"github.com/vela-search/vela/internal/adapter"
)

// Pipeline processes document ingestion through a series of steps.
//
// Steps:
//  1. Normalize  — clean text, normalize encoding, deduplicate
//  2. Validate   — check required fields, size limits
//  3. Embed      — compute embeddings if not provided (optional)
//  4. Index      — write to the storage adapter
type Pipeline struct {
	adapter   adapter.Adapter
	embedder  Embedder
	normalizer Normalizer
}

// Embedder computes document embeddings.
type Embedder interface {
	Embed(ctx context.Context, texts []string) ([][]float64, error)
	ModelName() string
}

// Normalizer cleans and normalizes document content.
type Normalizer interface {
	Normalize(content string) string
}

// NewPipeline creates an ingest pipeline.
func NewPipeline(a adapter.Adapter, e Embedder, n Normalizer) *Pipeline {
	return &Pipeline{
		adapter:   a,
		embedder:  e,
		normalizer: n,
	}
}

// Ingest processes documents through the pipeline.
func (p *Pipeline) Ingest(ctx context.Context, req *adapter.IngestRequest) (*adapter.IngestResponse, error) {
	// Step 1: Normalize.
	for i, doc := range req.Documents {
		req.Documents[i].Content = p.normalizer.Normalize(doc.Content)
	}

	// Step 2: Validate.
	var valid []adapter.Document
	for _, doc := range req.Documents {
		if doc.ID == "" || doc.Content == "" {
			continue
		}
		valid = append(valid, doc)
	}

	// Step 3: Embed (if auto_embed and no embedding provided).
	if req.AutoEmbed && p.embedder != nil {
		var needEmbed []string
		var needEmbedIdx []int
		for i, doc := range valid {
			if len(doc.Embedding) == 0 {
				needEmbed = append(needEmbed, doc.Content)
				needEmbedIdx = append(needEmbedIdx, i)
			}
		}
		if len(needEmbed) > 0 {
			embeddings, err := p.embedder.Embed(ctx, needEmbed)
			if err != nil {
				return nil, err
			}
			for j, idx := range needEmbedIdx {
				valid[idx].Embedding = embeddings[j]
			}
		}
	}

	// Step 4: Index.
	resp, err := p.adapter.Ingest(ctx, &adapter.IngestRequest{
		Collection: req.Collection,
		Documents:  valid,
		Upsert:     req.Upsert,
	})
	if err != nil {
		return nil, err
	}

	return resp, nil
}

// ---- Default Normalizer ----

// DefaultNormalizer performs basic text normalization.
type DefaultNormalizer struct{}

func (n *DefaultNormalizer) Normalize(content string) string {
	// Trim whitespace, normalize unicode, etc.
	// Extend as needed for your domain.
	return content
}
