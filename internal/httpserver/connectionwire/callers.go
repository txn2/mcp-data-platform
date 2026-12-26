package connectionwire

import (
	"context"
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpserver/peoplewire"
	"github.com/txn2/mcp-data-platform/internal/personaname"
	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// callers tells under which persona a person's call is made, for the test of a
// call (#3464).
type callers struct{ *people.Service }

// PersonaOf is the persona a person's next request would be made under.
func (c callers) PersonaOf(ctx context.Context, email string) (persona string, known bool, err error) {
	found, err := c.Store.Directory(ctx, strings.ToLower(strings.TrimSpace(email)))
	if err != nil {
		return "", false, fmt.Errorf("reading the person: %w", err)
	}
	if len(found) == 0 {
		return "", false, nil
	}
	held, _ := c.Effective(found[0].Person())
	return strings.Join(held, personaname.Separator), true, nil
}

// HasPersona reports whether each part of a persona's name is one.
func (c callers) HasPersona(_ context.Context, name string) bool {
	for _, n := range personaname.Names(name) {
		if _, ok := c.Registry.Get(n); !ok {
			return false
		}
	}
	return true
}

// tellCallers lets the test of a call know who people are.
func tellCallers(p *platform.Platform) {
	svc := peoplewire.Service(p)
	e := p.Endpoints()
	if svc == nil || e == nil || e.CallHandlers == nil {
		return
	}
	e.CallHandlers.Evaluator.SetPersons(callers{svc})
}
