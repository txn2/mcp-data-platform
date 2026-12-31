// Package logview is what the entries of logbooks add up to, as every surface
// answers it (#3712, #3713): a figure is the same type, with the same text, on a
// work item, on its epic, on a project, in a report and in the tool.
package logview

// Amount is what one field of a logbook adds up to. Text is what is shown and Value
// the same as a number: the minutes of a length of time, the whole units of an
// amount of money.
type Amount struct {
	Field    string  `json:"field" example:"hours"`
	Label    string  `json:"label" example:"Hours"`
	Type     string  `json:"type" example:"duration"`
	Text     string  `json:"text" example:"5h 15m"`
	Value    float64 `json:"value" example:"315"`
	Currency string  `json:"currency,omitempty" example:"USD"`
}

// Logged is what one logbook holds of an item, a project, a day or a person: how
// many entries, and what its fields add up to, an amount of money once for each
// currency.
type Logged struct {
	Log    string   `json:"log" example:"time"`
	Label  string   `json:"label" example:"Time"`
	Count  int      `json:"count" example:"4"`
	Totals []Amount `json:"totals"`
	Budget *Budget  `json:"budget,omitempty"`
}

// Budget is an attribute of an item beside what its logbook has used of it. Left is
// there while something is left, and Over once more is used than there is.
type Budget struct {
	Attribute string `json:"attribute" example:"planning.estimate"`
	Label     string `json:"label" example:"Estimate"`
	// Of is what the budget is held by: project, epic or work_item.
	Of      string  `json:"of" example:"work_item"`
	Budget  Amount  `json:"budget"`
	Used    Amount  `json:"used"`
	Left    *Amount `json:"left,omitempty"`
	Over    *Amount `json:"over,omitempty"`
	Percent int     `json:"percent" example:"66"`
	// GivenOut is, on an epic, what the budgets of its work items add up to.
	GivenOut *Amount `json:"given_out,omitempty"`
}
