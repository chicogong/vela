package eval

import (
	"context"
	"fmt"
	"math"

	"github.com/chicogong/vela/internal/client"
)

// Dataset is an evaluation dataset.
type Dataset struct {
	Name    string
	Queries []Query
}

// Query is a single evaluation query with relevance judgments.
type Query struct {
	ID           string
	Text         string
	Collection   string
	RelevantDocs []string // relevant document IDs (ground truth)
	Mode         string   // search mode: hybrid, bm25, knn
	TopK         int
}

// Metrics holds computed evaluation metrics.
type Metrics struct {
	RecallAtK    map[int]float64 // Recall@K for each K
	NDCGAtK      map[int]float64 // NDCG@K for each K
	MRR          float64         // Mean Reciprocal Rank
	PrecisionAtK map[int]float64 // Precision@K for each K
	Hits         int             // queries with at least one relevant result
	Total        int             // total queries
}

// QueryResult holds evaluation result for a single query.
type QueryResult struct {
	QueryID   string
	Retrieved []string // retrieved document IDs in rank order
	Relevant  []string // ground truth relevant IDs
}

// Evaluate runs an evaluation dataset against a Vela client.
func Evaluate(ctx context.Context, c client.Client, dataset *Dataset) (*EvaluationResult, error) {
	results := make([]QueryResult, 0, len(dataset.Queries))

	for _, q := range dataset.Queries {
		mode := q.Mode
		if mode == "" {
			mode = "hybrid"
		}
		topK := q.TopK
		if topK <= 0 {
			topK = 10
		}

		findResult, err := c.Find(ctx, &client.FindParams{
			Query:      q.Text,
			Collection: q.Collection,
			Mode:       mode,
			TopK:       topK,
		})
		if err != nil {
			results = append(results, QueryResult{
				QueryID:  q.ID,
				Relevant: q.RelevantDocs,
			})
			continue
		}

		retrieved := make([]string, 0, len(findResult.Results))
		for _, doc := range findResult.Results {
			retrieved = append(retrieved, doc.ID)
		}

		results = append(results, QueryResult{
			QueryID:   q.ID,
			Retrieved: retrieved,
			Relevant:  q.RelevantDocs,
		})
	}

	metrics := ComputeMetrics(results, []int{1, 3, 5, 10})

	return &EvaluationResult{
		Dataset: dataset.Name,
		Metrics: metrics,
		Results: results,
	}, nil
}

// ComputeMetrics computes evaluation metrics from query results.
func ComputeMetrics(results []QueryResult, ks []int) Metrics {
	m := Metrics{
		RecallAtK:    make(map[int]float64),
		NDCGAtK:      make(map[int]float64),
		PrecisionAtK: make(map[int]float64),
		Total:        len(results),
	}

	for _, k := range ks {
		var recallSum, ndcgSum, precSum float64
		evaluated := 0 // queries with non-empty relevance judgments

		for _, r := range results {
			if len(r.Relevant) == 0 {
				continue
			}
			evaluated++

			recall := recallAtK(r.Retrieved, r.Relevant, k)
			ndcg := ndcgAtK(r.Retrieved, r.Relevant, k)
			prec := precisionAtK(r.Retrieved, r.Relevant, k)

			recallSum += recall
			ndcgSum += ndcg
			precSum += prec
		}

		// Denominator: queries with non-empty ground truth (standard IR practice).
		n := float64(evaluated)
		if n == 0 {
			n = 1
		}
		m.RecallAtK[k] = recallSum / n
		m.NDCGAtK[k] = ndcgSum / n
		m.PrecisionAtK[k] = precSum / n
	}

	// MRR
	var mrrSum float64
	for _, r := range results {
		mrrSum += reciprocalRank(r.Retrieved, r.Relevant)
	}
	n := float64(len(results))
	if n == 0 {
		n = 1
	}
	m.MRR = mrrSum / n

	// Hits
	for _, r := range results {
		if hasOverlap(r.Retrieved, r.Relevant) {
			m.Hits++
		}
	}

	return m
}

// EvaluationResult holds the full evaluation output.
type EvaluationResult struct {
	Dataset string
	Metrics Metrics
	Results []QueryResult
}

// FormatSummary returns a human-readable summary of the evaluation.
func (r *EvaluationResult) FormatSummary() string {
	s := fmt.Sprintf("Dataset: %s\n", r.Dataset)
	s += fmt.Sprintf("Queries: %d | Hits: %d (%.1f%%)\n\n",
		r.Metrics.Total, r.Metrics.Hits,
		float64(r.Metrics.Hits)/float64(r.Metrics.Total)*100)

	s += fmt.Sprintf("%-12s %10s %10s %10s\n", "Metric", "Recall", "NDCG", "Precision")
	s += fmt.Sprintf("%-12s %10s %10s %10s\n", "-----", "------", "----", "---------")

	for _, k := range []int{1, 3, 5, 10} {
		s += fmt.Sprintf("@%-11d %10.4f %10.4f %10.4f\n",
			k, r.Metrics.RecallAtK[k], r.Metrics.NDCGAtK[k], r.Metrics.PrecisionAtK[k])
	}

	s += fmt.Sprintf("\nMRR: %.4f\n", r.Metrics.MRR)
	return s
}

