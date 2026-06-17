package elasticsearch

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/chicogong/vela/internal/adapter"
)

// Adapter implements adapter.Adapter for Elasticsearch 8.14+.
// Uses the ES REST API directly (zero external dependencies).
// Supports BM25, kNN, and hybrid search via the Retriever API.
type Adapter struct {
	client       *http.Client
	baseURL      string
	username     string
	password     string
	indexPrefix  string
	embeddingDim int
	// mappingCache tracks which indices have had their mapping ensured,
	// to avoid redundant PUT _mapping calls on every Ingest.
	mappingCache map[string]bool
}

// Config holds Elasticsearch adapter configuration.
type Config struct {
	Addresses    []string
	Username     string
	Password     string
	IndexPrefix  string
	EmbeddingDim int
}

// New creates a new Elasticsearch adapter.
func New(cfg Config) *Adapter {
	baseURL := "http://localhost:9200"
	if len(cfg.Addresses) > 0 {
		baseURL = cfg.Addresses[0]
	}
	dim := cfg.EmbeddingDim
	if dim <= 0 {
		dim = 1024
	}
	return &Adapter{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		baseURL:      strings.TrimRight(baseURL, "/"),
		username:     cfg.Username,
		password:     cfg.Password,
		indexPrefix:  cfg.IndexPrefix,
		embeddingDim: dim,
		mappingCache: make(map[string]bool),
	}
}

// indexName returns the full index name with prefix.
func (a *Adapter) indexName(collection string) string {
	if a.indexPrefix != "" {
		return a.indexPrefix + collection
	}
	return "vela_" + collection
}

func (a *Adapter) doRequest(ctx context.Context, method, path string, body interface{}) ([]byte, int, error) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("marshal request: %w", err)
		}
		bodyReader = bytes.NewReader(b)
	}

	req, err := http.NewRequestWithContext(ctx, method, a.baseURL+path, bodyReader)
	if err != nil {
		return nil, 0, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if a.username != "" {
		req.SetBasicAuth(a.username, a.password)
	}

	resp, err := a.client.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("execute request: %w", err)
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, resp.StatusCode, fmt.Errorf("read response: %w", err)
	}
	return data, resp.StatusCode, nil
}

// ensureIndex creates the index with proper mapping if it does not exist,
// then ensures the mapping is up-to-date by calling updateMapping.
// This two-step approach handles both new and existing indices:
//   - New index: PUT creates it with the full mapping
//   - Existing index: 400 from PUT → updateMapping adds any new fields
func (a *Adapter) ensureIndex(ctx context.Context, collection string) error {
	idx := a.indexName(collection)

	// Skip if we've already ensured this index's mapping in this process
	if a.mappingCache[idx] {
		return nil
	}

	// Step 1: Try to create the index with full mapping
	mapping := a.buildIndexMapping()

	_, statusCode, err := a.doRequest(ctx, "PUT", "/"+idx, mapping)
	if err != nil {
		return fmt.Errorf("create index: %w", err)
	}

	if statusCode < 300 {
		// Index created successfully — mapping is already set
		a.mappingCache[idx] = true
		return nil
	}

	if statusCode != 400 {
		return fmt.Errorf("create index failed: status %d", statusCode)
	}

	// 400 = index already exists — need to update mapping
	if err := a.updateMapping(ctx, collection); err != nil {
		return fmt.Errorf("update mapping for existing index: %w", err)
	}

	a.mappingCache[idx] = true
	return nil
}

// updateMapping updates the mapping of an existing index using PUT /{index}/_mapping.
// This allows adding new fields (e.g. chunk metadata) without recreating the index.
// Note: ES only allows adding new fields to existing mappings, not changing existing ones.
func (a *Adapter) updateMapping(ctx context.Context, collection string) error {
	idx := a.indexName(collection)

	newProperties := a.buildMappingProperties()

	updateBody := map[string]interface{}{
		"properties": newProperties,
	}

	_, statusCode, err := a.doRequest(ctx, "PUT", "/"+idx+"/_mapping", updateBody)
	if err != nil {
		return fmt.Errorf("update mapping: %w", err)
	}
	if statusCode >= 300 {
		return fmt.Errorf("update mapping failed: status %d", statusCode)
	}
	return nil
}

// buildIndexMapping returns the full index creation body with settings + mappings.
func (a *Adapter) buildIndexMapping() map[string]interface{} {
	return map[string]interface{}{
		"mappings": map[string]interface{}{
			"properties": a.buildMappingProperties(),
		},
	}
}

