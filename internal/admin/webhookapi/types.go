package webhookapi

import (
	"encoding/json"
	"time"

	"github.com/txn2/mcp-data-platform/internal/webhook/whimap"
	"github.com/txn2/mcp-data-platform/internal/webhook/whpgstate"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
	"github.com/txn2/mcp-data-platform/internal/webhook/whstore"
)

// The shapes the routes read and write.

// AuthView is a source's authentication without its secrets.
type AuthView struct {
	Mode             string     `json:"mode"`
	Preset           string     `json:"preset,omitempty"`
	SecretSet        bool       `json:"secret_set"`
	PreviousUntil    *time.Time `json:"previous_secret_until,omitempty"`
	Algorithm        string     `json:"algorithm,omitempty"`
	SignatureHeader  string     `json:"signature_header,omitempty"`
	Encoding         string     `json:"encoding,omitempty"`
	Prefix           string     `json:"prefix,omitempty"`
	TimestampHeader  string     `json:"timestamp_header,omitempty"`
	ToleranceSeconds int        `json:"tolerance_seconds,omitempty"`
	Signed           string     `json:"signed,omitempty"`
	IDHeader         string     `json:"id_header,omitempty"`
	HeaderFormat     string     `json:"header_format,omitempty"`
	HeaderPattern    string     `json:"header_pattern,omitempty"`
	SecretEncoding   string     `json:"secret_encoding,omitempty"`
	TimestampPath    string     `json:"timestamp_path,omitempty"`
	TokenPath        string     `json:"token_path,omitempty"`
	Header           string     `json:"header,omitempty"`
	Username         string     `json:"username,omitempty"`
	// SecretSetter is the person who sets a mailbox source's password
	// (#3129); SecretSetBy and SecretSetAt are who set the one held now,
	// and when. None is ever the password.
	SecretSetter string     `json:"secret_setter,omitempty" example:"lee@example.com"`
	SecretSetBy  string     `json:"secret_set_by,omitempty" example:"lee@example.com"`
	SecretSetAt  *time.Time `json:"secret_set_at,omitempty"`
}

// SourceView is the read shape.
type SourceView struct {
	Name       string `json:"name"`
	Enabled    bool   `json:"enabled"`
	Connection string `json:"connection"`
	// Path is where the sender posts, relative to the platform's address:
	// /hooks/{name}, with the token as a further segment for path_token.
	Path string `json:"path" example:"/hooks/esp-events"`
	// Table is what readers query, in the connection's scratch schema.
	Table     string          `json:"table" example:"webhook_esp_events"`
	Auth      AuthView        `json:"auth"`
	Config    whsource.Config `json:"config"`
	CreatedBy string          `json:"created_by,omitempty"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
	// Version goes in the If-Match header of a change made from this answer.
	Version string `json:"version"`
	// Warnings is what a create or change answers with besides the source,
	// without refusing it: a slow read of its partitions, which an uncached
	// file metastore causes (#2134). Absent from a list or a read.
	Warnings []string `json:"warnings,omitempty"`
}

// SourceDetail is one source with its status.
type SourceDetail struct {
	Source SourceView     `json:"source"`
	Status whstore.Status `json:"status"`
	// IMAP is each folder of an imap source as its polls left it: the
	// watermark, the messages stored and withheld, the last poll's error.
	IMAP []whimap.Mark `json:"imap,omitempty"`
	// AttachmentRepair is what the one-time repair of an imap source's
	// attachments did (#2836): when it ran, the folders it moved to their
	// new addresses, the later copies it deleted and the folders it kept.
	// Absent until it has run.
	AttachmentRepair *whimap.RepairRecord `json:"attachment_repair,omitempty"`
	// Reread is the latest re-read of one of a mailbox source's folders
	// (#3096): who started it, the folder and day, its state and its counts
	// by reason. A mailbox source always carries it, null until one has been
	// asked for (#3122), so a caller can tell "never re-read" from a platform
	// with no re-read; any other source leaves it out.
	Reread *whimap.Reread `json:"reread,omitempty" extensions:"x-nullable"`
	// Postgres is a postgres source's listener (#2408): the replica
	// listening, what it filed and refused, its last failure.
	Postgres *whpgstate.State `json:"postgres,omitempty"`
	// mailbox is whether the source is a mailbox, which is what makes Reread
	// present as null rather than absent.
	mailbox bool
}

// MarshalJSON writes a mailbox source's detail with reread always present:
// null until a re-read has run (#3122). Any other source's detail is written
// as it is, without the key.
func (d SourceDetail) MarshalJSON() ([]byte, error) {
	type plain SourceDetail
	if !d.mailbox {
		return json.Marshal(plain(d)) //nolint:wrapcheck // encoding a plain struct, the encoder's error is the whole story
	}
	return json.Marshal(struct { //nolint:wrapcheck // as above
		plain
		Reread *whimap.Reread `json:"reread"`
	}{plain(d), d.Reread})
}

// SourceList is the collection response.
type SourceList struct {
	Sources []SourceView `json:"sources"`
}
