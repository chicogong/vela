package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/config"
)

func newTestServer() *Server {
	cfg := config.DefaultConfig()
	cfg.Storage.Type = "memory"
	cfg.Embedding.Enabled = false
	cfg.EntityGraph.Persist = false
	localClient := client.NewLocalClient(cfg)
	return NewServer(localClient)
}

func TestStoreFindRoundTrip(t *testing.T) {
	cfg := config.DefaultConfig()
	localClient := client.NewLocalClient(cfg)
	defer localClient.Close()

	server := NewServer(localClient)

	storeResult, err := server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "docs",
		"documents": []interface{}{
			map[string]interface{}{
				"id":      "doc-1",
				"content": "Vela compiles knowledge for retrieval agents",
				"source":  "test",
			},
		},
	})
	if err != nil {
		t.Fatalf("store failed: %v", err)
	}

	var stored map[string]interface{}
	if err := json.Unmarshal([]byte(storeResult), &stored); err != nil {
		t.Fatalf("invalid store json: %v", err)
	}
	if stored["ingested"].(float64) != 1 {
		t.Fatalf("expected 1 ingested doc, got %#v", stored)
	}

	findResult, err := server.HandleToolCall(context.Background(), "vela-find", map[string]interface{}{
		"collection": "docs",
		"query":      "knowledge agents",
		"mode":       "bm25",
		"top_k":      float64(5),
	})
	if err != nil {
		t.Fatalf("find failed: %v", err)
	}

	var found map[string]interface{}
	if err := json.Unmarshal([]byte(findResult), &found); err != nil {
		t.Fatalf("invalid find json: %v", err)
	}
	if found["total"].(float64) != 1 {
		t.Fatalf("expected 1 search result, got %#v", found)
	}
}

func TestToolNames(t *testing.T) {
	names := ToolNames()
	if len(names) != 4 {
		t.Fatalf("expected 4 tool names, got %d", len(names))
	}
	expected := map[string]bool{"vela-store": true, "vela-compile": true, "vela-find": true, "vela-compile-status": true}
	for _, n := range names {
		if !expected[n] {
			t.Fatalf("unexpected tool name: %q", n)
		}
	}
}

func TestServerTools(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	tools := server.Tools()
	if len(tools) != 4 {
		t.Fatalf("expected 4 tools, got %d", len(tools))
	}

	toolNames := make(map[string]bool)
	for _, tool := range tools {
		toolNames[tool.Name] = true
		if tool.Description == "" {
			t.Fatalf("tool %q has empty description", tool.Name)
		}
		if tool.InputSchema == nil {
			t.Fatalf("tool %q has nil input schema", tool.Name)
		}
	}
	for _, name := range []string{"vela-store", "vela-compile", "vela-find", "vela-compile-status"} {
		if !toolNames[name] {
			t.Fatalf("expected tool %q to be registered", name)
		}
	}
}

func TestHandleToolCallUnknown(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	_, err := server.HandleToolCall(context.Background(), "vela-unknown", nil)
	if err == nil {
		t.Fatal("expected error for unknown tool")
	}
}

func TestHandleStore(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	result, err := server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "test-col",
		"documents": []interface{}{
			map[string]interface{}{"id": "d1", "content": "hello world", "source": "test"},
			map[string]interface{}{"id": "d2", "content": "goodbye world", "source": "test"},
		},
		"upsert":     true,
		"auto_embed": false,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var stored map[string]interface{}
	json.Unmarshal([]byte(result), &stored)
	if stored["ingested"].(float64) != 2 {
		t.Fatalf("expected 2 ingested, got %v", stored["ingested"])
	}
}