// buildMappingProperties returns the properties map for ES index mapping.
// Includes base fields (content, source, metadata, embedding) and
// chunk metadata sub-fields with explicit types to prevent ES dynamic
// mapping from inferring wrong types.
func (a *Adapter) buildMappingProperties() map[string]interface{} {
	props := map[string]interface{}{
		"content": map[string]interface{}{
			"type":     "text",
			"analyzer": "standard",
		},
		"source": map[string]interface{}{
			"type": "keyword",
		},
		"metadata": map[string]interface{}{
			"type":    "object",
			"enabled": true,
			"properties": map[string]interface{}{
				// Chunk metadata — explicit keyword types prevent ES from
				// inferring integer/date types that would break range queries.
				"_parent_id": map[string]interface{}{
					"type":  "keyword",
				},
				"_chunk_index": map[string]interface{}{
					"type": "keyword",
				},
				"_chunk_strategy": map[string]interface{}{
					"type":  "keyword",
				},
				"_chunk_size": map[string]interface{}{
					"type":  "keyword",
				},
				"_chunk_offset": map[string]interface{}{
					"type":  "keyword",
				},
			},
		},
		"embedding": map[string]interface{}{
			"type":       "dense_vector",
			"dims":       a.embeddingDim,
			"index":      true,
			"similarity": "cosine",
		},
	}
	return props
}

// Search executes a search against Elasticsearch.
func (a *Adapter) Search(ctx context.Context, req *adapter.SearchRequest) (*adapter.SearchResponse, error) {
	idx := a.indexName(req.Collection)
	topK := req.TopK
	if topK <= 0 {
		topK = 10
	}
	candidates := req.CandidatesPerStrategy
	if candidates <= 0 {
		candidates = 100
	}

	var esBody interface{}

	switch req.Mode {
	case "bm25":
		esBody = a.buildBM25Query(req, topK)
	case "knn":
		if len(req.QueryEmbedding) == 0 {
			return &adapter.SearchResponse{}, nil
		}
		esBody = a.buildKNNQuery(req, topK)
	case "hybrid":
		if len(req.QueryEmbedding) > 0 {
			esBody = a.buildHybridQuery(req, topK, candidates)
		} else {
			// No embedding available, fall back to BM25 only
			esBody = a.buildBM25Query(req, topK)
		}
	default:
		esBody = a.buildBM25Query(req, topK)
	}

	data, statusCode, err := a.doRequest(ctx, "POST", "/"+idx+"/_search", esBody)
	if err != nil {
		return nil, fmt.Errorf("search request: %w", err)
	}
	if statusCode >= 300 {
		return nil, fmt.Errorf("search failed: status %d: %s", statusCode, string(data))
	}

	return a.parseSearchResponse(data)
}

func (a *Adapter) buildBM25Query(req *adapter.SearchRequest, topK int) map[string]interface{} {
	return map[string]interface{}{
		"size": topK,
		"query": map[string]interface{}{
			"multi_match": map[string]interface{}{
				"query":  req.Query,
				"fields": []string{"content", "source"},
				"type":   "best_fields",
			},
		},
	}
}

func (a *Adapter) buildKNNQuery(req *adapter.SearchRequest, topK int) map[string]interface{} {
	return map[string]interface{}{
		"size": topK,
		"query": map[string]interface{}{
			"script_score": map[string]interface{}{
				"query": map[string]interface{}{
					"match_all": map[string]interface{}{},
				},
				"script": map[string]interface{}{
					"source": "cosineSimilarity(params.query_vector, 'embedding') + 1.0",
					"params": map[string]interface{}{
						"query_vector": req.QueryEmbedding,
					},
				},
			},
		},
	}
}

func (a *Adapter) buildHybridQuery(req *adapter.SearchRequest, topK, candidates int) map[string]interface{} {
	rrfK := req.RRFK
	if rrfK <= 0 {
		rrfK = 60
	}
	return map[string]interface{}{
		"size": topK,
		"retriever": map[string]interface{}{
			"rrf": map[string]interface{}{
				"retrievers": []interface{}{
					map[string]interface{}{
						"standard": map[string]interface{}{
							"query": map[string]interface{}{
								"multi_match": map[string]interface{}{
									"query":  req.Query,
									"fields": []string{"content"},
									"type":   "best_fields",
								},
							},
						},
					},
					map[string]interface{}{
						"knn": map[string]interface{}{
							"field":          "embedding",
							"query_vector":   req.QueryEmbedding,
							"k":              candidates,
							"num_candidates": candidates,
						},
					},
				},
				"rank_constant": rrfK,
			},
		},
	}
}

