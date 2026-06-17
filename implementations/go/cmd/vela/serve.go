package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/chicogong/vela/internal/api"
	"github.com/chicogong/vela/internal/client"
	grpcsvc "github.com/chicogong/vela/internal/grpcsvc"
	mcpserver "github.com/chicogong/vela/mcp"
	"github.com/spf13/cobra"
	"google.golang.org/grpc"
)

var serveCmd = &cobra.Command{
	Use:   "serve",
	Short: "Start the Vela server",
	Long: `Start the Vela server with HTTP and MCP endpoints.

This is the server mode for production deployments. It listens for
incoming requests on the configured HTTP port and MCP transport.
gRPC support will be added in a future release.`,
	RunE: runServe,
}

func init() {
	serveCmd.Flags().Int("http-port", 8080, "HTTP listen port")
	rootCmd.AddCommand(serveCmd)
}

func runServe(cmd *cobra.Command, args []string) error {
	cfg := loadConfig()

	// Override port from flags if explicitly set.
	if cmd.Flags().Changed("http-port") {
		cfg.Server.HTTPPort, _ = cmd.Flags().GetInt("http-port")
	}

	// Create LocalClient (server mode uses in-process client).
	localClient := client.NewLocalClient(cfg)
	defer localClient.Close()

	// Start HTTP listener with REST handler.
	restHandler := api.NewHandler(localClient)
	httpLis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.HTTPPort))
	if err != nil {
		return fmt.Errorf("failed to listen on HTTP port %d: %w", cfg.Server.HTTPPort, err)
	}

	httpServer := &http.Server{
		Handler:      restHandler,
		ReadTimeout:  15 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	// Graceful shutdown.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		<-sigCh
		log.Println("shutting down...")
		httpServer.Close()
		cancel()
	}()

	// Start HTTP server.
	go func() {
		log.Printf("HTTP server listening on :%d", cfg.Server.HTTPPort)
		if err := httpServer.Serve(httpLis); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	log.Printf("Vela server starting:")
	log.Printf("  HTTP: :%d", cfg.Server.HTTPPort)
	log.Printf("  Storage: %s", cfg.Storage.Type)
	log.Printf("  Embedding: enabled=%v model=%s", cfg.Embedding.Enabled, cfg.Embedding.Model)
	log.Printf("  Reranker: %s", cfg.Search.RerankerType)
	log.Printf("  LLM: model=%s", cfg.LLM.Model)
	log.Printf("  MCP: %v (transport: %s)", cfg.MCP.Enabled, cfg.MCP.Transport)
	log.Printf("  gRPC: %v (port: %d)", cfg.Server.GRPC.Enabled, cfg.Server.GRPC.Port)
	log.Printf("  Entity Graph: persist=%v max_hops=%d", cfg.EntityGraph.Persist, cfg.EntityGraph.MaxHops)

	// Start MCP server if enabled.
	if cfg.MCP.Enabled {
		mcpSrv := mcpserver.NewServer(localClient)
		switch cfg.MCP.Transport {
		case "stdio":
			go func() {
				if err := mcpSrv.ServeStdio(ctx); err != nil {
					log.Printf("MCP stdio server error: %v", err)
				}
			}()
		case "sse":
			mcpAddr := fmt.Sprintf(":%d", cfg.MCP.Port)
			go func() {
				if err := mcpSrv.ServeSSE(ctx, mcpAddr); err != nil {
					log.Printf("MCP SSE server error: %v", err)
				}
			}()
		default:
			log.Printf("MCP transport %q not supported, use 'stdio' or 'sse'", cfg.MCP.Transport)
		}
	}

	// Start gRPC server if enabled.
	if cfg.Server.GRPC.Enabled {
		grpcLis, err := net.Listen("tcp", fmt.Sprintf(":%d", cfg.Server.GRPC.Port))
		if err != nil {
			log.Printf("gRPC listen failed: %v", err)
		} else {
			grpcSrv := grpc.NewServer()
			grpcsvc.RegisterServices(grpcSrv, localClient)
			go func() {
				log.Printf("gRPC server listening on :%d", cfg.Server.GRPC.Port)
				if err := grpcSrv.Serve(grpcLis); err != nil {
					log.Printf("gRPC server error: %v", err)
				}
			}()
			go func() {
				<-ctx.Done()
				grpcSrv.GracefulStop()
			}()
		}
	}

	<-ctx.Done()
	log.Println("Vela server stopped")
	return nil
}
