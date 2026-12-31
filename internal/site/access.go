package site

import (
	"slices"
	"strings"
	"time"
)

// The levels of access someone can be given to a site.
const (
	// LevelManage publishes, promotes, rolls back, adds domains and shares
	// view access. It cannot add people who manage, change the owner or delete
	// the site.
	LevelManage = "manage"
	// LevelView opens the site's own address and reads the files it serves now
	// through manage_site. It changes nothing and sees no earlier release.
	LevelView = "view"
)

// Grant is access to a site for one person, keyed to the email the identity
// provider reports, or for everyone holding a persona. A persona grant is
// always view, matched against the viewer's persona on every request.
type Grant struct {
	Email   string `json:"email" example:"pat@client.example"`
	Persona string `json:"persona" example:"finance-team"`
	Level   string `json:"level" example:"view"`
	// Environments are the private environments a view grant opens; none is
	// every private environment. A manage grant is site-wide.
	Environments []string  `json:"environments"`
	GrantedBy    string    `json:"granted_by" example:"jane@example.com"`
	CreatedAt    time.Time `json:"created_at"`
}

// Opens reports whether a view grant opens env.
func (g *Grant) Opens(env string) bool {
	return len(g.Environments) == 0 || slices.Contains(g.Environments, env)
}

// ValidLevel reports whether level is one a grant can hold.
func ValidLevel(level string) bool { return level == LevelManage || level == LevelView }

// NormalizeEmail is the form a grant is stored and matched in.
func NormalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

// Access is what the store knows about one person and one environment of a
// site: read fresh on every request to a private environment, so that
// removing someone, or changing a persona, takes effect on their next request.
type Access struct {
	OwnerEmail string
	// InternalView is the environment's own setting.
	InternalView bool
	// ByEmail is true when a grant to the person's email opens the
	// environment: they manage the site, or a view grant names it.
	ByEmail bool
	// ByPersona is true when a view grant to the person's persona opens it.
	ByPersona bool
}

// Opens is who opens the files of a mounted folder on one environment (#3567):
// mounting publishes a folder to the site's audience, who may not be able to
// open the folder itself.
type Opens struct {
	Environment string `json:"environment"`
	OpenTo      string `json:"open_to"`
}

// FoldersOpen is who opens the mounted files on each environment, in the
// site's order; [] for a site with none.
func (s *Site) FoldersOpen() []Opens {
	out := []Opens{}
	if s == nil {
		return out
	}
	for i := range s.Environments {
		out = append(out, s.Environments[i].FoldersOpen())
	}
	return out
}

// FoldersOpen is who opens the mounted files on e.
func (e *Environment) FoldersOpen() Opens {
	who := []string{}
	if len(e.PublicDomains) > 0 {
		who = append(who, "anyone, with no sign-in, at "+strings.Join(e.PublicDomains, ", "))
	}
	private := "administrators, the site's owner, the people who manage it and whoever it is shared with, after they sign in"
	switch {
	case e.Access == AccessApplication:
		private = "everyone the application environment " + e.Name + " signs in"
	case e.InternalView:
		private = "everyone signed in to the platform whose persona is not external"
	}
	return Opens{Environment: e.Name, OpenTo: strings.Join(append(who, "at its private addresses "+private), "; ")}
}

// Reach is what the store knows about one person and one whole site, for a
// list of them (#3378).
type Reach struct {
	// Name and OwnerEmail are the site's.
	Name, OwnerEmail string
	// Level is the level they hold, "" for none.
	Level string
	// Access is each environment's, by its name.
	Access map[string]*Access
}
