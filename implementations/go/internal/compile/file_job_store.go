package compile

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type persistedJobState struct {
	Seq  int                    `json:"seq"`
	Jobs map[string]*CompileJob `json:"jobs"`
}

// FileJobStore is a JSON file-backed persistent implementation of JobStore.
// Writes are atomic (temp file + rename) and safe for concurrent access.
type FileJobStore struct {
	mu   sync.RWMutex
	path string
	jobs map[string]*CompileJob
	seq  int
}

// NewFileJobStore creates or hydrates a persistent FileJobStore at path.
func NewFileJobStore(path string) (*FileJobStore, error) {
	if strings.TrimSpace(path) == "" {
		return nil, fmt.Errorf("file job store path is required")
	}
	s := &FileJobStore{
		path: path,
		jobs: make(map[string]*CompileJob),
	}
	if err := s.load(); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	return s, nil
}

func (s *FileJobStore) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil
	}
	var state persistedJobState
	if err := json.Unmarshal(data, &state); err != nil {
		return fmt.Errorf("parse job store %s: %w", s.path, err)
	}
	if state.Jobs != nil {
		s.jobs = state.Jobs
	}
	s.seq = state.Seq
	return nil
}

func (s *FileJobStore) persistLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0755); err != nil {
		return fmt.Errorf("create job store dir: %w", err)
	}
	state := persistedJobState{
		Seq:  s.seq,
		Jobs: s.jobs,
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal job store: %w", err)
	}
	tmpPath := fmt.Sprintf("%s.tmp.%d.%d", s.path, os.Getpid(), time.Now().UnixNano())
	if err := os.WriteFile(tmpPath, data, 0644); err != nil {
		return fmt.Errorf("write temp job store: %w", err)
	}
	if err := os.Rename(tmpPath, s.path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("commit job store: %w", err)
	}
	return nil
}

func (s *FileJobStore) Create(collection string) string {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	id := fmt.Sprintf("compile-%s-%d", collection, s.seq)
	s.jobs[id] = &CompileJob{
		ID:         id,
		Collection: collection,
		Status:     JobPending,
		StartedAt:  time.Now().UTC(),
	}
	_ = s.persistLocked()
	return id
}

func (s *FileJobStore) Get(id string) (*CompileJob, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	job, ok := s.jobs[id]
	if !ok {
		return nil, false
	}
	return cloneJob(job), true
}

func (s *FileJobStore) UpdateStatus(id string, status JobStatus, processed, entities, relations int, enriched bool, errMsg string) {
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
		now := time.Now().UTC()
		job.EndedAt = &now
	}
	_ = s.persistLocked()
}

func (s *FileJobStore) UpdateProgress(id string, progress string, processed int) {
	s.mu.Lock()
	defer s.mu.Unlock()

	job, ok := s.jobs[id]
	if !ok {
		return
	}
	job.Progress = progress
	job.Processed = processed
	_ = s.persistLocked()
}

func (s *FileJobStore) List(collection string) []*CompileJob {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var result []*CompileJob
	for _, job := range s.jobs {
		if collection == "" || job.Collection == collection {
			result = append(result, cloneJob(job))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if !result[i].StartedAt.Equal(result[j].StartedAt) {
			return result[i].StartedAt.After(result[j].StartedAt)
		}
		return result[i].ID > result[j].ID
	})
	return result
}

func cloneJob(job *CompileJob) *CompileJob {
	cp := *job
	if job.EndedAt != nil {
		ended := *job.EndedAt
		cp.EndedAt = &ended
	}
	return &cp
}

var _ JobStore = (*FileJobStore)(nil)
