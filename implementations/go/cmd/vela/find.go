package main

import (
	"context"

	"github.com/chicogong/vela/internal/client"
	"github.com/spf13/cobra"
)

var findCmd = &cobra.Command{
	Use:   "find QUERY --collection NAME",
	Short: "Search compiled knowledge",
	Long: `Search compiled knowledge in a Vela collection.

Supports hybrid (BM25+kNN), BM25-only, and kNN-only modes.
Optionally expand related entities via N-hop graph traversal.

Examples:
  vela find "machine learning" --collection docs
  vela find "query" --collection docs --mode bm25 --top-k 5
  vela find "query" --collection docs --expand-entities --depth 3`,
	Args: cobra.ExactArgs(1),
	RunE: runFind,
}

func init() {
	findCmd.Flags().String("collection", "", "Collection to search (required)")
	findCmd.Flags().String("mode", "hybrid", "Search mode: hybrid|bm25|knn")
	findCmd.Flags().Int("top-k", 10, "Maximum results")
	findCmd.Flags().Bool("expand-entities", false, "Expand related entities via graph traversal")
	findCmd.Flags().Int("depth", 2, "Max hop depth for entity expansion (max: 5)")

	_ = findCmd.MarkFlagRequired("collection")

	rootCmd.AddCommand(findCmd)
}

func runFind(cmd *cobra.Command, args []string) error {
	query := args[0]
	collection, _ := cmd.Flags().GetString("collection")
	mode, _ := cmd.Flags().GetString("mode")
	topK, _ := cmd.Flags().GetInt("top-k")
	expandEntities, _ := cmd.Flags().GetBool("expand-entities")
	depth, _ := cmd.Flags().GetInt("depth")

	if depth > 5 {
		depth = 5
	}

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.Find(context.Background(), &client.FindParams{
		Query:          query,
		Collection:     collection,
		Mode:           mode,
		TopK:           topK,
		ExpandEntities: expandEntities,
		RelationDepth:  depth,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteFind(result)
}
