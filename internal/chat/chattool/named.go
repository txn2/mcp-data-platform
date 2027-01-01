package chattool

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/chat"
	"github.com/txn2/mcp-data-platform/internal/chat/chathttp"
	"github.com/txn2/mcp-data-platform/internal/refscheme"
	"github.com/txn2/mcp-data-platform/pkg/mcpcontext"
)

const (
	portalAPI     = "/api/v1/portal"
	chatsPath     = portalAPI + "/chats"
	messagesPath  = "messages"
	projectPrefix = "prj_"
	directPrefix  = "cht_"
)

// at is the path of a chat's route.
func at(id string, rest ...string) string {
	parts := append([]string{id}, rest...)
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return chatsPath + "/" + strings.Join(parts, "/")
}

// names reports whether a call names a chat.
func (in Input) names() bool { return in.Chat != "" || len(in.People) > 0 || in.Project != "" }

// named is the chat that a call names. send starts one between people who have none.
func (t *Tool) named(ctx context.Context, in Input, start bool) (*chat.Chat, error) {
	given := 0
	for _, is := range []bool{in.Chat != "", len(in.People) > 0, in.Project != ""} {
		if is {
			given++
		}
	}
	if given != 1 {
		return nil, say("name the chat with one of chat (its id, from list), people (names or addresses) or project (its id or name)")
	}
	if len(in.People) > 0 {
		return t.between(ctx, in.People, start)
	}
	id := in.Chat
	if in.Project != "" {
		var err error
		if id, err = t.project(ctx, in.Project); err != nil {
			return nil, err
		}
	}
	return get[*chat.Chat](ctx, t, at(id))
}

// project is the id of the project that is meant.
func (t *Tool) project(ctx context.Context, named string) (string, error) {
	named = strings.TrimPrefix(strings.TrimSpace(named), refscheme.Project)
	if strings.HasPrefix(named, projectPrefix) {
		return named, nil
	}
	found, err := get[struct {
		Projects []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"projects"`
	}](ctx, t, portalAPI+"/projects?status=any&q="+url.QueryEscape(named))
	if err != nil {
		return "", err
	}
	var same, near []string
	for _, p := range found.Projects {
		if strings.EqualFold(p.Name, named) {
			same = append(same, p.ID)
		}
		near = append(near, fmt.Sprintf("%s (%s)", p.Name, p.ID))
	}
	switch {
	case len(same) == 1:
		return same[0], nil
	case len(near) == 0:
		return "", say("there is no project called " + strconv.Quote(named) + " that the person you work for opens")
	case len(near) > offered:
		near = append(near[:offered], "and more")
	}
	return "", say("name one project by its id: " + strings.Join(near, ", "))
}

// between is the direct chat with the people that are named.
func (t *Tool) between(ctx context.Context, named []string, start bool) (*chat.Chat, error) {
	emails, err := t.addresses(ctx, named)
	if err != nil {
		return nil, err
	}
	if start {
		return put[*chat.Chat](ctx, t, http.MethodPost, chatsPath, chathttp.StartRequest{People: emails})
	}
	all, err := get[chathttp.List](ctx, t, chatsPath)
	if err != nil {
		return nil, err
	}
	if !all.Direct.On {
		return nil, say(all.Direct.Why)
	}
	slices.Sort(emails)
	for i := range all.Chats {
		if c := &all.Chats[i]; c.Kind == chat.KindDirect && slices.Equal(emails, sortedEmails(c.People)) {
			return c, nil
		}
	}
	return nil, say("the person you work for has no chat with " + strings.Join(emails, ", ") + " yet; send writes the first message of one")
}

func sortedEmails(people []chat.Person) []string {
	out := make([]string, 0, len(people))
	for _, p := range people {
		out = append(out, p.Email)
	}
	slices.Sort(out)
	return out
}

// somebody is a person of this platform.
type somebody struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	External  bool   `json:"external"`
}

func (p somebody) String() string {
	name := strings.TrimSpace(p.FirstName + " " + p.LastName)
	if name == "" {
		return p.Email
	}
	return name + " (" + p.Email + ")"
}

const (
	// peoplePage is how many people are looked through for a name.
	peoplePage = 100
	// offered is how many a refusal names.
	offered = 8
)

// addresses is the people a call names, each once. Every name that does not fit one
// person is said at once, and then nobody is written to.
func (t *Tool) addresses(ctx context.Context, named []string) ([]string, error) {
	var out, unclear []string
	for _, n := range named {
		n = strings.TrimSpace(n)
		if n == "" {
			continue
		}
		email := strings.ToLower(n)
		if !strings.Contains(n, "@") {
			var why string
			var err error
			if email, why, err = t.called(ctx, n); err != nil {
				return nil, err
			}
			if why != "" {
				unclear = append(unclear, why)
				continue
			}
		}
		if !slices.Contains(out, email) {
			out = append(out, email)
		}
	}
	if len(unclear) > 0 {
		return nil, say(strings.Join(unclear, " ") + " Nothing was sent. Ask the person you work for whom they mean, and name them by address.")
	}
	return out, nil
}

// called is the address of the one person with that name, or why there is not one.
func (t *Tool) called(ctx context.Context, name string) (email, why string, err error) {
	asked := parts(name)
	if len(asked) == 0 {
		return "", strconv.Quote(name) + " is not a name.", nil
	}
	longest := slices.MaxFunc(asked, func(a, b string) int { return cmp.Compare(utf8.RuneCountInString(a), utf8.RuneCountInString(b)) })
	found, err := get[struct {
		Users []somebody `json:"users"`
		Total int        `json:"total"`
	}](ctx, t, fmt.Sprintf("%s/users?confirmed=true&limit=%d&q=%s", portalAPI, peoplePage, url.QueryEscape(longest)))
	if err != nil {
		return "", "", err
	}
	same, near := sorted(ctx, found.Users, asked)
	unseen := found.Total > len(found.Users)
	switch {
	case len(same) == 1 && !unseen:
		return same[0].Email, "", nil
	case len(same) > 0:
		return "", fmt.Sprintf("%q can be %s.", name, listed(same, unseen)), nil
	case len(near) > 0:
		return "", fmt.Sprintf("Nobody here is called %q. It may be %s.", name, listed(near, unseen)), nil
	}
	return "", fmt.Sprintf("Nobody who signed in here is called %q.", name), nil
}

// sorted is those of people who have every word that was asked for in their name, and
// the others. The caller and people outside are neither.
func sorted(ctx context.Context, people []somebody, asked []string) (same, near []somebody) {
	me, _ := mcpcontext.GetCaller(ctx)
	for _, p := range people {
		switch {
		case p.External || strings.EqualFold(p.Email, me.Email):
		case p.has(asked):
			same = append(same, p)
		default:
			near = append(near, p)
		}
	}
	return same, near
}

// has reports whether every word that was asked for is one of the person's name or of
// their address.
func (p somebody) has(asked []string) bool {
	local, _, _ := strings.Cut(p.Email, "@")
	of := parts(p.FirstName + " " + p.LastName + " " + local)
	return !slices.ContainsFunc(asked, func(w string) bool { return !slices.Contains(of, w) })
}

// parts is the words of a name in lower case.
func parts(name string) []string {
	return strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsMark(r) && !unicode.IsDigit(r) && r != '\''
	})
}

func listed(people []somebody, more bool) string {
	if len(people) > offered {
		people, more = people[:offered], true
	}
	out := make([]string, 0, offered+1)
	for _, p := range people {
		out = append(out, p.String())
	}
	if more {
		out = append(out, "somebody else")
	}
	return strings.Join(out, " or ")
}
