package entity

import "testing"

func TestNeighborsReturnsEntitiesWithinDepth(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})
	graph.AddEntity(&Entity{ID: "c", Name: "C"})
	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "depends_on"})
	graph.AddRelation(&Relation{SourceID: "b", TargetID: "c", RelationType: "depends_on"})

	oneHop := graph.Neighbors("a", 1)
	if len(oneHop) != 1 || oneHop[0].ID != "b" {
		t.Fatalf("expected only b at depth 1, got %#v", oneHop)
	}

	twoHop := graph.Neighbors("a", 2)
	if len(twoHop) != 2 {
		t.Fatalf("expected b and c at depth 2, got %#v", twoHop)
	}
	seen := map[string]bool{}
	for _, e := range twoHop {
		seen[e.ID] = true
	}
	if !seen["b"] || !seen["c"] {
		t.Fatalf("expected b and c at depth 2, got %#v", twoHop)
	}
}

func TestAddAndGetEntity(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "e1", Name: "TestEntity", Type: "PERSON", Confidence: 0.9})

	e, ok := graph.GetEntity("e1")
	if !ok {
		t.Fatal("expected entity to be found")
	}
	if e.Name != "TestEntity" {
		t.Fatalf("expected name TestEntity, got %q", e.Name)
	}
	if e.Type != "PERSON" {
		t.Fatalf("expected type PERSON, got %q", e.Type)
	}
}

func TestGetEntityNotFound(t *testing.T) {
	graph := NewGraph()
	_, ok := graph.GetEntity("nonexistent")
	if ok {
		t.Fatal("expected entity not to be found")
	}
}

func TestAddEntityOverwrite(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "e1", Name: "V1", Confidence: 0.5})
	graph.AddEntity(&Entity{ID: "e1", Name: "V2", Confidence: 0.9})

	e, _ := graph.GetEntity("e1")
	if e.Name != "V2" {
		t.Fatalf("expected overwritten name V2, got %q", e.Name)
	}
}

func TestAddRelationAndGetOutgoingIncoming(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})

	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "knows", Confidence: 0.8})

	outgoing := graph.GetOutgoing("a")
	if len(outgoing) != 1 || outgoing[0].RelationType != "knows" {
		t.Fatalf("expected 1 outgoing 'knows' relation, got %#v", outgoing)
	}

	incoming := graph.GetIncoming("b")
	if len(incoming) != 1 || incoming[0].RelationType != "knows" {
		t.Fatalf("expected 1 incoming 'knows' relation, got %#v", incoming)
	}

	// Entity with no relations
	if len(graph.GetOutgoing("b")) != 0 {
		t.Fatal("expected no outgoing from b")
	}
	if len(graph.GetIncoming("a")) != 0 {
		t.Fatal("expected no incoming to a")
	}
}

func TestDeleteEntity(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})
	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "knows"})

	deleted := graph.DeleteEntity("a")
	if !deleted {
		t.Fatal("expected entity to be deleted")
	}

	_, ok := graph.GetEntity("a")
	if ok {
		t.Fatal("expected entity a to be gone")
	}

	// Relations referencing deleted entity should be cleaned up
	outgoing := graph.GetOutgoing("a")
	if len(outgoing) != 0 {
		t.Fatalf("expected outgoing to be empty after delete, got %d", len(outgoing))
	}
	incoming := graph.GetIncoming("a")
	if len(incoming) != 0 {
		t.Fatalf("expected incoming to be empty after delete, got %d", len(incoming))
	}

	// Entity b should still exist
	_, ok = graph.GetEntity("b")
	if !ok {
		t.Fatal("expected entity b to still exist")
	}
}

func TestDeleteEntityNotFound(t *testing.T) {
	graph := NewGraph()
	deleted := graph.DeleteEntity("nonexistent")
	if deleted {
		t.Fatal("expected false when deleting nonexistent entity")
	}
}

