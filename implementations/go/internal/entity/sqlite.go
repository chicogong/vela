package entity

import (
	"database/sql"
	"encoding/json"
	"fmt"

	_ "github.com/mattn/go-sqlite3"
)

// SQLiteStore persists entities and relations to a SQLite database.
// This is the production persistence layer for the Entity Graph.
//
// Design: the in-memory Graph is the primary read path (sub-millisecond).
// SQLite is the write-ahead log and recovery mechanism.
// On startup, the Graph is hydrated from SQLite.
type SQLiteStore struct {
	db *sql.DB
}

// NewSQLiteStore creates or opens a SQLite store at the given path.
func NewSQLiteStore(path string) (*SQLiteStore, error) {
	db, err := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// Create tables if not exist.
	schema := `
	CREATE TABLE IF NOT EXISTS entities (
		id          TEXT PRIMARY KEY,
		name        TEXT NOT NULL,
		type        TEXT NOT NULL DEFAULT '',
		confidence  REAL NOT NULL DEFAULT 0,
		source_count INTEGER NOT NULL DEFAULT 0,
		collection  TEXT NOT NULL DEFAULT '',
		properties  TEXT NOT NULL DEFAULT '{}',
		aliases     TEXT NOT NULL DEFAULT '[]'
	);
	CREATE INDEX IF NOT EXISTS idx_entities_collection ON entities(collection);
	CREATE INDEX IF NOT EXISTS idx_entities_type ON entities(type);

	CREATE TABLE IF NOT EXISTS relations (
		source_id     TEXT NOT NULL,
		target_id     TEXT NOT NULL,
		relation_type TEXT NOT NULL,
		confidence    REAL NOT NULL DEFAULT 0,
		doc_id        TEXT NOT NULL DEFAULT '',
		PRIMARY KEY (source_id, target_id, relation_type)
	);
	CREATE INDEX IF NOT EXISTS idx_relations_source ON relations(source_id);
	CREATE INDEX IF NOT EXISTS idx_relations_target ON relations(target_id);
	`
	if _, err := db.Exec(schema); err != nil {
		return nil, fmt.Errorf("create schema: %w", err)
	}

	return &SQLiteStore{db: db}, nil
}

// SaveEntity persists an entity.
func (s *SQLiteStore) SaveEntity(e *Entity) error {
	propsJSON, err := json.Marshal(e.Properties)
	if err != nil {
		return fmt.Errorf("marshal properties: %w", err)
	}
	aliasesJSON, err := json.Marshal(e.Aliases)
	if err != nil {
		return fmt.Errorf("marshal aliases: %w", err)
	}
	_, err = s.db.Exec(`
		INSERT OR REPLACE INTO entities (id, name, type, confidence, source_count, collection, properties, aliases)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`, e.ID, e.Name, e.Type, e.Confidence, e.SourceCount, e.Collection, string(propsJSON), string(aliasesJSON))
	return err
}

// SaveRelation persists a relation.
func (s *SQLiteStore) SaveRelation(r *Relation) error {
	_, err := s.db.Exec(`
		INSERT OR REPLACE INTO relations (source_id, target_id, relation_type, confidence, doc_id)
		VALUES (?, ?, ?, ?, ?)
	`, r.SourceID, r.TargetID, r.RelationType, r.Confidence, r.Source)
	return err
}

// LoadAllEntities loads all entities from SQLite.
func (s *SQLiteStore) LoadAllEntities() ([]*Entity, error) {
	rows, err := s.db.Query(`SELECT id, name, type, confidence, source_count, collection, properties, aliases FROM entities`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var entities []*Entity
	for rows.Next() {
		e := &Entity{}
		var propsJSON, aliasesJSON string
		if err := rows.Scan(&e.ID, &e.Name, &e.Type, &e.Confidence, &e.SourceCount, &e.Collection, &propsJSON, &aliasesJSON); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(propsJSON), &e.Properties); err != nil {
			return nil, fmt.Errorf("unmarshal properties for %s: %w", e.ID, err)
		}
		if err := json.Unmarshal([]byte(aliasesJSON), &e.Aliases); err != nil {
			return nil, fmt.Errorf("unmarshal aliases for %s: %w", e.ID, err)
		}
		entities = append(entities, e)
	}
	return entities, rows.Err()
}

// LoadAllRelations loads all relations from SQLite.
func (s *SQLiteStore) LoadAllRelations() ([]*Relation, error) {
	rows, err := s.db.Query(`SELECT source_id, target_id, relation_type, confidence, doc_id FROM relations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var relations []*Relation
	for rows.Next() {
		r := &Relation{}
		if err := rows.Scan(&r.SourceID, &r.TargetID, &r.RelationType, &r.Confidence, &r.Source); err != nil {
			return nil, err
		}
		relations = append(relations, r)
	}
	return relations, rows.Err()
}

// HydrateGraph loads all data from SQLite into an in-memory Graph.
func (s *SQLiteStore) HydrateGraph() (*Graph, error) {
	g := NewGraph()

	entities, err := s.LoadAllEntities()
	if err != nil {
		return nil, fmt.Errorf("load entities: %w", err)
	}
	for _, e := range entities {
		g.AddEntity(e)
	}

	relations, err := s.LoadAllRelations()
	if err != nil {
		return nil, fmt.Errorf("load relations: %w", err)
	}
	for _, r := range relations {
		g.AddRelation(r)
	}

	return g, nil
}

// Close closes the SQLite connection.
func (s *SQLiteStore) Close() error {
	return s.db.Close()
}
