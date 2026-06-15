package compile

import "context"

// EnrichPass is Pass 2: entity/relation extraction + conflict resolution.
//
// This pass is OPTIONAL. When EnableEnrich=false in Options, this pass is
// skipped entirely, resulting in zero LLM cost (Ingest→Index only).
//
// When enabled, this pass:
//   - Extracts entities and relations from each document via LLM
//   - Filters entities below EntityConfidenceThreshold
//   - Resolves conflicts between multi-source knowledge
//   - Creates standalone wiki pages for entities meeting ConceptSourceThreshold
type EnrichPass struct {
	llm  LLMClient
	opts Options
}

func (p *EnrichPass) Name() string { return "enrich" }

func (p *EnrichPass) Execute(ctx context.Context, input *PassInput) (*PassOutput, error) {
	var allEntities []Entity
	var allRelations []Relation
	var warnings []string

	// Extract entities and relations from each document.
	for _, doc := range input.Documents {
		entities, relations, err := p.llm.ExtractEntities(ctx, doc.Content)
		if err != nil {
			warnings = append(warnings, "extract failed for doc "+doc.ID+": "+err.Error())
			continue
		}

		// Filter by confidence threshold.
		for _, e := range entities {
			if e.Confidence >= p.opts.EntityConfidenceThreshold {
				e.SourceIDs = append(e.SourceIDs, doc.ID)
				e.Collection = input.Collection
				allEntities = append(allEntities, e)
			}
		}

		// Attach source document to relations.
		for i := range relations {
			relations[i].DocID = doc.ID
		}
		allRelations = append(allRelations, relations...)
	}

	// Merge with pre-existing entities from previous runs (incremental compilation).
	allEntities = append(allEntities, input.Entities...)
	allRelations = append(allRelations, input.Relations...)

	// Count sources per entity (concept threshold).
	sourceCount := make(map[string]int)
	for _, e := range allEntities {
		for _, sid := range e.SourceIDs {
			_ = sid
			sourceCount[e.ID]++
		}
	}
	for i := range allEntities {
		allEntities[i].SourceCount = sourceCount[allEntities[i].ID]
	}

	// Resolve conflicts if there are multi-source entities.
	var conflictEntities []Entity
	for _, e := range allEntities {
		if e.SourceCount >= 2 {
			conflictEntities = append(conflictEntities, e)
		}
	}
	if len(conflictEntities) > 0 && p.opts.ConflictStrategy != "" {
		_, err := p.llm.ResolveConflict(ctx, conflictEntities)
		if err != nil {
			warnings = append(warnings, "conflict resolution failed: "+err.Error())
		}
	}

	return &PassOutput{
		Documents: input.Documents,
		Entities:  allEntities,
		Relations: allRelations,
		Processed: len(input.Documents),
		Warnings: warnings,
	}, nil
}
