package taskcmd

import (
	"fmt"
	"path/filepath"
	"sync"
	"testing"

	"github.com/mgantlett/nomos/substrate/src/nomos/core/storage"
	"github.com/mgantlett/nomos/substrate/src/nomos/modules/task"
)

func TestAutoAcquireChoreClaimWithRetry_ConcurrentSQLiteBurst(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "nomos.db")
	db, err := storage.OpenDB(dbPath)
	if err != nil {
		t.Fatalf("OpenDB: %v", err)
	}
	defer func() {
		if cErr := db.Close(); cErr != nil {
			t.Errorf("close db: %v", cErr)
		}
	}()

	const workers = 8
	var wg sync.WaitGroup
	keys := make(chan string, workers)
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			wdb, oErr := storage.OpenDB(dbPath)
			if oErr != nil {
				errs <- oErr
				return
			}
			defer func() {
				if cErr := wdb.Close(); cErr != nil {
					errs <- cErr
				}
			}()
			store := task.NewSQLiteTaskStore(wdb)
			rec := task.TaskRecord{
				Plane: "substrate", Project: "demo", SchemaType: task.SchemaType("substrate"),
				Title: fmt.Sprintf("Concurrent chore %d", idx), Description: "Burst test",
				Status: task.StatusTodo, Tier: task.Tier1, Priority: 50,
			}
			created, cErr := AutoAcquireChoreClaimWithRetry(store, "", rec, true)
			if cErr != nil {
				errs <- cErr
				return
			}
			keys <- created.Key
		}(i)
	}
	wg.Wait()
	close(keys)
	close(errs)

	for e := range errs {
		t.Fatalf("concurrent chore allocation failed: %v", e)
	}
	seen := make(map[string]bool)
	for k := range keys {
		seen[k] = true
	}
	if len(seen) != workers {
		t.Fatalf("expected %d distinct allocated keys, got %d (%v)", workers, len(seen), seen)
	}
}
