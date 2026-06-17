package client

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/chicogong/vela/internal/adapter"
	"github.com/chicogong/vela/internal/adapter/elasticsearch"
	"github.com/chicogong/vela/internal/adapter/memory"
	"github.com/chicogong/vela/internal/compile"
	"github.com/chicogong/vela/internal/config"
	"github.com/chicogong/vela/internal/embedding"
	"github.com/chicogong/vela/internal/entity"
	"github.com/chicogong/vela/internal/llm"
	"github.com/chicogong/vela/internal/search"
)

// LocalClient calls engine/adapter/graph in-process.
// No network, no server required. Zero-config experience.
type LocalClient struct {
	engine    *search.Engine
	adapter   adapter.Adapter
	graph     *entity.Graph
	store     *entity.SQLiteStore // nil when EntityGraph.Persist = false
	embedder  embedding.Embedder
	llmClient compile.LLMClient
	jobStore  *compile.MemoryJobStore
	cfg       *config.Config
}

// NewLocalClient creates a LocalClient from config.
// Wires up adapter, embedding, reranker, and LLM based on config.
func NewLocalClient(cfg *config.Config) *LocalClient {
	// 1. Create adapter
	var a adapter.Adapter
	switch cfg.Storage.Type {
	case "elasticsearch":
		a = elasticsearch.New(elasticsearch.Config{
			Addresses:    cfg.Storage.Elasticsearch.Addresses,
			Username:     cfg.Storage.Elasticsearch.Username,
			Password:     cfg.Storage.Elasticsearch.Password,
			IndexPrefix:  cfg.Storage.Elasticsearch.IndexPrefix,
			EmbeddingDim: cfg.Embedding.Dimension,
		})
	default:
		// Fallback to memory for local mode.
		a = memory.New()
	}

	// 2. Create embedder
	var emb embedding.Embedder
	if cfg.Embedding.Enabled && cfg.Embedding.APIKey != "" {
		emb = embedding.NewOpenAIEmbedder(embedding.OpenAIConfig{
			BaseURL:   cfg.Embedding.BaseURL,
			APIKey:    cfg.Embedding.APIKey,
			Model:     cfg.Embedding.Model,
			Dimension: cfg.Embedding.Dimension,
		})
	} else {
		// Use HashEmbedder as the default local embedder.
		// It produces deterministic, non-zero vectors from text content,
		// enabling kNN/hybrid search without any external API.
		emb = embedding.NewHashEmbedder(cfg.Embedding.Dimension)
	}

	// 3. Create reranker
	var reranker search.Reranker
	switch cfg.Search.RerankerType {
	case "cross_encoder":
		reranker = search.NewCrossEncoderReranker(search.RerankerConfig{
			Endpoint: cfg.Search.RerankerEndpoint,
			APIKey:   cfg.Search.RerankerAPIKey,
			Model:    cfg.Search.RerankerModel,
		})
	case "tei":
		reranker = search.NewTEIReranker(cfg.Search.RerankerEndpoint)
	case "jina":
		reranker = search.NewJinaReranker(cfg.Search.RerankerAPIKey)
	default:
		reranker = &search.NoopReranker{}
	}

	// 4. Create engine with reranker
	engine := search.NewHybridEngine(reranker)

	// 4b. Create entity graph — hydrate from SQLite if persistence enabled
	var graph *entity.Graph
	var store *entity.SQLiteStore
	if cfg.EntityGraph.Persist && cfg.EntityGraph.SQLitePath != "" {
		var err error
		store, err = entity.NewSQLiteStore(cfg.EntityGraph.SQLitePath)
		if err != nil {
			fmt.Printf("vela: sqlite store init failed (%v), falling back to in-memory graph\n", err)
			graph = entity.NewGraph()
			store = nil
		} else {
			graph, err = store.HydrateGraph()
			if err != nil {
				fmt.Printf("vela: sqlite hydrate failed (%v), starting with empty graph\n", err)
				graph = entity.NewGraph()
			}
		}
	} else {
		graph = entity.NewGraph()
	}

	// 5. Create LLM client (for Enrich pass)
	var llmClient compile.LLMClient
	if cfg.LLM.APIKey != "" || cfg.LLM.BaseURL != "" {
		openAIClient := llm.NewOpenAIClient(llm.OpenAIConfig{
			BaseURL: cfg.LLM.BaseURL,
			APIKey:  cfg.LLM.APIKey,
			Model:   cfg.LLM.Model,
		})
		llmClient = llm.NewCompileLLMClient(openAIClient)
	}

	return &LocalClient{
		engine:    engine,
		adapter:   a,
		graph:     graph,
		store:     store,
		embedder:  emb,
		llmClient: llmClient,
		jobStore:  compile.NewMemoryJobStore(),
		cfg:       cfg,
	}
}

