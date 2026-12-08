package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/chicogong/vela/internal/client"
)

// Server implements an MCP server for Vela.
//
// It exposes four tools that let AI Agents interact with Vela:
//   - vela-store:  ingest documents into a collection
//   - vela-compile: trigger 3-Pass knowledge compilation
//   - vela-find:  search compiled knowledge and traverse entity graph
//   - vela-compile-status: check compile job status
//
// Transports: stdio (primary), SSE/HTTP (optional).
type Server struct {
	client client.Client
	tools  []Tool
}

// Tool represents an MCP tool definition.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
}

// NewServer creates an MCP server with the standard tools.
// All operations are routed through the Client interface.
func NewServer(c client.Client) *Server {
	s := &Server{
		client: c,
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
		{
			Name:        "vela-compile-status",
			Description: "Check the status of an asynchronous compile job. Returns current status (pending/running/completed/failed) and results when completed.",
			InputSchema: map[string]interface{}{
				"type": "object",
				"properties": map[string]interface{}{
					"job_id": map[string]interface{}{"type": "string", "description": "Compile job ID (returned by vela-compile)"},
				},
				"required": []string{"job_id"},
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
	case "vela-compile-status":
		return s.handleCompileStatus(ctx, arguments)
	default:
		return "", fmt.Errorf("unknown tool: %s", toolName)
	}
}

// --- Tool handlers ---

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

	var docs []client.Document
	for _, d := range docsRaw {
		dm, _ := d.(map[string]interface{})
		id, _ := dm["id"].(string)
		content, _ := dm["content"].(string)
		source, _ := dm["source"].(string)
		docs = append(docs, client.Document{
			ID:      id,
			Content: content,
			Source:  source,
		})
	}

	result, err := s.client.Store(ctx, &client.StoreParams{
		Collection: collection,
		Documents:  docs,
		AutoEmbed:  autoEmbed,
		Upsert:     upsert,
	})
	if err != nil {
		return "", err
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

	result, err := s.client.Compile(ctx, &client.CompileParams{
		Collection:       collection,
		EnableEnrich:     enableEnrich,
		ConflictStrategy: conflictStrategy,
	})
	if err != nil {
		return "", err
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

	result, err := s.client.Find(ctx, &client.FindParams{
		Query:          query,
		Collection:     collection,
		Mode:           mode,
		TopK:           topK,
		ExpandEntities: expandEntities,
		RelationDepth:  relationDepth,
	})
	if err != nil {
		return "", err
	}

	b, _ := json.Marshal(result)
	return string(b), nil
}

func (s *Server) handleCompileStatus(ctx context.Context, args map[string]interface{}) (string, error) {
	jobID, _ := args["job_id"].(string)
	if jobID == "" {
		return "", fmt.Errorf("job_id is required")
	}

	result, err := s.client.CompileStatus(ctx, &client.CompileStatusParams{
		JobID: jobID,
	})
	if err != nil {
		return "", err
	}

	b, _ := json.Marshal(result)
	return string(b), nil
}

// --- Protocol message handling (transport-agnostic) ---

// handleMessage processes a single JSON-RPC request and returns the response.
// This is the shared logic used by all transports (stdio, SSE, HTTP).
// Returns nil for JSON-RPC notifications (no response expected).
func (s *Server) handleMessage(ctx context.Context, request map[string]interface{}) map[string]interface{} {
	method, _ := request["method"].(string)

	// JSON-RPC notifications (requests without an "id" key) must not receive a response.
	if _, hasID := request["id"]; !hasID {
		return nil
	}
	id := request["id"]

	switch method {
	case "initialize":
		return s.jsonRPCResponse(id, map[string]interface{}{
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
		return s.jsonRPCResponse(id, map[string]interface{}{
			"tools": s.tools,
		})
	case "tools/call":
		params, _ := request["params"].(map[string]interface{})
		toolName, _ := params["name"].(string)
		arguments, _ := params["arguments"].(map[string]interface{})

		// Use a timeout context for tool calls to prevent hung operations.
		toolCtx, toolCancel := context.WithTimeout(ctx, 60*time.Second)
		result, err := s.HandleToolCall(toolCtx, toolName, arguments)
		toolCancel()

		if err != nil {
			return s.jsonRPCResponse(id, map[string]interface{}{
				"content": []map[string]interface{}{
					{"type": "text", "text": fmt.Sprintf("Error: %v", err)},
				},
				"isError": true,
			})
		}
		return s.jsonRPCResponse(id, map[string]interface{}{
			"content": []map[string]interface{}{
				{"type": "text", "text": result},
			},
		})
	default:
		return s.jsonRPCError(id, -32601, fmt.Sprintf("method not found: %s", method), nil)
	}
}

func (s *Server) jsonRPCResponse(id interface{}, result interface{}) map[string]interface{} {
	return map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"result":  result,
	}
}

func (s *Server) jsonRPCError(id interface{}, code int, message string, data interface{}) map[string]interface{} {
	errObj := map[string]interface{}{
		"code":    code,
		"message": message,
	}
	if data != nil {
		errObj["data"] = data
	}
	return map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   errObj,
	}
}

// --- Stdio transport ---

// ServeStdio runs the MCP server over stdio transport.
// The ctx parameter enables graceful shutdown; when cancelled,
// the server stops reading and returns ctx.Err().
func (s *Server) ServeStdio(ctx context.Context) error {
	decoder := json.NewDecoder(os.Stdin)
	encoder := json.NewEncoder(os.Stdout)

	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}

		var request map[string]interface{}
		if err := decoder.Decode(&request); err != nil {
			if err == io.EOF {
				return nil
			}
			log.Printf("mcp stdio: decode error: %v", err)
			continue
		}

		response := s.handleMessage(ctx, request)
		if response == nil {
			continue // notification, no response
		}
		if err := encoder.Encode(response); err != nil {
			log.Printf("mcp stdio: encode error: %v", err)
		}
	}
}

// --- SSE/HTTP transport ---

// sseSession represents a single SSE client connection.
type sseSession struct {
	id        string
	channel   chan map[string]interface{}
	closeOnce sync.Once
	done      chan struct{}
}

func newSSESession(id string) *sseSession {
	return &sseSession{
		id:      id,
		channel: make(chan map[string]interface{}, 64),
		done:    make(chan struct{}),
	}
}

func (ss *sseSession) send(msg map[string]interface{}) {
	select {
	case ss.channel <- msg:
	default:
		log.Printf("mcp sse: session %s channel full, dropping message", ss.id)
	}
}

func (ss *sseSession) close() {
	ss.closeOnce.Do(func() {
		close(ss.done)
	})
}

// sseSessionStore manages active SSE sessions.
type sseSessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*sseSession
}

