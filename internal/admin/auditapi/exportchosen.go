package auditapi

import (
	"cmp"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/pkg/audit"
)

// Chosen are the events another list chose to save, the newest first.
type Chosen struct {
	IDs []string
	// More says that more match, and Oldest when the last of IDs was.
	More   bool
	Oldest time.Time
}

// Save answers with a file of the chosen events, as the export route does, and
// records who saved it with the filters of the address.
func Save(cfg Config) func(w http.ResponseWriter, r *http.Request, of Chosen) {
	h := &handler{cfg: cfg}
	return func(w http.ResponseWriter, r *http.Request, of Chosen) {
		format := cmp.Or(r.URL.Query().Get(paramFormat), formatCSV)
		if format != formatCSV && format != formatJSON {
			httpjson.WriteError(w, http.StatusBadRequest, "format is csv or json")
			return
		}
		file := &exportFile{w: w, format: format, ext: extent{saved: len(of.IDs), matching: len(of.IDs), capped: of.More, oldest: of.Oldest}}
		h.write(r, file, audit.QueryFilter{IDs: of.IDs, Limit: len(of.IDs)})
	}
}

// write fills the file with the events f matches and records the export.
func (h *handler) write(r *http.Request, file *exportFile, f audit.QueryFilter) {
	var err error
	if file.ext.saved > 0 {
		err = h.each(r.Context(), f, file.add)
	}
	if err == nil {
		err = file.finish()
	}
	h.recordExport(r, file, err)
	if err == nil {
		return
	}
	reqlog.Failed(r, "audit export: writing the file", err)
	if file.started {
		// The status is sent: ending the connection is what tells the reader
		// the file is not whole.
		panic(http.ErrAbortHandler)
	}
	httpjson.WriteError(file.w, http.StatusInternalServerError, "failed to export audit events")
}
