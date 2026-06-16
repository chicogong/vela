package main

import (
	"context"

	"github.com/chicogong/vela/internal/client"
	"github.com/spf13/cobra"
)

var compileCmd = &cobra.Command{
	Use:   "compile --collection NAME",
	Short: "Trigger knowledge compilation",
	Long: `Trigger 3-Pass knowledge compilation on a collection.

Passes: Ingest → Enrich (optional) → Index.
Set --no-enrich for zero-LLM-cost compilation.

Examples:
  vela compile --collection docs
  vela compile --collection docs --no-enrich
  vela compile --collection docs --conflict flag`,
	RunE: runCompile,
}

func init() {
	compileCmd.Flags().String("collection", "", "Collection to compile (required)")
	compileCmd.Flags().Bool("no-enrich", false, "Skip Enrich pass (zero LLM cost)")
	compileCmd.Flags().String("conflict", "merge", "Conflict strategy: merge|keep_both|flag")

	_ = compileCmd.MarkFlagRequired("collection")

	rootCmd.AddCommand(compileCmd)
}

func runCompile(cmd *cobra.Command, args []string) error {
	collection, _ := cmd.Flags().GetString("collection")
	noEnrich, _ := cmd.Flags().GetBool("no-enrich")
	conflict, _ := cmd.Flags().GetString("conflict")

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.Compile(context.Background(), &client.CompileParams{
		Collection:       collection,
		EnableEnrich:     !noEnrich,
		ConflictStrategy: conflict,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteCompile(result)
}
