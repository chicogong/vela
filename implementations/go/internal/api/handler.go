package api

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/chicogong/vela/internal/client"
)

// Handler implements the Vela REST API.
// All endpoints delegate to the Client interface.
type Handler struct {
	client client.Client
	mux    *http.ServeMux
}

// NewHandler creates a REST API handler backed by the given client.
func NewHandler(c client.Client) *Handler {
	h := &Handler{
		client: c,
		mux:    http.NewServeMux(),
	}
	h.registerRoutes()
	return h
}

// ServeHTTP implements http.Handler.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) registerRoutes() {
	h.mux.HandleFunc("GET /v1/health", h.handleHealth)
	h.mux.HandleFunc("POST /v1/ingest", h.handleIngest)
	h.mux.HandleFunc("DELETE /v1/ingest", h.handleDelete)
	h.mux.HandleFunc("POST /v1/search", h.handleSearch)
	h.mux.HandleFunc("POST /v1/suggest", h.handleSuggest)
	h.mux.HandleFunc("POST /v1/compile", h.handleCompile)
	h.mux.HandleFunc("GET /v1/compile/", h.handleCompileStatus)
	h.mux.HandleFunc("GET /v1/entities/", h.handleGetEntity)
	h.mux.HandleFunc("POST /v1/entities/query", h.handleQueryEntities)
}

// ---- Health ----

func (h *Handler) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ---- Ingest ----

type ingestRequest struct {
	Collection string         `json:"collection"`
	Documents  []jsonDocument `json:"documents"`
	AutoEmbed  bool           `json:"auto_embed"`
	Upsert     bool           `json:"upsert"`
}

type jsonDocument struct {
	ID       string            `json:"id"`
	Content  string            `json:"content"`
	Source   string            `json:"source,omitempty"`
	Metadata map[string]string `json:"metadata,omitempty"`
}

