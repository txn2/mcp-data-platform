package application

import "fmt"

// Why a release was refused for a site (#3371), as the code of the answer.
const (
	// SiteContract is a site that would serve a release which does not work
	// with the application's contract. It is the one an administrator may
	// release over with force.
	SiteContract = "site-contract"
	// SiteNotReady is a site with no release to move to, or one that cannot be
	// read. Force does not pass it: there is nothing to pin.
	SiteNotReady = "site-not-ready"
)

// SiteNotMoved is the code of a SiteLeftError.
const SiteNotMoved = "site-not-moved"

// SiteLeftError is a move that was made and recorded, all but one site (#3584).
type SiteLeftError struct {
	// PartID is the site and its environment, Release the one it was to serve,
	// and Again what points it there.
	PartID  string
	Release int
	Again   string
	Err     error
}

func (e *SiteLeftError) Error() string {
	return fmt.Sprintf("the release was recorded, but site %s was not pointed at release %d, which %s: %v", e.PartID, e.Release, e.Again, e.Err)
}

func (e *SiteLeftError) Unwrap() error { return e.Err }

// RefusedSite is one site a release was refused for.
type RefusedSite struct {
	// PartID is the site and its environment.
	PartID string `json:"part_id" example:"store-web/prod"`
	// Release is the release the site would serve, Works the contracts that
	// release works with, and Contract the application's; all absent for a site
	// that has no release to serve.
	Release  int    `json:"release,omitempty" example:"22"`
	Works    string `json:"works_with,omitempty" example:">=2 <4"`
	Contract int    `json:"contract,omitempty" example:"5"`
}

// SiteRefusedError is a release refused for its sites, with what a page needs
// to offer the next step without reading the sentence.
type SiteRefusedError struct {
	Msg      string
	Code     string
	CanForce bool
	Sites    []RefusedSite
}

func (e *SiteRefusedError) Error() string { return e.Msg }

// Unwrap makes it a refusal like every other one.
func (e *SiteRefusedError) Unwrap() error { return &RefusedError{Msg: e.Msg} }
