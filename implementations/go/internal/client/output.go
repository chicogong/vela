package client

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
)

// OutputFormat controls how results are displayed.
type OutputFormat string

const (
	OutputTable OutputFormat = "table"
	OutputJSON  OutputFormat = "json"
)

// OutputWriter handles formatted output for CLI commands.
type OutputWriter struct {
	format OutputFormat
	out    io.Writer
}

// NewOutputWriter creates an output writer with the given format.
// If format is "table" but stdout is not a TTY, defaults to JSON.
func NewOutputWriter(format string) *OutputWriter {
	f := OutputFormat(format)
	if f == OutputTable && !isTTY() {
		f = OutputJSON
	}
	return &OutputWriter{format: f, out: os.Stdout}
}

func isTTY() bool {
	fi, _ := os.Stdout.Stat()
	return fi.Mode()&os.ModeCharDevice != 0
}

// WriteFind outputs search results.
func (w *OutputWriter) WriteFind(result *FindResult) error {
	if w.format == OutputJSON {
		return json.NewEncoder(w.out).Encode(result)
	}
	return w.writeFindTable(result)
}

func (w *OutputWriter) writeFindTable(r *FindResult) error {
	tw := tabwriter.NewWriter(w.out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSCORE\tSOURCE\tCONTENT")
	for _, doc := range r.Results {
		content := truncate(doc.Content, 60)
		fmt.Fprintf(tw, "%s\t%.4f\t%s\t%s\n", doc.ID, doc.Score, doc.Source, content)
	}
	tw.Flush()

	fmt.Fprintf(w.out, "\n%d results", r.Total)
	if len(r.RelatedEntities) > 0 {
		fmt.Fprintf(w.out, " | %d related entities", len(r.RelatedEntities))
	}
	fmt.Fprintln(w.out)
	return nil
}

// WriteStore outputs store results.
func (w *OutputWriter) WriteStore(result *StoreResult, collection string) error {
	if w.format == OutputJSON {
		return json.NewEncoder(w.out).Encode(result)
	}
	fmt.Fprintf(w.out, "Ingested %d documents into collection %q\n", result.Ingested, collection)
	if len(result.IDs) > 0 {
		fmt.Fprintf(w.out, "IDs: %s\n", joinStrings(result.IDs, ", "))
	}
	return nil
}

// WriteCompile outputs compile results.
func (w *OutputWriter) WriteCompile(result *CompileResult) error {
	if w.format == OutputJSON {
		return json.NewEncoder(w.out).Encode(result)
	}
	fmt.Fprintf(w.out, "Compile job: %s\n", result.JobID)
	fmt.Fprintf(w.out, "  Processed: %d documents\n", result.Processed)
	fmt.Fprintf(w.out, "  Entities:  %d extracted\n", result.Entities)
	fmt.Fprintf(w.out, "  Relations: %d mapped\n", result.Relations)
	enriched := "no"
	if result.Enriched {
		enriched = "yes"
	}
	fmt.Fprintf(w.out, "  Enriched:  %s\n", enriched)
	return nil
}

// WriteEntity outputs entity info.
func (w *OutputWriter) WriteEntity(result *GetEntityResult) error {
	if w.format == OutputJSON {
		return json.NewEncoder(w.out).Encode(result)
	}
	e := result.Entity
	fmt.Fprintf(w.out, "Entity: %s (%s)\n", e.Name, e.Type)
	fmt.Fprintf(w.out, "  ID:          %s\n", e.ID)
	fmt.Fprintf(w.out, "  Confidence:  %.2f\n", e.Confidence)
	fmt.Fprintf(w.out, "  Source count: %d\n", e.SourceCount)
	fmt.Fprintf(w.out, "  Collection:  %s\n", e.Collection)

	if len(result.Outgoing) > 0 {
		fmt.Fprintln(w.out, "  Outgoing relations:")
		for _, r := range result.Outgoing {
			fmt.Fprintf(w.out, "    → %s [%s] (%.2f)\n", r.TargetID, r.RelationType, r.Confidence)
		}
	}
	if len(result.Incoming) > 0 {
		fmt.Fprintln(w.out, "  Incoming relations:")
		for _, r := range result.Incoming {
			fmt.Fprintf(w.out, "    ← %s [%s] (%.2f)\n", r.SourceID, r.RelationType, r.Confidence)
		}
	}
	if len(result.RelatedEntities) > 0 {
		fmt.Fprintf(w.out, "  Related entities (%d):\n", len(result.RelatedEntities))
		for _, re := range result.RelatedEntities {
			fmt.Fprintf(w.out, "    - %s (%s)\n", re.Name, re.Type)
		}
	}
	return nil
}

// WriteQueryEntities outputs entity query results.
func (w *OutputWriter) WriteQueryEntities(result *QueryEntitiesResult) error {
	if w.format == OutputJSON {
		return json.NewEncoder(w.out).Encode(result)
	}
	fmt.Fprintf(w.out, "%d entities\n", result.Total)
	for _, e := range result.Entities {
		fmt.Fprintf(w.out, "  %s (%s) confidence=%.2f collection=%s\n", e.Name, e.Type, e.Confidence, e.Collection)
	}
	return nil
}

func truncate(s string, maxLen int) string {
	runes := []rune(s)
	if len(runes) <= maxLen {
		return s
	}
	return string(runes[:maxLen]) + "..."
}

func joinStrings(ss []string, sep string) string {
	if len(ss) == 0 {
		return ""
	}
	return strings.Join(ss, sep)
}