func (h *Handler) handleIngest(w http.ResponseWriter, r *http.Request) {
	var req ingestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Collection == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "collection is required")
		return
	}
	if len(req.Documents) == 0 {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "documents is required")
		return
	}

	docs := make([]client.Document, len(req.Documents))
	for i, d := range req.Documents {
		if d.ID == "" || d.Content == "" {
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", fmt.Sprintf("document %d: id and content are required", i))
			return
		}
		docs[i] = client.Document{
			ID:       d.ID,
			Content:  d.Content,
			Source:   d.Source,
			Metadata: d.Metadata,
		}
	}

	upsert := req.Upsert // default false per JSON semantics; callers who want upsert should set it explicitly

	result, err := h.client.Store(r.Context(), &client.StoreParams{
		Collection: req.Collection,
		Documents:  docs,
		AutoEmbed:  req.AutoEmbed,
		Upsert:     upsert,
	})
	if err != nil {
		log.Printf("ingest error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ---- Search ----

type searchRequest struct {
	Query          string       `json:"query"`
	Collection     string       `json:"collection"`
	Mode           string       `json:"mode,omitempty"`
	TopK           int          `json:"top_k,omitempty"`
	ExpandEntities bool         `json:"expand_entities,omitempty"`
	RelationDepth  int          `json:"relation_depth,omitempty"`
	Filters        []jsonFilter `json:"filters,omitempty"`
}

type jsonFilter struct {
	Field string `json:"field"`
	Op    string `json:"op"`
	Value string `json:"value"`
}

func (h *Handler) handleSearch(w http.ResponseWriter, r *http.Request) {
	var req searchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Query == "" || req.Collection == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "query and collection are required")
		return
	}

	mode := req.Mode
	if mode == "" {
		mode = "hybrid"
	}

	// Convert filters
	filters := make([]client.Filter, len(req.Filters))
	for i, f := range req.Filters {
		filters[i] = client.Filter{Field: f.Field, Op: f.Op, Value: f.Value}
	}

	result, err := h.client.Find(r.Context(), &client.FindParams{
		Query:          req.Query,
		Collection:     req.Collection,
		Mode:           mode,
		TopK:           req.TopK,
		ExpandEntities: req.ExpandEntities,
		RelationDepth:  req.RelationDepth,
		Filters:        filters,
	})
	if err != nil {
		log.Printf("search error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ---- Compile ----

type compileRequest struct {
	Collection       string `json:"collection"`
	EnableEnrich     *bool  `json:"enable_enrich,omitempty"`
	ConflictStrategy string `json:"conflict_strategy,omitempty"`
}

func (h *Handler) handleCompile(w http.ResponseWriter, r *http.Request) {
	var req compileRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Collection == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "collection is required")
		return
	}

	enableEnrich := true
	if req.EnableEnrich != nil {
		enableEnrich = *req.EnableEnrich
	}

	conflictStrategy := req.ConflictStrategy
	if conflictStrategy == "" {
		conflictStrategy = "merge"
	}

	result, err := h.client.Compile(r.Context(), &client.CompileParams{
		Collection:       req.Collection,
		EnableEnrich:     enableEnrich,
		ConflictStrategy: conflictStrategy,
	})
	if err != nil {
		log.Printf("compile error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, result)
}

func (h *Handler) handleCompileStatus(w http.ResponseWriter, r *http.Request) {
	// Extract job_id from path: /v1/compile/{job_id}
	jobID := strings.TrimPrefix(r.URL.Path, "/v1/compile/")
	if jobID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "job_id is required")
		return
	}

	result, err := h.client.CompileStatus(r.Context(), &client.CompileStatusParams{
		JobID: jobID,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "JOB_NOT_FOUND", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ---- Entities ----

func (h *Handler) handleGetEntity(w http.ResponseWriter, r *http.Request) {
	// Extract entity ID from path: /v1/entities/{id}
	entityID := strings.TrimPrefix(r.URL.Path, "/v1/entities/")
	if entityID == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "entity id is required")
		return
	}

	depth := 2
	if d := r.URL.Query().Get("relation_depth"); d != "" {
		if v, err := strconv.Atoi(d); err == nil {
			depth = v
		}
		if depth > 5 {
			depth = 5
		}
	}

	result, err := h.client.GetEntity(r.Context(), &client.GetEntityParams{
		ID:               entityID,
		IncludeRelations: true,
		RelationDepth:    depth,
	})
	if err != nil {
		writeError(w, http.StatusNotFound, "ENTITY_NOT_FOUND", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

type queryEntitiesRequest struct {
	Collection     string  `json:"collection"`
	EntityType     string  `json:"type,omitempty"`
	MinConfidence  float64 `json:"min_confidence,omitempty"`
	MinSourceCount int     `json:"min_source_count,omitempty"`
	Limit          int     `json:"limit,omitempty"`
}

func (h *Handler) handleQueryEntities(w http.ResponseWriter, r *http.Request) {
	var req queryEntitiesRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Collection == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "collection is required")
		return
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 50
	}

	result, err := h.client.QueryEntities(r.Context(), &client.QueryEntitiesParams{
		Collection:     req.Collection,
		EntityType:     req.EntityType,
		MinConfidence:  req.MinConfidence,
		MinSourceCount: req.MinSourceCount,
		Limit:          limit,
	})
	if err != nil {
		log.Printf("query entities error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ---- Helpers ----

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Response already started; can't change status code.
		log.Printf("writeJSON encode error: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, code string, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]interface{}{
		"error": map[string]string{
			"code":    code,
			"message": message,
		},
	}); err != nil {
		log.Printf("writeError encode error: %v", err)
	}
}

// ---- Delete ----

type deleteRequest struct {
	Collection string       `json:"collection"`
	IDs        []string     `json:"ids,omitempty"`
	Filters    []jsonFilter `json:"filters,omitempty"`
}

func (h *Handler) handleDelete(w http.ResponseWriter, r *http.Request) {
	var req deleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Collection == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "collection is required")
		return
	}
	if len(req.IDs) == 0 && len(req.Filters) == 0 {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "ids or filters are required")
		return
	}

	filters := make([]client.Filter, len(req.Filters))
	for i, f := range req.Filters {
		filters[i] = client.Filter{Field: f.Field, Op: f.Op, Value: f.Value}
	}

	result, err := h.client.Delete(r.Context(), &client.DeleteParams{
		Collection: req.Collection,
		IDs:        req.IDs,
		Filters:    filters,
	})
	if err != nil {
		log.Printf("delete error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}

// ---- Suggest ----

type suggestRequest struct {
	Prefix     string `json:"prefix"`
	Collection string `json:"collection"`
	Limit      int    `json:"limit,omitempty"`
}

func (h *Handler) handleSuggest(w http.ResponseWriter, r *http.Request) {
	var req suggestRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", err.Error())
		return
	}

	if req.Prefix == "" {
		writeError(w, http.StatusBadRequest, "INVALID_REQUEST", "prefix is required")
		return
	}

	limit := req.Limit
	if limit <= 0 {
		limit = 10
	}

	result, err := h.client.Suggest(r.Context(), &client.SuggestParams{
		Prefix:     req.Prefix,
		Collection: req.Collection,
		Limit:      limit,
	})
	if err != nil {
		log.Printf("suggest error: %v", err)
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, result)
}
