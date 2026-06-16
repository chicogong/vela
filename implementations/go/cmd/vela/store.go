package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/chicogong/vela/internal/client"
	"github.com/spf13/cobra"
)

var storeCmd = &cobra.Command{
	Use:   "store --collection NAME [--file PATH]",
	Short: "Ingest documents into a collection",
	Long: `Ingest documents into a Vela collection.

Supports JSON Lines format (one JSON object per line).
Reads from --file or stdin if no file specified.

Examples:
  vela store --collection docs --file data.jsonl
  cat data.jsonl | vela store --collection docs
  echo '{"id":"1","content":"hello"}' | vela store --collection docs`,
	RunE: runStore,
}

func init() {
	storeCmd.Flags().String("collection", "", "Target collection name (required)")
	storeCmd.Flags().String("file", "", "Input file path (default: stdin)")
	storeCmd.Flags().String("source", "", "Source label for documents")
	storeCmd.Flags().Bool("no-auto-embed", false, "Disable server-side auto-embedding")
	storeCmd.Flags().Bool("no-upsert", false, "Skip documents that already exist (default: upsert)")

	_ = storeCmd.MarkFlagRequired("collection")

	rootCmd.AddCommand(storeCmd)
}

func runStore(cmd *cobra.Command, args []string) error {
	collection, _ := cmd.Flags().GetString("collection")
	filePath, _ := cmd.Flags().GetString("file")
	source, _ := cmd.Flags().GetString("source")
	noAutoEmbed, _ := cmd.Flags().GetBool("no-auto-embed")
	noUpsert, _ := cmd.Flags().GetBool("no-upsert")

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	// Read documents from file or stdin.
	var reader io.Reader
	if filePath != "" {
		f, err := os.Open(filePath)
		if err != nil {
			return fmt.Errorf("failed to open file: %w", err)
		}
		defer f.Close()
		reader = f
	} else {
		reader = os.Stdin
	}

	docs, err := readJSONLines(reader, source)
	if err != nil {
		return fmt.Errorf("failed to parse input: %w", err)
	}

	if len(docs) == 0 {
		return fmt.Errorf("no documents to ingest")
	}

	result, err := c.Store(context.Background(), &client.StoreParams{
		Collection: collection,
		Documents:  docs,
		AutoEmbed:  !noAutoEmbed,
		Upsert:     !noUpsert,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteStore(result, collection)
}

// jsonLineDoc is the expected format for JSON Lines input.
type jsonLineDoc struct {
	ID       string            `json:"id"`
	Content  string            `json:"content"`
	Source   string            `json:"source,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

func readJSONLines(r io.Reader, defaultSource string) ([]client.Document, error) {
	var docs []client.Document
	scanner := bufio.NewScanner(r)
	// Increase buffer size for large documents.
	scanner.Buffer(make([]byte, 0), 10*1024*1024) // 10MB max line

	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := scanner.Text()
		if line == "" {
			continue
		}

		var doc jsonLineDoc
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNum, err)
		}

		if doc.ID == "" || doc.Content == "" {
			return nil, fmt.Errorf("line %d: id and content are required", lineNum)
		}

		src := doc.Source
		if src == "" {
			src = defaultSource
		}

		docs = append(docs, client.Document{
			ID:       doc.ID,
			Content:  doc.Content,
			Source:   src,
			Metadata: doc.Metadata,
		})
	}

	return docs, scanner.Err()
}
