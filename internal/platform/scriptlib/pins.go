package scriptlib

// What each library a script loads says beside its newest version (#3252):
// the version the script pins, the newest one saved, whether the script is
// behind, and the change summary of each version it has not taken. Nothing is
// moved: a pinned version is a choice, and being behind is never an error.

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/txn2/mcp-data-platform/internal/libraryuse"
	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// PinChange is one version of a library a script has not taken.
type PinChange struct {
	Version   int       `json:"version" example:"4"`
	Summary   string    `json:"summary" example:"Adds week_start(tz) for weeks that start on Monday."`
	Author    string    `json:"author" example:"priya@example.com"`
	CreatedAt time.Time `json:"created_at" example:"2026-12-10T14:30:00Z"`
}

// Pin is one library a script loads.
type Pin struct {
	// Name is the library as the load names it; a vendor library's holds its
	// API catalog, as "<catalog>/<name>".
	Name string `json:"name" example:"dates"`
	// Version is the version the script loads, and Latest the newest saved;
	// 0 when it is not known here (a vendor library, whose newest version the
	// portal reads for a caller who sees its catalog, or a library since
	// deleted).
	Version int  `json:"version" example:"3"`
	Latest  int  `json:"latest" example:"5"`
	Behind  bool `json:"behind"`
	// Changes are the versions after Version up to Latest, oldest first.
	Changes []PinChange `json:"changes"`
	// Vendor is a library an API catalog's vendor publishes (#2880).
	Vendor bool `json:"vendor,omitempty"`
}

// pinVersionsStmt is each named library's newest version and every saved
// version after the one the script pins: one row a library, with NULL
// version columns, when the script is not behind.
const pinVersionsStmt = `
	SELECT s.name, p.pinned, s.version, v.version, COALESCE(v.change_summary, ''), v.author, v.created_at
	  FROM unnest($1::text[], $2::int[]) AS p(name, pinned)
	  JOIN scripts s ON s.library AND s.name = p.name
	  LEFT JOIN script_versions v ON v.script_id = s.id AND v.version > p.pinned AND v.version <= s.version
	       AND v.status IN ('applied', 'superseded')
	 ORDER BY s.name, p.pinned, v.version`

// BehindOn is the condition, over a scripts row, that it loads the library
// whose name is bound at its placeholder at an older version than its newest:
// manage_script list's and the portal list's behind_on.
const BehindOn = `EXISTS (SELECT 1 FROM unnest(library_loads) l, scripts lib WHERE lib.library AND lib.name = $%d
	AND split_part(l, '@', 1) = lib.name AND split_part(l, '@', 2)::int < lib.version)`

// Pins reads loads, each "<name>@<version>" as a script's Loads holds them, in
// their order. A read that fails is logged and answers the pins alone.
func Pins(ctx context.Context, db *sql.DB, loads []string) []Pin {
	pins := make([]Pin, 0, len(loads))
	var names []string
	var pinned []int64
	for _, load := range loads {
		name, v, ok := strings.Cut(load, "@")
		n, err := strconv.Atoi(v)
		if !ok || err != nil {
			continue
		}
		p := Pin{Name: name, Version: n, Changes: []PinChange{}, Vendor: strings.Contains(name, "/")}
		pins = append(pins, p)
		if !p.Vendor {
			names, pinned = append(names, name), append(pinned, int64(n))
		}
	}
	if db == nil || len(names) == 0 {
		return pins
	}
	if err := fillPins(ctx, db, names, pinned, pins); err != nil {
		slog.WarnContext(ctx, "scripts: reading library versions failed", "error", logsan.SanitizeForLog(err.Error()))
	}
	return pins
}

// fillPins sets each platform library's newest version and the changes after
// its pin.
func fillPins(ctx context.Context, db *sql.DB, names []string, pinned []int64, pins []Pin) error {
	rows, err := db.QueryContext(ctx, pinVersionsStmt, pq.Array(names), pq.Array(pinned))
	if err != nil {
		return fmt.Errorf("reading library versions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	byName := map[string]*Pin{}
	for i := range pins {
		byName[pins[i].Name+"@"+strconv.Itoa(pins[i].Version)] = &pins[i]
	}
	for rows.Next() {
		var (
			name    string
			pin     int
			latest  int
			version sql.NullInt64
			summary string
			author  sql.NullString
			created sql.NullTime
		)
		if err := rows.Scan(&name, &pin, &latest, &version, &summary, &author, &created); err != nil {
			return fmt.Errorf("scanning a library version: %w", err)
		}
		p := byName[name+"@"+strconv.Itoa(pin)]
		if p == nil {
			continue
		}
		p.Latest, p.Behind = latest, p.Version < latest
		if version.Valid {
			p.Changes = append(p.Changes, PinChange{Version: int(version.Int64), Summary: summary, Author: author.String, CreatedAt: created.Time})
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("reading library versions: %w", err)
	}
	return nil
}

// PinSource is a store that reads a script's library versions itself.
type PinSource interface {
	LibraryPins(ctx context.Context, loads []string) []Pin
}

// PinsFor is loads read through store when it can, else the pins alone.
func PinsFor(ctx context.Context, store any, loads []string) []Pin {
	if s, ok := store.(PinSource); ok {
		return s.LibraryPins(ctx, loads)
	}
	return Pins(ctx, nil, loads)
}

// pinUsers is a store that lists the scripts loading a library.
type pinUsers interface {
	UsedBy(ctx context.Context, library string) ([]libraryuse.Use, error)
}

// PinScript is the script a get describes: its name, whether it is a library,
// and the library versions it loads.
type PinScript struct {
	Name    string
	Library bool
	Loads   []string
}

// PinFields adds to a script's get what its library loads say (libraries)
// and, for a library, the scripts that load it, each marked behind or not
// (used_by).
func PinFields(ctx context.Context, store any, sc PinScript, fields map[string]any) {
	fields["libraries"] = PinsFor(ctx, store, sc.Loads)
	u, ok := store.(pinUsers)
	if !sc.Library || !ok {
		return
	}
	used, err := u.UsedBy(ctx, sc.Name)
	if err != nil {
		slog.WarnContext(ctx, "scripts: listing a library's users failed", "error", logsan.SanitizeForLog(err.Error()))
		used = []libraryuse.Use{}
	}
	fields["used_by"] = used
}

// PinsForRefs is PinsFor over the library versions a validate report names.
func PinsForRefs(ctx context.Context, store any, refs []Ref) []Pin {
	loads := make([]string, 0, len(refs))
	for _, r := range refs {
		loads = append(loads, r.Name+"@"+strconv.Itoa(r.Version))
	}
	return PinsFor(ctx, store, loads)
}