// Close releases resources held by the client.
func (c *LocalClient) Close() error {
	var err error
	if c.store != nil {
		if e := c.store.Close(); e != nil {
			err = e
		}
	}
	if e := c.adapter.Close(); e != nil && err == nil {
		err = e
	}
	return err
}

func (c *LocalClient) Store(ctx context.Context, p *StoreParams) (*StoreResult, error) {
	docs := make([]adapter.Document, len(p.Documents))
	for i, d := range p.Documents {
		docs[i] = adapter.Document{
			ID:       d.ID,
			Content:  d.Content,
			Source:   d.Source,
			Metadata: d.Metadata,
		}

		// Auto-embed if enabled and document has no embedding
		if c.cfg.Embedding.Enabled && len(docs[i].Embedding) == 0 {
			vec, err := c.embedder.Embed(ctx, d.Content)
			if err != nil {
				// Log warning but continue — search will fall back to BM25
				fmt.Printf("vela: embed failed for doc %s: %v\n", d.ID, err)
			} else {
				docs[i].Embedding = vec
			}
		}
	}

	resp, err := c.adapter.Ingest(ctx, &adapter.IngestRequest{
		Collection: p.Collection,
		Documents:  docs,
		AutoEmbed:  p.AutoEmbed,
		Upsert:     p.Upsert,
	})
	if err != nil {
		return nil, err
	}

	return &StoreResult{
		Ingested: resp.Ingested,
		IDs:      resp.IDs,
	}, nil
}

func (c *LocalClient) Find(ctx context.Context, p *FindParams) (*FindResult, error) {
	mode := p.Mode
	if mode == "" {
		mode = "hybrid"
	}
	topK := p.TopK
	if topK <= 0 {
		topK = 10
	}

	searchReq := &adapter.SearchRequest{
		Query:      p.Query,
		Collection: p.Collection,
		Mode:       mode,
		TopK:       topK,
		Filters:    convertFilters(p.Filters),
	}

	// Generate query embedding for kNN/hybrid search
	if (mode == "knn" || mode == "hybrid") && c.cfg.Embedding.Enabled {
		vec, err := c.embedder.Embed(ctx, p.Query)
		if err != nil {
			fmt.Printf("vela: query embed failed: %v\n", err)
		} else {
			searchReq.QueryEmbedding = vec
		}
	}

	resp, err := c.engine.Search(ctx, c.adapter, searchReq)
	if err != nil {
		return nil, err
	}

	result := &FindResult{
		Total: resp.Total,
	}

	for _, doc := range resp.Results {
		result.Results = append(result.Results, ScoredDoc{
			ID:       doc.ID,
			Content:  doc.Content,
			Score:    doc.Score,
			Metadata: doc.Metadata,
			Source:   doc.Source,
		})
	}

	// Expand related entities if requested.
	if p.ExpandEntities && c.graph != nil {
		depth := p.RelationDepth
		if depth <= 0 {
			depth = 2
		}
		if depth > 5 {
			depth = 5
		}
		for _, doc := range resp.Results {
			if _, ok := c.graph.GetEntity(doc.ID); ok {
				neighbors := c.graph.Neighbors(doc.ID, depth)
				for _, n := range neighbors {
					result.RelatedEntities = append(result.RelatedEntities, n.Name)
				}
			}
		}
	}

	return result, nil
}

