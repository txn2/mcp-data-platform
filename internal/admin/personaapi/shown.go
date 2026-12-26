package personaapi

// Text is one text assistants read, and what the persona adds to it.
type Text struct {
	// Mode is add or replace, the platform's text.
	Mode string `json:"mode" example:"add"`
	Text string `json:"text"`
	// Platform is the platform's own text, and Read what assistants read.
	Platform string `json:"platform"`
	Read     string `json:"read"`
}

// Texts are both texts.
type Texts struct {
	Description  Text `json:"description"`
	Instructions Text `json:"instructions"`
}

// GivenBy is one role that gives the persona.
type GivenBy struct {
	Role
	// OtherFirst counts those with the role who get another persona, because
	// it comes first.
	OtherFirst int `json:"other_first" example:"3"`
}

// Role is one role of the sign-in system, or one given here.
type Role struct {
	Role string `json:"role" example:"data-analysts"`
	// People counts who has it; Seen is false when nobody signed in with it.
	People int   `json:"people" example:"22"`
	Seen   bool  `json:"seen"`
	Gives  []Ref `json:"gives"`
	// Automations counts those that are shared with it.
	Automations int `json:"automations" example:"2"`
}

// Roles are the roles a persona can be given by.
type Roles struct {
	Roles []Role `json:"roles"`
}
