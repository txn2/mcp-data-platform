package notifylayer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifypeople"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/producedby"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
	"github.com/txn2/mcp-data-platform/pkg/notification"
	"github.com/txn2/mcp-data-platform/pkg/user"
)

// memDirectory is the user directory, by address.
type memDirectory struct {
	people []user.User
	err    error
	// total is how many matches the directory holds, when that is more than
	// it lists.
	total int
}

func (m *memDirectory) List(_ context.Context, f user.Filter) ([]user.User, int, error) {
	if m.err != nil {
		return nil, 0, m.err
	}
	var out []user.User
	for _, p := range m.people {
		for _, column := range []string{p.Email, p.FirstName, p.LastName} {
			if strings.Contains(strings.ToLower(column), strings.ToLower(f.Query)) {
				out = append(out, p)
				break
			}
		}
	}
	return out, max(len(out), m.total), nil
}

func (m *memDirectory) Get(_ context.Context, email string) (*user.User, error) {
	if m.err != nil {
		return nil, m.err
	}
	for _, p := range m.people {
		if p.Email == email {
			return &p, nil
		}
	}
	return nil, user.ErrNotFound
}

// memGrants is memShares as assetshare reads it, safe for grants made at once.
type memGrants struct {
	mu sync.Mutex
	*memShares
	failFor string
}

func (g *memGrants) Insert(ctx context.Context, s *portaldomain.Share) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failFor != "" && s.SharedWithEmail == g.failFor {
		return errors.New("down")
	}
	return g.memShares.Insert(ctx, s)
}

func (g *memGrants) ListByAsset(ctx context.Context, id string) ([]portaldomain.Share, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.memShares.ListByAsset(ctx, id)
}

func (*memGrants) ListByCollection(context.Context, string) ([]portaldomain.Share, error) {
	return nil, nil
}

func (*memGrants) ListByPrompt(context.Context, string) ([]portaldomain.Share, error) {
	return nil, nil
}

func (*memGrants) SetPermission(context.Context, string, portaldomain.SharePermission) error {
	return errors.New("an existing permission was changed")
}

// peopleFixture is the notify tool where the analyst may message people.
type peopleFixture struct {
	h      *Handle
	queue  *memQueue
	shares *memShares
	grants *memGrants
	dir    *memDirectory
	// openTo are the people who can open the asset already.
	openTo []string
	allow  bool
	share  bool
}

func newPeople(t *testing.T) *peopleFixture {
	t.Helper()
	f := &peopleFixture{allow: true, share: true, openTo: []string{"dana@example.com"}, dir: &memDirectory{people: []user.User{
		{Email: "analyst@example.com", FirstName: "Ana", LastName: "Lyst"},
		{Email: "dana@example.com", FirstName: "Dana", LastName: "Reyes"},
		{Email: "sam.lee@example.com", FirstName: "Sam", LastName: "Lee"},
		{Email: "sam.oak@example.com", FirstName: "Sam", LastName: "Oak"},
		{Email: "key@apikey.local", FirstName: "Robot"},
	}}}
	f.h, f.queue, f.shares = shareHandle(t, ownedAsset(), func(c *Config) {
		shares, ok := c.Shares.(*memShares)
		require.True(t, ok)
		f.grants = &memGrants{memShares: shares}
		c.Grants = f.grants
		c.Directory = f.dir
		c.MessagingAllowed = func(p string) bool { return f.allow && p == "analyst" }
		c.SharingAllowed = func(string) bool { return f.share }
		c.CanOpen = func(_ context.Context, email, assetID string) bool {
			return assetID == "a1" && slices.Contains(f.openTo, email)
		}
	})
	return f
}

// asset is the stored asset every publish names.
func (f *peopleFixture) asset(t *testing.T) *portaldomain.Asset {
	t.Helper()
	assets, ok := f.h.cfg.Assets.(*memAssets)
	require.True(t, ok)
	return assets.asset
}

// call runs one call written as JSON under ctx.
func (f *peopleFixture) call(ctx context.Context, t *testing.T, args string) *mcp.CallToolResult {
	t.Helper()
	var in notifyInput
	require.NoError(t, json.Unmarshal([]byte(args), &in))
	res, _, err := f.h.handle(ctx, in)
	require.NoError(t, err)
	return res
}

