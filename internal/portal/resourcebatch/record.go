package resourcebatch

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Record is one managed resource as get and list report it: everything
// a fetch of its reference would carry except the bytes.
//
// It leads with the two names the caller hands to the next call for the reason
// a write's result does -- a lookup whose answer cannot be passed on is a
// lookup the caller has to repeat -- and it carries the address as well,
// because the address is what a caller holding no id looked the file up by.
type Record struct {
	ResourceID string `json:"resource_id"`
	Reference  string `json:"reference"`
	URI        string `json:"uri"`
	Filename   string `json:"filename"`
	// OriginalFilename is the name the file was given (#3026).
	OriginalFilename string    `json:"original_filename,omitempty"`
	DisplayName      string    `json:"display_name"`
	Description      string    `json:"description,omitempty"`
	Tags             []string  `json:"tags,omitempty"`
	Scope            string    `json:"scope"`
	ScopeID          string    `json:"scope_id,omitempty"`
	Path             string    `json:"path"`
	ContentType      string    `json:"content_type"`
	SizeBytes        int64     `json:"size_bytes"`
	UploadedBy       string    `json:"uploaded_by,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
}

// RecordOf renders a resource as get and list report it.
func RecordOf(res *resource.Resource) *Record {
	return &Record{
		ResourceID:       res.ID,
		Reference:        refscheme.Resource + res.ID,
		URI:              res.URI,
		Filename:         res.Filename,
		OriginalFilename: res.OriginalFilename,
		DisplayName:      res.DisplayName,
		Description:      res.Description,
		Tags:             res.Tags,
		Scope:            string(res.Scope),
		ScopeID:          res.ScopeID,
		Path:             res.Path,
		ContentType:      res.MIMEType,
		SizeBytes:        res.SizeBytes,
		UploadedBy:       res.UploaderEmail,
		CreatedAt:        res.CreatedAt,
		UpdatedAt:        res.UpdatedAt,
	}
}

// GetAnswer is what action=get reports.
type GetAnswer struct {
	// Found distinguishes an empty address from a file, because the two are
	// what the caller asked about: a create-or-replace decides on it, and a
	// person deciding whether to write there needs to know before they do.
	Found bool `json:"found"`
	// URI is the address that was looked up, reported whether or not anything
	// is filed at it. It is empty on a lookup by reference that resolved to
	// nothing, because a reference names a record rather than an address, so
	// there is no address to report until a record answers.
	URI string `json:"uri,omitempty"`
	// Reference is the reference that was looked up, reported on the reference
	// branch whether or not anything answers it, so an absent answer names what
	// it looked for the way the address branch names the address (#1690).
	Reference string  `json:"reference,omitempty"`
	Resource  *Record `json:"resource,omitempty"`
	Message   string  `json:"message"`
}

// ListAnswer is what action=list reports.
type ListAnswer struct {
	Path      string   `json:"path"`
	Resources []Record `json:"resources"`
	// Total is everything under the folder, of which Resources is one page.
	Total   int    `json:"total"`
	Offset  int    `json:"offset"`
	Message string `json:"message"`
}
