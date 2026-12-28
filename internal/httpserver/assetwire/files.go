package assetwire

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcesharewire"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
	"github.com/txn2/mcp-data-platform/internal/portal/library"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// resources is what the pages of Resources are built from (#3349).
type resources struct {
	db       *sql.DB
	files    filelist.Files
	personas *persona.Registry
	who      whocan.Reader
	with     Shared
}

// mount adds the pages of Resources, nothing on a deployment without files.
func (s resources) mount() func(*http.ServeMux, *access.Checker) {
	if s.files == nil || s.with.Claims == nil {
		return func(*http.ServeMux, *access.Checker) {}
	}
	return filelist.Mount(filelist.Config{
		Store: &filelist.Store{DB: s.db, Personas: s.personas.Names, Everyone: s.everyone(externalfiles.NewStore(s.db))},
		Files: s.files, Who: s.who, Routes: s.with.Projects, Undo: s.with.Undo, Opens: library.New(s.db, nil),
		Caller: s.caller(),
	})
}

// caller reads whose files a request reads, as every page of Resources does.
func (s resources) caller() func(r *http.Request, user *access.User) (filelist.Caller, error) {
	outside := externalfiles.New(externalfiles.NewStore(s.db), s.personas.GetForRoles)
	claims := outside.Bind(resource.ClaimsExtractor(s.with.Claims))
	shares := resourceshare.New(resourceshare.Deps{Shares: resourceshare.NewStore(s.db)})
	as := resourcesharewire.CallerOf(s.personas)
	return func(r *http.Request, user *access.User) (filelist.Caller, error) {
		c, err := claims(r)
		if err != nil {
			return filelist.Caller{}, fmt.Errorf("reading the caller's permissions: %w", err)
		}
		if c == nil {
			return filelist.Caller{}, errors.New("a request without a caller")
		}
		holds := as(c.Roles)
		c.Shared = shares.Lookup(r.Context(), c, holds)
		out := filelist.Caller{Claims: *c, Key: library.UserKey(user.UserID, user.Email), Persona: holds.Persona, External: holds.External}
		if c.ExternalFolder == nil {
			return out, nil
		}
		folders, err := outside.Folders(r.Context())
		if err != nil {
			return filelist.Caller{}, fmt.Errorf("reading who is from outside: %w", err)
		}
		out.Outside = keysOf(folders)
		return out, nil
	}
}

// keysOf is what the files of people from outside are kept by: a file saved
// before they signed in by the address.
func keysOf(folders []externalfiles.Folder) []string {
	var out []string
	for _, f := range folders {
		out = append(out, f.ScopeID)
		if f.Email != f.ScopeID {
			out = append(out, f.Email)
		}
	}
	return out
}

// everyone reads each person who has signed in, with what they resolve to now.
func (s resources) everyone(from externalfiles.Source) func(context.Context) ([]filelist.Person, error) {
	return func(ctx context.Context) ([]filelist.Person, error) {
		all, err := from.People(ctx)
		if err != nil {
			return nil, fmt.Errorf("reading the people: %w", err)
		}
		out := make([]filelist.Person, len(all))
		for i, p := range all {
			out[i] = filelist.Person{Email: p.Email, Name: strings.TrimSpace(p.FirstName + " " + p.LastName), Subject: p.Subject}
			if holds, ok := s.personas.GetForRoles(p.Roles); ok {
				out[i].Persona, out[i].PersonaName, out[i].Outside = holds.Name, holds.DisplayName, holds.External
			}
		}
		return out, nil
	}
}
