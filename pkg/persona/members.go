package persona

import (
	"context"

	"github.com/txn2/mcp-data-platform/pkg/user"
)

// Members lists the people a persona reaches: the confirmed people in the
// user directory whose recorded roles resolve to it, read a page at a time.
// A share addressed to a persona (#2089) and an alert routed to one (#2909)
// tell these people.
func (r *Registry) Members(ctx context.Context, users user.Store, name string) []string {
	members := make([]string, 0)
	r.eachMember(ctx, users, func(p, email string) {
		if p == name {
			members = append(members, email)
		}
	})
	return members
}

// MemberCounts is how many confirmed people each persona's roles resolve
// for, in one walk of the directory.
func (r *Registry) MemberCounts(ctx context.Context, users user.Store) map[string]int {
	n := make(map[string]int)
	r.eachMember(ctx, users, func(p, _ string) { n[p]++ })
	return n
}

// eachMember calls fn with the persona and address of every confirmed person
// in the directory whose recorded roles resolve to a persona, a page at a
// time. A page that cannot be read ends the walk.
func (r *Registry) eachMember(ctx context.Context, users user.Store, fn func(name, email string)) {
	if r == nil || users == nil {
		return
	}
	for offset := 0; ; offset += user.MaxListLimit {
		page, total, err := users.List(ctx, user.Filter{ConfirmedOnly: true, Limit: user.MaxListLimit, Offset: offset})
		if err != nil {
			return
		}
		for _, u := range page {
			// Someone holding several personas is a member of each (#3503).
			p, _ := r.GetForRoles(u.Roles)
			for _, held := range p.Held() {
				fn(held.Name, u.Email)
			}
		}
		if len(page) == 0 || offset+len(page) >= total {
			return
		}
	}
}