func (a *Adapter) parseSearchResponse(data []byte) (*adapter.SearchResponse, error) {
	var resp struct {
		Hits struct {
			Total struct {
				Value int64 `json:"value"`
			} `json:"total"`
			Hits []struct {
				ID     string                 `json:"_id"`
				Score  float64                `json:"_score"`
				Source map[string]interface{} `json:"_source"`
			} `json:"hits"`
		} `json:"hits"`
		Took int64 `json:"took"`
	}

	if err := json.Unmarshal(data, &resp); err != nil {
		return nil, fmt.Errorf("parse response: %w", err)
	}

	results := make([]adapter.ScoredDoc, 0, len(resp.Hits.Hits))
	for _, hit := range resp.Hits.Hits {
		doc := adapter.ScoredDoc{
			ID:      hit.ID,
			Score:   hit.Score,
			Content: strVal(hit.Source["content"]),
			Source:  strVal(hit.Source["source"]),
		}
		if md, ok := hit.Source["metadata"].(map[string]interface{}); ok {
			doc.Metadata = make(map[string]string, len(md))
			for k, v := range md {
				doc.Metadata[k] = fmt.Sprintf("%v", v)
			}
		}
		results = append(results, doc)
	}

	return &adapter.SearchResponse{
		Results: results,
		Total:   resp.Hits.Total.Value,
		TookMs:  resp.Took,
	}, nil
}

// Ingest writes documents to Elasticsearch using bulk API.
func (a *Adapter) Ingest(ctx context.Context, req *adapter.IngestRequest) (*adapter.IngestResponse, error) {
	if err := a.ensureIndex(ctx, req.Collection); err != nil {
		return nil, err
	}

	idx := a.indexName(req.Collection)

	// Build NDJSON bulk body
	var buf bytes.Buffer
	var ids []string
	ingested := 0

	for _, doc := range req.Documents {
		action := map[string]interface{}{
			"index": map[string]interface{}{
				"_index": idx,
				"_id":    doc.ID,
			},
		}
		actionLine, err := json.Marshal(action)
		if err != nil {
			return nil, fmt.Errorf("marshal index action: %w", err)
		}
		buf.Write(actionLine)
		buf.WriteByte('\n')

		docBody := map[string]interface{}{
			"content":  doc.Content,
			"source":   doc.Source,
			"metadata": doc.Metadata,
		}
		if len(doc.Embedding) > 0 {
			docBody["embedding"] = doc.Embedding
		}
		docLine, err := json.Marshal(docBody)
		if err != nil {
			return nil, fmt.Errorf("marshal document %s: %w", doc.ID, err)
		}
		buf.Write(docLine)
		buf.WriteByte('\n')

		ids = append(ids, doc.ID)
		ingested++
	}

	httpReq, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+"/"+idx+"/_bulk", &buf)
	if err != nil {
		return nil, fmt.Errorf("create bulk request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/x-ndjson")
	if a.username != "" {
		httpReq.SetBasicAuth(a.username, a.password)
	}

	resp, err := a.client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("bulk request: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("bulk ingest failed: status %d: %s", resp.StatusCode, string(body))
	}

	return &adapter.IngestResponse{
		Ingested: ingested,
		IDs:      ids,
	}, nil
}

