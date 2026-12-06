package platformfeedback

// Caller is who posts.
type Caller struct {
	UserID    string
	Persona   string
	SessionID string
}

// Result is what a post did.
type Result struct {
	ID          string `json:"id"`
	ReportCount int    `json:"report_count"`
	// Folded is true when the post repeated an open one and was counted on it
	// rather than stored and sent again.
	Folded bool `json:"folded"`
	// Channels is how many channels the new post was queued for, and People
	// how many people it was written to (#2909).
	Channels int    `json:"channels"`
	People   int    `json:"people"`
	Message  string `json:"message"`
}

// Detail is one post with its reports and deliveries.
type Detail struct {
	Item
	Reports    []Report   `json:"reports"`
	Deliveries []Delivery `json:"deliveries"`
}
