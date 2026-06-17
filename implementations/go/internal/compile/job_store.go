package compile

import (
	"fmt"
	"sync"
	"time"
)

// JobStatus represents the status of a compile job.
type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobCompleted JobStatus = "completed"
	JobFailed    JobStatus = "failed"
)

// CompileJob tracks the state of an asynchronous compilation run.
type CompileJob struct {
	ID         string     `json:"id"`
	Collection string     `json:"collection"`
	Status     JobStatus  `json:"status"`
	Progress   string     `json:"progress,omitempty"` // current step: "reading", "ingesting", "enriching", "indexing", "completed"
	Processed  int        `json:"processed"`
	Total      int        `json:"total"` // total documents to process
	Entities   int        `json:"entities"`
	Relations  int        `json:"relations"`
	Enriched   bool       `json:"enriched"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// JobStore stores compile job states.
type JobStore interface {
	// Create creates a new job and returns its ID.
	Create(collection string) string
	// Get retrieves a job by ID.
	Get(id string) (*CompileJob, bool)
	// UpdateStatus updates the job status and related fields.
	UpdateStatus(id string, status JobStatus, processed, entities, relations int, enriched bool, errMsg string)
	// UpdateProgress updates the progress description for a running job.
	UpdateProgress(id string, progress string, processed int)
	// List returns all jobs, optionally filtered by collection.
	List(collection string) []*CompileJob
}

// MemoryJobStore is an in-memory implementation of JobStore.
type MemoryJobStore struct {
	mu   sync.RWMutex
	jobs map[string]*CompileJob
	seq  int
}

// NewMemoryJobStore creates a new in-memory job store.
func NewMemoryJobStore() *MemoryJobStore {
	return &MemoryJobStore{
		jobs: make(map[string]*CompileJob),
	}
}

func (s *MemoryJobStore) Create(collection string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	id := fmt.Sprintf("compile-%s-%d", collection, s.seq)
	s.jobs[id] = &CompileJob{
		ID:         id,
		Collection: collection,
		Status:     JobPending,
		StartedAt:  time.Now(),
	}
	return id
}

func (s *MemoryJobStore) Get(id string) (*CompileJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	// Return a copy to prevent data races.
	copy := *job
	return &copy, true
}

func (s *MemoryJobStore) UpdateStatus(id string, status JobStatus, processed, entities, relations int, enriched bool, errMsg string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[id]
	if !ok {
		return
	}

	job.Status = status
	job.Processed = processed
	job.Entities = entities
	job.Relations = relations
	job.Enriched = enriched
	if errMsg != "" {
		job.Error = errMsg
	}
	if status == JobCompleted || status == JobFailed {
		now := time.Now()
		job.EndedAt = &now
	}
}

func (s *MemoryJobStore) UpdateProgress(id string, progress string, processed int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[id]
	if !ok {
		return
	}

	job.Progress = progress
	job.Processed = processed
}

func (s *MemoryJobStore) List(collection string) []*CompileJob {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*CompileJob
	for _, job := range s.jobs {
		if collection == "" || job.Collection == collection {
			copy := *job
			result = append(result, &copy)
		}
	}
	return result
}
