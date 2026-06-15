package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/chicogong/vela/internal/adapter"
	"github.com/chicogong/vela/internal/adapter/memory"
	"github.com/chicogong/vela/internal/config"
	"github.com/chicogong/vela/internal/entity"
	mcpserver "github.com/chicogong/vela/mcp"
	"github.com/chicogong/vela/internal/search"
)

func main() {
	cfg := config.DefaultConfig()

	// Create storage adapter.
	var storageAdapter adapter.Adapter
	switch cfg.Storage.Type {
	case "memory":
		storageAdapter = memory.New()
	case "elasticsearch":
		log.Fatal("elasticsearch adapter not yet implemented")
	default:
		log.Fatalf("unknown storage type: %s", cfg.Storage.Type)
	}

	// Create search engine.
	engine := search.NewHybridEngine(&search.NoopReranker{})

	// Create entity graph.
	graph := entity.NewGraph()

	// Start gRPC listener.
	grpcLis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.GRPCPort))
	if err != nil {
		log.Fatalf("failed to listen on gRPC port %d: %v", cfg.Server.GRPCPort, err)
	}

	// Start HTTP listener.
	httpLis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.HTTPPort))
	if err != nil {
		log.Fatalf("failed to listen on HTTP port %d: %v", cfg.Server.HTTPPort, err)
	}

	// Graceful shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		log.Println("shutting down...")
		cancel()
	}()

	// TODO: Register gRPC services.

	log.Printf("Vela server starting:")
	log.Printf("  gRPC: :%d", cfg.Server.GRPCPort)
	log.Printf("  HTTP: :%d", cfg.Server.HTTPPort)
	log.Printf("  Storage: %s", cfg.Storage.Type)
	log.Printf("  MCP: %v (transport: %s)", cfg.MCP.Enabled, cfg.MCP.Transport)
	log.Printf("  Entity Graph: persist=%v max_hops=%d", cfg.EntityGraph.Persist, cfg.EntityGraph.MaxHops)

	// Start MCP server if enabled.
	if cfg.MCP.Enabled {
		mcpSrv := mcpserver.NewServer(engine, storageAdapter, graph)
		switch cfg.MCP.Transport {
		case "stdio":
			go func() {
				if err := mcpSrv.ServeStdio(); err != nil {
					log.Printf("MCP stdio server error: %v", err)
				}
			}()
		default:
			log.Printf("MCP transport %s not yet implemented", cfg.MCP.Transport)
		}
	}

	_ = grpcLis
	_ = httpLis

	<-ctx.Done()
	log.Println("Vela server stopped")
}
