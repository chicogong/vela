package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestLoadEmbeddedBEIRDataset(t *testing.T) {
	ds, err := LoadEmbeddedBEIRDataset("test-collection")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	if ds.Name != "beir-sample" {
		t.Errorf("Name = %q, want %q", ds.Name, "beir-sample")
	}

	if len(ds.Corpus) == 0 {
		t.Error("Corpus is empty")
	}
	if len(ds.Corpus) != 15 {
		t.Errorf("Corpus has %d docs, want 15", len(ds.Corpus))
	}

	if len(ds.Queries) == 0 {
		t.Error("Queries is empty")
	}
	if len(ds.Queries) != 8 {
		t.Errorf("Queries has %d entries, want 8", len(ds.Queries))
	}

	if len(ds.Qrels) == 0 {
		t.Error("Qrels is empty")
	}

	// Verify queries have collection set
	for _, q := range ds.Queries {
		if q.Collection != "test-collection" {
			t.Errorf("Query %s Collection = %q, want %q", q.ID, q.Collection, "test-collection")
		}
		if len(q.RelevantDocs) == 0 {
			t.Errorf("Query %s has no relevant docs", q.ID)
		}
	}

	// Verify corpus doc IDs are valid
	for _, doc := range ds.Corpus {
		if doc.ID == "" {
			t.Error("Corpus doc has empty ID")
		}
		if doc.Text == "" {
			t.Errorf("Corpus doc %s has empty text", doc.ID)
		}
	}
}

func TestEmbeddedBEIRCorpusContent(t *testing.T) {
	ds, err := LoadEmbeddedBEIRDataset("")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	// Verify a known document exists
	found := false
	for _, doc := range ds.Corpus {
		if doc.ID == "doc-1" {
			found = true
			if doc.Title != "Attention Is All You Need" {
				t.Errorf("doc-1 Title = %q, want %q", doc.Title, "Attention Is All You Need")
			}
			if len(doc.Text) < 50 {
				t.Errorf("doc-1 Text too short: %q", doc.Text)
			}
			break
		}
	}
	if !found {
		t.Error("doc-1 not found in corpus")
	}
}

func TestEmbeddedBEIRQrelMapping(t *testing.T) {
	ds, err := LoadEmbeddedBEIRDataset("beir")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	// Query q1 should have doc-1 and doc-13 as relevant
	for _, q := range ds.Queries {
		if q.ID == "q1" {
			if len(q.RelevantDocs) != 2 {
				t.Errorf("q1 has %d relevant docs, want 2", len(q.RelevantDocs))
			}
			hasDoc1 := false
			hasDoc13 := false
			for _, docID := range q.RelevantDocs {
				if docID == "doc-1" {
					hasDoc1 = true
				}
				if docID == "doc-13" {
					hasDoc13 = true
				}
			}
			if !hasDoc1 || !hasDoc13 {
				t.Errorf("q1 missing expected relevant docs: doc-1=%v doc-13=%v", hasDoc1, hasDoc13)
			}
			break
		}
	}
}

func TestEmbeddedBEIRDefaultCollection(t *testing.T) {
	ds, err := LoadEmbeddedBEIRDataset("")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	// Default collection name should be used
	for _, q := range ds.Queries {
		if q.Collection != "beir-sample" {
			t.Errorf("Query %s Collection = %q, want %q", q.ID, q.Collection, "beir-sample")
		}
	}
}

func TestEmbeddedBEIRToDataset(t *testing.T) {
	bd, err := LoadEmbeddedBEIRDataset("test")
	if err != nil {
		t.Fatalf("LoadEmbeddedBEIRDataset: %v", err)
	}

	ds := bd.ToDataset()
	if ds.Name != bd.Name {
		t.Errorf("ToDataset Name = %q, want %q", ds.Name, bd.Name)
	}
	if len(ds.Queries) != len(bd.Queries) {
		t.Errorf("ToDataset Queries len = %d, want %d", len(ds.Queries), len(bd.Queries))
	}
}

func TestLoadBEIRDatasetFromDir(t *testing.T) {
	// Create a temp directory with BEIR-format files
	dir := t.TempDir()

	// Write corpus.jsonl
	corpus := `{"_id": "c1", "title": "Test Doc 1", "text": "This is test document one about machine learning."}
{"_id": "c2", "title": "Test Doc 2", "text": "This is test document two about deep learning."}
`
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	// Write queries.jsonl
	queries := `{"_id": "q1", "text": "machine learning test"}
{"_id": "q2", "text": "deep learning"}
`
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	// Write qrels.tsv
	qrels := "q1\t0\tc1\t2\nq2\t0\tc2\t1\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "custom-collection", 0)
	if err != nil {
		t.Fatalf("LoadBEIRDataset: %v", err)
	}

	if len(ds.Corpus) != 2 {
		t.Errorf("Corpus len = %d, want 2", len(ds.Corpus))
	}
	if len(ds.Queries) != 2 {
		t.Errorf("Queries len = %d, want 2", len(ds.Queries))
	}
	if len(ds.Qrels) != 2 {
		t.Errorf("Qrels len = %d, want 2", len(ds.Qrels))
	}

	// Verify collection name
	for _, q := range ds.Queries {
		if q.Collection != "custom-collection" {
			t.Errorf("Query %s Collection = %q, want %q", q.ID, q.Collection, "custom-collection")
		}
	}
}