func (f *peopleFixture) recipients() []string {
	out := make([]string, 0, len(f.queue.rows))
	for _, r := range f.queue.rows {
		out = append(out, r.Recipient)
	}
	slices.Sort(out)
	return out
}

func TestSendToPeople_EveryFormOfPeople(t *testing.T) {
	for _, tc := range []struct{ form, people string }{
		{"an address", `"dana@example.com"`},
		{"a name", `"Dana Reyes"`},
		{"a list", `["dana@example.com"]`},
		{"a string of JSON", `"[\"Dana Reyes\", \"DANA@example.com\"]"`},
		{"an address with a name", `["Dana Reyes <dana@example.com>"]`},
	} {
		t.Run(tc.form, func(t *testing.T) {
			f := newPeople(t)
			res := f.call(asAnalyst(t), t, `{"action":"send","title":"Hi","body":"b","people":`+tc.people+`}`)
			require.False(t, res.IsError, resultText(t, res))
			assert.Equal(t, []string{"dana@example.com"}, f.recipients())
			p := f.queue.rows[0].Payload
			assert.Equal(t, notification.KindMessage, p.Kind)
			assert.Equal(t, "analyst@example.com", p.Actor)
			assert.Equal(t, "Ana Lyst", p.People.SenderName)
			out := resultJSON(t, res)
			assert.Equal(t, "people", out["kind"])
			assert.Equal(t, float64(1), out["queued"])
			assert.Equal(t, []any{map[string]any{"person": "dana@example.com", "email": "immediate"}}, out["recipients"])
		})
	}
}

// Every refusal tells nobody and shares nothing.
func TestPeople_Refusals(t *testing.T) {
	long, err := json.Marshal(make([]string, notifypeople.MaxPerMessage+1))
	require.NoError(t, err)
	send := func(people string) string { return `{"action":"send","title":"t","people":` + people + `}` }
	publish := func(rest string) string {
		return `{"action":"publish","asset":"a1","people":["dana@example.com"]` + rest + `}`
	}
	for _, tc := range []struct{ name, args, want string }{
		{"one unknown address among known ones", send(`["dana@example.com","who@elsewhere.org"]`), `nobody in the user directory matches "who@elsewhere.org"`},
		{"an unknown name", send(`"Nobody Here"`), "an administrator can add an email channel"},
		{"an application's customer", send(`"buyer@elsewhere.org"`), "through an api connection to the application's email service: mcp:knowledge_page:platform-application-email"},
		{"a name two people have", send(`["Sam"]`), "Sam Lee <sam.lee@example.com>, Sam Oak <sam.oak@example.com>"},
		{"an identity with no mailbox", send(`"key@apikey.local"`), "nobody in the user directory"},
		{"a name of an identity with no mailbox", send(`"Robot"`), "nobody in the user directory"},
		{"an empty list", send(`[]`), "people names nobody"},
		{"too many", send(string(long)), "at most 50 people"},
		{"a number", send(`7`), "one address or name"},
		{"a number in the list", send(`["dana@example.com", 7]`), "entry 2"},
		{"a broken JSON string", send(`"[dana"`), "not a JSON list"},
		{"a channel as well", `{"action":"send","title":"t","channel":"list","people":"dana@example.com"}`, "not both"},
		{"neither", `{"action":"send","title":"t"}`, "name a channel"},
		{"neither, publishing", `{"action":"publish","asset":"a1","people":""}`, "name a channel"},
		{"no title", `{"action":"send","people":"dana@example.com"}`, "needs a title"},
		{"target", `{"action":"send","title":"t","people":"dana@example.com","target":"town"}`, "remove target: it applies to a channel"},
		{"data", `{"action":"send","title":"t","people":"dana@example.com","data":{"a":1}}`, "remove data: it applies to a channel"},
		{"reply_to", `{"action":"send","title":"t","people":"dana@example.com","reply_to":"x@example.com"}`, "remove reply_to: it applies to a channel"},
		{"access on a send", `{"action":"send","title":"t","people":"dana@example.com","access":"share"}`, "access applies to action=publish"},
		{"a bad repeat_after", `{"action":"send","title":"t","people":"dana@example.com","repeat_after":"soon"}`, "repeat_after"},
		{"a bad repeat_after, publishing", publish(`,"repeat_after":"soon"`), "repeat_after"},
		{"a missing attachment", `{"action":"send","title":"t","people":"dana@example.com","attachments":["nope"]}`, "no asset or resource"},
		{"signed_in", publish(`,"access":"signed_in"`), "posts a link to a channel"},
		{"public", publish(`,"access":"public"`), "posts a link to a channel"},
		{"an unknown access", publish(`,"access":"all"`), "must be share or existing"},
		{"expires_in", publish(`,"expires_in":"24h"`), "remove expires_in: it applies to a channel"},
		{"no such asset", `{"action":"publish","asset":"zz","people":"dana@example.com"}`, "no asset"},
		{"one unknown person, publishing", `{"action":"publish","asset":"a1","people":["sam.lee@example.com","who@elsewhere.org"]}`, "nobody in the user directory"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPeople(t)
			res := f.call(asAnalyst(t), t, tc.args)
			require.True(t, res.IsError, resultText(t, res))
			assert.Contains(t, refusalText(t, res), tc.want)
			assert.Empty(t, f.queue.rows, "a refused message reached somebody")
			assert.Empty(t, f.shares.shares, "a refused message shared the asset")
		})
	}
}

