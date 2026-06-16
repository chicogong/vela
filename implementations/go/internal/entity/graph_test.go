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
