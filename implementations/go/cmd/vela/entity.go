package main

import (
	"context"

	"github.com/chicogong/vela/internal/client"
	"github.com/spf13/cobra"
)

var entityCmd = &cobra.Command{
	Use:   "entity",
	Short: "Entity graph operations",
	Long:  `Query and explore the entity knowledge graph.`,
}

var entityGetCmd = &cobra.Command{
	Use:   "get ID",
	Short: "Get an entity by ID",
	Long: `Get an entity by ID with optional relation expansion.

Examples:
  vela entity get entity-ml
  vela entity get entity-ml --depth 3
  vela entity get entity-ml --relation-types is_type_of,invented_by`,
	Args: cobra.ExactArgs(1),
	RunE: runEntityGet,
}

var entityQueryCmd = &cobra.Command{
	Use:   "query --collection NAME",
	Short: "Query entities with filters",
	Long: `Query entities with filters.

Examples:
  vela entity query --collection docs
  vela entity query --collection docs --type CONCEPT --min-confidence 0.8`,
	RunE: runEntityQuery,
}

var entityNeighborsCmd = &cobra.Command{
	Use:   "neighbors ID",
	Short: "Get N-hop neighbors of an entity",
	Long: `Get entities connected to the given entity within N hops.

Examples:
  vela entity neighbors entity-ml --depth 2
  vela entity neighbors entity-ml --depth 3`,
	Args: cobra.ExactArgs(1),
	RunE: runEntityNeighbors,
}

func init() {
	// entity get flags
	entityGetCmd.Flags().Int("depth", 2, "Relation traversal depth (max: 5)")
	entityGetCmd.Flags().StringSlice("relation-types", nil, "Filter by relation types")

	// entity query flags
	entityQueryCmd.Flags().String("collection", "", "Collection to query (required)")
	entityQueryCmd.Flags().String("type", "", "Filter by entity type")
	entityQueryCmd.Flags().Float64("min-confidence", 0, "Minimum confidence threshold")
	entityQueryCmd.Flags().Int("min-sources", 0, "Minimum source count")
	entityQueryCmd.Flags().Int("limit", 50, "Maximum results")

	_ = entityQueryCmd.MarkFlagRequired("collection")

	// entity neighbors flags
	entityNeighborsCmd.Flags().Int("depth", 2, "Hop depth (max: 5)")

	// Wire up subcommands
	entityCmd.AddCommand(entityGetCmd)
	entityCmd.AddCommand(entityQueryCmd)
	entityCmd.AddCommand(entityNeighborsCmd)

	rootCmd.AddCommand(entityCmd)
}

func runEntityGet(cmd *cobra.Command, args []string) error {
	id := args[0]
	depth, _ := cmd.Flags().GetInt("depth")
	relationTypes, _ := cmd.Flags().GetStringSlice("relation-types")

	if depth > 5 {
		depth = 5
	}

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.GetEntity(context.Background(), &client.GetEntityParams{
		ID:               id,
		IncludeRelations: true,
		RelationDepth:    depth,
		RelationTypes:    relationTypes,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteEntity(result)
}

func runEntityQuery(cmd *cobra.Command, args []string) error {
	collection, _ := cmd.Flags().GetString("collection")
	entityType, _ := cmd.Flags().GetString("type")
	minConfidence, _ := cmd.Flags().GetFloat64("min-confidence")
	minSources, _ := cmd.Flags().GetInt("min-sources")
	limit, _ := cmd.Flags().GetInt("limit")

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.QueryEntities(context.Background(), &client.QueryEntitiesParams{
		Collection:     collection,
		EntityType:     entityType,
		MinConfidence:  minConfidence,
		MinSourceCount: minSources,
		Limit:          limit,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteQueryEntities(result)
}

func runEntityNeighbors(cmd *cobra.Command, args []string) error {
	id := args[0]
	depth, _ := cmd.Flags().GetInt("depth")

	if depth > 5 {
		depth = 5
	}

	cfg := loadConfig()
	c := newClient(cfg)
	defer c.Close()

	result, err := c.GetEntity(context.Background(), &client.GetEntityParams{
		ID:               id,
		IncludeRelations: true,
		RelationDepth:    depth,
	})
	if err != nil {
		return err
	}

	output := client.NewOutputWriter(cfg.CLI.Output)
	return output.WriteEntity(result)
}