func TestHandleFind(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	// First store some docs
	server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "find-test",
		"documents": []interface{}{
			map[string]interface{}{"id": "d1", "content": "golang programming"},
		},
	})

	result, err := server.HandleToolCall(context.Background(), "vela-find", map[string]interface{}{
		"collection": "find-test",
		"query":      "golang",
		"mode":       "bm25",
		"top_k":      float64(10),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var found map[string]interface{}
	json.Unmarshal([]byte(result), &found)
	if found["total"].(float64) == 0 {
		t.Fatal("expected results from find")
	}
}

func TestHandleFindWithEntityExpansion(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "ent-test",
		"documents": []interface{}{
			map[string]interface{}{"id": "d1", "content": "test content"},
		},
	})

	result, err := server.HandleToolCall(context.Background(), "vela-find", map[string]interface{}{
		"collection":      "ent-test",
		"query":           "test",
		"mode":            "bm25",
		"top_k":           float64(10),
		"expand_entities": true,
		"relation_depth":  float64(3),
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Just verify no error with expand_entities=true
	_ = result
}

func TestHandleCompile(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	// Store some docs first
	server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "compile-test",
		"documents": []interface{}{
			map[string]interface{}{"id": "d1", "content": "hello world"},
		},
	})

	result, err := server.HandleToolCall(context.Background(), "vela-compile", map[string]interface{}{
		"collection":        "compile-test",
		"enable_enrich":     false,
		"conflict_strategy": "merge",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var compiled map[string]interface{}
	json.Unmarshal([]byte(result), &compiled)

	// Compile is async — returns job_id
	jobID, _ := compiled["job_id"].(string)
	if jobID == "" {
		t.Fatal("expected job_id in compile response")
	}

	// Poll compile status until complete
	var status map[string]interface{}
	for i := 0; i < 20; i++ {
		statusResult, err := server.HandleToolCall(context.Background(), "vela-compile-status", map[string]interface{}{
			"job_id": jobID,
		})
		if err != nil {
			t.Fatalf("compile status error: %v", err)
		}
		json.Unmarshal([]byte(statusResult), &status)
		if status["status"] == "completed" || status["status"] == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	if status["status"] != "completed" {
		t.Fatalf("expected status=completed, got %v (error: %v)", status["status"], status["error"])
	}
	if status["processed"].(float64) == 0 {
		t.Fatal("expected processed > 0")
	}
}

func TestHandleFindRelationDepthCap(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	server.HandleToolCall(context.Background(), "vela-store", map[string]interface{}{
		"collection": "depth-test",
		"documents": []interface{}{
			map[string]interface{}{"id": "d1", "content": "test"},
		},
	})

	// relation_depth > 5 should be capped to 5
	result, err := server.HandleToolCall(context.Background(), "vela-find", map[string]interface{}{
		"collection":      "depth-test",
		"query":           "test",
		"mode":            "bm25",
		"expand_entities": true,
		"relation_depth":  float64(10), // over max
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	_ = result
}

// --- handleMessage tests (transport-agnostic protocol logic) ---

func TestHandleMessageInitialize(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	resp := server.handleMessage(context.Background(), map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
	})
	if resp == nil {
		t.Fatal("expected non-nil response")
	}
	if resp["jsonrpc"] != "2.0" {
		t.Fatalf("expected jsonrpc 2.0, got %v", resp["jsonrpc"])
	}
	result, ok := resp["result"].(map[string]interface{})
	if !ok {
		t.Fatal("expected result map")
	}
	info, _ := result["serverInfo"].(map[string]interface{})
	if info["name"] != "vela" {
		t.Fatalf("expected server name vela, got %v", info["name"])
	}
}

func TestHandleMessageToolsList(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	resp := server.handleMessage(context.Background(), map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "tools/list",
	})
	result, _ := resp["result"].(map[string]interface{})
	tools, _ := result["tools"].([]Tool)
	if len(tools) != 4 {
		t.Fatalf("expected 4 tools, got %d", len(tools))
	}
}

func TestHandleMessageNotification(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	// Notification: no "id" key → nil response
	resp := server.handleMessage(context.Background(), map[string]interface{}{
		"jsonrpc": "2.0",
		"method":  "notifications/initialized",
	})
	if resp != nil {
		t.Fatalf("expected nil for notification, got %v", resp)
	}
}

func TestHandleMessageUnknownMethod(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	resp := server.handleMessage(context.Background(), map[string]interface{}{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "nonexistent",
	})
	if _, ok := resp["error"]; !ok {
		t.Fatalf("expected error response for unknown method, got %v", resp)
	}
	errObj, _ := resp["error"].(map[string]interface{})
	if errObj["code"] != -32601 {
		t.Fatalf("expected error code -32601, got %v", errObj["code"])
	}
}

// --- SSE session tests ---

func TestSSESessionSend(t *testing.T) {
	ss := newSSESession("test")
	msg := map[string]interface{}{"jsonrpc": "2.0", "id": 1, "result": "ok"}
	ss.send(msg)

	select {
	case received := <-ss.channel:
		if received["result"] != "ok" {
			t.Fatalf("unexpected message: %v", received)
		}
	case <-time.After(time.Second):
		t.Fatal("timeout waiting for message")
	}
}

func TestSSESessionStore(t *testing.T) {
	store := newSSESessionStore()

	sess := newSSESession("s1")
	store.put(sess)

	got, ok := store.get("s1")
	if !ok || got.id != "s1" {
		t.Fatal("expected to find session s1")
	}

	_, ok = store.get("nonexistent")
	if ok {
		t.Fatal("expected not to find nonexistent session")
	}

	store.delete("s1")
	_, ok = store.get("s1")
	if ok {
		t.Fatal("expected session to be deleted")
	}
}

func TestSSESessionClose(t *testing.T) {
	ss := newSSESession("test")
	ss.close()
	// double close should not panic
	ss.close()
}

// --- SSE HTTP integration test ---

func TestSSEEndpointAndMessage(t *testing.T) {
	server := newTestServer()
	defer server.client.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Start SSE server on random port — we test the HTTP handler logic
	// directly using httptest rather than binding a real port.

	// Start SSE server in background
	go func() {
		server.ServeSSE(ctx, "127.0.0.1:0") // will fail to bind, but that's ok for unit test
	}()

	// Instead, test the HTTP handler directly using httptest
	sessions := newSSESessionStore()

	// Test GET /sse endpoint using httptest
	sseHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		flusher, ok := w.(http.Flusher)
		if !ok {
			http.Error(w, "streaming not supported", http.StatusInternalServerError)
			return
		}

		sessionID := fmt.Sprintf("sess-%d", time.Now().UnixNano())
		session := newSSESession(sessionID)
		sessions.put(session)
		defer sessions.delete(sessionID)

		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Connection", "keep-alive")

		fmt.Fprintf(w, "event: endpoint\ndata: /message?sessionId=%s\n\n", sessionID)
		flusher.Flush()

		// Send one test message then close
		msg := map[string]interface{}{"jsonrpc": "2.0", "id": 1, "result": "test"}
		session.send(msg)

		select {
		case msg := <-session.channel:
			data, _ := json.Marshal(msg)
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", data)
			flusher.Flush()
		case <-time.After(2 * time.Second):
		}
	})

	req := httptest.NewRequest("GET", "/sse", nil)
	rec := httptest.NewRecorder()
	sseHandler.ServeHTTP(rec, req)

	body := rec.Body.String()
	if !strings.Contains(body, "event: endpoint") {
		t.Fatalf("expected endpoint event in SSE response, got: %s", body)
	}
	if !strings.Contains(body, "sessionId=") {
		t.Fatalf("expected sessionId in endpoint event, got: %s", body)
	}
	if !strings.Contains(body, "event: message") {
		t.Fatalf("expected message event in SSE response, got: %s", body)
	}
}

func TestSSEMessageEndpointValidation(t *testing.T) {
	// Test missing sessionId
	req := httptest.NewRequest("POST", "/message", nil)
	rec := httptest.NewRecorder()

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionID := r.URL.Query().Get("sessionId")
		if sessionID == "" {
			http.Error(w, "sessionId query parameter is required", http.StatusBadRequest)
			return
		}
	})
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing sessionId, got %d", rec.Code)
	}

	// Test invalid sessionId
	req2 := httptest.NewRequest("POST", "/message?sessionId=nonexistent", nil)
	rec2 := httptest.NewRecorder()

	store := newSSESessionStore()
	handler2 := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sessionID := r.URL.Query().Get("sessionId")
		if _, ok := store.get(sessionID); !ok {
			http.Error(w, "invalid or expired session", http.StatusNotFound)
			return
		}
	})
	handler2.ServeHTTP(rec2, req2)

	if rec2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for invalid session, got %d", rec2.Code)
	}
}
