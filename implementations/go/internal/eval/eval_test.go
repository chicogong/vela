package eval

import (
	"testing"
)

func TestRecallAtK(t *testing.T) {
	retrieved := []string{"a", "b", "c", "d", "e"}
	relevant := []string{"a", "c", "f"}

	tests := []struct {
		k        int
		expected float64
	}{
		{1, 1.0 / 3.0},  // {a} → 1/3
		{3, 2.0 / 3.0},  // {a,b,c} → 2/3
		{5, 2.0 / 3.0},  // {a,b,c,d,e} → 2/3
		{10, 2.0 / 3.0}, // all retrieved → 2/3
	}

	for _, tt := range tests {
		got := recallAtK(retrieved, relevant, tt.k)
		if abs(got-tt.expected) > 0.001 {
			t.Errorf("recallAtK(k=%d) = %.4f, want %.4f", tt.k, got, tt.expected)
		}
	}
}

func TestPrecisionAtK(t *testing.T) {
	retrieved := []string{"a", "b", "c", "d", "e"}
	relevant := []string{"a", "c", "f"}

	tests := []struct {
		k        int
		expected float64
	}{
		{1, 1.0},       // {a} → 1/1
		{3, 2.0 / 3.0}, // {a,b,c} → 2/3
		{5, 2.0 / 5.0}, // {a,b,c,d,e} → 2/5
	}

	for _, tt := range tests {
		got := precisionAtK(retrieved, relevant, tt.k)
		if abs(got-tt.expected) > 0.001 {
			t.Errorf("precisionAtK(k=%d) = %.4f, want %.4f", tt.k, got, tt.expected)
		}
	}
}

func TestNDCGAtK(t *testing.T) {
	// Perfect ranking: all relevant docs at top
	retrieved := []string{"a", "c", "b", "d", "e"}
	relevant := []string{"a", "c"}

	ndcg := ndcgAtK(retrieved, relevant, 5)
	if ndcg != 1.0 {
		t.Errorf("NDCG for perfect ranking should be 1.0, got %.4f", ndcg)
	}

	// Worst ranking: no relevant docs in results
	retrieved2 := []string{"b", "d", "e"}
	ndcg2 := ndcgAtK(retrieved2, relevant, 3)
	if ndcg2 != 0.0 {
		t.Errorf("NDCG for no relevant results should be 0.0, got %.4f", ndcg2)
	}
}

func TestMRR(t *testing.T) {
	tests := []struct {
		retrieved []string
		relevant  []string
		expected  float64
	}{
		{[]string{"a", "b", "c"}, []string{"a"}, 1.0},       // rank 1
		{[]string{"b", "a", "c"}, []string{"a"}, 0.5},       // rank 2
		{[]string{"b", "c", "a"}, []string{"a"}, 1.0 / 3.0}, // rank 3
		{[]string{"b", "c", "d"}, []string{"a"}, 0.0},       // not found
	}

	for _, tt := range tests {
		got := reciprocalRank(tt.retrieved, tt.relevant)
		if abs(got-tt.expected) > 0.001 {
			t.Errorf("MRR(%v, %v) = %.4f, want %.4f", tt.retrieved, tt.relevant, got, tt.expected)
		}
	}
}

func TestComputeMetrics(t *testing.T) {
	results := []QueryResult{
		{
			QueryID:   "q1",
			Retrieved: []string{"a", "b", "c"},
			Relevant:  []string{"a"},
		},
		{
			QueryID:   "q2",
			Retrieved: []string{"d", "e", "f"},
			Relevant:  []string{"e"},
		},
	}

	metrics := ComputeMetrics(results, []int{1, 3, 5})

	// q1: recall@1 = 1.0, q2: recall@1 = 0.0 → avg = 0.5
	if abs(metrics.RecallAtK[1]-0.5) > 0.001 {
		t.Errorf("Recall@1 = %.4f, want 0.5", metrics.RecallAtK[1])
	}

	// Both have a hit
	if metrics.Hits != 2 {
		t.Errorf("Hits = %d, want 2", metrics.Hits)
	}

	if metrics.Total != 2 {
		t.Errorf("Total = %d, want 2", metrics.Total)
	}
}

func TestFormatSummary(t *testing.T) {
	result := &EvaluationResult{
		Dataset: "test",
		Metrics: Metrics{
			RecallAtK:    map[int]float64{1: 0.5, 3: 0.7, 5: 0.8, 10: 0.9},
			NDCGAtK:      map[int]float64{1: 0.6, 3: 0.7, 5: 0.75, 10: 0.8},
			PrecisionAtK: map[int]float64{1: 0.5, 3: 0.4, 5: 0.35, 10: 0.2},
			MRR:          0.65,
			Hits:         8,
			Total:        10,
		},
	}

	summary := result.FormatSummary()
	if summary == "" {
		t.Error("FormatSummary returned empty string")
	}
}

func TestBuiltinDatasets(t *testing.T) {
	ds := SciDocsDataset()
	if ds.Name != "scidocs-subset" {
		t.Errorf("unexpected dataset name: %s", ds.Name)
	}
	if len(ds.Queries) == 0 {
		t.Error("scidocs dataset has no queries")
	}

	cd := ConflictDataset()
	if cd.Name != "conflict-resolution" {
		t.Errorf("unexpected dataset name: %s", cd.Name)
	}

	ed := EntityRelationDataset()
	if ed.Name != "entity-relation" {
		t.Errorf("unexpected dataset name: %s", ed.Name)
	}
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