func TestLoadBEIRDatasetWithLimit(t *testing.T) {
	dir := t.TempDir()

	corpus := ""
	for i := 0; i < 100; i++ {
		corpus += fmt.Sprintf(`{"_id": "d%d", "title": "Doc %d", "text": "Content %d"}`, i, i, i) + "\n"
	}
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	queries := `{"_id": "q1", "text": "test"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	qrels := "q1\t0\td0\t1\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "limit-test", 10)
	if err != nil {
		t.Fatalf("LoadBEIRDataset: %v", err)
	}

	if len(ds.Corpus) != 10 {
		t.Errorf("Corpus with limit=10 has %d docs, want 10", len(ds.Corpus))
	}
}

func TestLoadBEIRDatasetMissingFile(t *testing.T) {
	dir := t.TempDir()
	_, err := LoadBEIRDataset(dir, "missing", 0)
	if err == nil {
		t.Error("Expected error for missing corpus.jsonl")
	}
}

func TestLoadBEIRDatasetMalformedCorpus(t *testing.T) {
	dir := t.TempDir()

	// Write malformed corpus
	corpus := "not valid json\n"
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	queries := `{"_id": "q1", "text": "test"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	qrels := "q1\t0\td0\t1\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "malformed", 0)
	if err != nil {
		t.Fatalf("LoadBEIRDataset with malformed lines should not error: %v", err)
	}
	// Malformed lines should be skipped
	if len(ds.Corpus) != 0 {
		t.Errorf("Corpus should be empty for malformed input, got %d docs", len(ds.Corpus))
	}
}

func TestLoadBEIRDatasetQueryNoQrel(t *testing.T) {
	dir := t.TempDir()

	corpus := `{"_id": "d1", "title": "Doc", "text": "Content"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	// Two queries but only one has qrels
	queries := `{"_id": "q1", "text": "has qrel"}
{"_id": "q2", "text": "no qrel"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	qrels := "q1\t0\td1\t1\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "no-qrel-test", 0)
	if err != nil {
		t.Fatalf("LoadBEIRDataset: %v", err)
	}

	// q2 should be excluded since it has no qrels
	if len(ds.Queries) != 1 {
		t.Errorf("Queries len = %d, want 1 (q2 should be excluded)", len(ds.Queries))
	}
	if ds.Queries[0].ID != "q1" {
		t.Errorf("Expected q1, got %s", ds.Queries[0].ID)
	}
}

func TestLoadBEIRQrelsHeaderSkip(t *testing.T) {
	dir := t.TempDir()

	corpus := `{"_id": "d1", "title": "Doc", "text": "Content"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	queries := `{"_id": "q1", "text": "test"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	// qrels with header line
	qrels := "query-id\t0\tcorpus-id\tscore\nq1\t0\td1\t2\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "header-test", 0)
	if err != nil {
		t.Fatalf("LoadBEIRDataset: %v", err)
	}

	if len(ds.Qrels) != 1 {
		t.Errorf("Qrels len = %d, want 1 (header should be skipped)", len(ds.Qrels))
	}
}

func TestLoadBEIRDatasetEmptyDocID(t *testing.T) {
	dir := t.TempDir()

	corpus := `{"_id": "", "title": "No ID", "text": "Should be skipped"}
{"_id": "d1", "title": "Valid", "text": "Content"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "corpus.jsonl"), []byte(corpus), 0644); err != nil {
		t.Fatal(err)
	}

	queries := `{"_id": "q1", "text": "test"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "queries.jsonl"), []byte(queries), 0644); err != nil {
		t.Fatal(err)
	}

	qrels := "q1\t0\td1\t1\n"
	if err := os.WriteFile(filepath.Join(dir, "qrels.tsv"), []byte(qrels), 0644); err != nil {
		t.Fatal(err)
	}

	ds, err := LoadBEIRDataset(dir, "empty-id-test", 0)
	if err != nil {
		t.Fatalf("LoadBEIRDataset: %v", err)
	}

	if len(ds.Corpus) != 1 {
		t.Errorf("Corpus len = %d, want 1 (empty ID should be skipped)", len(ds.Corpus))
	}
}

func TestListBEIRDatasets(t *testing.T) {
	list := ListBEIRDatasets()
	if len(list) == 0 {
		t.Error("ListBEIRDatasets returned empty list")
	}
	found := false
	for _, name := range list {
		if name == "beir-sample" {
			found = true
			break
		}
	}
	if !found {
		t.Error("ListBEIRDatasets missing 'beir-sample'")
	}
}