func newSSESessionStore() *sseSessionStore {
	return &sseSessionStore{
		sessions: make(map[string]*sseSession),
	}
}

func (store *sseSessionStore) put(session *sseSession) {
	store.mu.Lock()
	defer store.mu.Unlock()
	store.sessions[session.id] = session
}

func (store *sseSessionStore) get(id string) (*sseSession, bool) {
	store.mu.RLock()
	defer store.mu.RUnlock()
	s, ok := store.sessions[id]
	return s, ok
}

func (store *sseSessionStore) delete(id string) {
	store.mu.Lock()
	defer store.mu.Unlock()
	if s, ok := store.sessions[id]; ok {
		s.close()
		delete(store.sessions, id)
	}
}

// ServeSSE runs the MCP server over SSE/HTTP transport.
// It starts an HTTP server on the given listener address with two endpoints:
//   - GET /sse — SSE stream for server-to-client messages
//   - POST /message — client-to-server JSON-RPC messages
//
// The ctx parameter enables graceful shutdown.
func (s *Server) ServeSSE(ctx context.Context, addr string) error {
	sessions := newSSESessionStore()

	mux := http.NewServeMux()

	// GET /sse — Client opens SSE connection to receive server-pushed events.
	// The server sends an "endpoint" event with the URL for posting messages.
	mux.HandleFunc("GET /sse", func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}

		sessionID := fmt.Sprintf("sess-%d", time.Now().UnixNano())
		session := newSSESession(sessionID)
		sessions.put(session)

		// Clean up on disconnect.
		defer func() {
			sessions.delete(sessionID)
		}()

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")
		w.Header().Set("Access-Control-Allow-Origin", "*")

		// Send the endpoint event so the client knows where to POST messages.
		fmt.Fprintf(w, "event: endpoint\ndata: /message?sessionId=%s\n\n", sessionID)
		flusher.Flush()

		// Stream responses to the client.
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.Context().Done():
				return
			case <-session.done:
				return
			case msg := <-session.channel:
				data, err := json.Marshal(msg)
				if err != nil {
					log.Printf("mcp sse: marshal error: %v", err)
					continue
				}
				fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
				flusher.Flush()
			}
		}
	})

	// POST /message — Client sends JSON-RPC requests here.
	// The response is pushed to the corresponding SSE session.
	mux.HandleFunc("POST /message", func(w http.ResponseWriter, r *http.Request) {
		sessionID := r.URL.Query().Get("sessionId")
		if sessionID == "" {
			http.Error(w, "sessionId query parameter is required", http.StatusBadRequest)
			return
		}

		session, ok := sessions.get(sessionID)
		if !ok {
			http.Error(w, "invalid or expired session", http.StatusNotFound)
			return
		}

		// Limit request body size.
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)) // 1MB max
		if err != nil {
			http.Error(w, "failed to read request body", http.StatusInternalServerError)
			return
		}

		var request map[string]interface{}
		if err := json.Unmarshal(body, &request); err != nil {
			http.Error(w, "invalid JSON-RPC request", http.StatusBadRequest)
			return
		}

		response := s.handleMessage(r.Context(), request)
		if response != nil {
			session.send(response)
		}

		w.WriteHeader(http.StatusAccepted)
	})

	// CORS preflight for browser-based MCP clients.
	mux.HandleFunc("OPTIONS /sse", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("OPTIONS /message", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.WriteHeader(http.StatusNoContent)
	})

	httpServer := &http.Server{
		Handler:      mux,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 0, // SSE connections are long-lived; no write timeout.
		IdleTimeout:  120 * time.Second,
	}

	// Graceful shutdown on context cancellation.
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := httpServer.Shutdown(shutdownCtx); err != nil {
			log.Printf("MCP SSE server shutdown error: %v", err)
		}

		// Close all sessions.
		sessions.mu.Lock()
		for id, ss := range sessions.sessions {
			ss.close()
			delete(sessions.sessions, id)
		}
		sessions.mu.Unlock()
	}()

	log.Printf("MCP SSE server listening on %s", addr)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
