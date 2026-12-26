package whspool

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
)

// restExt names what was cut off a spool file: it is not read again, and is
// there for a person to look at until restKept has passed.
const (
	restExt  = ".damaged"
	restKept = 7 * 24 * time.Hour
)

// recordStart is how the JSON of every record begins.
const recordStart = `{"hash":`

// cut takes rest, which follows the last whole record of seg, off its file. It
// is kept beside the file, and logged: as events that are lost when whole
// records follow the damage, and otherwise as the end of a file that a stopped
// process leaves. A rest that cannot be kept stays in the file, which left
// says; the next start tries again.
func cut(seg Segment, rest []byte) (left bool, err error) {
	kept := strings.TrimSuffix(seg.path, fileExt) + restExt
	log := slog.With("source", logsan.SanitizeForLog(seg.Source), "file", logsan.SanitizeForLog(filepath.Base(seg.path)),
		"cut_bytes", len(rest), "events_kept", seg.Events, "cut_part", logsan.SanitizeForLog(filepath.Base(kept)))
	if lost := eventsIn(rest); lost > 0 {
		log.Error("whspool: a file is damaged and events in it are lost", "events_lost_at_least", lost)
	} else {
		log.Warn("whspool: a file does not end in a whole record; a process that was stopped while it wrote leaves this, and its sender got no answer and sends again")
	}
	if err := keep(filepath.Dir(kept), filepath.Base(kept), rest); err != nil {
		log.Error("whspool: the cut part could not be kept, so it stays in the file", "error", logsan.SanitizeForLog(err.Error()))
		return true, nil
	}
	if err := os.Truncate(seg.path, seg.Bytes); err != nil {
		return true, fmt.Errorf("whspool: cutting the end of %s: %w", seg.path, err)
	}
	return false, nil
}

// keep writes rest to the file name of dir, and to no file outside it.
func keep(dir, name string, rest []byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("whspool: opening %s: %w", dir, err)
	}
	defer func() { _ = root.Close() }()
	if err := root.WriteFile(name, rest, fileMode); err != nil {
		return fmt.Errorf("whspool: writing %s: %w", name, err)
	}
	return nil
}

// eventsIn counts the events of the whole records that lie anywhere in rest.
func eventsIn(rest []byte) int {
	events := 0
	for off := 0; ; {
		at := bytes.Index(rest[off:], []byte(recordStart))
		if at < 0 {
			return events
		}
		start := off + at - headerBytes
		off += at + len(recordStart)
		if start < 0 {
			continue
		}
		payload, next, ok := nextRecord(rest, start)
		var rec Record
		if ok && json.Unmarshal(payload, &rec) == nil {
			events += len(rec.Events)
			off = next
		}
	}
}

// dropOldRest deletes a cut part that was kept long enough.
func dropOldRest(dir string, f os.DirEntry, now time.Time) {
	if f.IsDir() || !strings.HasSuffix(f.Name(), restExt) {
		return
	}
	info, err := f.Info()
	if err != nil || now.Sub(info.ModTime()) < restKept {
		return
	}
	if err := os.Remove(filepath.Join(dir, f.Name())); err != nil {
		slog.Warn("whspool: an old cut part was not deleted", "file", logsan.SanitizeForLog(f.Name()), "error", logsan.SanitizeForLog(err.Error()))
	}
}
