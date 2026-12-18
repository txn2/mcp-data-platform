package resourcebatch

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/zipout"

	"github.com/txn2/mcp-data-platform/internal/platform/resourcedownload"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
	"github.com/txn2/mcp-data-platform/pkg/toolkit"
)

// One download link to a zip of several files (#3089): download_link naming
// references, filenames in a folder, or a folder. A file is in the zip only
// when the caller could have a download link to it alone, and the link pins
// the list and each file's content at the moment it is made.

// Lister lists a folder, and everything beneath it, as the caller may read it.
type Lister interface {
	List(ctx context.Context, q toolkit.ResourceQuery, claims resource.Claims) ([]resource.Resource, int, error)
}

// Zipped is what a zip link is made of, and the files named and left out.
type Zipped struct {
	resourcedownload.Zip
	LeftOut []Skipped
}

// ZipFile is one file a zip link holds.
type ZipFile struct {
	Reference string `json:"reference"`
	Filename  string `json:"filename"`
	// Entry is the name the file has in the zip.
	Entry     string `json:"entry"`
	SizeBytes int64  `json:"size_bytes"`
}

// ZipLink is a zip link as the caller is handed it.
type ZipLink struct {
	resourcedownload.Link
	Name string `json:"name"`
	// FileCount and TotalBytes are every file the zip holds, added up.
	FileCount  int   `json:"file_count"`
	TotalBytes int64 `json:"total_bytes"`
	// Files are the files the zip holds, the first MaxZipFilesListed of
	// them for a whole folder (#3153).
	Files   []ZipFile `json:"files"`
	LeftOut []Skipped `json:"left_out"`
	Message string    `json:"message"`
}

// MaxZipFilesListed is the most files a folder's zip link answer names; a
// folder of thousands answers its count and size, not each file.
const MaxZipFilesListed = 50

// SelectZip finds the files req names, or the folder it names with
// everything beneath it, as the caller may download them, or the refusal.
func SelectZip(ctx context.Context, claims resource.Claims, lookup Lookup, lister Lister, req Request) (zipped Zipped, refusal string) {
	if req.Scope == "" {
		req.Scope = string(resource.ScopeUser)
	}
	if !req.Several() {
		folder, err := req.folder()
		if err != nil {
			return Zipped{}, err.Error()
		}
		return zipFolder(ctx, claims, lister, folder)
	}
	targets, folder, refusal := req.targets(resourcedownload.MaxZipFiles, "zipped")
	if refusal != "" {
		return Zipped{}, refusal
	}
	sel := Zipped{Name: "files", By: cmp.Or(claims.Sub, claims.Email), LeftOut: []Skipped{}}
	lookup.Folder = folder
	for _, target := range targets {
		res, reason := lookup.Find(ctx, claims, target)
		if res == nil {
			sel.LeftOut = append(sel.LeftOut, Skipped{Reference: target.Reference, Filename: target.Filename, Reason: reason})
			continue
		}
		sel.Files = append(sel.Files, res)
	}
	if len(req.Filenames) > 0 {
		sel.Name, sel.Path, sel.Folder = folderName(folder.Path), folder.Path, libraryOf(sel.Files)
	}
	if len(sel.Files) == 0 {
		return Zipped{}, "none of the files named can be downloaded, so there is no zip: " + leftOutSummary(sel.LeftOut)
	}
	return sel, ""
}

// zipFolder lists a folder, and everything beneath it, as the caller may
// read it: up to zipout.MaxFolderFiles files, bounded by bytes when the
// link is minted (#3153).
func zipFolder(ctx context.Context, claims resource.Claims, lister Lister, folder toolkit.ResourceAddress) (zipped Zipped, refusal string) {
	sel := Zipped{Name: folderName(folder.Path), Path: folder.Path, By: cmp.Or(claims.Sub, claims.Email), LeftOut: []Skipped{}}
	sel.Whole = true
	for offset := 0; ; {
		page, total, err := lister.List(ctx, toolkit.ResourceQuery{
			Scope: folder.Scope, ScopeID: folder.ScopeID, Path: folder.Path, Offset: offset,
		}, claims)
		if err != nil {
			return Zipped{}, err.Error()
		}
		for i := range page {
			sel.Files = append(sel.Files, &page[i])
		}
		if len(sel.Files) > zipout.MaxFolderFiles {
			return Zipped{}, zipout.FolderTooLarge(folder.Path, total)
		}
		offset += len(page)
		if len(page) == 0 || offset >= total {
			break
		}
	}
	sel.Folder = libraryOf(sel.Files)
	if len(sel.Files) == 0 {
		return Zipped{}, "there is no file you can read in that folder"
	}
	return sel, ""
}

// Answer is the zip link link is to sel, as the caller is handed it.
func (sel Zipped) Answer(link resourcedownload.Link) ZipLink {
	out := ZipLink{Link: link, Name: resourcedownload.ZipName(sel.Name), FileCount: len(sel.Files), Files: []ZipFile{}, LeftOut: sel.LeftOut}
	for i, name := range resourcedownload.ZipNames(sel.Folder, sel.Path, sel.Files) {
		f := sel.Files[i]
		out.TotalBytes += f.SizeBytes
		if !sel.Whole || len(out.Files) < MaxZipFilesListed {
			out.Files = append(out.Files, ZipFile{Reference: refscheme.Resource + f.ID, Filename: f.Filename, Entry: name, SizeBytes: f.SizeBytes})
		}
	}
	until := "until its first download or expires_at, whichever comes first"
	if link.Expires == resourcedownload.SixHours {
		until = "until expires_at"
	}
	out.Message = fmt.Sprintf("Anybody holding url can download a zip of these %d files (%s), with no sign-in, %s. "+
		"It holds the files as they are now: a file changed later is served as it is now, and a file added to "+
		"the folder later is not in it.", out.FileCount, resourcedownload.FormatBytes(out.TotalBytes), until)
	if len(out.Files) < out.FileCount {
		out.Message += fmt.Sprintf(" files names the first %d; manage_resource action=list on the folder lists every one.", len(out.Files))
	}
	if len(out.LeftOut) > 0 {
		out.Message += fmt.Sprintf(" %d named files were left out; left_out says why for each.", len(out.LeftOut))
	}
	return out
}

// libraryOf is the library the first file is in.
func libraryOf(files []*resource.Resource) resource.ScopeFilter {
	if len(files) == 0 {
		return resource.ScopeFilter{}
	}
	return resource.ScopeFilter{Scope: files[0].Scope, ScopeID: files[0].ScopeID}
}

// folderName is a zip's name for a folder: its last segment.
func folderName(p string) string {
	p = strings.Trim(p, sep)
	if p == "" {
		return "files"
	}
	return path.Base(p)
}

// leftOutSummary names the files left out and why, for a refusal.
func leftOutSummary(left []Skipped) string {
	parts := make([]string, 0, len(left))
	for _, l := range left {
		parts = append(parts, strings.TrimSpace(l.Reference+l.Filename)+": "+l.Reason)
	}
	return strings.Join(parts, "; ")
}
