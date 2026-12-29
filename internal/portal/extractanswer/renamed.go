package extractanswer

import (
	"bytes"
	"cmp"
	"context"
	"encoding/csv"
	"fmt"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/csvcell"
	"github.com/txn2/mcp-data-platform/internal/indexpolicy"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

const (
	// renamedInline is how many renamed members an answer lists itself.
	renamedInline = 100
	// renamedFolder is the folder of the caller's own library a longer list
	// is filed under. Never the folder extracted into, which a site may serve.
	renamedFolder = "extract-reports"
)

// RenamedMember is a member filed under a path other than its own (#3568).
type RenamedMember struct {
	// Member is its path in what was extracted.
	Member string `json:"member"`
	// Address is the folder and name it is filed at in the library.
	Address string `json:"address"`
}

// RenamedFile is where the list of renamed members was filed.
type RenamedFile struct {
	Reference string `json:"reference"`
	URI       string `json:"uri"`
	Version   int    `json:"version"`
}

// renamedOf is each member whose path under folder is not the one it had, in
// order.
func renamedOf(folder string, members []Member) []RenamedMember {
	folder = strings.Trim(folder, " /")
	out := []RenamedMember{}
	for _, m := range members {
		address := path.Join(m.Path, m.Filename)
		own := path.Clean(strings.ReplaceAll(m.Member, `\`, "/"))
		if address != path.Join(folder, own) {
			out = append(out, RenamedMember{Member: m.Member, Address: address})
		}
	}
	return out
}

// nameRenamed puts the renamed members in the summary: listed when they are
// few, filed as a CSV file in the caller's own library otherwise, and listed
// whole when that file cannot be written. It returns the sentence that says
// where they are, "" for none.
func (s *Summary) nameRenamed(ctx context.Context, x Call, renamed []RenamedMember) string {
	if len(renamed) == 0 {
		return ""
	}
	const mounted = " A site that mounts the folder answers at a file's own path as well as at its address."
	if len(renamed) > renamedInline && x.Lander != nil {
		if filed, err := fileRenamed(ctx, x, renamed); err == nil {
			s.RenamedFile = filed
			return fmt.Sprintf(" renamed_file is a CSV file in your own library with the path and the address of each of the %d "+
				"renamed; read it with manage_resource action=get_content and reference=%s.", len(renamed), filed.Reference) + mounted
		}
	}
	s.RenamedMembers = renamed
	return " renamed_members gives the path and the address of each one renamed." + mounted
}

// fileRenamed files the list as the caller.
func fileRenamed(ctx context.Context, x Call, renamed []RenamedMember) (*RenamedFile, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	_ = w.Write([]string{"member", "address"})
	for _, r := range renamed {
		_ = w.Write([]string{csvcell.Text(r.Member), csvcell.Text(r.Address)})
	}
	// A failed write is kept by the writer, and Error answers it.
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, fmt.Errorf("writing the renamed files: %w", err)
	}
	from := x.Archive
	if from == "" {
		from = x.Source
	}
	landed, err := x.Lander.LandResource(ctx, toolkit.ResourceDestination{
		Path:     renamedFolder,
		Filename: cmp.Or(strings.ReplaceAll(strings.Trim(x.Folder, " /"), "/", "-"), "top-level") + "-renamed.csv",
		Index:    string(indexpolicy.None),
		// The labels of the file, and what its version says.
		DisplayName:   "Renamed files in " + path.Base(x.into()),
		Description:   fmt.Sprintf("The path each of %d files had in %s, and the address it is filed at.", len(renamed), from),
		ChangeSummary: "Extract of " + from,
	}, &buf, "text/csv")
	if err != nil {
		return nil, fmt.Errorf("filing the renamed files: %w", err)
	}
	return &RenamedFile{Reference: landed.Reference, URI: landed.URI, Version: landed.Version}, nil
}
