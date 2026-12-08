// Package grpcsvc implements the ANRP v1 gRPC services backed by the Client interface.
package grpcsvc

import (
	"context"

	pb "github.com/chicogong/vela/api/v1"
	"github.com/chicogong/vela/internal/client"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// RegisterServices registers all ANRP v1 gRPC services on the given server.
// All services delegate to the Client interface.
func RegisterServices(srv *grpc.Server, c client.Client) {
	pb.RegisterIngestServiceServer(srv, &ingestService{client: c})
	pb.RegisterSearchServiceServer(srv, &searchService{client: c})
	pb.RegisterCompileServiceServer(srv, &compileService{client: c})
	pb.RegisterEntityServiceServer(srv, &entityService{client: c})
}

// --- IngestService ---

type ingestService struct {
	pb.UnimplementedIngestServiceServer
	client client.Client
}

func (s *ingestService) Ingest(ctx context.Context, req *pb.IngestRequest) (*pb.IngestResponse, error) {
	docs := make([]client.Document, len(req.Documents))
	for i, d := range req.Documents {
		docs[i] = client.Document{
			ID:       d.Id,
			Content:  d.Content,
			Source:   d.Source,
			Metadata: d.Metadata,
		}
	}

	result, err := s.client.Store(ctx, &client.StoreParams{
		Collection: req.Collection,
		Documents:  docs,
		AutoEmbed:  req.AutoEmbed,
		Upsert:     req.Upsert,
	})
	if err != nil {
		return nil, err
	}

	return &pb.IngestResponse{
		Ingested: int32(result.Ingested),
		Ids:      result.IDs,
	}, nil
}

func (s *ingestService) Delete(ctx context.Context, req *pb.DeleteRequest) (*pb.DeleteResponse, error) {
	if req.Collection == "" {
		return nil, status.Error(codes.InvalidArgument, "collection is required")
	}

	filters := make([]client.Filter, len(req.Filters))
	for i, f := range req.Filters {
		filters[i] = client.Filter{
			Field: f.Field,
			Op:    filterOpToString(f.Op),
			Value: f.Value,
		}
	}

	result, err := s.client.Delete(ctx, &client.DeleteParams{
		Collection: req.Collection,
		IDs:        req.Ids,
		Filters:    filters,
	})
	if err != nil {
		return nil, err
	}

	return &pb.DeleteResponse{
		Deleted: int32(result.Deleted),
	}, nil
}

// --- SearchService ---

type searchService struct {
	pb.UnimplementedSearchServiceServer
	client client.Client
}

func (s *searchService) Search(ctx context.Context, req *pb.SearchRequest) (*pb.SearchResponse, error) {
	mode := "hybrid"
	switch req.Mode {
	case pb.SearchMode_SEARCH_MODE_BM25:
		mode = "bm25"
	case pb.SearchMode_SEARCH_MODE_KNN:
		mode = "knn"
	}

	topK := int(req.TopK)
	if topK <= 0 {
		topK = 10
	}

	filters := make([]client.Filter, len(req.Filters))
	for i, f := range req.Filters {
		filters[i] = client.Filter{
			Field: f.Field,
			Op:    filterOpToString(f.Op),
			Value: f.Value,
		}
	}

	collection := ""
	if len(req.Collections) > 0 {
		collection = req.Collections[0]
	}

	result, err := s.client.Find(ctx, &client.FindParams{
		Query:          req.Query,
		Collection:     collection,
		Mode:           mode,
		TopK:           topK,
		Filters:        filters,
		ExpandEntities: false,
	})
	if err != nil {
		return nil, err
	}

	results := make([]*pb.SearchResult, len(result.Results))
	for i, doc := range result.Results {
		results[i] = &pb.SearchResult{
			Document: &pb.Document{
				Id:       doc.ID,
				Content:  doc.Content,
				Source:   doc.Source,
				Metadata: doc.Metadata,
			},
			Score: doc.Score,
		}
	}

	return &pb.SearchResponse{
		Results: results,
		Total:   int64(result.Total),
	}, nil
}

func (s *searchService) Suggest(ctx context.Context, req *pb.SuggestRequest) (*pb.SuggestResponse, error) {
	if req.Prefix == "" {
		return nil, status.Error(codes.InvalidArgument, "prefix is required")
	}

	limit := int(req.Limit)
	if limit <= 0 {
		limit = 10
	}

	result, err := s.client.Suggest(ctx, &client.SuggestParams{
		Prefix:     req.Prefix,
		Collection: req.Collection,
		Limit:      limit,
	})
	if err != nil {
		return nil, err
	}

	suggestions := make([]*pb.Suggestion, len(result.Suggestions))
	for i, s := range result.Suggestions {
		suggestions[i] = &pb.Suggestion{
			Text:  s.Text,
			Score: s.Score,
			Type:  s.Type,
		}
	}

	return &pb.SuggestResponse{
		Suggestions: suggestions,
	}, nil
}

// --- CompileService ---

type compileService struct {
	pb.UnimplementedCompileServiceServer
	client client.Client
}

func (s *compileService) GetStatus(ctx context.Context, req *pb.CompileStatusRequest) (*pb.CompileStatus, error) {
	if req.Collection == "" {
		return nil, status.Error(codes.InvalidArgument, "collection is required")
	}

	// List compile jobs for the collection and return the latest one.
	jobs, err := s.client.ListCompileJobs(ctx, &client.ListCompileJobsParams{
		Collection: req.Collection,
	})
	if err != nil {
		return nil, err
	}

	if len(jobs) == 0 {
		return nil, status.Errorf(codes.NotFound, "no compile jobs found for collection %q", req.Collection)
	}

	// Return the most recent job (last in the list from MemoryJobStore.List).
	job := jobs[len(jobs)-1]

	// Map internal status to proto CompilePhase.
	var phase pb.CompilePhase
	switch job.Status {
	case "pending":
		phase = pb.CompilePhase_COMPILE_PHASE_UNSPECIFIED
	case "running":
		// Map progress string to phase for more detail.
		switch job.Progress {
		case "reading":
			phase = pb.CompilePhase_COMPILE_PHASE_INGEST
		case "compiling":
			phase = pb.CompilePhase_COMPILE_PHASE_ENRICH
		case "indexing":
			phase = pb.CompilePhase_COMPILE_PHASE_INDEX
		default:
			phase = pb.CompilePhase_COMPILE_PHASE_UNSPECIFIED
		}
	case "completed":
		phase = pb.CompilePhase_COMPILE_PHASE_INDEX
	default: // failed
		phase = pb.CompilePhase_COMPILE_PHASE_UNSPECIFIED
	}

	// Compute progress percentage.
	var progress int32
	if job.Total > 0 {
		progress = int32(float64(job.Processed) / float64(job.Total) * 100)
	}
	if job.Status == "completed" {
		progress = 100
	}

	return &pb.CompileStatus{
		Phase:            phase,
		Progress:         progress,
		DocsProcessed:    int64(job.Processed),
		DocsTotal:        int64(job.Total),
		EntitiesEnriched: int64(job.Entities),
	}, nil
}

func (s *compileService) TriggerCompile(ctx context.Context, req *pb.TriggerCompileRequest) (*pb.TriggerCompileResponse, error) {
	enableEnrich := true
	conflictStrategy := "merge"
	if req.Options != nil {
		enableEnrich = req.Options.EnableEnrich
		switch req.Options.ConflictStrategy {
		case pb.ConflictStrategy_CONFLICT_STRATEGY_KEEP_BOTH:
			conflictStrategy = "keep_both"
		case pb.ConflictStrategy_CONFLICT_STRATEGY_FLAG:
			conflictStrategy = "flag"
		}
	}

	result, err := s.client.Compile(ctx, &client.CompileParams{
		Collection:       req.Collection,
		EnableEnrich:     enableEnrich,
		ConflictStrategy: conflictStrategy,
	})
	if err != nil {
		return nil, err
	}

	return &pb.TriggerCompileResponse{
		JobId: result.JobID,
	}, nil
}

// --- EntityService ---

type entityService struct {
	pb.UnimplementedEntityServiceServer
	client client.Client
}

func (s *entityService) QueryEntities(ctx context.Context, req *pb.EntityQuery) (*pb.EntityQueryResponse, error) {
	entityType := ""
	switch req.Type {
	case pb.EntityType_ENTITY_TYPE_PERSON:
		entityType = "person"
	case pb.EntityType_ENTITY_TYPE_CONCEPT:
		entityType = "concept"
	case pb.EntityType_ENTITY_TYPE_EVENT:
		entityType = "event"
	case pb.EntityType_ENTITY_TYPE_LOCATION:
		entityType = "location"
	case pb.EntityType_ENTITY_TYPE_ORGANIZATION:
		entityType = "organization"
	}

	limit := int(req.Limit)
	if limit <= 0 {
		limit = 50
	}

	result, err := s.client.QueryEntities(ctx, &client.QueryEntitiesParams{
		Collection:     req.Collection,
		EntityType:     entityType,
		MinConfidence:  req.MinConfidence,
		MinSourceCount: int(req.MinSourceCount),
		Limit:          limit,
	})
	if err != nil {
		return nil, err
	}

	entities := make([]*pb.Entity, len(result.Entities))
	for i, e := range result.Entities {
		entities[i] = &pb.Entity{
			Id:          e.ID,
			Name:        e.Name,
			Collection:  e.Collection,
			Confidence:  e.Confidence,
			SourceCount: int32(e.SourceCount),
		}
	}

	return &pb.EntityQueryResponse{
		Entities: entities,
		Total:    result.Total,
	}, nil
}

func (s *entityService) GetEntity(ctx context.Context, req *pb.GetEntityRequest) (*pb.GetEntityResponse, error) {
	result, err := s.client.GetEntity(ctx, &client.GetEntityParams{
		ID:               req.Id,
		IncludeRelations: req.IncludeRelations,
		RelationDepth:    int(req.RelationDepth),
	})
	if err != nil {
		return nil, err
	}

	resp := &pb.GetEntityResponse{
		Entity: &pb.Entity{
			Id:          result.Entity.ID,
			Name:        result.Entity.Name,
			Collection:  result.Entity.Collection,
			Confidence:  result.Entity.Confidence,
			SourceCount: int32(result.Entity.SourceCount),
		},
	}

	for _, r := range result.Outgoing {
		resp.Outgoing = append(resp.Outgoing, &pb.EntityRelation{
			SourceId:     r.SourceID,
			TargetId:     r.TargetID,
			RelationType: r.RelationType,
			Confidence:   r.Confidence,
		})
	}
	for _, r := range result.Incoming {
		resp.Incoming = append(resp.Incoming, &pb.EntityRelation{
			SourceId:     r.SourceID,
			TargetId:     r.TargetID,
			RelationType: r.RelationType,
			Confidence:   r.Confidence,
		})
	}

	return resp, nil
}

// --- Helpers ---

func filterOpToString(op pb.FilterOp) string {
	switch op {
	case pb.FilterOp_FILTER_OP_EQ:
		return "eq"
	case pb.FilterOp_FILTER_OP_NEQ:
		return "neq"
	case pb.FilterOp_FILTER_OP_GT:
		return "gt"
	case pb.FilterOp_FILTER_OP_GTE:
		return "gte"
	case pb.FilterOp_FILTER_OP_LT:
		return "lt"
	case pb.FilterOp_FILTER_OP_LTE:
		return "lte"
	case pb.FilterOp_FILTER_OP_IN:
		return "in"
	case pb.FilterOp_FILTER_OP_CONTAINS:
		return "contains"
	default:
		return "eq"
	}
}
