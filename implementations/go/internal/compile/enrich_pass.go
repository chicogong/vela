package compile

import (
	"context"
	"fmt"
)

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
		sourceCount[e.ID] += len(e.SourceIDs)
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
		// Group entities by ID to find actual conflicts (same ID, different source lists)
		entityByID := make(map[string][]Entity)
		for _, e := range conflictEntities {
			entityByID[e.ID] = append(entityByID[e.ID], e)
		}

		for id, group := range entityByID {
			if len(group) < 2 {
				continue // single entity with enough sources, not a conflict
			}
			decision, err := p.llm.ResolveConflict(ctx, group)
			if err != nil {
				warnings = append(warnings, "conflict resolution failed for "+id+": "+err.Error())
				continue
			}

			switch decision {
			case "merge":
				// Merge all variants into one: union SourceIDs, take max Confidence
				merged := group[0]
				for _, variant := range group[1:] {
					merged.SourceIDs = append(merged.SourceIDs, variant.SourceIDs...)
					merged.Aliases = append(merged.Aliases, variant.Aliases...)
					if variant.Confidence > merged.Confidence {
						merged.Confidence = variant.Confidence
					}
				}
				// Deduplicate SourceIDs
				seen := make(map[string]bool)
				deduped := make([]string, 0, len(merged.SourceIDs))
				for _, sid := range merged.SourceIDs {
					if !seen[sid] {
						seen[sid] = true
						deduped = append(deduped, sid)
					}
				}
				merged.SourceIDs = deduped
				merged.SourceCount = len(deduped)

				// Replace all occurrences of this entity in allEntities with the merged version.
				// Two-phase: mark first, then compact — avoids delete-while-iterating.
				firstIdx := -1
				for i := range allEntities {
					if allEntities[i].ID == id {
						if firstIdx == -1 {
							firstIdx = i
							allEntities[i] = merged
						}
					}
				}
				if firstIdx >= 0 {
					// Compact: remove duplicates after firstIdx
					write := firstIdx + 1
					for read := write; read < len(allEntities); read++ {
						if allEntities[read].ID != id {
							allEntities[write] = allEntities[read]
							write++
						}
					}
					allEntities = allEntities[:write]
				}
			case "flag":
				warnings = append(warnings, "entity "+id+" ("+group[0].Name+") has conflicting information from "+fmt.Sprintf("%d sources", len(group))+", flagged for human review")
			case "keep_both":
				// No action — keep all variants as-is
			default:
				warnings = append(warnings, "unknown conflict resolution decision for "+id+": "+decision)
			}
		}
	}

	return &PassOutput{
		Documents: input.Documents,
		Entities:  allEntities,
		Relations: allRelations,
		Processed: len(input.Documents),
		Warnings:  warnings,
	}, nil
}