// refusalText is what a refusal says, in the bare form the middleware wraps or
// in the coded form of a message to someone outside the platform (#3576).
func refusalText(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	text := resultText(t, res)
	if !strings.HasPrefix(text, "{") {
		return text
	}
	msg, _ := resultJSON(t, res)["error"].(string)
	return msg
}

// A name looked up in a directory that held more than was read could be
// somebody else's, so it reaches nobody and gives nobody the asset.
func TestPeople_ANameThatMayBeSomebodyElsesReachesNobody(t *testing.T) {
	for _, name := range []string{"Sam Lee", "Dana", "Nobody Here"} {
		f := newPeople(t)
		f.dir.total = 900
		for _, args := range []string{
			`{"action":"send","title":"t","people":["dana@example.com","` + name + `"]}`,
			`{"action":"publish","asset":"a1","people":["dana@example.com","` + name + `"]}`,
		} {
			res := f.call(asAnalyst(t), t, args)
			require.True(t, res.IsError, name)
			assert.Contains(t, resultText(t, res), "name the person by email address")
			assert.NotContains(t, resultText(t, res), "nobody in the user directory")
		}
		assert.Empty(t, f.queue.rows, name)
		assert.Empty(t, f.shares.shares, name)
	}
}

func TestPeople_ThePersonaDecidesAndAnAdministratorAlwaysMay(t *testing.T) {
	f := newPeople(t)
	f.allow = false
	const args = `{"action":"send","title":"t","people":"dana@example.com"}`
	res := f.call(asAnalyst(t), t, args)
	require.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "not available to your persona")
	assert.Equal(t, false, resultJSON(t, f.call(asAnalyst(t), t, `{"action":"list"}`))["message_people"])
	assert.Empty(t, f.queue.rows)

	require.False(t, f.call(asAdmin(t), t, args).IsError)
	list := resultJSON(t, f.call(asAdmin(t), t, `{"action":"list"}`))
	assert.Equal(t, true, list["message_people"])
	assert.Equal(t, float64(100), list["people_per_hour"])

	f.h.cfg.MessagingAllowed = nil
	require.True(t, f.call(asAnalyst(t), t, args).IsError, "with no persona registry only an administrator may")
	f.h.cfg.Directory = nil
	res = f.call(asAdmin(t), t, args)
	assert.Contains(t, resultText(t, res), "no user directory")
}

// A message always has a person's name on it: a session signed in as nobody
// sends none.
func TestPeople_ASessionThatIsNobodySendsNothing(t *testing.T) {
	f := newPeople(t)
	for _, email := range []string{"", "service", "key@apikey.local"} {
		ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{UserEmail: email, PersonaName: "analyst"})
		res := f.call(ctx, t, `{"action":"send","title":"t","people":"dana@example.com"}`)
		require.True(t, res.IsError, email)
		assert.Contains(t, resultText(t, res), "is from a person")
	}
	require.True(t, f.call(context.Background(), t, `{"action":"send","title":"t","people":"dana@example.com"}`).IsError)
	assert.Empty(t, f.queue.rows)
}

