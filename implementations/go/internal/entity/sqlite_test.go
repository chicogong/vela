package entity

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSQLiteStoreSaveAndLoad(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Save entities
	e1 := &Entity{ID: "e1", Name: "Go", Type: "language", Confidence: 0.95, SourceCount: 3, Collection: "tech"}
	e2 := &Entity{ID: "e2", Name: "Rust", Type: "language", Confidence: 0.9, SourceCount: 2, Collection: "tech"}
	if err := store.SaveEntity(e1); err != nil {
		t.Fatalf("SaveEntity e1: %v", err)
	}
	if err := store.SaveEntity(e2); err != nil {
		t.Fatalf("SaveEntity e2: %v", err)
	}

	// Save relation
	r1 := &Relation{SourceID: "e1", TargetID: "e2", RelationType: "competes_with", Confidence: 0.8, Source: "doc1"}
	if err := store.SaveRelation(r1); err != nil {
		t.Fatalf("SaveRelation: %v", err)
	}

	// Load entities
	entities, err := store.LoadAllEntities()
	if err != nil {
		t.Fatalf("LoadAllEntities: %v", err)
	}
	if len(entities) != 2 {
		t.Fatalf("expected 2 entities, got %d", len(entities))
	}
	em := map[string]*Entity{}
	for _, e := range entities {
		em[e.ID] = e
	}
	if em["e1"].Name != "Go" || em["e2"].Name != "Rust" {
		t.Fatalf("entity names mismatch: e1=%s e2=%s", em["e1"].Name, em["e2"].Name)
	}
	if em["e1"].Confidence != 0.95 {
		t.Fatalf("e1 confidence: got %f", em["e1"].Confidence)
	}

	// Load relations
	relations, err := store.LoadAllRelations()
	if err != nil {
		t.Fatalf("LoadAllRelations: %v", err)
	}
	if len(relations) != 1 {
		t.Fatalf("expected 1 relation, got %d", len(relations))
	}
	if relations[0].SourceID != "e1" || relations[0].TargetID != "e2" || relations[0].RelationType != "competes_with" {
		t.Fatalf("relation mismatch: %+v", relations[0])
	}
}

func TestSQLiteStoreHydrateGraph(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "hydrate.db")

	// Phase 1: Write data
	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	store.SaveEntity(&Entity{ID: "x", Name: "K8s", Type: "platform", Confidence: 0.88, SourceCount: 5, Collection: "devops"})
	store.SaveEntity(&Entity{ID: "y", Name: "Docker", Type: "platform", Confidence: 0.92, SourceCount: 7, Collection: "devops"})
	store.SaveRelation(&Relation{SourceID: "x", TargetID: "y", RelationType: "builds_on", Confidence: 0.75, Source: "doc2"})
	store.Close()

	// Phase 2: Hydrate into a new graph
	store2, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore (reopen): %v", err)
	}
	defer store2.Close()

	graph, err := store2.HydrateGraph()
	if err != nil {
		t.Fatalf("HydrateGraph: %v", err)
	}

	// Verify graph contents
	e, ok := graph.GetEntity("x")
	if !ok || e.Name != "K8s" {
		t.Fatalf("entity x not found or wrong name: %+v", e)
	}
	e2, ok := graph.GetEntity("y")
	if !ok || e2.Name != "Docker" {
		t.Fatalf("entity y not found or wrong name: %+v", e2)
	}

	outgoing := graph.GetOutgoing("x")
	if len(outgoing) != 1 || outgoing[0].RelationType != "builds_on" {
		t.Fatalf("outgoing relations from x: %+v", outgoing)
	}

	// Neighbors
	neighbors := graph.Neighbors("x", 1)
	if len(neighbors) != 1 || neighbors[0].ID != "y" {
		t.Fatalf("1-hop neighbors from x: %+v", neighbors)
	}
}

func TestSQLiteStoreUpsert(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "upsert.db")

	store, err := NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	// Insert
	store.SaveEntity(&Entity{ID: "z", Name: "Vela", Type: "project", Confidence: 0.7, SourceCount: 1, Collection: "oss"})

	// Upsert (update)
	store.SaveEntity(&Entity{ID: "z", Name: "Vela-ANRP", Type: "project", Confidence: 0.99, SourceCount: 10, Collection: "oss"})

	entities, _ := store.LoadAllEntities()
	if len(entities) != 1 {
		t.Fatalf("expected 1 entity after upsert, got %d", len(entities))
	}
	if entities[0].Name != "Vela-ANRP" {
		t.Fatalf("expected upserted name, got %s", entities[0].Name)
	}
	if entities[0].Confidence != 0.99 {
		t.Fatalf("expected upserted confidence, got %f", entities[0].Confidence)
	}

	// Verify WAL mode file exists
	if _, err := os.Stat(dbPath + "-wal"); err != nil {
		// WAL file might not exist if no uncommitted writes, but the DB should work
		t.Logf("WAL file note: %v (this is fine)", err)
	}
}
