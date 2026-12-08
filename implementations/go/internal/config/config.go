package config

// Config holds the Vela server configuration.
type Config struct {
	Server      ServerConfig      `yaml:"server" mapstructure:"server"`
	Storage     StorageConfig     `yaml:"storage" mapstructure:"storage"`
	Search      SearchConfig      `yaml:"search" mapstructure:"search"`
	Compile     CompileConfig     `yaml:"compile" mapstructure:"compile"`
	Embedding   EmbeddingConfig   `yaml:"embedding" mapstructure:"embedding"`
	LLM         LLMConfig         `yaml:"llm" mapstructure:"llm"`
	MCP         MCPConfig         `yaml:"mcp" mapstructure:"mcp"`
	EntityGraph EntityGraphConfig `yaml:"entity_graph" mapstructure:"entity_graph"`
	CLI         CLIConfig         `yaml:"cli" mapstructure:"cli"`
}

type ServerConfig struct {
	HTTPPort int        `yaml:"http_port" mapstructure:"http_port"`
	GRPC     GRPCConfig `yaml:"grpc" mapstructure:"grpc"`
}

type GRPCConfig struct {
	Enabled bool `yaml:"enabled" mapstructure:"enabled"`
	Port    int  `yaml:"port" mapstructure:"port"`
}

type StorageConfig struct {
	// Adapter type: "memory", "elasticsearch", etc.
	Type string `yaml:"type" mapstructure:"type"`

	// Elasticsearch configuration (when type = "elasticsearch").
	Elasticsearch ElasticsearchConfig `yaml:"elasticsearch" mapstructure:"elasticsearch"`
}

type ElasticsearchConfig struct {
	Addresses    []string `yaml:"addresses" mapstructure:"addresses"`
	Username     string   `yaml:"username" mapstructure:"username"`
	Password     string   `yaml:"password" mapstructure:"password"`
	IndexPrefix  string   `yaml:"index_prefix" mapstructure:"index_prefix"`
	EmbeddingDim int      `yaml:"embedding_dim" mapstructure:"embedding_dim"`
}

// EmbeddingConfig configures the embedding service.
type EmbeddingConfig struct {
	// Whether to enable auto-embedding on ingest.
	Enabled bool `yaml:"enabled" mapstructure:"enabled"`

	// OpenAI-compatible endpoint base URL.
	BaseURL string `yaml:"base_url" mapstructure:"base_url"`

	// API key for the embedding service.
	APIKey string `yaml:"api_key" mapstructure:"api_key"`

	// Model name (e.g. "text-embedding-3-small", "BAAI/bge-m3").
	Model string `yaml:"model" mapstructure:"model"`

	// Vector dimension.
	Dimension int `yaml:"dimension" mapstructure:"dimension"`
}

// LLMConfig configures the LLM service for enrichment.
type LLMConfig struct {
	// OpenAI-compatible endpoint base URL.
	BaseURL string `yaml:"base_url" mapstructure:"base_url"`

	// API key.
	APIKey string `yaml:"api_key" mapstructure:"api_key"`

	// Model name (e.g. "gpt-4", "deepseek-chat").
	Model string `yaml:"model" mapstructure:"model"`
}

type SearchConfig struct {
	// Default search mode: "hybrid", "bm25", "knn".
	DefaultMode string `yaml:"default_mode" mapstructure:"default_mode"`

	// RRF rank constant.
	RRFConstant int `yaml:"rrf_constant" mapstructure:"rrf_constant"`

	// Default number of results.
	DefaultTopK int `yaml:"default_top_k" mapstructure:"default_top_k"`

	// Candidates per strategy before fusion.
	CandidatesPerStrategy int `yaml:"candidates_per_strategy" mapstructure:"candidates_per_strategy"`

	// Reranker type: "none", "cross_encoder", "tei", "jina".
	RerankerType string `yaml:"reranker_type" mapstructure:"reranker_type"`

	// Cross-encoder / TEI reranker endpoint.
	RerankerEndpoint string `yaml:"reranker_endpoint" mapstructure:"reranker_endpoint"`

	// Reranker model (for cross_encoder type).
	RerankerModel string `yaml:"reranker_model" mapstructure:"reranker_model"`

	// Reranker API key (for cloud reranker services).
	RerankerAPIKey string `yaml:"reranker_api_key" mapstructure:"reranker_api_key"`
}

