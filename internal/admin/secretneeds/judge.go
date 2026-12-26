package secretneeds

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// Why something cannot use a secret.
const (
	WhyNotAllowed = "not_allowed"  // the secret is not allowed for it
	WhyPersonas   = "personas"     // it serves everybody, or acts as a persona that may not
	WhyCodes      = "codes"        // it needs a value, and the secret makes codes
	WhyText       = "text_differs" // it writes the text for the other kind
)

// Reason is one thing that keeps a use from working.
type Reason struct {
	Why string `json:"why" enums:"not_allowed,personas,codes,text_differs" example:"not_allowed"`
	// Text goes on after the name of what cannot use it.
	Text string `json:"text" example:"may not send it"`
}

// Rules decide who may use a secret, as the platform does when it sends one.
type Rules struct {
	Personas     *persona.Registry
	AdminPersona string
}

// Judge says of each use whether it can use the secret as it is stored, and
// whether a service refused the value entered at valueAt.
func (r Rules) Judge(uses []Use, sec secretstore.Secret, valueAt *time.Time) []Use {
	out := make([]Use, len(uses))
	for i, u := range uses {
		u.Cannot = r.cannot(u, sec)
		u.Refused = !sec.Waiting && len(u.Cannot) == 0 && !u.refusedAt.IsZero() && (valueAt == nil || u.refusedAt.After(*valueAt))
		out[i] = u
	}
	return out
}

func (r Rules) cannot(u Use, sec secretstore.Secret) []Reason {
	out := []Reason{}
	if u.Kind == KindConnection && secretstore.ConnectionAllowed(sec, u.through[0]) == nil {
		return out
	}
	if len(u.through) > 0 && !slices.ContainsFunc(u.through, func(c string) bool { return slices.Contains(sec.AllowConnections, c) }) {
		out = append(out, Reason{WhyNotAllowed, notAllowed(u)})
	}
	out = append(out, kindDiffers(u, sec)...)
	return append(out, r.personas(u, sec)...)
}

func notAllowed(u Use) string {
	switch {
	case u.Kind == KindConnection:
		return "may not send it"
	case u.Kind == KindBotCheck:
		return "may not use it"
	case u.signs:
		return "may not sign with it"
	case PortalUses[u.through[0]] != "":
		return "may not sign people in with it"
	}
	return "may not send it through " + strings.Join(u.through, " or ")
}

func kindDiffers(u Use, sec secretstore.Secret) []Reason {
	if sec.Kind != secretstore.KindTOTP {
		if u.code && !sec.Waiting {
			return []Reason{{WhyText, "still uses the text for a code, so it has to use {{secret:" + sec.Name + "}} now"}}
		}
		return nil
	}
	switch {
	case u.Kind == KindConnection:
		return []Reason{{WhyCodes, "cannot sign in with codes"}}
	case u.Kind == KindBotCheck || u.signs || PortalUses[u.Through()] != "":
		return []Reason{{WhyCodes, "cannot use codes"}}
	case u.value:
		return []Reason{{WhyText, "still uses the text for a value, so it has to use {{totp:" + sec.Name + "}} now"}}
	}
	return nil
}

func (r Rules) personas(u Use, sec secretstore.Secret) []Reason {
	if len(sec.AllowPersonas) == 0 {
		return nil
	}
	switch u.Kind {
	case KindConnection:
		return []Reason{{WhyPersonas, "serves everybody, and this secret is only for some personas"}}
	case KindBotCheck:
		return []Reason{{WhyPersonas, "serves every visitor, and this secret is only for some personas"}}
	case KindAutomation:
		if u.actsAs == nil || r.Personas.IsAdminName(u.actsAs.Name, r.AdminPersona) ||
			personaname.HoldsAny(u.actsAs.Name, sec.AllowPersonas) {
			return nil
		}
		var names []string
		for _, p := range u.actsAs.Held() {
			names = append(names, cmp.Or(p.DisplayName, p.Name))
		}
		return []Reason{{WhyPersonas, "acts as " + strings.Join(names, " or ") + ", which may not use it"}}
	}
	return nil
}
