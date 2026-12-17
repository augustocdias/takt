package model

import "time"

// WorkerStorage estimates space in worker-managed checkout and project
// cache directories. The coordinator registry has a separate policy.
// No paths, project IDs or user files leave the worker.
type WorkerStorage struct {
	At               time.Time `json:"at"`
	FreeBytes        uint64    `json:"free_bytes"`
	ReclaimableBytes uint64    `json:"reclaimable_bytes"`
	ProtectedBytes   uint64    `json:"protected_bytes"`
	RegistryBytes    uint64    `json:"registry_bytes"`
}
