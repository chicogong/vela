package main

import (
	"fmt"
	"log"
	"os"

	"github.com/chicogong/vela/internal/client"
	"github.com/chicogong/vela/internal/config"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// mustBindEnv is a helper that panics on BindEnv errors.
// BindEnv should never fail with valid key/env pairs, so a panic
// indicates a programming error that should be caught immediately.
func mustBindEnv(key, env string) {
	if err := viper.BindEnv(key, env); err != nil {
		log.Fatalf("vela: bind env %s -> %s: %v", env, key, err)
	}
}

// bindNestedEnvVars registers explicit env var bindings for nested config keys.
// Viper's AutomaticEnv only handles one-level nesting (VELA_FOO_BAR -> foo.bar).
// For deeper keys like storage.elasticsearch.addresses, we need BindEnv.
func bindNestedEnvVars() {
	// Storage / Elasticsearch
	mustBindEnv("storage.elasticsearch.addresses", "VELA_STORAGE_ELASTICSEARCH_ADDRESSES")
	mustBindEnv("storage.elasticsearch.username", "VELA_STORAGE_ELASTICSEARCH_USERNAME")
	mustBindEnv("storage.elasticsearch.password", "VELA_STORAGE_ELASTICSEARCH_PASSWORD")
	mustBindEnv("storage.elasticsearch.index_prefix", "VELA_STORAGE_ELASTICSEARCH_INDEX_PREFIX")
	mustBindEnv("storage.elasticsearch.embedding_dim", "VELA_STORAGE_ELASTICSEARCH_EMBEDDING_DIM")

	// Search
	mustBindEnv("search.reranker_type", "VELA_SEARCH_RERANKER_TYPE")
	mustBindEnv("search.reranker_endpoint", "VELA_SEARCH_RERANKER_ENDPOINT")
	mustBindEnv("search.reranker_model", "VELA_SEARCH_RERANKER_MODEL")
	mustBindEnv("search.reranker_api_key", "VELA_SEARCH_RERANKER_API_KEY")

	// Entity graph
	mustBindEnv("entity_graph.persist", "VELA_ENTITY_GRAPH_PERSIST")
	mustBindEnv("entity_graph.sqlite_path", "VELA_ENTITY_GRAPH_SQLITE_PATH")
	mustBindEnv("entity_graph.max_hops", "VELA_ENTITY_GRAPH_MAX_HOPS")

	// LLM
	mustBindEnv("llm.base_url", "VELA_LLM_BASE_URL")
	mustBindEnv("llm.api_key", "VELA_LLM_API_KEY")
	mustBindEnv("llm.model", "VELA_LLM_MODEL")
}

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

var cfgFile string

var rootCmd = &cobra.Command{
	Use:   "vela",
	Short: "AI-Native compilable retrieval engine",
	Long: `Vela is an AI-Native compilable retrieval engine (ANRP protocol).
Core flow: Ingest → Compile (3-Pass) → Search

By default, commands run in local mode (in-process, zero setup).
Use --server URL to run in remote mode against a Vela server.`,
	SilenceUsage:  true,
	SilenceErrors: true,
}

func init() {
	cobra.OnInitialize(initConfig)

	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default: ./vela.yaml or ~/.vela.yaml)")
	rootCmd.PersistentFlags().String("server", "", "Vela server URL (remote mode, default: local in-process)")
	rootCmd.PersistentFlags().String("output", "table", "output format: table|json")
	rootCmd.PersistentFlags().Bool("verbose", false, "verbose logging")

	_ = viper.BindPFlag("cli.server", rootCmd.PersistentFlags().Lookup("server"))
	_ = viper.BindPFlag("cli.output", rootCmd.PersistentFlags().Lookup("output"))
	_ = viper.BindPFlag("cli.verbose", rootCmd.PersistentFlags().Lookup("verbose"))

	// Register sub-commands
	rootCmd.AddCommand(serveCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(storeCmd)
	rootCmd.AddCommand(findCmd)
	rootCmd.AddCommand(compileCmd)
	rootCmd.AddCommand(entityCmd)
	rootCmd.AddCommand(evalCmd)
}

func initConfig() {
	if cfgFile != "" {
		viper.SetConfigFile(cfgFile)
	} else {
		viper.SetConfigName("vela")
		viper.SetConfigType("yaml")
		viper.AddConfigPath(".")
		viper.AddConfigPath("$HOME")
	}

	viper.SetEnvPrefix("VELA")
	viper.AutomaticEnv()
	bindNestedEnvVars()

	if err := viper.ReadInConfig(); err != nil {
		// Config file not found is fine — use defaults.
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			fmt.Fprintf(os.Stderr, "error reading config: %v\n", err)
		}
	}
}

// loadConfig merges defaults + viper into a Config struct.
// Viper's Unmarshal maps viper keys to struct fields via mapstructure tags,
// so all config fields (from YAML, env vars, or flags) are applied in one call.
func loadConfig() *config.Config {
	cfg := config.DefaultConfig()

	// Unmarshal all viper values into config struct.
	// This handles: YAML file, VELA_ prefixed env vars, and bound pflags.
	if err := viper.Unmarshal(cfg); err != nil {
		fmt.Fprintf(os.Stderr, "vela: config unmarshal failed: %v\n", err)
		os.Exit(1)
	}

	return cfg
}

// newClient creates the appropriate Client based on --server flag.
// If --server is set, returns HTTPClient (remote mode).
// Otherwise returns LocalClient (in-process, zero setup).
func newClient(cfg *config.Config) client.Client {
	if cfg.CLI.Server != "" {
		return client.NewHTTPClient(cfg.CLI.Server)
	}
	return client.NewLocalClient(cfg)
}

func main() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
