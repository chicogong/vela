package config

// Config holds the Vela server configuration.
type Config struct {
	Server   ServerConfig   `yaml:"server"`
	Storage  StorageConfig  `yaml:"storage"`
	Search   SearchConfig   `yaml:"search"`
	Compile  CompileConfig  `yaml:"compile"`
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
	// LLM model for compilation.
	LLMModel string `yaml:"llm_model"`

	// Entity confidence threshold.
	EntityConfidenceThreshold float64 `yaml:"entity_confidence_threshold"`

	// Concept threshold: min sources before standalone wiki page.
	ConceptSourceThreshold int `yaml:"concept_source_threshold"`

	// Conflict strategy: "merge", "keep_both", "flag".
	ConflictStrategy string `yaml:"conflict_strategy"`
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
			CandidatesPerStrategy: 100,
			RerankerType:           "none",
		},
		Compile: CompileConfig{
			LLMModel:                 "gpt-4",
			EntityConfidenceThreshold: 0.7,
			ConceptSourceThreshold:    2,
			ConflictStrategy:          "merge",
		},
	}
}
