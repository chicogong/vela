package adapter

import "context"

// Adapter is the storage backend interface.
// Implement this to add a new storage backend (ES, Milvus, Memory, etc.).
//
// Design principle: the adapter owns all storage concerns.
// Vela's search engine calls Adapter methods — it never talks to ES/Milvus directly.
type Adapter interface {
	// Search executes a query against the storage backend.
	// Returns raw scored results before RRF fusion or reranking.
	Search(ctx context.Context, req *SearchRequest) (*SearchResponse, error)

	// Ingest writes documents to the storage backend.
	Ingest(ctx context.Context, req *IngestRequest) (*IngestResponse, error)

	// Delete removes documents from the storage backend.
	Delete(ctx context.Context, req *DeleteRequest) (*DeleteResponse, error)

	// ListDocuments returns all documents in a collection (for compilation).
	// Use limit=0 to return all documents.
	ListDocuments(ctx context.Context, collection string, limit int) ([]Document, error)

	// Close releases resources held by the adapter.
	Close() error
}

// SearchRequest is the adapter-level search request.
// Different from the proto SearchRequest — this is the internal representation
// after the engine has parsed and validated the user request.
type SearchRequest struct {
	// Query text (for BM25).
	Query string
	// Query embedding (for kNN).
	QueryEmbedding []float64
	// Collection to search.
	Collection string
	// Maximum results.
	TopK int
	// Filters.
	Filters []Filter
	// Search mode: "bm25", "knn", or "hybrid".
	Mode string
	// Number of candidates per strategy.
	CandidatesPerStrategy int
	// RRF rank constant.
	RRFK int
}

// SearchResponse is the adapter-level search response.
type SearchResponse struct {
	Results []ScoredDoc
	Total   int64
	TookMs  int64
}

// ScoredDoc is a document with a relevance score.
type ScoredDoc struct {
	ID       string
	Content  string
	Score    float64
	Metadata map[string]string
	Source   string
}

// IngestRequest is the adapter-level ingest request.
type IngestRequest struct {
	Collection string
	Documents  []Document
	AutoEmbed  bool
	Upsert     bool
}

// Document represents a document to ingest.
type Document struct {
	ID        string
	Content   string
	Embedding []float64
	Metadata  map[string]string
	Source    string
}

// IngestResponse is the adapter-level ingest response.
type IngestResponse struct {
	Ingested int
	IDs      []string
	Errors   []Error
}

// DeleteRequest is the adapter-level delete request.
type DeleteRequest struct {
	Collection string
	IDs        []string
	Filters    []Filter
}

// DeleteResponse is the adapter-level delete response.
type DeleteResponse struct {
	Deleted int
	Errors  []Error
}

// Filter is a query filter.
type Filter struct {
	Field string
	Op    string // "eq", "neq", "gt", "gte", "lt", "lte", "in", "contains"
	Value string
}

// Error represents a partial-failure error.
type Error struct {
	Code    string
	Message string
}
