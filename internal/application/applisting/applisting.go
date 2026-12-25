// Package applisting is an application as the list shows it: its record, how
// many parts it has, and its status as counts.
package applisting

import (
	"time"

	"github.com/txn2/mcp-data-platform/internal/application"
)

// Counts is how many of each thing an application's status reports (#2950):
// numbers alone, never a part's name or a finding's text.
type Counts struct {
	// Known is false when the status, or where a schema's migrations stand,
	// could not be read or was not read yet: a zero then says nothing.
	Known bool `json:"known" example:"true"`
	// Problems are the status's problems, and Blocking the findings that
	// would refuse a release.
	Problems int `json:"problems" example:"1"`
	Blocking int `json:"blocking" example:"0"`
	// Unreleased is the parts with a version newer than the release's.
	Unreleased int `json:"unreleased" example:"2"`
	// Migrations is each environment's pending migrations, in promotion order;
	// empty for an application holding no schema.
	Migrations []PendingMigrations `json:"migrations"`
}

// PendingMigrations is how many migrations one environment has not applied.
// The environment is "" for an application with no environments.
type PendingMigrations struct {
	Environment string `json:"environment" example:"prod"`
	Pending     int    `json:"pending" example:"1"`
}

// Listed is an application in the list: its record, how many parts it has and
// its counts. The parts themselves are on the application's own route and in
// manage_application get (#3043).
type Listed struct {
	ID                   string `json:"id" example:"app_01J9..."`
	Name                 string `json:"name" example:"shop"`
	Description          string `json:"description" example:"The storefront, its API and its orders"`
	OwnerEmail           string `json:"owner_email" example:"jane@example.com"`
	Connection           string `json:"connection" example:"orders"`
	Schema               string `json:"schema" example:"shop"`
	SchemaAdoptedVersion int    `json:"schema_adopted_version" example:"0"`
	// CurrentRelease is the number of the release in force, 0 before the first.
	CurrentRelease  int       `json:"current_release" example:"3"`
	ContractVersion int       `json:"contract_version" example:"3"`
	CreatedBy       string    `json:"created_by" example:"jane@example.com"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
	// PartCount is how many parts it has, its schema included.
	PartCount    int                       `json:"part_count" example:"4"`
	Environments []application.Environment `json:"environments"`
	Counts       Counts                    `json:"counts"`
	// CountsState says what counts hold: read, reading (they are read now and
	// counts are what was read before, if anything was) or failed.
	CountsState string `json:"counts_state" example:"read" enums:"read,reading,failed"`
	// CountsReadAt is when counts were read, absent before the first time.
	CountsReadAt *time.Time `json:"counts_read_at,omitempty"`
}

// The states counts are in (#3583).
const (
	StateRead    = "read"
	StateReading = "reading"
	StateFailed  = "failed"
)

// Status is an application's counts, what they are and when they were read.
type Status struct {
	Counts
	State  string
	ReadAt *time.Time
}

// With is the entry with its counts.
func (l Listed) With(st Status) Listed {
	l.Counts, l.CountsState, l.CountsReadAt = st.Counts, st.State, st.ReadAt
	return l
}

// Of is a's entry in the list, before its counts are read.
func Of(a *application.Application) Listed {
	envs := a.Environments
	if envs == nil {
		envs = []application.Environment{}
	}
	return Listed{
		ID: a.ID, Name: a.Name, Description: a.Description, OwnerEmail: a.OwnerEmail,
		Connection: a.Connection, Schema: a.Schema, SchemaAdoptedVersion: a.SchemaAdoptedVersion,
		CurrentRelease: a.CurrentRelease, ContractVersion: a.ContractVersion,
		CreatedBy: a.CreatedBy, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
		PartCount: len(a.Parts), Environments: envs,
	}
}

// Unknown is the counts of an application whose status could not be read.
func Unknown() Counts { return Counts{Migrations: []PendingMigrations{}} }