func (c *LocalClient) Compile(ctx context.Context, p *CompileParams) (*CompileResult, error) {
	enableEnrich := p.EnableEnrich
	conflictStrategy := p.ConflictStrategy
	if conflictStrategy == "" {
		conflictStrategy = "merge"
	}

	opts := compile.DefaultOptions()
	opts.EnableEnrich = enableEnrich
	opts.ConflictStrategy = strings.ToLower(conflictStrategy)

	// Chunk config: use params if specified, otherwise keep defaults from DefaultOptions
	if p.ChunkSize > 0 {
		opts.ChunkSize = p.ChunkSize
	}
	if p.ChunkOverlap > 0 {
		opts.ChunkOverlap = p.ChunkOverlap
	}

	// Create job in the store
	jobID := c.jobStore.Create(p.Collection)

	// Capture everything needed for the goroutine
	adapter := c.adapter
	embedder := c.embedder
	llmForCompile := c.llmClient
	graphUpdater := &localGraphUpdater{graph: c.graph, store: c.store}
	jobStore := c.jobStore

	// Use a detached context so the goroutine survives request cancellation.
	// The compile job may outlive the originating HTTP request; using the
	// request ctx would cause adapter/LLM calls to fail with context.Canceled.
	// Add a 30-minute timeout to prevent goroutine leaks from hung LLM/API calls.
	compileCtx, compileCancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Minute)

	// Copy params to avoid closure capturing a pointer that callers might modify.
	collection := p.Collection
	enableEnrichCopy := enableEnrich
	optsCopy := opts

	// Run compilation asynchronously
	go func() {
		defer compileCancel()
		jobStore.UpdateStatus(jobID, compile.JobRunning, 0, 0, 0, false, "")
		jobStore.UpdateProgress(jobID, "reading", 0)

		// 1. Read documents from adapter for the target collection
		docs, err := adapter.ListDocuments(compileCtx, collection, 0)
		if err != nil {
			jobStore.UpdateStatus(jobID, compile.JobFailed, 0, 0, 0, false, fmt.Sprintf("read documents: %v", err))
			return
		}

		// Update total count
		if job, ok := jobStore.Get(jobID); ok {
			jobStore.UpdateProgress(jobID, "reading", job.Processed)
			_ = job
		}

		// Convert adapter documents to compile documents
		compileDocs := make([]compile.Document, len(docs))
		for i, d := range docs {
			compileDocs[i] = compile.Document{
				ID:       d.ID,
				Content:  d.Content,
				Source:   d.Source,
				Metadata: d.Metadata,
			}
		}

		// 2. Create compiler with injected dependencies
		indexer := &localIndexer{
			adapter:  adapter,
			embedder: embedder,
		}

		compiler := compile.NewCompilerWithDeps(llmForCompile, optsCopy, indexer, graphUpdater, embedder)

		// 3. Run compilation pipeline with actual documents
		jobStore.UpdateProgress(jobID, "compiling", 0)

		// Set up progress callback to update job store
		compiler.SetProgressFunc(func(step string, processed int) {
			jobStore.UpdateProgress(jobID, step, processed)
		})

		output, err := compiler.Run(compileCtx, &compile.PassInput{
			Documents:  compileDocs,
			Collection: collection,
			Options:    optsCopy,
		})
		if err != nil {
			jobStore.UpdateStatus(jobID, compile.JobFailed, 0, 0, 0, false, err.Error())
			return
		}

		jobStore.UpdateStatus(jobID, compile.JobCompleted, output.Processed, len(output.Entities), len(output.Relations), enableEnrichCopy, "")
	}()

	return &CompileResult{
		JobID: jobID,
	}, nil
}

func (c *LocalClient) CompileStatus(_ context.Context, p *CompileStatusParams) (*CompileStatusResult, error) {
	job, ok := c.jobStore.Get(p.JobID)
	if !ok {
		return nil, fmt.Errorf("compile job not found: %s", p.JobID)
	}

	return &CompileStatusResult{
		JobID:      job.ID,
		Collection: job.Collection,
		Status:     string(job.Status),
		Progress:   job.Progress,
		Processed:  job.Processed,
		Total:      job.Total,
		Entities:   job.Entities,
		Relations:  job.Relations,
		Enriched:   job.Enriched,
		Error:      job.Error,
	}, nil
}