// An automation's message is from the person it acts for, names the
// automation, and reaches that person when they are who it names.
func TestPublishToPeople_AnAutomationSendsItsOwnerTheirReport(t *testing.T) {
	f := newPeople(t)
	f.dir.people = f.dir.people[1:] // the owner has not been recorded
	f.openTo = nil
	ctx := middleware.WithPlatformContext(context.Background(), &middleware.PlatformContext{
		UserEmail: "script:weekly", UserID: "script:weekly", PersonaName: "analyst",
		OnBehalfOfEmail: "analyst@example.com", Source: middleware.SourceScript,
	})
	ctx = producedby.With(ctx, producedby.Producer{Kind: producedby.KindScript, ID: "scr_1", Label: "weekly"})
	res := f.call(ctx, t, `{"action":"publish","asset":"a1","people":"analyst@example.com","key":"w","repeat_after":"72h"}`)
	require.False(t, res.IsError, resultText(t, res))
	require.Equal(t, []string{"analyst@example.com"}, f.recipients())
	p := f.queue.rows[0].Payload
	assert.Equal(t, "analyst@example.com", p.Actor)
	assert.Equal(t, "weekly", p.People.Automation)
	assert.Equal(t, notifypeople.AccessHeld, p.People.Access)
	assert.Equal(t, notification.DocumentScriptPublished, p.Document.Type)
	gate := f.queue.gates[0]
	assert.Equal(t, "person:analyst@example.com:scr_1", gate.Channel)
	assert.Equal(t, 72*time.Hour, gate.Window)
	assert.Empty(t, f.shares.shares)
}

func TestPublishToPeople_GivesAccessToThoseWithoutIt(t *testing.T) {
	f := newPeople(t)
	res := f.call(asAnalyst(t), t, `{"action":"publish","asset":"a1","message":"Read this","people":["dana@example.com","Sam Lee"]}`)
	require.False(t, res.IsError, resultText(t, res))
	require.Len(t, f.shares.shares, 1, "only the person who could not open it is given access")
	s := f.shares.shares[0]
	assert.Equal(t, "sam.lee@example.com", s.SharedWithEmail)
	assert.Equal(t, portaldomain.PermissionViewer, s.Permission)
	assert.Nil(t, s.ExpiresAt)
	out := resultJSON(t, res)
	assert.Equal(t, "share", out["access"])
	assert.Equal(t, []any{
		map[string]any{"person": "dana@example.com", "email": "immediate", "access": "held"},
		map[string]any{"person": "sam.lee@example.com", "email": "immediate", "access": "given"},
	}, out["recipients"])
	p := f.queue.rows[0].Payload
	assert.Equal(t, "a1", p.ItemID)
	assert.Equal(t, "https://portal.example.com/portal/assets/a1", p.Link)
	assert.Contains(t, p.Document.Body, "Read this")
	assert.Contains(t, p.Document.Body, "numbers")
}

// Someone who cannot open the asset, and whom the caller could not share it
// with, is told nothing of it and is named in the answer.
func TestPublishToPeople_NeverTellsSomeoneWhoCannotOpenIt(t *testing.T) {
	for _, tc := range []struct {
		name, access, detail string
		set                  func(f *peopleFixture)
	}{
		{"existing", `,"access":"existing"`, "", func(*peopleFixture) {}},
		{"the persona withholds sharing", "", "nobody was given access", func(f *peopleFixture) { f.share = false }},
		{"the caller does not own it", "", "nobody was given access", func(f *peopleFixture) {
			f.asset(t).OwnerID, f.asset(t).OwnerEmail = "u9", "owner@example.com"
		}},
		{"shares cannot be written", "", "nobody was given access", func(f *peopleFixture) { f.h.cfg.Grants = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newPeople(t)
			tc.set(f)
			res := f.call(asAnalyst(t), t, `{"action":"publish","asset":"a1","people":["dana@example.com","Sam Lee"]`+tc.access+`}`)
			require.False(t, res.IsError, resultText(t, res))
			assert.Equal(t, []string{"dana@example.com"}, f.recipients())
			assert.Empty(t, f.shares.shares)
			out := resultJSON(t, res)
			assert.Equal(t, []any{map[string]any{"person": "sam.lee@example.com", "reason": "they cannot open the asset"}}, out["not_sent"])
			assert.Contains(t, out["detail"], "not sent to sam.lee@example.com: they cannot open the asset")
			assert.Contains(t, out["detail"], tc.detail)
			assert.Equal(t, "sam.lee@example.com", f.queue.rows[0].Payload.People.NotSent[0].Person)
		})
	}
}

