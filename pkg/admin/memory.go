package admin

import (
	"github.com/txn2/mcp-data-platform/internal/admin/memoryapi"
	"github.com/txn2/mcp-data-platform/internal/adminchange"
)

// MemoryLister reads memory records by filter for the admin memory list.
// Satisfied by memory.Store.
type MemoryLister = memoryapi.Lister

// MemoryChanger reads and changes one memory record. Satisfied by memory.Store.
type MemoryChanger = memoryapi.Changer

// registerMemoryRoutes mounts the admin memory list and the changes of one
// record, implemented in the memoryapi subpackage. Without a memory store the
// routes stay off.
func (h *Handler) registerMemoryRoutes() {
	memoryapi.Register(h.mux, memoryapi.Config{
		Records: h.deps.MemoryRecords, Changes: h.deps.MemoryChanges,
		Actor: requestAuthor, Trail: adminchange.Trail{Audit: h.deps.AuditLogger},
	})
}
