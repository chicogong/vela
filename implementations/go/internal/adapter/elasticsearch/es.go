package elasticsearch

import (
	"context"

	"github.com/vela-search/vela/internal/adapter"
)

// Adapter implements the storage adapter for Elasticsearch 8.14+.
//
// Uses the ES Retriever API for hybrid search (BM25 + kNN + RRF).
// This is a placeholder — implement based on your ES cluster config.
type Adapter struct {
	// ES client configuration.
	addresses []string
	username  string
	password  string
	indexPrefix string
}

// Config holds Elasticsearch adapter configuration.
type Config struct {
	Addresses    []string
	Username     string
	Password     string
	IndexPrefix  string
}

// New creates a new Elasticsearch adapter.
func New(cfg Config) *Adapter {
	return &Adapter{
		addresses:    cfg.Addresses,
		username:     cfg.Username,
		password:     cfg.Password,
		indexPrefix:  cfg.IndexPrefix,
	}
}

func (a *Adapter) Search(ctx context.Context, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	// TODO: Implement using ES Retriever API.
	//
	// Hybrid search example:
	//   {
	//     "retriever": {
	//       "rrf": {
	//         "retrievers": [
	//           { "standard": { "query": { "multi_match": {...} } } },
	//           { "knn": { "field": "embedding", "query_vector": [...], "k": 100 } }
	//         ],
	//         "rank_constant": 60
	//       }
	//     }
	//   }
	//
	// For now, return empty results.
	return &adapter.SearchResponse{}, nil
}

func (a *Adapter) Ingest(ctx context.Context, req *adapter.IngestRequest) (*adapter.IngestResponse, error) {
	// TODO: Implement bulk indexing.
	return &adapter.IngestResponse{}, nil
}

func (a *Adapter) Delete(ctx context.Context, req *adapter.DeleteRequest) (*adapter.DeleteResponse, error) {
	// TODO: Implement delete by query.
	return &adapter.DeleteResponse{}, nil
}

func (a *Adapter) Close() error {
	return nil
}

// Ensure Adapter implements adapter.Adapter interface.
var _ adapter.Adapter = (*Adapter)(nil)
