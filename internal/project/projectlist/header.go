package projectlist

import (
	"context"
	"errors"
	"fmt"

	"github.com/txn2/mcp-data-platform/internal/project"
)

// Header is what stands above every page of a project (#3316).
type Header struct {
	Row
	// Team is how many lines the project's own team has, a persona being one,
	// as its page lists them: the number beside Team (#3316, #3327).
	Team int `json:"team" example:"6"`
	// SubProjects are the projects right below it, by name.
	SubProjects []project.Ref `json:"sub_projects"`
	// Height is how many levels it and the projects below it take: a place
	// for it has that many left of project.MaxDepth.
	Height int `json:"height" example:"2"`
	// Topics is left out for a reader who does not read discussions (#3597).
	Topics *Topics `json:"topics,omitempty"`
}

// Topics is how many topics of a project's Discussions are open, and in how many
// of those somebody else wrote since the reader opened them.
type Topics struct {
	Open int `json:"open" example:"12"`
	New  int `json:"new" example:"3"`
}

// Tree is what the header reads of the project's place.
type Tree interface {
	Open(ctx context.Context, actor project.Actor, id, role, what string) (*project.Opened, error)
}

// Below reads the projects under some projects.
type Below func(ctx context.Context, ids []string) ([]project.Project, error)

// Header is one project's, read without the rest of the list.
func (l *Lister) Header(ctx context.Context, actor project.Actor, id string, tree Tree, below Below) (*Header, error) {
	own, err := tree.Open(ctx, actor, id, project.RoleViewer, "")
	if err != nil {
		return nil, err
	}
	summaries, err := above(ctx, actor, own, tree)
	if err != nil {
		return nil, err
	}
	got, err := l.read(ctx, actor, summaries)
	if err != nil {
		return nil, err
	}
	out := &Header{Row: got.rows(actor)[0], Team: len(got.members[id]), SubProjects: []project.Ref{}, Height: 1}
	if err := out.measure(ctx, id, below); err != nil {
		return nil, err
	}
	if l.Topics != nil {
		counted, reads, err := l.Topics(ctx, actor, id)
		if err != nil {
			return nil, fmt.Errorf("the topics of a project: %w", err)
		}
		if reads {
			out.Topics = &counted
		}
	}
	return out, nil
}

// above is a project and the ones above it the reader can open.
func above(ctx context.Context, actor project.Actor, own *project.Opened, tree Tree) ([]project.Summary, error) {
	summaries := []project.Summary{{Project: own.Project, Role: own.Role}}
	for _, up := range own.Chain[1:] {
		p, err := tree.Open(ctx, actor, up, project.RoleViewer, "")
		if errors.Is(err, project.ErrNotFound) {
			break // a project above one the reader cannot open is not shown either
		}
		if err != nil {
			return nil, err
		}
		if len(summaries) == 1 {
			summaries[0].Parent = p.Project.Name
		}
		summaries = append(summaries, project.Summary{Project: p.Project, Role: p.Role})
	}
	return summaries, nil
}

// measure reads the projects under id level by level.
func (h *Header) measure(ctx context.Context, id string, below Below) error {
	under := []string{id}
	for len(under) > 0 && h.Height <= project.MaxDepth {
		kids, err := below(ctx, under)
		if err != nil {
			return fmt.Errorf("the projects under a project: %w", err)
		}
		under = under[:0:0]
		for _, k := range kids {
			if k.ParentID == id {
				h.SubProjects = append(h.SubProjects, project.Ref{ID: k.ID, Name: k.Name, Status: k.Status})
			}
			under = append(under, k.ID)
		}
		if len(kids) > 0 {
			h.Height++
		}
	}
	return nil
}
