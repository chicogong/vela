package config

// Config holds the Vela server configuration.
type Config struct {
	Server      ServerConfig      `yaml:"server"`
	Storage     StorageConfig     `yaml:"storage"`
	Search      SearchConfig      `yaml:"search"`
	Compile     CompileConfig     `yaml:"compile"`
	MCP         MCPConfig         `yaml:"mcp"`
	EntityGraph EntityGraphConfig `yaml:"entity_graph"`
}

type ServerConfig struct {
	GRPCPort int `yaml:"grpc_port"`
	HTTPPort int `yaml:"http_port"`
}

type StorageConfig struct {
	// Adapter type: "memory", "elasticsearch", etc.
	Type string `yaml:"type"`

	// Elasticsearch configuration (when type = "elasticsearch").
	Elasticsearch ElasticsearchConfig `yaml:"elasticsearch"`
}

type ElasticsearchConfig struct {
	Addresses   []string `yaml:"addresses"`
	Username    string   `yaml:"username"`
	Password    string   `yaml:"password"`
	IndexPrefix string   `yaml:"index_prefix"`
}

type SearchConfig struct {
	// Default search mode: "hybrid", "bm25", "knn".
	DefaultMode string `yaml:"default_mode"`

	// RRF rank constant.
	RRFConstant int `yaml:"rrf_constant"`

	// Default number of results.
	DefaultTopK int `yaml:"default_top_k"`

	// Candidates per strategy before fusion.
	CandidatesPerStrategy int `yaml:"candidates_per_strategy"`

	// Reranker type: "none", "cross_encoder", "llm".
	RerankerType string `yaml:"reranker_type"`

	// Cross-encoder endpoint.
	RerankerEndpoint string `yaml:"reranker_endpoint"`

	// Reranker model.
	RerankerModel string `yaml:"reranker_model"`
}

type CompileConfig struct {
	// Whether to enable Enrich pass (default: true).
	EnableEnrich bool `yaml:"enable_enrich"`

	// LLM model for enrichment.
	LLMModel string `yaml:"llm_model"`

	// Entity confidence threshold (0-1).
	EntityConfidenceThreshold float64 `yaml:"entity_confidence_threshold"`

	// Concept threshold: min sources before standalone page.
	ConceptSourceThreshold int `yaml:"concept_source_threshold"`

	// Conflict strategy: "merge", "keep_both", "flag".
	ConflictStrategy string `yaml:"conflict_strategy"`

	// Max relation depth for entity graph traversal.
	MaxRelationDepth int `yaml:"max_relation_depth"`
}

// MCPConfig configures the MCP server.
type MCPConfig struct {
	// Whether to enable the MCP server.
	Enabled bool `yaml:"enabled"`

	// Transport: "stdio", "http", "sse".
	Transport string `yaml:"transport"`

	// HTTP port for HTTP/SSE transport.
	Port int `yaml:"port"`
}

// EntityGraphConfig configures the entity graph persistence.
type EntityGraphConfig struct {
	// Whether to persist the entity graph to SQLite.
	Persist bool `yaml:"persist"`

	// SQLite database path (when persist = true).
	SQLitePath string `yaml:"sqlite_path"`

	// Max hops for N-hop traversal (default: 3, max: 5).
	MaxHops int `yaml:"max_hops"`
}

// DefaultConfig returns a sensible default configuration.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			GRPCPort: 50051,
			HTTPPort: 8080,
		},
		Storage: StorageConfig{
			Type: "memory",
		},
		Search: SearchConfig{
			DefaultMode:            "hybrid",
			RRFConstant:            60,
			DefaultTopK:            10,
			CandidatesPerStrategy:  100,
			RerankerType:           "none",
		},
		Compile: CompileConfig{
			EnableEnrich:              true,
			LLMModel:                  "gpt-4",
			EntityConfidenceThreshold: 0.7,
			ConceptSourceThreshold:    2,
			ConflictStrategy:          "merge",
			MaxRelationDepth:          3,
		},
		MCP: MCPConfig{
			Enabled:    true,
			Transport:  "stdio",
			Port:       8081,
		},
		EntityGraph: EntityGraphConfig{
			Persist:    false,
			SQLitePath: "vela_entities.db",
			MaxHops:    3,
		},
	}
}
