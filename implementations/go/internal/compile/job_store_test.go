package compile

import (
	"context"
	"testing"
)

func TestMemoryJobStoreCreate(t *testing.T) {
	store := NewMemoryJobStore()

	id := store.Create("my-collection")
	if id == "" {
		t.Fatal("expected non-empty job ID")
	}

	job, ok := store.Get(id)
	if !ok {
		t.Fatal("expected to find created job")
	}
	if job.Status != JobPending {
		t.Fatalf("expected pending status, got %s", job.Status)
	}
	if job.Collection != "my-collection" {
		t.Fatalf("expected collection 'my-collection', got %q", job.Collection)
	}
}

func TestMemoryJobStoreUpdateStatus(t *testing.T) {
	store := NewMemoryJobStore()
	id := store.Create("test")

	store.UpdateStatus(id, JobRunning, 0, 0, 0, false, "")

	job, _ := store.Get(id)
	if job.Status != JobRunning {
		t.Fatalf("expected running, got %s", job.Status)
	}

	store.UpdateStatus(id, JobCompleted, 10, 5, 3, true, "")

	job, _ = store.Get(id)
	if job.Status != JobCompleted {
		t.Fatalf("expected completed, got %s", job.Status)
	}
	if job.Processed != 10 {
		t.Fatalf("expected processed=10, got %d", job.Processed)
	}
	if job.Entities != 5 {
		t.Fatalf("expected entities=5, got %d", job.Entities)
	}
	if job.Relations != 3 {
		t.Fatalf("expected relations=3, got %d", job.Relations)
	}
	if !job.Enriched {
		t.Fatal("expected enriched=true")
	}
	if job.EndedAt == nil {
		t.Fatal("expected ended_at to be set for completed job")
	}
}

func TestMemoryJobStoreFailed(t *testing.T) {
	store := NewMemoryJobStore()
	id := store.Create("test")

	store.UpdateStatus(id, JobFailed, 0, 0, 0, false, "something went wrong")

	job, _ := store.Get(id)
	if job.Status != JobFailed {
		t.Fatalf("expected failed, got %s", job.Status)
	}
	if job.Error != "something went wrong" {
		t.Fatalf("expected error message, got %q", job.Error)
	}
	if job.EndedAt == nil {
		t.Fatal("expected ended_at to be set for failed job")
	}
}

func TestMemoryJobStoreGetNotFound(t *testing.T) {
	store := NewMemoryJobStore()

	_, ok := store.Get("nonexistent")
	if ok {
		t.Fatal("expected not found")
	}
}

func TestMemoryJobStoreList(t *testing.T) {
	store := NewMemoryJobStore()

	store.Create("col-a")
	store.Create("col-b")
	store.Create("col-a")

	// List all
	all := store.List("")
	if len(all) != 3 {
		t.Fatalf("expected 3 jobs, got %d", len(all))
	}

	// List by collection
	colA := store.List("col-a")
	if len(colA) != 2 {
		t.Fatalf("expected 2 jobs for col-a, got %d", len(colA))
	}

	colB := store.List("col-b")
	if len(colB) != 1 {
		t.Fatalf("expected 1 job for col-b, got %d", len(colB))
	}
}

func TestMemoryJobStoreUpdateNonexistent(t *testing.T) {
	store := NewMemoryJobStore()

	// Should not panic
	store.UpdateStatus("nonexistent", JobCompleted, 1, 0, 0, false, "")
}

func TestMemoryJobStoreUpdateProgress(t *testing.T) {
	store := NewMemoryJobStore()
	id := store.Create("progress-test")

	// Start running
	store.UpdateStatus(id, JobRunning, 0, 0, 0, false, "")

	// Update progress
	store.UpdateProgress(id, "reading", 0)
	job, _ := store.Get(id)
	if job.Progress != "reading" {
		t.Fatalf("expected progress 'reading', got %q", job.Progress)
	}

	store.UpdateProgress(id, "ingesting", 5)
	job, _ = store.Get(id)
	if job.Progress != "ingesting" {
		t.Fatalf("expected progress 'ingesting', got %q", job.Progress)
	}
	if job.Processed != 5 {
		t.Fatalf("expected processed=5, got %d", job.Processed)
	}

	store.UpdateProgress(id, "indexing", 10)
	job, _ = store.Get(id)
	if job.Progress != "indexing" {
		t.Fatalf("expected progress 'indexing', got %q", job.Progress)
	}
}

func TestMemoryJobStoreUpdateProgressNonexistent(t *testing.T) {
	store := NewMemoryJobStore()

	// Should not panic
	store.UpdateProgress("nonexistent", "testing", 0)
}

func TestCompilerProgressCallback(t *testing.T) {
	var progressCalls []string

	compiler := NewCompilerWithDeps(nil, Options{EnableEnrich: false}, &noopIndexer{}, &noopGraphUpdater{}, nil)
	compiler.SetProgressFunc(func(step string, processed int) {
		progressCalls = append(progressCalls, step)
	})

	_, err := compiler.Run(context.Background(), &PassInput{
		Documents:  []Document{{ID: "d1", Content: "test"}},
		Collection: "test",
		Options:    Options{EnableEnrich: false},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Should have received progress for: ingesting, indexing (no enrich)
	if len(progressCalls) < 2 {
		t.Fatalf("expected at least 2 progress calls, got %d: %v", len(progressCalls), progressCalls)
	}
	if progressCalls[0] != "ingesting" {
		t.Errorf("first progress = %q, want 'ingesting'", progressCalls[0])
	}
	if progressCalls[1] != "indexing" {
		t.Errorf("second progress = %q, want 'indexing'", progressCalls[1])
	}
}

// test helpers for Compiler tests

type noopIndexer struct{}

func (n *noopIndexer) Reindex(ctx context.Context, collection string, docs []Document, entities []Entity) (int, error) {
	return len(docs), nil
}

type noopGraphUpdater struct{}

func (n *noopGraphUpdater) AddEntities(ctx context.Context, entities []Entity) error {
	return nil
}

func (n *noopGraphUpdater) AddRelations(ctx context.Context, relations []Relation) error {
	return nil
}

func TestJobStoreConcurrentAccess(t *testing.T) {
	store := NewMemoryJobStore()

	// Simulate concurrent creates and updates
	done := make(chan bool)

	go func() {
		for i := 0; i < 100; i++ {
			id := store.Create("concurrent-test")
			store.UpdateStatus(id, JobRunning, 0, 0, 0, false, "")
			store.Get(id)
		}
		done <- true
	}()

	go func() {
		for i := 0; i < 100; i++ {
			id := store.Create("concurrent-test")
			store.UpdateStatus(id, JobCompleted, i, i, i, false, "")
			store.List("concurrent-test")
		}
		done <- true
	}()

	<-done
	<-done

	jobs := store.List("concurrent-test")
	if len(jobs) != 200 {
		t.Fatalf("expected 200 jobs, got %d", len(jobs))
	}
}
