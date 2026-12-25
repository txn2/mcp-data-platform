package site

import (
	"encoding/json"
	"time"
)

// The kinds of work that run apart from the request that started them.
const (
	JobPublish = "publish"
	JobCrawl   = "crawl"
)

// The states a job is in.
const (
	JobRunning = "running"
	JobDone    = "done"
	JobFailed  = "failed"
	JobStopped = "stopped"
)

// Skipped is one address a copy of a site could not bring across, and why.
type Skipped struct {
	Address string `json:"address" example:"/old/report.pdf"`
	Reason  string `json:"reason" example:"answered 404"`
}

// FormPage is a copied page that has a form, whose answers still go to the
// website it was copied from (#3379).
type FormPage struct {
	Page string `json:"page" example:"/contact/"`
	// Forms is how many there are on the page.
	Forms int `json:"forms" example:"1"`
}

// Job is a publish or a copy running in the background.
type Job struct {
	ID     string `json:"id" example:"sjob_01J9"`
	SiteID string `json:"site_id"`
	Kind   string `json:"kind" example:"publish"`
	Status string `json:"status" example:"running"`
	Phase  string `json:"phase" example:"Writing files"`
	// Step is which of its Steps the work is at, from 1.
	Step        int    `json:"step" example:"2"`
	Steps       int    `json:"steps" example:"4"`
	Environment string `json:"environment" example:"default"`
	Source      string `json:"source"`
	// Done and Total count the files written, or the pages copied.
	Done  int `json:"done"`
	Total int `json:"total"`
	Pages int `json:"pages"`
	// Bytes is what a copy has downloaded; SkippedCount the addresses it could
	// not bring across so far, listed in Skipped when it ends.
	Bytes        int64     `json:"bytes"`
	SkippedCount int       `json:"skipped_count"`
	Redirects    int       `json:"redirects"`
	Skipped      []Skipped `json:"skipped"`
	// Forms are the copied pages with a form, and LeftOver is how many
	// addresses were found and not copied because the limit was reached.
	Forms    []FormPage `json:"forms"`
	LeftOver int        `json:"left_over,omitempty" example:"140"`
	// Result is what a check or a picture found: a sitepaths.List, or the id
	// of the picture.
	Result    json.RawMessage `json:"result,omitempty" swaggertype:"object"`
	Release   int             `json:"release"`
	Error     string          `json:"error,omitempty"`
	CreatedBy string          `json:"created_by"`
	CreatedAt time.Time       `json:"created_at"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// What one person asked for, which only they see.
const (
	JobCheck   = "check"
	JobCapture = "capture"
)

// Own reports whether the job is one person's own.
func (j Job) Own() bool { return j.Kind == JobCheck || j.Kind == JobCapture }

// For reports whether a person may see the job: their own are only theirs.
func (j Job) For(email string) bool {
	return !j.Own() || email != "" && j.CreatedBy == email
}

// The steps of a job, in their order. A site with no templates skips the one
// that makes its pages.
const (
	PhaseWaiting   = "Waiting for another publish"
	PhaseReading   = "Reading files"
	PhaseCopying   = "Copying pages"
	PhaseWriting   = "Writing files"
	PhaseRendering = "Rendering"
	jobSteps       = 4
)

// stepOf is which of the steps a phase is, the last for every other.
var stepOf = map[string]int{PhaseWaiting: 1, PhaseReading: 1, PhaseCopying: 1, PhaseWriting: 2, PhaseRendering: 3}

// Placed is the job with the step its phase is.
func (j Job) Placed() Job {
	j.Steps = jobSteps
	switch j.Kind {
	case JobCapture:
		j.Step, j.Steps = j.Done, j.Total
		return j
	case JobCheck:
		j.Step, j.Steps = 1, 1
		return j
	}
	j.Step = jobSteps
	if at, ok := stepOf[j.Phase]; ok {
		j.Step = at
	}
	return j
}

// JobProgress is one report of a running job's state.
type JobProgress struct {
	Phase     string
	Done      int
	Total     int
	Pages     int
	Bytes     int64
	Redirects int
	Skipped   int
}

// JobResult is how a job ended.
type JobResult struct {
	Status    string
	Release   int
	Pages     int
	Redirects int
	Skipped   []Skipped
	Forms     []FormPage
	LeftOver  int
	// Result is what a job of one person\'s own found.
	Result json.RawMessage
	Error  string
}
