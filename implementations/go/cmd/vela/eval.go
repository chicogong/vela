package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/eval"
	"github.com/spf13/cobra"
)

var evalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run evaluation benchmarks against Vela",
	Long: `Evaluate retrieval quality using built-in or custom datasets. Computes NDCG, Recall, Precision, and MRR.

Built-in datasets (no ingestion needed, but require pre-stored documents):
  scidocs, conflict, entity-relation

BEIR datasets (auto-ingest corpus before evaluation):
  beir-sample          — embedded small BEIR dataset (15 docs, 8 queries)
  --beir-dir <path>    — load any BEIR-format directory (corpus.jsonl + queries.jsonl + qrels.tsv)`,
	RunE: runEval,
}

var (
	evalDataset  string
	evalOutput   string
	evalCompare  bool
	evalBEIRDir  string
	evalLimit    int
	evalNoIngest bool
)

func init() {
	evalCmd.Flags().StringVar(&evalDataset, "dataset", "scidocs", "evaluation dataset: scidocs, conflict, entity-relation, beir-sample")
	evalCmd.Flags().StringVar(&evalOutput, "output", "table", "output format: table, json")
	evalCmd.Flags().BoolVar(&evalCompare, "compare", false, "compare before and after compilation")
	evalCmd.Flags().StringVar(&evalBEIRDir, "beir-dir", "", "path to BEIR-format dataset directory (corpus.jsonl, queries.jsonl, qrels.tsv)")
	evalCmd.Flags().IntVar(&evalLimit, "limit", 0, "limit number of documents to load from corpus (0 = all)")
	evalCmd.Flags().BoolVar(&evalNoIngest, "no-ingest", false, "skip auto-ingestion of BEIR corpus (assume already stored)")
}

func runEval(cmd *cobra.Command, args []string) error {
	cfg := loadConfig()

	c := newClient(cfg)
	defer c.Close()

	ctx := context.Background()

	// Determine if we're using a BEIR dataset
	var beirDS *eval.BEIRDataset
	var dataset *eval.Dataset

	if evalBEIRDir != "" {
		// Load BEIR dataset from external directory
		var err error
		beirDS, err = eval.LoadBEIRDataset(evalBEIRDir, "", evalLimit)
		if err != nil {
			return fmt.Errorf("load BEIR dataset from %s: %w", evalBEIRDir, err)
		}
		dataset = beirDS.ToDataset()
	} else if evalDataset == "beir-sample" {
		// Load embedded BEIR dataset
		var err error
		beirDS, err = eval.LoadEmbeddedBEIRDataset("beir-sample")
		if err != nil {
			return fmt.Errorf("load embedded BEIR dataset: %w", err)
		}
		dataset = beirDS.ToDataset()
	} else {
		// Legacy synthetic datasets
		switch evalDataset {
		case "scidocs":
			dataset = eval.SciDocsDataset()
		case "conflict":
			dataset = eval.ConflictDataset()
		case "entity-relation":
			dataset = eval.EntityRelationDataset()
		default:
			available := []string{"scidocs", "conflict", "entity-relation", "beir-sample"}
			return fmt.Errorf("unknown dataset: %s (available: %s)", evalDataset, strings.Join(available, ", "))
		}
	}

	// Auto-ingest BEIR corpus if applicable
	if beirDS != nil && !evalNoIngest {
		fmt.Fprintf(os.Stderr, "Ingesting %d documents into collection %q...\n", len(beirDS.Corpus), dataset.Queries[0].Collection)
		if err := ingestBEIRCorpus(ctx, c, beirDS); err != nil {
			return fmt.Errorf("ingest corpus: %w", err)
		}
		fmt.Fprintf(os.Stderr, "Ingestion complete.\n\n")
	}

	fmt.Fprintf(os.Stderr, "Running evaluation: %s (%d queries)\n\n", dataset.Name, len(dataset.Queries))

	// Run evaluation
	result, err := eval.Evaluate(ctx, c, dataset)
	if err != nil {
		return fmt.Errorf("evaluation failed: %w", err)
	}

	if evalCompare {
		// Compile first, then re-evaluate
		fmt.Fprintf(os.Stderr, "Compiling collections...\n")
		compiled := map[string]bool{}
		for _, q := range dataset.Queries {
			if !compiled[q.Collection] {
				if _, err := c.Compile(ctx, &client.CompileParams{
					Collection:       q.Collection,
					EnableEnrich:     true,
					ConflictStrategy: "merge",
				}); err != nil {
					fmt.Fprintf(os.Stderr, "compile %s: %v\n", q.Collection, err)
				}
				compiled[q.Collection] = true
			}
		}

		fmt.Fprintf(os.Stderr, "\nRe-evaluating after compilation...\n\n")
		afterResult, err := eval.Evaluate(ctx, c, dataset)
		if err != nil {
			return fmt.Errorf("post-compilation evaluation failed: %w", err)
		}

		fmt.Println("=== BEFORE compilation ===")
		fmt.Println(result.FormatSummary())
		fmt.Println("=== AFTER compilation ===")
		fmt.Println(afterResult.FormatSummary())

		// Delta
		fmt.Println("=== IMPROVEMENT ===")
		for _, k := range []int{1, 3, 5, 10} {
			delta := afterResult.Metrics.NDCGAtK[k] - result.Metrics.NDCGAtK[k]
			indicator := ""
			if delta > 0 {
				indicator = "+"
			}
			fmt.Printf("NDCG@%d: %s%.4f\n", k, indicator, delta)
		}
		return nil
	}

	// Print results
	if evalOutput == "json" {
		data, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return fmt.Errorf("json marshal: %w", err)
		}
		fmt.Println(string(data))
	} else {
		fmt.Println(result.FormatSummary())
	}

	return nil
}

// ingestBEIRCorpus ingests all documents from a BEIR dataset into Vela.
// Documents are batched (100 per batch) for efficiency.
func ingestBEIRCorpus(ctx context.Context, c client.Client, bd *eval.BEIRDataset) error {
	if len(bd.Corpus) == 0 {
		return nil
	}

	collection := "eval"
	if len(bd.Queries) > 0 {
		collection = bd.Queries[0].Collection
	}
	batchSize := 100

	for i := 0; i < len(bd.Corpus); i += batchSize {
		end := i + batchSize
		if end > len(bd.Corpus) {
			end = len(bd.Corpus)
		}

		batch := bd.Corpus[i:end]
		docs := make([]client.Document, len(batch))
		for j, doc := range batch {
			// Combine title + text for richer content
			content := doc.Text
			if doc.Title != "" {
				content = doc.Title + ". " + content
			}
			docs[j] = client.Document{
				ID:      doc.ID,
				Content: content,
				Source:  "beir",
				Metadata: map[string]string{
					"title": doc.Title,
				},
			}
		}

		_, err := c.Store(ctx, &client.StoreParams{
			Collection: collection,
			Documents:  docs,
			AutoEmbed:  true,
			Upsert:     true,
		})
		if err != nil {
			return fmt.Errorf("store batch %d-%d: %w", i, end-1, err)
		}

		fmt.Fprintf(os.Stderr, "  Ingested %d/%d documents...\n", end, len(bd.Corpus))
	}

	return nil
}