// Delete removes documents from Elasticsearch.
func (a *Adapter) Delete(ctx context.Context, req *adapter.DeleteRequest) (*adapter.DeleteResponse, error) {
	idx := a.indexName(req.Collection)

	if len(req.IDs) > 0 {
		// Delete by specific IDs using bulk
		var buf bytes.Buffer
		for _, id := range req.IDs {
			action := map[string]interface{}{
				"delete": map[string]interface{}{
					"_index": idx,
					"_id":    id,
				},
			}
			line, _ := json.Marshal(action)
			buf.Write(line)
			buf.WriteByte('\n')
		}

		httpReq, err := http.NewRequestWithContext(ctx, "POST", a.baseURL+"/"+idx+"/_bulk", &buf)
		if err != nil {
			return nil, err
		}
		httpReq.Header.Set("Content-Type", "application/x-ndjson")
		if a.username != "" {
			httpReq.SetBasicAuth(a.username, a.password)
		}

		resp, err := a.client.Do(httpReq)
		if err != nil {
			return nil, err
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("bulk delete failed: status %d: %s", resp.StatusCode, string(body))
		}

		// Parse actual deleted count from bulk response
		deleted := 0
		var bulkResp struct {
			Items []map[string]struct {
				Status int    `json:"status"`
				Result string `json:"result"`
			} `json:"items"`
		}
		if json.Unmarshal(body, &bulkResp) == nil {
			for _, item := range bulkResp.Items {
				if del, ok := item["delete"]; ok && (del.Result == "deleted" || del.Status == 200) {
					deleted++
				}
			}
		}

		return &adapter.DeleteResponse{Deleted: deleted}, nil
	}

	return &adapter.DeleteResponse{}, nil
}

// Close releases resources. No-op for HTTP-based client.
func (a *Adapter) Close() error {
	return nil
}

// ListDocuments returns all documents in a collection using scroll API.
func (a *Adapter) ListDocuments(ctx context.Context, collection string, limit int) ([]adapter.Document, error) {
	idx := a.indexName(collection)

	size := 1000
	if limit > 0 && limit < size {
		size = limit
	}

	body := map[string]interface{}{
		"size": size,
		"query": map[string]interface{}{
			"match_all": map[string]interface{}{},
		},
		"_source": []string{"content", "source", "metadata"},
	}

	var allDocs []adapter.Document
	path := "/" + idx + "/_search?scroll=1m"

	var lastScrollID string

	for {
		data, statusCode, err := a.doRequest(ctx, "POST", path, body)
		if err != nil {
			return nil, fmt.Errorf("list documents: %w", err)
		}
		if statusCode >= 300 {
			return nil, fmt.Errorf("list documents failed: status %d: %s", statusCode, string(data))
		}

		var resp struct {
			ScrollID string `json:"_scroll_id"`
			Hits     struct {
				Total struct {
					Value int `json:"value"`
				} `json:"total"`
				Hits []struct {
					ID     string                 `json:"_id"`
					Source map[string]interface{} `json:"_source"`
				} `json:"hits"`
			} `json:"hits"`
		}

		if err := json.Unmarshal(data, &resp); err != nil {
			return nil, fmt.Errorf("parse list response: %w", err)
		}

		lastScrollID = resp.ScrollID

		if len(resp.Hits.Hits) == 0 {
			break
		}

		for _, hit := range resp.Hits.Hits {
			doc := adapter.Document{
				ID:      hit.ID,
				Content: strVal(hit.Source["content"]),
				Source:  strVal(hit.Source["source"]),
			}
			if md, ok := hit.Source["metadata"].(map[string]interface{}); ok {
				doc.Metadata = make(map[string]string, len(md))
				for k, v := range md {
					doc.Metadata[k] = fmt.Sprintf("%v", v)
				}
			}
			allDocs = append(allDocs, doc)
			if limit > 0 && len(allDocs) >= limit {
				break
			}
		}

		if limit > 0 && len(allDocs) >= limit {
			break
		}

		if len(allDocs) >= resp.Hits.Total.Value {
			break
		}

		// Continue with scroll
		path = "/_search/scroll"
		body = map[string]interface{}{
			"scroll":    "1m",
			"scroll_id": resp.ScrollID,
		}
	}

	// Clean up scroll context to free ES resources
	if lastScrollID != "" {
		if _, _, err := a.doRequest(ctx, "DELETE", "/_search/scroll", map[string]interface{}{"scroll_id": lastScrollID}); err != nil {
			// Best-effort cleanup; log but don't fail the listing
			log.Printf("scroll cleanup warning: %v", err)
		}
	}

	return allDocs, nil
}

// Health checks Elasticsearch connectivity.
func (a *Adapter) Health(ctx context.Context) error {
	_, statusCode, err := a.doRequest(ctx, "GET", "/_cluster/health", nil)
	if err != nil {
		return err
	}
	if statusCode >= 300 {
		return fmt.Errorf("elasticsearch health check failed: status %d", statusCode)
	}
	return nil
}

func strVal(v interface{}) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprintf("%v", v)
}

// Ensure Adapter implements adapter.Adapter interface.
var _ adapter.Adapter = (*Adapter)(nil)
