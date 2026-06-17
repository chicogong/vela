package mcp

import (
	"context"
	"encoding/json"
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