func (c *LocalClient) ListCompileJobs(_ context.Context, p *ListCompileJobsParams) ([]CompileStatusResult, error) {
	jobs := c.jobStore.List(p.Collection)
	results := make([]CompileStatusResult, len(jobs))
	for i, job := range jobs {
		results[i] = CompileStatusResult{
			JobID:      job.ID,
			Collection: job.Collection,
			Status:     string(job.Status),
			Progress:   job.Progress,
			Processed:  job.Processed,
			Total:      job.Total,
			Entities:   job.Entities,
			Relations:  job.Relations,
			Enriched:   job.Enriched,
			Error:      job.Error,
		}
	}
	return results, nil
}

func (c *LocalClient) GetEntity(ctx context.Context, p *GetEntityParams) (*GetEntityResult, error) {
	e, ok := c.graph.GetEntity(p.ID)
	if !ok {
		return nil, fmt.Errorf("entity not found: %s", p.ID)
	}

	result := &GetEntityResult{
		Entity: EntityInfo{
			ID:          e.ID,
			Name:        e.Name,
			Type:        e.Type,
			Confidence:  e.Confidence,
			SourceCount: e.SourceCount,
			Collection:  e.Collection,
		},
	}

	if p.IncludeRelations {
		for _, r := range c.graph.GetOutgoing(p.ID) {
			result.Outgoing = append(result.Outgoing, RelationInfo{
				SourceID:     r.SourceID,
				TargetID:     r.TargetID,
				RelationType: r.RelationType,
				Confidence:   r.Confidence,
			})
		}
		for _, r := range c.graph.GetIncoming(p.ID) {
			result.Incoming = append(result.Incoming, RelationInfo{
				SourceID:     r.SourceID,
				TargetID:     r.TargetID,
				RelationType: r.RelationType,
				Confidence:   r.Confidence,
			})
		}

		depth := p.RelationDepth
		if depth <= 0 {
			depth = 2
		}
		neighbors := c.graph.Neighbors(p.ID, depth)
		for _, n := range neighbors {
			result.RelatedEntities = append(result.RelatedEntities, EntityInfo{
				ID:          n.ID,
				Name:        n.Name,
				Type:        n.Type,
				Confidence:  n.Confidence,
				SourceCount: n.SourceCount,
				Collection:  n.Collection,
			})
		}
	}

	return result, nil
}

func (c *LocalClient) QueryEntities(ctx context.Context, p *QueryEntitiesParams) (*QueryEntitiesResult, error) {
	entities := c.graph.QueryEntities(p.Collection, p.EntityType, p.MinConfidence, p.MinSourceCount, p.Limit)

	result := &QueryEntitiesResult{
		Total: int64(len(entities)),
	}

	for _, e := range entities {
		result.Entities = append(result.Entities, EntityInfo{
			ID:          e.ID,
			Name:        e.Name,
			Type:        e.Type,
			Confidence:  e.Confidence,
			SourceCount: e.SourceCount,
			Collection:  e.Collection,
		})
	}

	return result, nil
}

func (c *LocalClient) Delete(ctx context.Context, p *DeleteParams) (*DeleteResult, error) {
	resp, err := c.adapter.Delete(ctx, &adapter.DeleteRequest{
		Collection: p.Collection,
		IDs:        p.IDs,
		Filters:    convertFilters(p.Filters),
	})
	if err != nil {
		return nil, err
	}
	return &DeleteResult{Deleted: resp.Deleted}, nil
}

func (c *LocalClient) Suggest(ctx context.Context, p *SuggestParams) (*SuggestResult, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 10
	}

	// Use BM25 search as the suggestion backend — search by prefix,
	// return top matching document terms as suggestions.
	resp, err := c.engine.Search(ctx, c.adapter, &adapter.SearchRequest{
		Query:      p.Prefix,
		Collection: p.Collection,
		Mode:       "bm25",
		TopK:       limit,
	})
	if err != nil {
		return nil, err
	}

	// Extract unique high-scoring terms from results.
	seen := make(map[string]bool)
	var suggestions []Suggestion
	for _, doc := range resp.Results {
		// Use the document content as a phrase suggestion.
		text := doc.Content
		if len(text) > 200 {
			text = text[:200]
		}
		if !seen[text] {
			seen[text] = true
			suggestions = append(suggestions, Suggestion{
				Text:  text,
				Score: doc.Score,
				Type:  "phrase",
			})
		}
		if len(suggestions) >= limit {
			break
		}
	}

	return &SuggestResult{Suggestions: suggestions}, nil
}

