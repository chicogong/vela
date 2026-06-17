package grpcsvc

import (
	"context"
	"net"
	"testing"

	pb "github.com/chicogong/vela/api/v1"
	"github.com/chicogong/vela/internal/client"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// mockClient implements client.Client for testing gRPC services.
type mockClient struct {
	storeResult    *client.StoreResult
	findResult     *client.FindResult
	compileResult  *client.CompileResult
	statusResult   *client.CompileStatusResult
	deleteResult   *client.DeleteResult
	suggestResult  *client.SuggestResult
	entityResult   *client.GetEntityResult
	queryEntResult *client.QueryEntitiesResult
	jobsResult     []client.CompileStatusResult
	storeErr       error
	findErr        error
	compileErr     error
	statusErr      error
	deleteErr      error
	suggestErr     error
	entityErr      error
	queryEntErr    error
	jobsErr        error
}

func (m *mockClient) Store(_ context.Context, p *client.StoreParams) (*client.StoreResult, error) {
	return m.storeResult, m.storeErr
}
func (m *mockClient) Find(_ context.Context, p *client.FindParams) (*client.FindResult, error) {
	return m.findResult, m.findErr
}
func (m *mockClient) Compile(_ context.Context, p *client.CompileParams) (*client.CompileResult, error) {
	return m.compileResult, m.compileErr
}
func (m *mockClient) CompileStatus(_ context.Context, p *client.CompileStatusParams) (*client.CompileStatusResult, error) {
	return m.statusResult, m.statusErr
}
func (m *mockClient) ListCompileJobs(_ context.Context, p *client.ListCompileJobsParams) ([]client.CompileStatusResult, error) {
	return m.jobsResult, m.jobsErr
}
func (m *mockClient) GetEntity(_ context.Context, p *client.GetEntityParams) (*client.GetEntityResult, error) {
	return m.entityResult, m.entityErr
}
func (m *mockClient) QueryEntities(_ context.Context, p *client.QueryEntitiesParams) (*client.QueryEntitiesResult, error) {
	return m.queryEntResult, m.queryEntErr
}
func (m *mockClient) Delete(_ context.Context, p *client.DeleteParams) (*client.DeleteResult, error) {
	return m.deleteResult, m.deleteErr
}
func (m *mockClient) Suggest(_ context.Context, p *client.SuggestParams) (*client.SuggestResult, error) {
	return m.suggestResult, m.suggestErr
}
func (m *mockClient) Close() error { return nil }

// startTestServer creates an in-process gRPC server for testing.
// Returns the client connection and a cleanup function.
func startTestServer(t *testing.T, mc *mockClient) (pb.IngestServiceClient, pb.SearchServiceClient, pb.CompileServiceClient, pb.EntityServiceClient) {
	t.Helper()

	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	srv := grpc.NewServer()
	RegisterServices(srv, mc)
	go srv.Serve(lis)

	conn, err := grpc.NewClient(
		lis.Addr().String(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		srv.Stop()
		t.Fatalf("dial: %v", err)
	}

	t.Cleanup(func() {
		conn.Close()
		srv.Stop()
	})

	return pb.NewIngestServiceClient(conn), pb.NewSearchServiceClient(conn),
		pb.NewCompileServiceClient(conn), pb.NewEntityServiceClient(conn)
}

// --- IngestService tests ---

func TestIngestService_Ingest(t *testing.T) {
	mc := &mockClient{
		storeResult: &client.StoreResult{Ingested: 2, IDs: []string{"d1", "d2"}},
	}
	ingestC, _, _, _ := startTestServer(t, mc)

	resp, err := ingestC.Ingest(context.Background(), &pb.IngestRequest{
		Collection: "test",
		Documents: []*pb.Document{
			{Id: "d1", Content: "hello"},
			{Id: "d2", Content: "world"},
		},
		AutoEmbed: true,
	})
	if err != nil {
		t.Fatalf("Ingest: %v", err)
	}
	if resp.Ingested != 2 {
		t.Errorf("Ingested = %d, want 2", resp.Ingested)
	}
	if len(resp.Ids) != 2 {
		t.Errorf("len(Ids) = %d, want 2", len(resp.Ids))
	}
}

func TestIngestService_Delete(t *testing.T) {
	mc := &mockClient{
		deleteResult: &client.DeleteResult{Deleted: 3},
	}
	ingestC, _, _, _ := startTestServer(t, mc)

	resp, err := ingestC.Delete(context.Background(), &pb.DeleteRequest{
		Collection: "test",
		Ids:        []string{"d1", "d2", "d3"},
	})
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if resp.Deleted != 3 {
		t.Errorf("Deleted = %d, want 3", resp.Deleted)
	}
}

func TestIngestService_Delete_MissingCollection(t *testing.T) {
	mc := &mockClient{}
	ingestC, _, _, _ := startTestServer(t, mc)

	_, err := ingestC.Delete(context.Background(), &pb.DeleteRequest{})
	if err == nil {
		t.Fatal("expected error for missing collection")
	}
}

// --- SearchService tests ---

func TestSearchService_Search(t *testing.T) {
	mc := &mockClient{
		findResult: &client.FindResult{
			Results: []client.ScoredDoc{
				{ID: "d1", Content: "hello world", Score: 0.95, Source: "src1"},
			},
			Total: 1,
		},
	}
	_, searchC, _, _ := startTestServer(t, mc)

	resp, err := searchC.Search(context.Background(), &pb.SearchRequest{
		Query:       "hello",
		Collections: []string{"test"},
		TopK:        10,
	})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(resp.Results) != 1 {
		t.Fatalf("len(Results) = %d, want 1", len(resp.Results))
	}
	if resp.Results[0].Score != 0.95 {
		t.Errorf("Score = %f, want 0.95", resp.Results[0].Score)
	}
}

func TestSearchService_Suggest(t *testing.T) {
	mc := &mockClient{
		suggestResult: &client.SuggestResult{
			Suggestions: []client.Suggestion{
				{Text: "hello world", Score: 0.9, Type: "phrase"},
				{Text: "hello there", Score: 0.8, Type: "phrase"},
			},
		},
	}
	_, searchC, _, _ := startTestServer(t, mc)

	resp, err := searchC.Suggest(context.Background(), &pb.SuggestRequest{
		Prefix:     "hel",
		Collection: "test",
		Limit:      5,
	})
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(resp.Suggestions) != 2 {
		t.Fatalf("len(Suggestions) = %d, want 2", len(resp.Suggestions))
	}
	if resp.Suggestions[0].Text != "hello world" {
		t.Errorf("Suggestion[0].Text = %q, want %q", resp.Suggestions[0].Text, "hello world")
	}
}

func TestSearchService_Suggest_MissingPrefix(t *testing.T) {
	mc := &mockClient{}
	_, searchC, _, _ := startTestServer(t, mc)

	_, err := searchC.Suggest(context.Background(), &pb.SuggestRequest{})
	if err == nil {
		t.Fatal("expected error for missing prefix")
	}
}

// --- CompileService tests ---

func TestCompileService_TriggerCompile(t *testing.T) {
	mc := &mockClient{
		compileResult: &client.CompileResult{JobID: "compile-test-1"},
	}
	_, _, compileC, _ := startTestServer(t, mc)

	resp, err := compileC.TriggerCompile(context.Background(), &pb.TriggerCompileRequest{
		Collection: "test",
		Options:    &pb.CompileOptions{EnableEnrich: true},
	})
	if err != nil {
		t.Fatalf("TriggerCompile: %v", err)
	}
	if resp.JobId != "compile-test-1" {
		t.Errorf("JobId = %q, want %q", resp.JobId, "compile-test-1")
	}
}

func TestCompileService_GetStatus(t *testing.T) {
	mc := &mockClient{
		jobsResult: []client.CompileStatusResult{
			{
				JobID:      "compile-test-1",
				Collection: "test",
				Status:     "completed",
				Progress:   "completed",
				Processed:  10,
				Total:      10,
				Entities:   5,
				Enriched:   true,
			},
		},
	}
	_, _, compileC, _ := startTestServer(t, mc)

	resp, err := compileC.GetStatus(context.Background(), &pb.CompileStatusRequest{
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if resp.Progress != 100 {
		t.Errorf("Progress = %d, want 100", resp.Progress)
	}
	if resp.DocsProcessed != 10 {
		t.Errorf("DocsProcessed = %d, want 10", resp.DocsProcessed)
	}
}

func TestCompileService_GetStatus_MissingCollection(t *testing.T) {
	mc := &mockClient{}
	_, _, compileC, _ := startTestServer(t, mc)

	_, err := compileC.GetStatus(context.Background(), &pb.CompileStatusRequest{})
	if err == nil {
		t.Fatal("expected error for missing collection")
	}
}

func TestCompileService_GetStatus_NoJobs(t *testing.T) {
	mc := &mockClient{
		jobsResult: []client.CompileStatusResult{},
	}
	_, _, compileC, _ := startTestServer(t, mc)

	_, err := compileC.GetStatus(context.Background(), &pb.CompileStatusRequest{
		Collection: "nonexistent",
	})
	if err == nil {
		t.Fatal("expected error for no jobs found")
	}
}

func TestCompileService_GetStatus_Running(t *testing.T) {
	mc := &mockClient{
		jobsResult: []client.CompileStatusResult{
			{
				JobID:      "compile-test-2",
				Collection: "test",
				Status:     "running",
				Progress:   "compiling",
				Processed:  5,
				Total:      10,
			},
		},
	}
	_, _, compileC, _ := startTestServer(t, mc)

	resp, err := compileC.GetStatus(context.Background(), &pb.CompileStatusRequest{
		Collection: "test",
	})
	if err != nil {
		t.Fatalf("GetStatus: %v", err)
	}
	if resp.Phase != pb.CompilePhase_COMPILE_PHASE_ENRICH {
		t.Errorf("Phase = %v, want COMPILE_PHASE_ENRICH", resp.Phase)
	}
	if resp.Progress != 50 {
		t.Errorf("Progress = %d, want 50", resp.Progress)
	}
}

// --- EntityService tests ---

func TestEntityService_QueryEntities(t *testing.T) {
	mc := &mockClient{
		queryEntResult: &client.QueryEntitiesResult{
			Entities: []client.EntityInfo{
				{ID: "e1", Name: "Go", Type: "concept", Confidence: 0.95, Collection: "test"},
			},
			Total: 1,
		},
	}
	_, _, _, entityC := startTestServer(t, mc)

	resp, err := entityC.QueryEntities(context.Background(), &pb.EntityQuery{
		Collection: "test",
		Type:       pb.EntityType_ENTITY_TYPE_CONCEPT,
		Limit:      10,
	})
	if err != nil {
		t.Fatalf("QueryEntities: %v", err)
	}
	if len(resp.Entities) != 1 {
		t.Fatalf("len(Entities) = %d, want 1", len(resp.Entities))
	}
	if resp.Entities[0].Name != "Go" {
		t.Errorf("Name = %q, want %q", resp.Entities[0].Name, "Go")
	}
}

func TestEntityService_GetEntity(t *testing.T) {
	mc := &mockClient{
		entityResult: &client.GetEntityResult{
			Entity: client.EntityInfo{ID: "e1", Name: "Go", Type: "concept", Confidence: 0.95, Collection: "test"},
			Outgoing: []client.RelationInfo{
				{SourceID: "e1", TargetID: "e2", RelationType: "related_to", Confidence: 0.8},
			},
		},
	}
	_, _, _, entityC := startTestServer(t, mc)

	resp, err := entityC.GetEntity(context.Background(), &pb.GetEntityRequest{
		Id:               "e1",
		IncludeRelations: true,
		RelationDepth:    2,
	})
	if err != nil {
		t.Fatalf("GetEntity: %v", err)
	}
	if resp.Entity.Name != "Go" {
		t.Errorf("Name = %q, want %q", resp.Entity.Name, "Go")
	}
	if len(resp.Outgoing) != 1 {
		t.Fatalf("len(Outgoing) = %d, want 1", len(resp.Outgoing))
	}
}
