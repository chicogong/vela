package compile

import (
	"path/filepath"
	"sync"
	"testing"
)

func TestFileJobStorePersistenceAndSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.json")

	store1, err := NewFileJobStore(path)
	if err != nil {
		t.Fatalf("NewFileJobStore create: %v", err)
	}
	id1 := store1.Create("docs")
	store1.UpdateProgress(id1, "enriching", 5)
	store1.UpdateStatus(id1, JobCompleted, 10, 4, 3, true, "")

	// Reload from disk in a new store instance.
	store2, err := NewFileJobStore(path)
	if err != nil {
		t.Fatalf("NewFileJobStore reload: %v", err)
	}
	job, ok := store2.Get(id1)
	if !ok {
		t.Fatalf("expected persisted job %s to exist after reload", id1)
	}
	if job.Status != JobCompleted || job.Processed != 10 || job.Entities != 4 || job.Relations != 3 || !job.Enriched || job.EndedAt == nil {
		t.Fatalf("unexpected hydrated job: %+v", job)
	}

	// Next created job must preserve monotonic sequence without colliding with id1.
	id2 := store2.Create("docs")
	if id2 == id1 {
		t.Fatalf("expected unique sequence ID after reload, got duplicate %s", id2)
	}

	listed := store2.List("docs")
	if len(listed) != 2 {
		t.Fatalf("expected 2 jobs for collection docs, got %d", len(listed))
	}
}

func TestFileJobStoreConcurrentSafety(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent-jobs.json")
	store, err := NewFileJobStore(path)
	if err != nil {
		t.Fatalf("NewFileJobStore: %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			id := store.Create("col")
			store.UpdateProgress(id, "ingesting", 1)
			store.UpdateStatus(id, JobCompleted, 2, 1, 0, false, "")
			_, _ = store.Get(id)
			_ = store.List("col")
		}()
	}
	wg.Wait()

	if got := len(store.List("col")); got != 8 {
		t.Fatalf("expected 8 concurrent jobs, got %d", got)
	}
}
