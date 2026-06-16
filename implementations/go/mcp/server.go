package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"strings"

	"github.com/chicogong/vela/internal/adapter"
	"github.com/chicogong/vela/internal/compile"
	"github.com/chicogong/vela/internal/entity"
	"github.com/chicogong/vela/internal/search"
)

// Server implements an MCP server for Vela.
//
// It exposes three tools that let AI Agents interact with Vela:
//   - vela-store:  ingest documents into a collection
//   - vela-compile: trigger 3-Pass knowledge compilation
//   - vela-find:  search compiled knowledge and traverse entity graph
//
// Transport: stdio (primary), HTTP/SSE (optional).
type Server struct {
	engine  *search.Engine
	adapter adapter.Adapter
	graph   *entity.Graph
	tools   []Tool
}

// Tool represents an MCP tool definition.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

// NewServer creates an MCP server with the standard three tools.
func NewServer(engine *search.Engine, a adapter.Adapter, g *entity.Graph) *Server {
	s := &Server{
		engine:  engine,
		adapter: a,
		graph:   g,
	}
	s.tools = s.registerTools()
	return s
}

func (s *Server) registerTools() []Tool {
	return []Tool{
		{
			Name:        "vela-store",
			Description: "Ingest documents into a Vela collection. Supports auto-embedding and upsert mode.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"collection": map[string]interface{}{"type": "string", "description": "Target collection name"},
					"documents": map[string]interface{}{
						"type": "array",
						"items": map[string]interface{}{
							"type": "object",
							"properties": map[string]interface{}{
								"id":      map[string]interface{}{"type": "string"},
								"content": map[string]interface{}{"type": "string"},
								"source":  map[string]interface{}{"type": "string"},
							},
							"required": []string{"id", "content"},
						},
					},
					"upsert":     map[string]interface{}{"type": "boolean", "description": "Update if exists (default: true)"},
					"auto_embed": map[string]interface{}{"type": "boolean", "description": "Compute embeddings server-side (default: true)"},
				},
				"required": []string{"collection", "documents"},
			},
		},
		{
			Name:        "vela-compile",
			Description: "Trigger 3-Pass knowledge compilation on a collection. Ingest→Enrich(optional)→Index. Set enable_enrich=false for zero-LLM-cost compilation.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"collection":    map[string]interface{}{"type": "string", "description": "Collection to compile"},
					"enable_enrich": map[string]interface{}{"type": "boolean", "description": "Run Enrich pass (entity extraction + conflict resolution). Default: true"},
					"conflict_strategy": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"merge", "keep_both", "flag"},
						"description": "How to resolve multi-source conflicts. Default: merge",
					},
					"full_recompile": map[string]interface{}{"type": "boolean", "description": "Full recompile vs incremental. Default: false"},
				},
				"required": []string{"collection"},
			},
		},
		{
			Name:        "vela-find",
			Description: "Search compiled knowledge and traverse entity graph. Supports hybrid (BM25+kNN), BM25-only, and kNN-only modes. Optionally expand related entities via N-hop traversal.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"query":      map[string]interface{}{"type": "string", "description": "Search query text"},
					"collection": map[string]interface{}{"type": "string", "description": "Collection to search"},
					"mode": map[string]interface{}{
						"type":        "string",
						"enum":        []string{"hybrid", "bm25", "knn"},
						"description": "Search mode. Default: hybrid",
					},
					"top_k": map[string]interface{}{"type": "integer", "description": "Max results. Default: 10"},
					"expand_entities": map[string]interface{}{
						"type":        "boolean",
						"description": "Expand related entities via graph traversal. Default: false",
					},
					"relation_depth": map[string]interface{}{
						"type":        "integer",
						"description": "Max hop depth for entity expansion. Default: 2, max: 5",
					},
				},
				"required": []string{"query", "collection"},
			},
		},
	}
}

// Tools returns the list of available MCP tools.
func (s *Server) Tools() []Tool {
	return s.tools
}

// HandleToolCall dispatches an MCP tool call.
func (s *Server) HandleToolCall(ctx context.Context, toolName string, arguments map[string]interface{}) (string, error) {
	switch toolName {
	case "vela-store":
		return s.handleStore(ctx, arguments)
	case "vela-compile":
		return s.handleCompile(ctx, arguments)
	case "vela-find":
		return s.handleFind(ctx, arguments)
	default:
		return "", fmt.Errorf("unknown tool: %s", toolName)
	}
}

func (s *Server) handleStore(ctx context.Context, args map[string]interface{}) (string, error) {
	collection, _ := args["collection"].(string)
	docsRaw, _ := args["documents"].([]interface{})
	upsert := true
	if v, ok := args["upsert"].(bool); ok {
		upsert = v
	}
	autoEmbed := true
	if v, ok := args["auto_embed"].(bool); ok {
		autoEmbed = v
	}

	var docs []adapter.Document
	for _, d := range docsRaw {
		dm, _ := d.(map[string]interface{})
		id, _ := dm["id"].(string)
		content, _ := dm["content"].(string)
		source, _ := dm["source"].(string)
		docs = append(docs, adapter.Document{
			ID:      id,
			Content: content,
			Source:  source,
		})
	}

	resp, err := s.adapter.Ingest(ctx, &adapter.IngestRequest{
		Collection: collection,
		Documents:  docs,
		AutoEmbed:  autoEmbed,
		Upsert:     upsert,
	})
	if err != nil {
		return "", err
	}

	result := map[string]interface{}{
		"ingested": resp.Ingested,
		"ids":      resp.IDs,
	}
	b, _ := json.Marshal(result)
	return string(b), nil
}

