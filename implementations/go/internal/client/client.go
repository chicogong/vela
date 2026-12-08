package client

import "context"

// Client is the unified interface for Vela operations.
// Both CLI commands and MCP server use this interface.
// Implementation determines local vs remote mode.
type Client interface {
	// Store ingests documents into a collection.
	Store(ctx context.Context, params *StoreParams) (*StoreResult, error)

	// Find searches compiled knowledge.
	Find(ctx context.Context, params *FindParams) (*FindResult, error)

	// Compile triggers knowledge compilation on a collection.
	Compile(ctx context.Context, params *CompileParams) (*CompileResult, error)

	// CompileStatus queries the status of a compile job.
	CompileStatus(ctx context.Context, params *CompileStatusParams) (*CompileStatusResult, error)

	// ListCompileJobs lists compile jobs, optionally filtered by collection.
	// Returns the most recent jobs first.
	ListCompileJobs(ctx context.Context, params *ListCompileJobsParams) ([]CompileStatusResult, error)

	// GetEntity retrieves an entity by ID with optional relation expansion.
	GetEntity(ctx context.Context, params *GetEntityParams) (*GetEntityResult, error)

	// QueryEntities queries entities with filters.
	QueryEntities(ctx context.Context, params *QueryEntitiesParams) (*QueryEntitiesResult, error)

	// Delete removes documents from a collection.
	Delete(ctx context.Context, params *DeleteParams) (*DeleteResult, error)

	// Suggest returns autocomplete suggestions for a prefix query.
	Suggest(ctx context.Context, params *SuggestParams) (*SuggestResult, error)

	// Close releases resources held by the client.
	Close() error
}

// ---- Store ----

type StoreParams struct {
	Collection string     `json:"collection"`
	Documents  []Document `json:"documents"`
	AutoEmbed  bool       `json:"auto_embed"`
	Upsert     bool       `json:"upsert"`
}

type Document struct {
	ID       string            `json:"id"`
	Content  string            `json:"content"`
	Source   string            `json:"source,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

type StoreResult struct {
	Ingested int      `json:"ingested"`
	IDs      []string `json:"ids"`
}

// ---- Find ----

type FindParams struct {
	Query          string   `json:"query"`
	Collection     string   `json:"collection"`
	Mode           string   `json:"mode,omitempty"` // "hybrid", "bm25", "knn"
	TopK           int      `json:"top_k,omitempty"`
	ExpandEntities bool     `json:"expand_entities,omitempty"`
	RelationDepth  int      `json:"relation_depth,omitempty"`
	Filters        []Filter `json:"filters,omitempty"`
}

type Filter struct {
	Field string `json:"field"`
	Op    string `json:"op"` // "eq", "neq", "gt", "gte", "lt", "lte", "in", "contains"
	Value string `json:"value"`
}

type FindResult struct {
	Results         []ScoredDoc `json:"results"`
	Total           int64       `json:"total"`
	RelatedEntities []string    `json:"related_entities,omitempty"`
}

type ScoredDoc struct {
	ID       string            `json:"id"`
	Content  string            `json:"content"`
	Score    float64           `json:"score"`
	Metadata map[string]string `json:"metadata,omitempty"`
	Source   string            `json:"source,omitempty"`
}

// ---- Compile ----

type CompileParams struct {
	Collection       string `json:"collection"`
	EnableEnrich     bool   `json:"enable_enrich"`
	ConflictStrategy string `json:"conflict_strategy,omitempty"` // "merge", "keep_both", "flag"
	ChunkSize        int    `json:"chunk_size,omitempty"`        // 0 = use default (512)
	ChunkOverlap     int    `json:"chunk_overlap,omitempty"`     // 0 = use default (64)
}

type CompileResult struct {
	JobID     string `json:"job_id"`
	Processed int    `json:"processed"`
	Entities  int    `json:"entities"`
	Relations int    `json:"relations"`
	Enriched  bool   `json:"enriched"`
}

// ---- CompileStatus ----

type CompileStatusParams struct {
	JobID string `json:"job_id"`
}

type CompileStatusResult struct {
	JobID      string `json:"job_id"`
	Collection string `json:"collection"`
	Status     string `json:"status"`             // "pending", "running", "completed", "failed"
	Progress   string `json:"progress,omitempty"` // current step: "reading", "compiling", "completed"
	Processed  int    `json:"processed"`
	Total      int    `json:"total"` // total documents to process
	Entities   int    `json:"entities"`
	Relations  int    `json:"relations"`
	Enriched   bool   `json:"enriched"`
	Error      string `json:"error,omitempty"`
}

// ---- ListCompileJobs ----

type ListCompileJobsParams struct {
	Collection string `json:"collection,omitempty"`
}

// ---- GetEntity ----

type GetEntityParams struct {
	ID               string   `json:"id"`
	IncludeRelations bool     `json:"include_relations"`
	RelationDepth    int      `json:"relation_depth,omitempty"`
	RelationTypes    []string `json:"relation_types,omitempty"`
}

type GetEntityResult struct {
	Entity          EntityInfo     `json:"entity"`
	Outgoing        []RelationInfo `json:"outgoing,omitempty"`
	Incoming        []RelationInfo `json:"incoming,omitempty"`
	RelatedEntities []EntityInfo   `json:"related_entities,omitempty"`
}

type EntityInfo struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Confidence  float64 `json:"confidence"`
	SourceCount int     `json:"source_count"`
	Collection  string  `json:"collection"`
}

type RelationInfo struct {
	SourceID     string  `json:"source_id"`
	TargetID     string  `json:"target_id"`
	RelationType string  `json:"relation_type"`
	Confidence   float64 `json:"confidence"`
}

// ---- QueryEntities ----

type QueryEntitiesParams struct {
	Collection     string  `json:"collection"`
	EntityType     string  `json:"type,omitempty"`
	MinConfidence  float64 `json:"min_confidence,omitempty"`
	MinSourceCount int     `json:"min_source_count,omitempty"`
	Limit          int     `json:"limit,omitempty"`
}

type QueryEntitiesResult struct {
	Entities []EntityInfo `json:"entities"`
	Total    int64        `json:"total"`
}

// ---- Delete ----

type DeleteParams struct {
	Collection string   `json:"collection"`
	IDs        []string `json:"ids,omitempty"`
	Filters    []Filter `json:"filters,omitempty"`
}

type DeleteResult struct {
	Deleted int `json:"deleted"`
}

// ---- Suggest ----

type SuggestParams struct {
	Prefix     string `json:"prefix"`
	Collection string `json:"collection"`
	Limit      int    `json:"limit,omitempty"`
}

type SuggestResult struct {
	Suggestions []Suggestion `json:"suggestions"`
}

type Suggestion struct {
	Text  string  `json:"text"`
	Score float64 `json:"score"`
	Type  string  `json:"type"` // "keyword", "phrase", "entity"
}
