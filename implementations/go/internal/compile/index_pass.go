package compile

import "context"

// IndexPass is Pass 3: index compiled pages into the retrieval backend.
//
// This pass always runs. It:
//   - Writes compiled documents and entities to the storage adapter
//   - Updates the entity graph with extracted relations
//   - Marks the compilation as complete
//
// The actual indexing is delegated to the Adapter (ES/Infinity/Qdrant/Memory).
type IndexPass struct{}

func (p *IndexPass) Name() string { return "index" }

func (p *IndexPass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	// TODO: Write documents and entities to the storage adapter.
	// TODO: Update entity graph with extracted relations.
	// TODO: Mark compilation job as complete.
	//
	// For now, pass through all data unchanged.
	return &PassOutput{
		Documents: input.Documents,
		Entities:  input.Entities,
		Relations: input.Relations,
		Processed: len(input.Documents),
	}, nil
}
