package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/chicogong/vela/internal/adapter/memory"
	"github.com/chicogong/vela/internal/entity"
	"github.com/chicogong/vela/internal/search"
)

func TestStoreFindRoundTrip(t *testing.T) {
	server := NewServer(search.NewHybridEngine(&search.NoopReranker{}), memory.New(), entity.NewGraph())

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
