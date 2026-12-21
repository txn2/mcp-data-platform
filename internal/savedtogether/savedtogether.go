// Package savedtogether is what a script version's history says of the one
// change that saved it and other scripts' versions (#3200).
package savedtogether

// Change is one change that saved several scripts at once.
type Change struct {
	// Scripts is each script of the change that is still here to open, the one
	// whose history is read first, with the version the change saved.
	Scripts []Script `json:"scripts"`
	// Others counts the scripts of the change the reader cannot open.
	Others int `json:"others" example:"1"`
}

// Script is one script a change saved, and as which version.
type Script struct {
	ID      string `json:"id" example:"script_a1b2c3d4"`
	Name    string `json:"name" example:"orders-rollup"`
	Version int    `json:"version" example:"8"`
}