// convertFilters converts client.Filter to adapter.Filter.
func convertFilters(filters []Filter) []adapter.Filter {
	if len(filters) == 0 {
		return nil
	}
	result := make([]adapter.Filter, len(filters))
	for i, f := range filters {
		result[i] = adapter.Filter{Field: f.Field, Op: f.Op, Value: f.Value}
	}
	return result
}

// Ensure LocalClient implements Client interface.
var _ Client = (*LocalClient)(nil)

// localIndexer implements compile.Indexer — reindexes documents with entity metadata.
type localIndexer struct {
	adapter  adapter.Adapter
	embedder embedding.Embedder
}

func (li *localIndexer) Reindex(ctx context.Context, collection string, docs []compile.Document, entities []compile.Entity) (int, error) {
	// Build entity lookup: doc ID → entity names mentioned
	entityByDoc := make(map[string][]string)
	for _, e := range entities {
		for _, sid := range e.SourceIDs {
			entityByDoc[sid] = append(entityByDoc[sid], e.Name)
		}
	}

	// Re-ingest documents with enriched metadata
	adocs := make([]adapter.Document, len(docs))
	for i, d := range docs {
		metadata := d.Metadata
		if metadata == nil {
			metadata = make(map[string]string)
		}
		// Add entity references to metadata
		if names, ok := entityByDoc[d.ID]; ok {
			metadata["_compiled_entities"] = strings.Join(names, ",")
		}
		metadata["_compiled"] = "true"

		adocs[i] = adapter.Document{
			ID:       d.ID,
			Content:  d.Content,
			Source:   d.Source,
			Metadata: metadata,
		}

		// Re-embed if we have an embedder
		if li.embedder != nil {
			vec, err := li.embedder.Embed(ctx, d.Content)
			if err == nil {
				adocs[i].Embedding = vec
			}
		}
	}

	resp, err := li.adapter.Ingest(ctx, &adapter.IngestRequest{
		Collection: collection,
		Documents:  adocs,
		Upsert:     true,
	})
	if err != nil {
		return 0, err
	}
	return resp.Ingested, nil
}

// localGraphUpdater implements compile.GraphUpdater — adds entities/relations to the in-memory graph.
// When store is non-nil, also persists to SQLite for crash recovery.
type localGraphUpdater struct {
	graph *entity.Graph
	store *entity.SQLiteStore // nil when persistence is disabled
}

func (u *localGraphUpdater) AddEntities(_ context.Context, entities []compile.Entity) error {
	for _, e := range entities {
		ent := &entity.Entity{
			ID:          e.ID,
			Name:        e.Name,
			Type:        e.Type,
			Confidence:  e.Confidence,
			SourceCount: e.SourceCount,
			Collection:  e.Collection,
			Aliases:     e.Aliases,
		}
		u.graph.AddEntity(ent)
		if u.store != nil {
			if err := u.store.SaveEntity(ent); err != nil {
				fmt.Printf("vela: sqlite save entity %s failed: %v\n", e.ID, err)
			}
		}
	}
	return nil
}

func (u *localGraphUpdater) AddRelations(_ context.Context, relations []compile.Relation) error {
	for _, r := range relations {
		rel := &entity.Relation{
			SourceID:     r.SourceID,
			TargetID:     r.TargetID,
			RelationType: r.RelationType,
			Confidence:   r.Confidence,
			Source:       r.DocID,
		}
		u.graph.AddRelation(rel)
		if u.store != nil {
			if err := u.store.SaveRelation(rel); err != nil {
				fmt.Printf("vela: sqlite save relation %s→%s failed: %v\n", r.SourceID, r.TargetID, err)
			}
		}
	}
	return nil
}
