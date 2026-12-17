package worker

import (
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"time"

	"takt.now/takt/internal/model"
)

// Probe only reads the last completed hourly measurement. This is
// independent of the home disk and Docker's potentially separate disk.
var measuredStorage atomic.Pointer[model.WorkerStorage]

// Both worktrees/<repo>/<job> and cache/<repo>/<cache> are managed
// as whole directories. Keep their sizes during the existing hourly
// budget walk so reporting never needs a second walk of their files.
func (e *tidyEnv) measureProjects() {
	e.sizes = make(map[string]uint64)
	for _, kind := range []string{"worktrees", "cache"} {
		dir := filepath.Join(e.root, kind)
		repos, _ := os.ReadDir(dir)
		for _, repo := range repos {
			if !repo.IsDir() {
				continue
			}
			base := filepath.Join(dir, repo.Name())
			entries, _ := os.ReadDir(base)
			for _, entry := range entries {
				path := filepath.Join(base, entry.Name())
				n := dirBytes(path)
				e.cacheDisk.takt += n
				if entry.IsDir() {
					e.sizes[path] = n
				}
			}
		}
	}
}

// storage reports only paths left after cleanup. Candidate sizes are
// estimates: shared blocks and locks can reduce actual space freed.
func (e tidyEnv) storage(ctx context.Context) *model.WorkerStorage {
	if e.sizes == nil {
		return nil
	}
	e.preview = true
	e.now = time.Now()
	eligible := make(map[string]bool)
	for _, it := range append(e.checkoutItems(ctx), e.cacheItems(ctx)...) {
		if it.path != "" {
			eligible[it.path] = true
		}
	}
	s := &model.WorkerStorage{At: e.now, RegistryBytes: dirBytes(filepath.Join(e.root, "registry"))}
	for path, n := range e.sizes {
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			continue
		}
		if eligible[path] {
			s.ReclaimableBytes += n
		} else {
			s.ProtectedBytes += n
		}
	}
	free, _, ok := e.cacheDisk.stat()
	if !ok || ctx.Err() != nil {
		return nil
	}
	s.FreeBytes = free
	return s
}
