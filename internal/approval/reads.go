package approval

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

// PortalLink is the portal address that opens one request (#2725), whatever
// its status, or the Approvals page for no id; empty when the deployment has
// no public address. The page is the request's own, which the people it names
// and its requester open whatever their portal areas (#2907). It names the
// request and nothing else: the address opens the page, and deciding takes a
// signed-in person who may (#3174).
func PortalLink(baseURL, requestID string) string {
	if requestID == "" {
		return notification.PortalLink(baseURL, "/approvals")
	}
	return notification.PortalLink(baseURL, "/approvals/"+url.PathEscape(requestID))
}

// PlanCall is one recorded call of a plan as the people who may decide it read
// it.
type PlanCall struct {
	// Number is its place in the plan, from 1, and Of how many the plan has.
	Number     int    `json:"number" example:"1"`
	Of         int    `json:"of" example:"5"`
	Kind       string `json:"kind" example:"call"`
	Operation  string `json:"operation" example:"addMembers"`
	Route      string `json:"route,omitempty" example:"POST /lists/{id}/members"`
	Connection string `json:"connection,omitempty" example:"acme-mailing"`
	Items      int    `json:"items" example:"500"`
	// Arguments are what the call sends, as indented JSON. A stored secret is
	// the placeholder the script wrote.
	Arguments string `json:"arguments" example:"{\n  \"body\": {}\n}"`
	// Truncated is whether Arguments stops short of the whole.
	Truncated bool `json:"truncated"`
	// Files is the version of each stored file it sends, by reference.
	Files map[string]int `json:"files,omitempty"`
}

// PlanReader reads the recorded calls of a plan while it is kept.
type PlanReader interface {
	Call(ctx context.Context, requestID string, n int) (*PlanCall, error)
}

var (
	// ErrPlanNotKept is a plan whose calls cannot be read: it has ended, or
	// may not be kept.
	ErrPlanNotKept = errors.New("the plan's recorded calls are not kept: they are deleted when a request ends, and a connection that keeps " +
		"nothing of what callers send has none")
	// ErrNoPlanCall is a number the plan has no call for.
	ErrNoPlanCall = errors.New("the plan records no such call")
)

// PlanCall is the n-th recorded call of a plan, for whoever may read its
// request.
func (s *Service) PlanCall(ctx context.Context, actor Actor, id string, n int) (*PlanCall, error) {
	r, err := s.Get(ctx, actor, id)
	if err != nil {
		return nil, err
	}
	if r.SubjectKind != SubjectPlan || s.Plans == nil {
		return nil, ErrPlanNotKept
	}
	return s.Plans.Call(ctx, id, n)
}

// FileState is where one version of a file stands.
type FileState struct {
	Version int `json:"version" example:"7"`
	// Status is pending, approved or denied.
	Status    string     `json:"status" example:"approved"`
	DecidedBy string     `json:"decided_by,omitempty" example:"dana@example.com"`
	DecidedAt *time.Time `json:"decided_at,omitempty"`
	// RequestID is the request, for a reader who may open it.
	RequestID string `json:"request_id,omitempty" example:"apr_4c1f"`
}

// FileStates is where each version of a file somebody was asked about stands,
// newest first, of the versions the caller ctx carries may read. A file they
// may not read is ErrNotFound, as one that does not exist is.
func (s *Service) FileStates(ctx context.Context, actor Actor, reference string) ([]FileState, error) {
	reference = refscheme.Canon(strings.TrimSpace(reference))
	if _, _, ok := FileOf(reference); s.Opens == nil || !ok && !refscheme.IsResourceAddress(reference) {
		return nil, ErrNotFound
	}
	reference, err := s.Opens(ctx, reference, 0)
	if err != nil {
		return nil, err
	}
	kind, id, _ := FileOf(reference)
	all, err := s.fileRequests(ctx, kind, id, 0)
	if err != nil {
		return nil, err
	}
	out := []FileState{}
	for _, r := range latest(all) {
		if _, err := s.Opens(ctx, reference, r.Version); errors.Is(err, ErrNotFound) {
			continue // no longer kept, or not one they are served
		} else if err != nil {
			return nil, err
		}
		out = append(out, r.fileState(actor))
	}
	return out, nil
}

// latest is the request each version stands by, newest version first: the
// first of its requests that was not ended without a decision.
func latest(all []Request) []*Request {
	out := []*Request{}
	seen := map[int]bool{}
	for i := range all {
		r := &all[i]
		if !seen[r.Version] && r.Status != StatusWithdrawn && r.Status != StatusExpired {
			seen[r.Version] = true
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *Request) int { return b.Version - a.Version })
	return out
}

// fileState is where the version r is about stands, as actor may see it.
func (r *Request) fileState(actor Actor) FileState {
	st := FileState{Version: r.Version, Status: r.Status, DecidedBy: r.DecidedBy, DecidedAt: r.DecidedAt}
	if mayRead(actor, r) {
		st.RequestID = r.ID
	}
	return st
}

// Disconnected are the requests among of, by id, that wait for a yes to calls
// on a connection that was deleted since. They can only be declined.
func (s *Service) Disconnected(ctx context.Context, of []*Request) map[string]bool {
	names := map[string][]string{}
	for _, r := range of {
		if used := r.connections(); r.Status == StatusPending && len(used) > 0 {
			names[r.ID] = used
		}
	}
	if s.Connections == nil || len(names) == 0 {
		return nil
	}
	have := s.Connections(ctx)
	if have == nil {
		return nil
	}
	out := map[string]bool{}
	for id, used := range names {
		out[id] = slices.ContainsFunc(used, func(name string) bool { return !have[name] })
	}
	return out
}

// connections names the connections of the calls r asks for. An output's group
// names where the output is written, which is no connection.
func (r *Request) connections() []string {
	if r.SubjectKind == SubjectCall && r.CallConnection != "" {
		return []string{r.CallConnection}
	}
	if r.Plan == nil {
		return nil
	}
	var out []string
	for _, g := range r.Plan.Groups {
		if g.Connection != "" && g.Kind != GroupOutput {
			out = append(out, g.Connection)
		}
	}
	return out
}

// stillConnected refuses approving calls on a connection that is gone.
func (s *Service) stillConnected(ctx context.Context, r *Request) error {
	if s.Disconnected(ctx, []*Request{r})[r.ID] {
		return refused("the connection was deleted since. There is nothing left to approve, so the request can only be declined")
	}
	return nil
}
