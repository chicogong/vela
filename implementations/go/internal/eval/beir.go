package eval

import (
	"bufio"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

//go:embed beir/sample/*.jsonl beir/sample/*.tsv
var beirFS embed.FS

// BEIRDocument represents a document in BEIR corpus.jsonl format.
type BEIRDocument struct {
	ID    string `json:"_id"`
	Title string `json:"title"`
	Text  string `json:"text"`
}

// BEIRQuery represents a query in BEIR queries.jsonl format.
type BEIRQuery struct {
	ID   string `json:"_id"`
	Text string `json:"text"`
}

// BEIRQrel represents a relevance judgment in BEIR qrels.tsv format.
type BEIRQrel struct {
	QueryID   string
	DocID     string
	Relevance int
}

// BEIRDataset holds a loaded BEIR dataset including both corpus and queries.
// Unlike the basic Dataset, this includes the actual corpus documents so the
// evaluation pipeline can ingest them before running queries.
type BEIRDataset struct {
	Name     string
	Corpus   []BEIRDocument
	Queries  []Query
	Qrels    []BEIRQrel
}

// LoadBEIRDataset loads a BEIR-format dataset from a directory.
// The directory must contain:
//   - corpus.jsonl  — documents with _id, title, text
//   - queries.jsonl — queries with _id, text
//   - qrels.tsv     — TSV: query_id \t 0 \t doc_id \t relevance
//
// If limit > 0, only the first `limit` documents are loaded from the corpus.
// Queries without matching qrels are excluded.
func LoadBEIRDataset(dir string, collection string, limit int) (*BEIRDataset, error) {
	if collection == "" {
		collection = filepath.Base(dir)
	}

	corpus, err := loadBEIRCorpus(filepath.Join(dir, "corpus.jsonl"), limit)
	if err != nil {
		return nil, fmt.Errorf("load corpus: %w", err)
	}

	beirQueries, err := loadBEIRQueries(filepath.Join(dir, "queries.jsonl"))
	if err != nil {
		return nil, fmt.Errorf("load queries: %w", err)
	}

	qrels, err := loadBEIRQrels(filepath.Join(dir, "qrels.tsv"))
	if err != nil {
		return nil, fmt.Errorf("load qrels: %w", err)
	}

	// Build query ID → relevant doc IDs map from qrels
	qrelMap := make(map[string][]string) // queryID → []docID
	for _, qrel := range qrels {
		qrelMap[qrel.QueryID] = append(qrelMap[qrel.QueryID], qrel.DocID)
	}

	// Convert BEIR queries to eval.Query, only keeping those with qrels
	queries := make([]Query, 0, len(beirQueries))
	for _, bq := range beirQueries {
		docs, ok := qrelMap[bq.ID]
		if !ok || len(docs) == 0 {
			continue // skip queries without relevance judgments
		}
		queries = append(queries, Query{
			ID:           bq.ID,
			Text:         bq.Text,
			Collection:   collection,
			RelevantDocs: docs,
			Mode:         "hybrid",
			TopK:         10,
		})
	}

	return &BEIRDataset{
		Name:    filepath.Base(dir),
		Corpus:  corpus,
		Queries: queries,
		Qrels:   qrels,
	}, nil
}

// LoadEmbeddedBEIRDataset loads the embedded sample BEIR dataset.
// This is a small curated dataset (15 docs, 8 queries) for quick evaluation.
func LoadEmbeddedBEIRDataset(collection string) (*BEIRDataset, error) {
	if collection == "" {
		collection = "beir-sample"
	}

	corpus, err := loadBEIRCorpusFromFS(beirFS, "beir/sample/corpus.jsonl", 0)
	if err != nil {
		return nil, fmt.Errorf("load embedded corpus: %w", err)
	}

	beirQueries, err := loadBEIRQueriesFromFS(beirFS, "beir/sample/queries.jsonl")
	if err != nil {
		return nil, fmt.Errorf("load embedded queries: %w", err)
	}

	qrels, err := loadBEIRQrelsFromFS(beirFS, "beir/sample/qrels.tsv")
	if err != nil {
		return nil, fmt.Errorf("load embedded qrels: %w", err)
	}

	qrelMap := make(map[string][]string)
	for _, qrel := range qrels {
		qrelMap[qrel.QueryID] = append(qrelMap[qrel.QueryID], qrel.DocID)
	}

	queries := make([]Query, 0, len(beirQueries))
	for _, bq := range beirQueries {
		docs, ok := qrelMap[bq.ID]
		if !ok || len(docs) == 0 {
			continue
		}
		queries = append(queries, Query{
			ID:           bq.ID,
			Text:         bq.Text,
			Collection:   collection,
			RelevantDocs: docs,
			Mode:         "hybrid",
			TopK:         10,
		})
	}

	return &BEIRDataset{
		Name:    "beir-sample",
		Corpus:  corpus,
		Queries: queries,
		Qrels:   qrels,
	}, nil
}

// ToDataset converts BEIRDataset to a basic Dataset for evaluation.
func (bd *BEIRDataset) ToDataset() *Dataset {
	return &Dataset{
		Name:    bd.Name,
		Queries: bd.Queries,
	}
}

// --- File-based loaders ---

func loadBEIRCorpus(path string, limit int) ([]BEIRDocument, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRCorpus(f, limit)
}

func loadBEIRQueries(path string) ([]BEIRQuery, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRQueries(f)
}

func loadBEIRQrels(path string) ([]BEIRQrel, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRQrels(f)
}

// --- FS-based loaders (for embedded data) ---

func loadBEIRCorpusFromFS(fsys embed.FS, path string, limit int) ([]BEIRDocument, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRCorpus(f, limit)
}

func loadBEIRQueriesFromFS(fsys embed.FS, path string) ([]BEIRQuery, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRQueries(f)
}

func loadBEIRQrelsFromFS(fsys embed.FS, path string) ([]BEIRQrel, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBEIRQrels(f)
}

// --- Generic readers ---

func readBEIRCorpus(r fs.File, limit int) ([]BEIRDocument, error) {
	var docs []BEIRDocument
	scanner := bufio.NewScanner(r)
	// Allow larger lines for documents with long text
	scanner.Buffer(make([]byte, 0), 10*1024*1024) // 10MB max line

	for scanner.Scan() {
		if limit > 0 && len(docs) >= limit {
			break
		}
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var doc BEIRDocument
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			continue // skip malformed lines
		}
		if doc.ID == "" {
			continue
		}
		docs = append(docs, doc)
	}
	return docs, scanner.Err()
}

func readBEIRQueries(r fs.File) ([]BEIRQuery, error) {
	var queries []BEIRQuery
	scanner := bufio.NewScanner(r)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var q BEIRQuery
		if err := json.Unmarshal([]byte(line), &q); err != nil {
			continue
		}
		if q.ID == "" {
			continue
		}
		queries = append(queries, q)
	}
	return queries, scanner.Err()
}

func readBEIRQrels(r fs.File) ([]BEIRQrel, error) {
	var qrels []BEIRQrel
	scanner := bufio.NewScanner(r)
	lineNum := 0
	for scanner.Scan() {
		lineNum++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "query-id") {
			// Skip header line if present
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 4 {
			continue // skip malformed lines
		}
		rel, err := strconv.Atoi(fields[3])
		if err != nil {
			continue
		}
		qrels = append(qrels, BEIRQrel{
			QueryID:   fields[0],
			DocID:     fields[2],
			Relevance: rel,
		})
	}
	return qrels, scanner.Err()
}

// ListBEIRDatasets returns the names of available embedded BEIR datasets.
func ListBEIRDatasets() []string {
	return []string{"beir-sample"}
}
