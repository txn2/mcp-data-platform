package producedby

import "fmt"

// RunNotePattern matches the line RunNote writes, as Go and PostgreSQL both
// read it: a history that names the automation itself leaves the line out.
const RunNotePattern = `^.* (v\d+|draft), run [^ ]+$`

// RunNote is the line a version written by a run carries in the history of its
// file: the script and the version of it that wrote, 0 for a draft that was
// allowed to write (#1822), and the run. what is what else the write was, ""
// for nothing.
func RunNote(what, name string, version int, run string) string {
	at := "draft"
	if version > 0 {
		at = fmt.Sprintf("v%d", version)
	}
	return fmt.Sprintf("%s%s %s, run %s", what, name, at, run)
}
