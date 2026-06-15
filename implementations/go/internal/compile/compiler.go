package compile

import "context"

// Pass is a single compilation pass in the 3-Pass pipeline:
//
//   1. IngestPass  — normalize, deduplicate, chunk raw documents
//   2. EnrichPass  — entity/relation extraction + conflict resolution (optional, requires LLM)
//   3. IndexPass   — index compiled pages into retrieval backend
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
	Properties  map[string]string
	Aliases     []string
	Collection  string
	SourceCount int // number of sources mentioning this entity
}

// Relation represents a relation between entities.
type Relation struct {
	SourceID     string  // source entity ID
	TargetID     string  // target entity ID
	RelationType string  // e.g. "related_to", "part_of", "contradicts"
	Confidence   float64
	DocID        string  // source document ID
}

// Options controls the compilation behavior (aligned with CompileOptions proto).
type Options struct {
	// Whether to run Enrich pass. If false, pipeline is Ingest→Index only (zero LLM cost).
	EnableEnrich bool
	// LLM model for enrichment.
	LLMModel string
	// Confidence threshold for entity extraction (0-1, default: 0.7).
	EntityConfidenceThreshold float64
	// Concept threshold: min sources before standalone page (default: 2).
	ConceptSourceThreshold int
	// Conflict resolution strategy: "merge", "keep_both", "flag".
	ConflictStrategy string
	// Maximum relation depth for entity graph traversal.
	MaxRelationDepth int
}

// DefaultOptions returns sensible defaults.
func DefaultOptions() Options {
	return Options{
		EnableEnrich:              true,
		LLMModel:                  "gpt-4",
		EntityConfidenceThreshold: 0.7,
		ConceptSourceThreshold:    2,
		ConflictStrategy:          "merge",
		MaxRelationDepth:          3,
	}
}

// LLMClient is the interface for LLM calls during enrichment.
type LLMClient interface {
	// ExtractEntities extracts entities and relations from a document.
	ExtractEntities(ctx context.Context, text string) ([]Entity, []Relation, error)
	// ResolveConflict resolves conflicting facts between entities.
	ResolveConflict(ctx context.Context, entities []Entity) (string, error)
}

// Compiler runs the 3-Pass compilation pipeline.
type Compiler struct {
	passes []Pass
}

// NewCompiler creates a compiler with the standard 3 passes.
// If enableEnrich is false, only IngestPass and IndexPass are registered.
func NewCompiler(llm LLMClient, opts Options) *Compiler {
	passes := []Pass{
		&IngestPass{},
	}
	if opts.EnableEnrich {
		passes = append(passes, &EnrichPass{llm: llm, opts: opts})
	}
	passes = append(passes, &IndexPass{})
	return &Compiler{passes: passes}
}

// NewCompilerWithPasses creates a compiler with custom passes.
func NewCompilerWithPasses(passes []Pass) *Compiler {
	return &Compiler{passes: passes}
}

// Run executes all passes sequentially.
func (c *Compiler) Run(ctx context.Context, input *PassInput) (*PassOutput, error) {
	var output *PassOutput
	var err error

	current := input
	for _, pass := range c.passes {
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
