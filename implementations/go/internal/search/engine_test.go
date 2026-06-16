package search

import (
	"testing"

	"github.com/chicogong/vela/internal/adapter"
)

func TestRRFFusePromotesDocumentsReturnedByMultipleStrategies(t *testing.T) {
	results := map[string][]adapter.ScoredDoc{
		"bm25": {
			{ID: "doc-a", Content: "keyword"},
			{ID: "doc-b", Content: "shared"},
		},
		"knn": {
			{ID: "doc-c", Content: "semantic"},
			{ID: "doc-b", Content: "shared"},
		},
	}

	fused := RRFFuse(results, 60)

	if len(fused) != 3 {
		t.Fatalf("expected 3 fused docs, got %d", len(fused))
	}
	if fused[0].ID != "doc-b" {
		t.Fatalf("expected doc-b to rank first because it appears in both strategies, got %q", fused[0].ID)
	}
	if fused[0].Score <= 0 {
		t.Fatalf("expected RRF score to be set, got %f", fused[0].Score)
	}
}
