package connectionwire

import (
	"context"
	"fmt"
	"time"

	"github.com/txn2/mcp-data-platform/internal/connhealth"
	"github.com/txn2/mcp-data-platform/internal/platform/connalert"
	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// EndingSignIns is the sign-ins of connections that end in some days and that
// nobody was told of yet (#3462).
func EndingSignIns(ctx context.Context, p *platform.Platform) ([]connalert.Alert, error) {
	conns, err := all(ctx, p)
	if err != nil {
		return nil, err
	}
	kinds := OAuthKinds(p)
	var signs []connhealth.SignsIn
	for _, c := range conns {
		if signsIn(kinds, c) {
			signs = append(signs, connhealth.SignsIn{Kind: c.Kind, Name: c.Name, Longest: readMaxLifetime(c.Kind, c.Name, c.Config)})
		}
	}
	ending, err := connhealth.Store{DB: p.DB()}.EndingSignIns(ctx, signs, time.Now())
	if err != nil {
		return nil, fmt.Errorf("reading the sign-ins that end soon: %w", err)
	}
	out := make([]connalert.Alert, 0, len(ending))
	for id, in := range ending {
		out = append(out, connalert.Alert{Kind: id.Kind, Name: id.Name, AuthorizedBy: in.By, IDPHost: in.Service, EndsAt: *in.EndsAt})
	}
	return out, nil
}