// --- Metric implementations ---

func recallAtK(retrieved, relevant []string, k int) float64 {
	if len(relevant) == 0 {
		return 0
	}
	if k > len(retrieved) {
		k = len(retrieved)
	}
	relSet := toSet(relevant)
	hits := 0
	for i := 0; i < k; i++ {
		if relSet[retrieved[i]] {
			hits++
		}
	}
	return float64(hits) / float64(len(relevant))
}

func precisionAtK(retrieved, relevant []string, k int) float64 {
	if k == 0 {
		return 0
	}
	if k > len(retrieved) {
		k = len(retrieved)
	}
	relSet := toSet(relevant)
	hits := 0
	for i := 0; i < k; i++ {
		if relSet[retrieved[i]] {
			hits++
		}
	}
	return float64(hits) / float64(k)
}

func ndcgAtK(retrieved, relevant []string, k int) float64 {
	if len(relevant) == 0 {
		return 0
	}
	if k > len(retrieved) {
		k = len(retrieved)
	}

	relSet := toSet(relevant)

	// DCG
	dcg := 0.0
	for i := 0; i < k; i++ {
		if relSet[retrieved[i]] {
			dcg += 1.0 / math.Log2(float64(i)+2) // i+2 because rank starts at 1
		}
	}

	// IDCG (ideal: all relevant docs at top positions)
	idcg := 0.0
	n := min(len(relevant), k)
	for i := 0; i < n; i++ {
		idcg += 1.0 / math.Log2(float64(i)+2)
	}

	if idcg == 0 {
		return 0
	}
	return dcg / idcg
}

func reciprocalRank(retrieved, relevant []string) float64 {
	relSet := toSet(relevant)
	for i, id := range retrieved {
		if relSet[id] {
			return 1.0 / float64(i+1)
		}
	}
	return 0
}

func hasOverlap(a, b []string) bool {
	set := toSet(a)
	for _, s := range b {
		if set[s] {
			return true
		}
	}
	return false
}

func toSet(items []string) map[string]bool {
	s := make(map[string]bool, len(items))
	for _, item := range items {
		s[item] = true
	}
	return s
}

// --- Built-in synthetic test datasets ---
// NOTE: These use hardcoded doc IDs that must be pre-stored manually.
// For real evaluation with automatic corpus ingestion, use BEIR datasets
// (see beir.go: LoadBEIRDataset / LoadEmbeddedBEIRDataset).

// SciDocsDataset returns a synthetic dataset for quick smoke testing.
// DEPRECATED: Use LoadEmbeddedBEIRDataset("beir-sample") for real evaluation.
func SciDocsDataset() *Dataset {
	return &Dataset{
		Name: "scidocs-subset",
		Queries: []Query{
			{ID: "q1", Text: "deep learning for natural language processing", Collection: "scidocs", RelevantDocs: []string{"doc-1", "doc-5"}, Mode: "hybrid"},
			{ID: "q2", Text: "transformer attention mechanism", Collection: "scidocs", RelevantDocs: []string{"doc-2", "doc-7"}, Mode: "hybrid"},
			{ID: "q3", Text: "graph neural networks", Collection: "scidocs", RelevantDocs: []string{"doc-3"}, Mode: "hybrid"},
			{ID: "q4", Text: "reinforcement learning policy gradient", Collection: "scidocs", RelevantDocs: []string{"doc-4", "doc-8"}, Mode: "hybrid"},
			{ID: "q5", Text: "variational autoencoder generative model", Collection: "scidocs", RelevantDocs: []string{"doc-6"}, Mode: "hybrid"},
		},
	}
}

// ConflictDataset returns a dataset for testing conflict resolution quality.
func ConflictDataset() *Dataset {
	return &Dataset{
		Name: "conflict-resolution",
		Queries: []Query{
			{ID: "cq1", Text: "iPhone 15 上市时间", Collection: "conflict", RelevantDocs: []string{"news-iphone15-global", "news-iphone15-china"}, Mode: "hybrid"},
			{ID: "cq2", Text: "Python 3.12 release date", Collection: "conflict", RelevantDocs: []string{"py-release-blog", "py-release-official"}, Mode: "hybrid"},
		},
	}
}

// EntityRelationDataset returns a dataset for testing entity graph quality.
func EntityRelationDataset() *Dataset {
	return &Dataset{
		Name: "entity-relation",
		Queries: []Query{
			{ID: "eq1", Text: "Transformer and Attention relationship", Collection: "entity-test", RelevantDocs: []string{"doc-transformer", "doc-attention"}, Mode: "hybrid"},
			{ID: "eq2", Text: "Kubernetes Docker container", Collection: "entity-test", RelevantDocs: []string{"doc-k8s", "doc-docker"}, Mode: "hybrid"},
		},
	}
}

