package main

import (
	"context"
	"fmt"
	"time"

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
	compileCmd.Flags().Int("chunk-size", 0, "Chunk size in chars (0 = use default 512)")
	compileCmd.Flags().Int("chunk-overlap", 0, "Chunk overlap in chars (0 = use default 64)")
	compileCmd.Flags().Bool("async", false, "Return immediately without waiting for completion")

	_ = compileCmd.MarkFlagRequired("collection")

	rootCmd.AddCommand(compileCmd)
}

func runCompile(cmd *cobra.Command, args []string) error {
	collection, _ := cmd.Flags().GetString("collection")
	noEnrich, _ := cmd.Flags().GetBool("no-enrich")
	conflict, _ := cmd.Flags().GetString("conflict")
	chunkSize, _ := cmd.Flags().GetInt("chunk-size")
	chunkOverlap, _ := cmd.Flags().GetInt("chunk-overlap")
	async, _ := cmd.Flags().GetBool("async")

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.Compile(context.Background(), &client.CompileParams{
		Collection:       collection,
		EnableEnrich:     !noEnrich,
		ConflictStrategy: conflict,
		ChunkSize:        chunkSize,
		ChunkOverlap:     chunkOverlap,
	})
	if err != nil {
		return err
	}

	// If async mode, just print job ID and return
	if async {
		fmt.Printf("Compile job submitted: %s\n", result.JobID)
		fmt.Printf("Check status: vela compile-status %s\n", result.JobID)
		return nil
	}

	// Sync mode: poll until complete (with timeout)
	fmt.Printf("Compiling %s (job: %s)...\n", collection, result.JobID)

	pollCtx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	lastProgress := ""
	for {
		select {
		case <-pollCtx.Done():
			return fmt.Errorf("compile timed out after 5 minutes (job: %s)", result.JobID)
		default:
		}

		status, err := c.CompileStatus(pollCtx, &client.CompileStatusParams{
			JobID: result.JobID,
		})
		if err != nil {
			return fmt.Errorf("checking compile status: %w", err)
		}

		// Show progress if it changed
		if status.Progress != "" && status.Progress != lastProgress {
			lastProgress = status.Progress
			fmt.Printf("  [%s] %s\n", status.Status, status.Progress)
		}

		switch status.Status {
		case "completed":
			output := client.NewOutputWriter(cfg.CLI.Output)
			return output.WriteCompile(&client.CompileResult{
				JobID:     status.JobID,
				Processed: status.Processed,
				Entities:  status.Entities,
				Relations: status.Relations,
				Enriched:  status.Enriched,
			})
		case "failed":
			return fmt.Errorf("compile failed: %s", status.Error)
		case "pending", "running":
			time.Sleep(500 * time.Millisecond)
		default:
			return fmt.Errorf("unknown compile status: %s", status.Status)
		}
	}
}
