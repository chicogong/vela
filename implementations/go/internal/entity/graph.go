package entity

import "sync"

// Graph is an in-memory directed entity graph.
// For production, replace with a persistent graph store.
type Graph struct {
	mu        sync.RWMutex
	entities  map[string]*Entity
	relations []*Relation
	// Index: entity ID → outgoing relations.
	outgoing map[string][]*Relation
	// Index: entity ID → incoming relations.
	incoming map[string][]*Relation
}

// Entity represents a node in the knowledge graph.
type Entity struct {
	ID          string
	Name        string
	Type        string // person, concept, event, location, organization
	Confidence  float64
	SourceCount int
	Properties  map[string]string
	Aliases     []string
	Collection  string
}

// Relation is a directed edge between two entities.
type Relation struct {
	SourceID     string
	TargetID     string
	RelationType string // e.g. "related_to", "part_of", "contradicts"
	Confidence   float64
	Source       string // source document ID
}

// NewGraph creates an empty entity graph.
func NewGraph() *Graph {
	return &Graph{
		entities: make(map[string]*Entity),
		outgoing: make(map[string][]*Relation),
		incoming: make(map[string][]*Relation),
	}
}

// AddEntity adds or updates an entity.
func (g *Graph) AddEntity(e *Entity) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.entities[e.ID] = e
}

// AddRelation adds a directed relation.
func (g *Graph) AddRelation(r *Relation) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.relations = append(g.relations, r)
	g.outgoing[r.SourceID] = append(g.outgoing[r.SourceID], r)
	g.incoming[r.TargetID] = append(g.incoming[r.TargetID], r)
}

// GetEntity retrieves an entity by ID.
// Returns a copy to prevent data races from concurrent modification.
func (g *Graph) GetEntity(id string) (*Entity, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	e, ok := g.entities[id]
	if !ok {
		return nil, false
	}
	copy := *e
	return &copy, true
}

// QueryEntities queries entities with filters.
func (g *Graph) QueryEntities(collection string, entityType string, minConfidence float64, minSourceCount int, limit int) []*Entity {
	g.mu.RLock()
	defer g.mu.RUnlock()

	var results []*Entity
	for _, e := range g.entities {
		if collection != "" && e.Collection != collection {
			continue
		}
		if entityType != "" && e.Type != entityType {
			continue
		}
		if e.Confidence < minConfidence {
			continue
		}
		if e.SourceCount < minSourceCount {
			continue
		}
		results = append(results, e)
		if limit > 0 && len(results) >= limit {
			break
		}
	}
	return results
}

// DeleteEntity removes an entity by ID. Returns false if not found.
func (g *Graph) DeleteEntity(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, ok := g.entities[id]; !ok {
		return false
	}
	delete(g.entities, id)
	// Remove relations referencing this entity.
	delete(g.outgoing, id)
	delete(g.incoming, id)
	var filtered []*Relation
	for _, r := range g.relations {
		if r.SourceID != id && r.TargetID != id {
			filtered = append(filtered, r)
		}
	}
	g.relations = filtered
	return true
}

// DeleteRelation removes a relation by source, target, and type. Returns false if not found.
func (g *Graph) DeleteRelation(sourceID, targetID, relationType string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	found := false
	var filtered []*Relation
	for _, r := range g.relations {
		if r.SourceID == sourceID && r.TargetID == targetID && r.RelationType == relationType {
			found = true
			continue
		}
		filtered = append(filtered, r)
	}
	if found {
		g.relations = filtered
		// Rebuild indexes for affected entities
		g.rebuildIndex(sourceID)
		g.rebuildIndex(targetID)
	}
	return found
}

// rebuildIndex rebuilds the outgoing/incoming indexes for the given entity ID.
func (g *Graph) rebuildIndex(entityID string) {
	g.outgoing[entityID] = nil
	g.incoming[entityID] = nil
	for _, r := range g.relations {
		if r.SourceID == entityID {
			g.outgoing[entityID] = append(g.outgoing[entityID], r)
		}
		if r.TargetID == entityID {
			g.incoming[entityID] = append(g.incoming[entityID], r)
		}
	}
}

// GetOutgoing returns a copy of outgoing relations from an entity.
func (g *Graph) GetOutgoing(entityID string) []*Relation {
	g.mu.RLock()
	defer g.mu.RUnlock()
	orig := g.outgoing[entityID]
	out := make([]*Relation, len(orig))
	for i, r := range orig {
		rCopy := *r
		out[i] = &rCopy
	}
	return out
}

// GetIncoming returns a copy of incoming relations to an entity.
func (g *Graph) GetIncoming(entityID string) []*Relation {
	g.mu.RLock()
	defer g.mu.RUnlock()
	orig := g.incoming[entityID]
	out := make([]*Relation, len(orig))
	for i, r := range orig {
		rCopy := *r
		out[i] = &rCopy
	}
	return out
}

// Neighbors returns entities connected to the given entity within N hops.
func (g *Graph) Neighbors(entityID string, depth int) []*Entity {
	g.mu.RLock()
	defer g.mu.RUnlock()

	visited := map[string]bool{entityID: true}
	var results []*Entity
	queue := []string{entityID}

	for d := 0; d < depth; d++ {
		var nextQueue []string
		for _, id := range queue {
			for _, r := range g.outgoing[id] {
				if !visited[r.TargetID] {
					visited[r.TargetID] = true
					nextQueue = append(nextQueue, r.TargetID)
					if e, ok := g.entities[r.TargetID]; ok {
						results = append(results, e)
					}
				}
			}
			for _, r := range g.incoming[id] {
				if !visited[r.SourceID] {
					visited[r.SourceID] = true
					nextQueue = append(nextQueue, r.SourceID)
					if e, ok := g.entities[r.SourceID]; ok {
						results = append(results, e)
					}
				}
			}
		}
		queue = nextQueue
	}
	return results
}
