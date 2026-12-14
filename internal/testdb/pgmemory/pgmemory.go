//go:build integration

// Package pgmemory keeps a test's own PostgreSQL container in memory, so a run
// leaves no volume behind and does not depend on the Docker host's disk.
package pgmemory

import (
	"os"

	"github.com/testcontainers/testcontainers-go"
)

// Data keeps the container's data directory in memory. A CI runner, which is
// thrown away with its disk, keeps it on disk (PG_IN_MEMORY in the Makefile).
func Data() testcontainers.CustomizeRequestOption {
	if os.Getenv("CI") != "" {
		return func(*testcontainers.GenericContainerRequest) error { return nil }
	}
	return testcontainers.WithTmpfs(map[string]string{"/var/lib/postgresql/data": "rw"})
}
