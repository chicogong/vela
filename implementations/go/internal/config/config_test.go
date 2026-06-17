package config

import "testing"

func TestDefaultConfigValues(t *testing.T) {
	cfg := DefaultConfig()

	// Server
	if cfg.Server.HTTPPort != 8080 {
		t.Errorf("expected Server.HTTPPort=8080, got %d", cfg.Server.HTTPPort)
	}

	// Storage
	if cfg.Storage.Type != "memory" {
		t.Errorf("expected Storage.Type='memory', got %q", cfg.Storage.Type)
	}

	// Search
	if cfg.Search.DefaultMode != "hybrid" {
		t.Errorf("expected Search.DefaultMode='hybrid', got %q", cfg.Search.DefaultMode)
	}
	if cfg.Search.RRFConstant != 60 {
		t.Errorf("expected Search.RRFConstant=60, got %d", cfg.Search.RRFConstant)
	}
	if cfg.Search.DefaultTopK != 10 {
		t.Errorf("expected Search.DefaultTopK=10, got %d", cfg.Search.DefaultTopK)
	}
	if cfg.Search.CandidatesPerStrategy != 100 {
		t.Errorf("expected Search.CandidatesPerStrategy=100, got %d", cfg.Search.CandidatesPerStrategy)
	}
	if cfg.Search.RerankerType != "none" {
		t.Errorf("expected Search.RerankerType='none', got %q", cfg.Search.RerankerType)
	}

	// Compile
	if cfg.Compile.EnableEnrich != true {
		t.Errorf("expected Compile.EnableEnrich=true, got %v", cfg.Compile.EnableEnrich)
	}
	if cfg.Compile.ConflictStrategy != "merge" {
		t.Errorf("expected Compile.ConflictStrategy='merge', got %q", cfg.Compile.ConflictStrategy)
	}
	if cfg.Compile.EntityConfidenceThreshold != 0.7 {
		t.Errorf("expected Compile.EntityConfidenceThreshold=0.7, got %f", cfg.Compile.EntityConfidenceThreshold)
	}
	if cfg.Compile.ChunkSize != 512 {
		t.Errorf("expected Compile.ChunkSize=512, got %d", cfg.Compile.ChunkSize)
	}
	if cfg.Compile.ChunkOverlap != 64 {
		t.Errorf("expected Compile.ChunkOverlap=64, got %d", cfg.Compile.ChunkOverlap)
	}

	// Embedding
	if cfg.Embedding.Enabled != false {
		t.Errorf("expected Embedding.Enabled=false, got %v", cfg.Embedding.Enabled)
	}
	if cfg.Embedding.Dimension != 1024 {
		t.Errorf("expected Embedding.Dimension=1024, got %d", cfg.Embedding.Dimension)
	}
	if cfg.Embedding.Model != "text-embedding-3-small" {
		t.Errorf("expected Embedding.Model='text-embedding-3-small', got %q", cfg.Embedding.Model)
	}

	// LLM
	if cfg.LLM.Model != "gpt-4" {
		t.Errorf("expected LLM.Model='gpt-4', got %q", cfg.LLM.Model)
	}

	// MCP
	if cfg.MCP.Enabled != true {
		t.Errorf("expected MCP.Enabled=true, got %v", cfg.MCP.Enabled)
	}
	if cfg.MCP.Transport != "stdio" {
		t.Errorf("expected MCP.Transport='stdio', got %q", cfg.MCP.Transport)
	}
	if cfg.MCP.Port != 8081 {
		t.Errorf("expected MCP.Port=8081, got %d", cfg.MCP.Port)
	}

	// EntityGraph
	if cfg.EntityGraph.Persist != false {
		t.Errorf("expected EntityGraph.Persist=false, got %v", cfg.EntityGraph.Persist)
	}
	if cfg.EntityGraph.SQLitePath != "vela_entities.db" {
		t.Errorf("expected EntityGraph.SQLitePath='vela_entities.db', got %q", cfg.EntityGraph.SQLitePath)
	}
	if cfg.EntityGraph.MaxHops != 3 {
		t.Errorf("expected EntityGraph.MaxHops=3, got %d", cfg.EntityGraph.MaxHops)
	}

	// CLI
	if cfg.CLI.Output != "table" {
		t.Errorf("expected CLI.Output='table', got %q", cfg.CLI.Output)
	}
	if cfg.CLI.Verbose != false {
		t.Errorf("expected CLI.Verbose=false, got %v", cfg.CLI.Verbose)
	}
	if cfg.CLI.Server != "" {
		t.Errorf("expected CLI.Server='', got %q", cfg.CLI.Server)
	}
}

func TestDefaultConfigNotNil(t *testing.T) {
	cfg := DefaultConfig()
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}
}

func TestDefaultConfigElasticsearchDefaults(t *testing.T) {
	cfg := DefaultConfig()
	// Elasticsearch fields should be zero-valued by default
	if len(cfg.Storage.Elasticsearch.Addresses) != 0 {
		t.Errorf("expected empty ES addresses, got %v", cfg.Storage.Elasticsearch.Addresses)
	}
	if cfg.Storage.Elasticsearch.IndexPrefix != "" {
		t.Errorf("expected empty index prefix, got %q", cfg.Storage.Elasticsearch.IndexPrefix)
	}
}
