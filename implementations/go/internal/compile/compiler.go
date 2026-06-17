package compile

import (
	"context"

	"github.com/chicogong/vela/internal/embedding"
)

// Pass is a single compilation pass in the 3-Pass pipeline:
//
//  1. IngestPass  — normalize, deduplicate, chunk raw documents
//  2. EnrichPass  — entity/relation extraction + conflict resolution (optional, requires LLM)
//  3. IndexPass   — index compiled pages into retrieval backend
//
// Each pass receives the output of the previous pass.
// EnrichPass is optional: when skip_enrich=true, the pipeline runs Ingest→Index only.
type Pass interface {
	// Name returns the pass identifier.
	Name() string
	// Execute runs the pass.
	Execute(ctx context.Context, input *PassInput) (*PassOutput, error)
}

// PassInput is the input to a compilation pass.
type PassInput struct {
	// Documents from the previous pass (or raw documents for pass 1).
	Documents []Document
	// Entities extracted so far (populated by EnrichPass).
	Entities []Entity
	// Relations extracted so far (populated by EnrichPass).
	Relations []Relation
	// Options for this compilation run.
	Options Options
	// Collection being compiled.
	Collection string
}

// PassOutput is the output of a compilation pass.
type PassOutput struct {
	Documents []Document
	Entities  []Entity
	Relations []Relation
	// Number of items processed in this pass.
	Processed int
	// Any warnings.
	Warnings []string
}

// Document represents a document in the compilation pipeline.
type Document struct {
	ID       string
	Content  string
	Source   string
	Metadata map[string]string
}

// Entity represents an extracted entity.
type Entity struct {
	ID          string
	Name        string
	Type        string
	Confidence  float64
	SourceIDs   []string // which documents mention this entity
	Aliases     []string
	Collection  string
	SourceCount int // number of sources mentioning this entity
}

// Relation represents a relation between entities.
type Relation struct {
	SourceID     string // source entity ID
	TargetID     string // target entity ID
	RelationType string // e.g. "related_to", "part_of", "contradicts"
	Confidence   float64
	DocID        string // source document ID
}

// Options controls the compilation behavior.
type Options struct {
	// Whether to run Enrich pass. If false, pipeline is Ingest→Index only (zero LLM cost).
	EnableEnrich bool
	// Confidence threshold for entity extraction (0-1, default: 0.7).
	EntityConfidenceThreshold float64
	// Conflict resolution strategy: "merge", "keep_both", "flag".
	ConflictStrategy string
	// Chunk size in characters for splitting long documents (0 = no chunking, default: 512).
	ChunkSize int
	// Overlap in characters between consecutive chunks (default: 64).
	ChunkOverlap int
	// Chunk strategy: "fixed" (default), "sentence", "semantic".
	ChunkStrategy string
}

// DefaultOptions returns sensible defaults.
func DefaultOptions() Options {
	return Options{
		EnableEnrich:              true,
		EntityConfidenceThreshold: 0.7,
		ConflictStrategy:          "merge",
		ChunkSize:                 512,
		ChunkOverlap:              64,
	}
}

// LLMClient is the interface for LLM calls during enrichment.
type LLMClient interface {
	// ExtractEntities extracts entities and relations from a document.
	ExtractEntities(ctx context.Context, text string) ([]Entity, []Relation, error)
	// ResolveConflict resolves conflicting facts between entities.
	ResolveConflict(ctx context.Context, entities []Entity) (string, error)
}

// ProgressFunc is called during compilation to report progress.
// step is the current pass name (e.g. "ingesting", "enriching", "indexing"),
// and processed is the number of items processed so far.
type ProgressFunc func(step string, processed int)

// Compiler runs the 3-Pass compilation pipeline.
type Compiler struct {
	passes       []Pass
	indexer      Indexer
	graphUpdater GraphUpdater
	onProgress   ProgressFunc
}

// NewCompilerWithDeps creates a compiler with injected dependencies for IndexPass.
// The embedder is used by the SemanticChunker when ChunkStrategy is "semantic".
// Pass nil for embedder to disable semantic chunking (falls back to sentence chunking).
func NewCompilerWithDeps(llm LLMClient, opts Options, indexer Indexer, graphUpdater GraphUpdater, embedder embedding.Embedder) *Compiler {
	// Create the appropriate chunker based on strategy
	var chunker Chunker
	if opts.ChunkSize > 0 {
		chunker = NewChunker(opts.ChunkStrategy, opts.ChunkSize, opts.ChunkOverlap, embedder)
	}
	// If ChunkSize == 0, chunker remains nil → no chunking

	passes := []Pass{
		&IngestPass{
			Chunker: chunker,
		},
	}
	if opts.EnableEnrich {
		passes = append(passes, &EnrichPass{llm: llm, opts: opts})
	}
	passes = append(passes, &IndexPass{
		Indexer:      indexer,
		GraphUpdater: graphUpdater,
	})
	return &Compiler{
		passes:       passes,
		indexer:      indexer,
		graphUpdater: graphUpdater,
	}
}

// SetProgressFunc sets the progress callback.
func (c *Compiler) SetProgressFunc(fn ProgressFunc) {
	c.onProgress = fn
}

// Run executes all passes sequentially.
func (c *Compiler) Run(ctx context.Context, input *PassInput) (*PassOutput, error) {
	var output *PassOutput
	var err error

	// Map pass names to progress step labels
	stepNames := map[string]string{
		"ingest": "ingesting",
		"enrich": "enriching",
		"index":  "indexing",
	}

	current := input
	for _, pass := range c.passes {
		// Report progress before each pass
		if c.onProgress != nil {
			step := stepNames[pass.Name()]
			if step == "" {
				step = pass.Name()
			}
			processed := 0
			if current.Documents != nil {
				processed = len(current.Documents)
			}
			c.onProgress(step, processed)
		}

		output, err = pass.Execute(ctx, current)
		if err != nil {
			return nil, err
		}
		// Feed output into next pass.
		current = &PassInput{
			Documents:  output.Documents,
			Entities:   output.Entities,
			Relations:  output.Relations,
			Options:    input.Options,
			Collection: input.Collection,
		}
	}
	return output, nil
}
