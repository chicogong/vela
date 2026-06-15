package compile

import "context"

// Pass is a single compilation pass.
// The 5-Pass compiler runs passes sequentially:
//
//   1. IngestPass   — normalize & deduplicate raw documents
//   2. ExtractPass  — entity/relation extraction via LLM
//   3. ResolvePass  — entity deduplication & cross-referencing
//   4. CompilePass  — generate wiki pages from resolved entities
//   5. IndexPass    — index compiled pages for retrieval
//
// Each pass receives the output of the previous pass.
// This design allows custom passes to be inserted.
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
	// Entities extracted so far.
	Entities []Entity
	// Relations extracted so far.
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
	ID         string
	Name       string
	Type       string
	Confidence float64
	SourceIDs  []string // which documents mention this entity
	Properties map[string]string
}

// Relation represents a relation between entities.
type Relation struct {
	SourceID     string
	TargetID     string
	RelationType string
	Confidence   float64
	SourceID_    string // source document
}

// Options controls the compilation behavior.
type Options struct {
	ExtractEntities          bool
	GenerateWiki             bool
	ResolveRefs              bool
	LLMModel                string
	EntityConfidenceThreshold float64
	ConceptSourceThreshold  int // min sources before standalone page (default: 2)
	ConflictStrategy         string // "merge", "keep_both", "flag"
}

// Compiler runs the 5-Pass compilation pipeline.
type Compiler struct {
	passes []Pass
}

// NewCompiler creates a compiler with the standard 5 passes.
func NewCompiler(llm LLMClient) *Compiler {
	return &Compiler{
		passes: []Pass{
			&IngestPass{},
			&ExtractPass{llm: llm},
			&ResolvePass{},
			&CompilePass{llm: llm},
			&IndexPass{},
		},
	}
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
			Documents: output.Documents,
			Entities:  output.Entities,
			Relations: output.Relations,
			Options:   input.Options,
			Collection: input.Collection,
		}
	}
	return output, nil
}

// LLMClient is the interface for LLM calls during compilation.
type LLMClient interface {
	ExtractEntities(ctx context.Context, text string) ([]Entity, error)
	GenerateWiki(ctx context.Context, entity Entity, docs []Document) (string, error)
	ResolveConflict(ctx context.Context, entities []Entity) (string, error)
}

// ---- Standard Passes (stubs) ----

type IngestPass struct{}

func (p *IngestPass) Name() string { return "ingest" }
func (p *IngestPass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	// Normalize and deduplicate documents.
	return &PassOutput{
		Documents: input.Documents,
		Processed: len(input.Documents),
	}, nil
}

type ExtractPass struct {
	llm LLMClient
}

func (p *ExtractPass) Name() string { return "extract" }
func (p *ExtractPass) Execute(ctx context.Context, input *PassInput) (*PassOutput, error) {
	if !input.Options.ExtractEntities {
		return &PassOutput{Documents: input.Documents}, nil
	}
	var allEntities []Entity
	var allRelations []Relation
	for _, doc := range input.Documents {
		entities, err := p.llm.ExtractEntities(ctx, doc.Content)
		if err != nil {
			continue
		}
		for i := range entities {
			entities[i].SourceIDs = append(entities[i].SourceIDs, doc.ID)
		}
		allEntities = append(allEntities, entities...)
		// TODO: extract relations from document context.
	}
	return &PassOutput{
		Documents: input.Documents,
		Entities:  append(input.Entities, allEntities...),
		Relations: append(input.Relations, allRelations...),
		Processed: len(input.Documents),
	}, nil
}

type ResolvePass struct{}

func (p *ResolvePass) Name() string { return "resolve" }
func (p *ResolvePass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	// Entity deduplication and cross-referencing.
	return &PassOutput{
		Documents: input.Documents,
		Entities:  input.Entities,
		Relations: input.Relations,
	}, nil
}

type CompilePass struct {
	llm LLMClient
}

func (p *CompilePass) Name() string { return "compile" }
func (p *CompilePass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	if !input.Options.GenerateWiki {
		return &PassOutput{Documents: input.Documents, Entities: input.Entities}, nil
	}
	// Generate wiki pages for entities meeting the concept threshold.
	return &PassOutput{
		Documents: input.Documents,
		Entities:  input.Entities,
		Relations: input.Relations,
	}, nil
}

type IndexPass struct{}

func (p *IndexPass) Name() string { return "index" }
func (p *IndexPass) Execute(_ context.Context, input *PassInput) (*PassOutput, error) {
	// Index compiled pages for retrieval.
	return &PassOutput{
		Documents: input.Documents,
		Entities:  input.Entities,
		Relations: input.Relations,
	}, nil
}
