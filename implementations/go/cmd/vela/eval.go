package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/eval"
	"github.com/spf13/cobra"
)

var evalCmd = &cobra.Command{
	Use:   "eval",
	Short: "Run evaluation benchmarks against Vela",
	Long:  `Evaluate retrieval quality using built-in or custom datasets. Computes NDCG, Recall, Precision, and MRR.`,
	RunE:  runEval,
}

var (
	evalDataset string
	evalOutput  string
	evalCompare bool
)

func init() {
	evalCmd.Flags().StringVar(&evalDataset, "dataset", "scidocs", "evaluation dataset: scidocs, conflict, entity-relation")
	evalCmd.Flags().StringVar(&evalOutput, "output", "table", "output format: table, json")
	evalCmd.Flags().BoolVar(&evalCompare, "compare", false, "compare before and after compilation")
}

func runEval(cmd *cobra.Command, args []string) error {
	cfg := loadConfig()

	c := newClient(cfg)
	defer c.Close()

	ctx := context.Background()

	// Select dataset
	var dataset *eval.Dataset
	switch evalDataset {
	case "scidocs":
		dataset = eval.SciDocsDataset()
	case "conflict":
		dataset = eval.ConflictDataset()
	case "entity-relation":
		dataset = eval.EntityRelationDataset()
	default:
		return fmt.Errorf("unknown dataset: %s (available: scidocs, conflict, entity-relation)", evalDataset)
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
		// Compile each unique collection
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
