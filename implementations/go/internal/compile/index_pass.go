package compile

import (
	"context"
	"fmt"
)

// IndexPass is Pass 3: index compiled pages into the retrieval backend.
//
// This pass always runs. It:
//   - Writes compiled documents (with entity metadata) to the storage adapter
//   - Updates the entity graph with extracted relations
//   - Marks the compilation as complete
//
// The actual indexing is delegated to the Adapter (ES/Infinity/Qdrant/Memory).
type IndexPass struct {
	// Indexer is called to write compiled documents back to the adapter.
	// If nil, documents are not re-indexed (useful for dry-run).
	Indexer Indexer
	// GraphUpdater is called to add entities and relations to the graph.
	// If nil, the graph is not updated.
	GraphUpdater GraphUpdater
}

// Indexer writes compiled documents back to storage.
type Indexer interface {
	// Reindex writes compiled documents with enriched metadata back to the adapter.
	Reindex(ctx context.Context, collection string, docs []Document, entities []Entity) (int, error)
}

// GraphUpdater adds entities and relations to the entity graph.
type GraphUpdater interface {
	// AddEntities adds extracted entities to the graph.
	AddEntities(ctx context.Context, entities []Entity) error
	// AddRelations adds extracted relations to the graph.
	AddRelations(ctx context.Context, relations []Relation) error
}

func (p *IndexPass) Name() string { return "index" }

func (p *IndexPass) Execute(ctx context.Context, input *PassInput) (*PassOutput, error) {
	var warnings []string
	reindexed := 0

	// 1. Re-index documents with enriched metadata (entity references, compiled annotations).
	if p.Indexer != nil && len(input.Documents) > 0 {
		var err error
		reindexed, err = p.Indexer.Reindex(ctx, input.Collection, input.Documents, input.Entities)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("reindex failed: %v", err))
		}
	}

	// 2. Add entities to the graph.
	if p.GraphUpdater != nil && len(input.Entities) > 0 {
		if err := p.GraphUpdater.AddEntities(ctx, input.Entities); err != nil {
			warnings = append(warnings, fmt.Sprintf("add entities to graph failed: %v", err))
		}
	}

	// 3. Add relations to the graph.
	if p.GraphUpdater != nil && len(input.Relations) > 0 {
		if err := p.GraphUpdater.AddRelations(ctx, input.Relations); err != nil {
			warnings = append(warnings, fmt.Sprintf("add relations to graph failed: %v", err))
		}
	}

	return &PassOutput{
		Documents: input.Documents,
		Entities:  input.Entities,
		Relations: input.Relations,
		Processed: reindexed,
		Warnings:  warnings,
	}, nil
}