func TestDeleteRelation(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})
	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "knows"})
	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "works_with"})

	deleted := graph.DeleteRelation("a", "b", "knows")
	if !deleted {
		t.Fatal("expected relation to be deleted")
	}

	// Only "works_with" should remain
	outgoing := graph.GetOutgoing("a")
	if len(outgoing) != 1 || outgoing[0].RelationType != "works_with" {
		t.Fatalf("expected 1 outgoing 'works_with' after delete, got %#v", outgoing)
	}
}

func TestDeleteRelationNotFound(t *testing.T) {
	graph := NewGraph()
	deleted := graph.DeleteRelation("x", "y", "nonexistent")
	if deleted {
		t.Fatal("expected false when deleting nonexistent relation")
	}
}

func TestQueryEntities(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "e1", Name: "Go", Type: "technology", Confidence: 0.95, SourceCount: 5, Collection: "lang"})
	graph.AddEntity(&Entity{ID: "e2", Name: "Python", Type: "technology", Confidence: 0.90, SourceCount: 3, Collection: "lang"})
	graph.AddEntity(&Entity{ID: "e3", Name: "Alice", Type: "person", Confidence: 0.80, SourceCount: 1, Collection: "people"})
	graph.AddEntity(&Entity{ID: "e4", Name: "LowConf", Type: "technology", Confidence: 0.3, SourceCount: 1, Collection: "lang"})

	// Filter by collection
	results := graph.QueryEntities("lang", "", 0, 0, 0)
	if len(results) != 3 {
		t.Fatalf("expected 3 entities in 'lang', got %d", len(results))
	}

	// Filter by type
	results = graph.QueryEntities("", "technology", 0, 0, 0)
	if len(results) != 3 {
		t.Fatalf("expected 3 technology entities, got %d", len(results))
	}

	// Filter by confidence
	results = graph.QueryEntities("", "", 0.8, 0, 0)
	if len(results) != 3 {
		t.Fatalf("expected 3 entities with confidence >= 0.8, got %d", len(results))
	}

	// Filter by source count
	results = graph.QueryEntities("", "", 0, 2, 0)
	if len(results) != 2 {
		t.Fatalf("expected 2 entities with sourceCount >= 2, got %d", len(results))
	}

	// With limit
	results = graph.QueryEntities("", "", 0, 0, 2)
	if len(results) != 2 {
		t.Fatalf("expected 2 entities with limit, got %d", len(results))
	}

	// Combined filters
	results = graph.QueryEntities("lang", "technology", 0.8, 2, 0)
	if len(results) != 2 {
		t.Fatalf("expected 2 entities with combined filters, got %d", len(results))
	}
}

func TestQueryEntitiesEmpty(t *testing.T) {
	graph := NewGraph()
	results := graph.QueryEntities("", "", 0, 0, 0)
	if len(results) != 0 {
		t.Fatalf("expected 0 results from empty graph, got %d", len(results))
	}
}

func TestNeighborsBidirectional(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})

	// Add reverse-direction relation
	graph.AddRelation(&Relation{SourceID: "b", TargetID: "a", RelationType: "refers_to"})

	neighbors := graph.Neighbors("a", 1)
	if len(neighbors) != 1 || neighbors[0].ID != "b" {
		t.Fatalf("expected b as neighbor via incoming relation, got %#v", neighbors)
	}
}

func TestNeighborsNoCycles(t *testing.T) {
	graph := NewGraph()
	graph.AddEntity(&Entity{ID: "a", Name: "A"})
	graph.AddEntity(&Entity{ID: "b", Name: "B"})
	graph.AddRelation(&Relation{SourceID: "a", TargetID: "b", RelationType: "knows"})
	graph.AddRelation(&Relation{SourceID: "b", TargetID: "a", RelationType: "knows"})

	// Should not loop infinitely or return duplicates
	neighbors := graph.Neighbors("a", 5)
	if len(neighbors) != 1 {
		t.Fatalf("expected 1 unique neighbor, got %d", len(neighbors))
	}
}

func TestNeighborsNonExistentEntity(t *testing.T) {
	graph := NewGraph()
	neighbors := graph.Neighbors("nonexistent", 3)
	if len(neighbors) != 0 {
		t.Fatalf("expected 0 neighbors for nonexistent entity, got %d", len(neighbors))
	}
}