func (s *Server) handleCompile(ctx context.Context, args map[string]interface{}) (string, error) {
	collection, _ := args["collection"].(string)
	enableEnrich := true
	if v, ok := args["enable_enrich"].(bool); ok {
		enableEnrich = v
	}
	conflictStrategy := "merge"
	if v, ok := args["conflict_strategy"].(string); ok {
		conflictStrategy = strings.ToLower(v)
	}

	opts := compile.DefaultOptions()
	opts.EnableEnrich = enableEnrich
	opts.ConflictStrategy = conflictStrategy

	// Create compiler and run 3-Pass pipeline.
	compiler := compile.NewCompiler(nil, opts) // LLM client injected in production
	output, err := compiler.Run(ctx, &compile.PassInput{
		Collection: collection,
		Options:    opts,
	})
	if err != nil {
		return "", err
	}

	result := map[string]interface{}{
		"job_id":    fmt.Sprintf("compile-%s", collection),
		"processed": output.Processed,
		"entities":  len(output.Entities),
		"relations": len(output.Relations),
		"enriched":  enableEnrich,
	}
	b, _ := json.Marshal(result)
	return string(b), nil
}

func (s *Server) handleFind(ctx context.Context, args map[string]interface{}) (string, error) {
	query, _ := args["query"].(string)
	collection, _ := args["collection"].(string)
	mode := "hybrid"
	if v, ok := args["mode"].(string); ok {
		mode = strings.ToLower(v)
	}
	topK := 10
	if v, ok := args["top_k"].(float64); ok {
		topK = int(v)
	}
	expandEntities := false
	if v, ok := args["expand_entities"].(bool); ok {
		expandEntities = v
	}
	relationDepth := 2
	if v, ok := args["relation_depth"].(float64); ok {
		relationDepth = int(v)
		if relationDepth > 5 {
			relationDepth = 5
		}
	}

	// Execute search via engine.
	resp, err := s.engine.Search(ctx, s.adapter, &adapter.SearchRequest{
		Query:      query,
		Collection: collection,
		Mode:       mode,
		TopK:       topK,
	})
	if err != nil {
		return "", err
	}

	result := map[string]interface{}{
		"results": resp.Results,
		"total":   resp.Total,
	}

	// Optionally expand related entities from graph.
	if expandEntities && s.graph != nil {
		// Find entities mentioned in search results and expand.
		var relatedEntities []string
		for _, doc := range resp.Results {
			if e, ok := s.graph.GetEntity(doc.ID); ok {
				neighbors := s.graph.Neighbors(e.ID, relationDepth)
				for _, n := range neighbors {
					relatedEntities = append(relatedEntities, n.Name)
				}
			}
		}
		result["related_entities"] = relatedEntities
	}

	b, _ := json.Marshal(result)
	return string(b), nil
}

// ServeStdio runs the MCP server over stdio transport.
// This is the primary transport for MCP integrations.
func (s *Server) ServeStdio() error {
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)

	for {
		var request map[string]interface{}
		if err := decoder.Decode(&request); err != nil {
			if err == io.EOF {
				return nil
			}
			log.Printf("decode error: %v", err)
			continue
		}

		// Handle MCP protocol messages.
		method, _ := request["method"].(string)
		id := request["id"]

		switch method {
		case "initialize":
			s.respond(encoder, id, map[string]interface{}{
				"protocolVersion": "2024-11-05",
				"capabilities": map[string]interface{}{
					"tools": map[string]interface{}{},
				},
				"serverInfo": map[string]interface{}{
					"name":    "vela",
					"version": "0.1.0",
				},
			})
		case "tools/list":
			s.respond(encoder, id, map[string]interface{}{
				"tools": s.tools,
			})
		case "tools/call":
			params, _ := request["params"].(map[string]interface{})
			toolName, _ := params["name"].(string)
			arguments, _ := params["arguments"].(map[string]interface{})
			result, err := s.HandleToolCall(context.Background(), toolName, arguments)
			if err != nil {
				s.respond(encoder, id, map[string]interface{}{
					"content": []map[string]interface{}{
						{"type": "text", "text": fmt.Sprintf("Error: %v", err)},
					},
					"isError": true,
				})
			} else {
				s.respond(encoder, id, map[string]interface{}{
					"content": []map[string]interface{}{
						{"type": "text", "text": result},
					},
				})
			}
		}
	}
}

func (s *Server) respond(encoder *json.Encoder, id interface{}, result interface{}) {
	response := map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}
	if err := encoder.Encode(response); err != nil {
		log.Printf("encode error: %v", err)
	}
}
