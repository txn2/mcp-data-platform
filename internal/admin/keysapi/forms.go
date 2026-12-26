package keysapi

// Available says whether a name can be used, and why not.
type Available struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty" example:"There is a key with this name already."`
}

// PreviewInput is what a key would have.
type PreviewInput struct {
	Owner   string   `json:"owner,omitempty"`
	Persona string   `json:"persona,omitempty"`
	Roles   []string `json:"roles,omitempty"`
}

// Preview is what a key would do.
type Preview struct {
	Access Access   `json:"access"`
	Roles  []string `json:"roles"`
	Owner  *Owner   `json:"owner,omitempty"`
}