type CompileConfig struct {
	// Whether to enable Enrich pass (default: true).
	EnableEnrich bool `yaml:"enable_enrich" mapstructure:"enable_enrich"`

	// LLM model for enrichment.
	LLMModel string `yaml:"llm_model" mapstructure:"llm_model"`

	// Entity confidence threshold (0-1).
	EntityConfidenceThreshold float64 `yaml:"entity_confidence_threshold" mapstructure:"entity_confidence_threshold"`

	// Concept threshold: min sources before standalone page.
	ConceptSourceThreshold int `yaml:"concept_source_threshold" mapstructure:"concept_source_threshold"`

	// Conflict strategy: "merge", "keep_both", "flag".
	ConflictStrategy string `yaml:"conflict_strategy" mapstructure:"conflict_strategy"`

	// Max relation depth for entity graph traversal.
	MaxRelationDepth int `yaml:"max_relation_depth" mapstructure:"max_relation_depth"`

	// Chunk size in characters for splitting long documents (0 = no chunking, default: 512).
	ChunkSize int `yaml:"chunk_size" mapstructure:"chunk_size"`

	// Overlap in characters between consecutive chunks (default: 64).
	ChunkOverlap int `yaml:"chunk_overlap" mapstructure:"chunk_overlap"`

	// Chunk strategy: "fixed" (default), "sentence", "semantic".
	ChunkStrategy string `yaml:"chunk_strategy" mapstructure:"chunk_strategy"`
}

// MCPConfig configures the MCP server.
type MCPConfig struct {
	// Whether to enable the MCP server.
	Enabled bool `yaml:"enabled" mapstructure:"enabled"`

	// Transport: "stdio", "http", "sse".
	Transport string `yaml:"transport" mapstructure:"transport"`

	// HTTP port for HTTP/SSE transport.
	Port int `yaml:"port" mapstructure:"port"`
}

// EntityGraphConfig configures the entity graph persistence.
type EntityGraphConfig struct {
	// Whether to persist the entity graph to SQLite.
	Persist bool `yaml:"persist" mapstructure:"persist"`

	// SQLite database path (when persist = true).
	SQLitePath string `yaml:"sqlite_path" mapstructure:"sqlite_path"`

	// Max hops for N-hop traversal (default: 3, max: 5).
	MaxHops int `yaml:"max_hops" mapstructure:"max_hops"`
}

// CLIConfig configures CLI-specific behavior.
type CLIConfig struct {
	// Server URL for remote mode. Empty = local in-process mode.
	Server string `yaml:"server" mapstructure:"server"`

	// Output format: "table" or "json".
	Output string `yaml:"output" mapstructure:"output"`

	// Verbose logging.
	Verbose bool `yaml:"verbose" mapstructure:"verbose"`
}

// DefaultConfig returns a sensible default configuration.
func DefaultConfig() *Config {
	return &Config{
		Server: ServerConfig{
			HTTPPort: 8080,
			GRPC: GRPCConfig{
				Enabled: false,
				Port:    9090,
			},
		},
		Storage: StorageConfig{
			Type: "memory",
		},
		Search: SearchConfig{
			DefaultMode:           "hybrid",
			RRFConstant:           60,
			DefaultTopK:           10,
			CandidatesPerStrategy: 100,
			RerankerType:          "none",
		},
		Compile: CompileConfig{
			EnableEnrich:              true,
			LLMModel:                  "gpt-4",
			EntityConfidenceThreshold: 0.7,
			ConceptSourceThreshold:    2,
			ConflictStrategy:          "merge",
			MaxRelationDepth:          3,
			ChunkSize:                 512,
			ChunkOverlap:              64,
			ChunkStrategy:             "fixed",
		},
		Embedding: EmbeddingConfig{
			Enabled:   false,
			Model:     "text-embedding-3-small",
			Dimension: 1024,
		},
		LLM: LLMConfig{
			Model: "gpt-4",
		},
		MCP: MCPConfig{
			Enabled:   true,
			Transport: "stdio",
			Port:      8081,
		},
		EntityGraph: EntityGraphConfig{
			Persist:    false,
			SQLitePath: "vela_entities.db",
			MaxHops:    3,
		},
		CLI: CLIConfig{
			Server:  "",
			Output:  "table",
			Verbose: false,
		},
	}
}