func TestPublishToPeople_NobodyCanOpenIt(t *testing.T) {
	f := newPeople(t)
	res := f.call(asAnalyst(t), t, `{"action":"publish","asset":"a1","access":"existing","people":"Sam Lee"}`)
	require.False(t, res.IsError)
	out := resultJSON(t, res)
	assert.Equal(t, float64(0), out["queued"])
	assert.Contains(t, out["detail"], "nobody was sent this")
	assert.Empty(t, f.queue.rows)
}

// A publish that reaches nobody leaves nobody with access it gave.
func TestPublishToPeople_TakesBackTheAccessItGave(t *testing.T) {
	const args = `{"action":"publish","asset":"a1","key":"w","people":["Sam Lee","Sam Oak"]}`
	live := func(f *peopleFixture) int {
		n := 0
		for _, s := range f.shares.shares {
			if !s.Revoked {
				n++
			}
		}
		return n
	}
	t.Run("held back by its key", func(t *testing.T) {
		f := newPeople(t)
		f.queue.suppress = true
		out := resultJSON(t, f.call(asAnalyst(t), t, args))
		assert.Equal(t, true, out["suppressed"])
		assert.Contains(t, out["detail"], "repeat window")
		assert.Zero(t, live(f))
	})
	t.Run("over the cap", func(t *testing.T) {
		f := newPeople(t)
		f.queue.refuse = notification.ErrChannelOverCap
		res := f.call(asAnalyst(t), t, args)
		require.True(t, res.IsError)
		assert.Contains(t, resultText(t, res), "100 people")
		assert.Len(t, f.shares.shares, 2)
		assert.Zero(t, live(f))
	})
	t.Run("one share fails", func(t *testing.T) {
		f := newPeople(t)
		f.grants.failFor = "sam.oak@example.com"
		res := f.call(asAnalyst(t), t, args)
		require.True(t, res.IsError)
		assert.Contains(t, resultText(t, res), "giving sam.oak@example.com access failed")
		assert.Zero(t, live(f))
		assert.Empty(t, f.queue.rows)
	})
}

// A persona that may not share sends no files either: an attachment hands
// over a file as a share does.
func TestSendToPeople_AFileNeedsSharing(t *testing.T) {
	const args = `{"action":"send","title":"t","people":"dana@example.com","attachments":["a1"]}`
	f := newPeople(t)
	require.False(t, f.call(asAnalyst(t), t, args).IsError)
	assert.Len(t, f.queue.rows[0].Payload.Document.Attachments, 1)
	f = newPeople(t)
	f.share = false
	res := f.call(asAnalyst(t), t, args)
	require.True(t, res.IsError)
	assert.Contains(t, resultText(t, res), "cannot carry a file")
	assert.Empty(t, f.queue.rows)
}

func TestPeople_UnreadableDirectoryAndUnavailablePieces(t *testing.T) {
	f := newPeople(t)
	f.dir.err = errors.New("down")
	for _, who := range []string{"dana@example.com", "Dana Reyes"} {
		res := f.call(asAnalyst(t), t, fmt.Sprintf(`{"action":"send","title":"t","people":%q}`, who))
		require.True(t, res.IsError)
		assert.Contains(t, resultText(t, res), "failed; nobody was sent this")
	}
	f.dir.err = nil
	f.h.cfg.CanOpen = nil
	res := f.call(asAnalyst(t), t, `{"action":"publish","asset":"a1","people":"dana@example.com"}`)
	assert.Contains(t, resultText(t, res), "cannot tell who can open an asset")
	assert.Equal(t, "nobody was sent this: this deployment has no notification delivery", peopleDetail("", notifypeople.Result{Unavailable: true}))
	assert.Contains(t, peopleDetail("", notifypeople.Result{RateLimited: true}), "last minute")
	f.h.cfg.PeoplePerHour = 7
	assert.Equal(t, float64(7), resultJSON(t, f.call(asAnalyst(t), t, `{"action":"list"}`))["people_per_hour"])
}

// An asset in the trash is published to no one.
func TestPublish_ADeletedAssetIsNotPublished(t *testing.T) {
	f := newPeople(t)
	now := time.Now()
	f.asset(t).DeletedAt = &now
	for _, args := range []string{`{"action":"publish","asset":"a1","people":"dana@example.com"}`, `{"action":"publish","asset":"a1","channel":"list"}`} {
		res := f.call(asAnalyst(t), t, args)
		require.True(t, res.IsError)
		assert.Contains(t, resultText(t, res), "no asset")
	}
	assert.Empty(t, f.queue.rows)
}
