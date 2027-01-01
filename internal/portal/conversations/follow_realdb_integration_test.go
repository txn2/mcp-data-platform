//go:build integration

package conversations

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portalperm"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// TestMayHearRealDB (#3601): who may know that something was said is who reads it,
// and somebody else is told so in the same way as of a thing that does not exist.
func TestMayHearRealDB(t *testing.T) {
	f := newInbox(t)
	as := func(who string, p persona.PortalAccess) context.Context {
		ctx := access.ContextWithUser(context.Background(), &access.User{UserID: who, Email: who + "@example.com", Roles: []string{map[bool]string{true: "guest", false: "analyst"}[p.External]}})
		return portalperm.WithAccess(ctx, p)
	}
	member, guest, no := persona.FullPortalAccess(), persona.PortalAccess{External: true}, false
	for _, c := range []struct {
		who     string
		rights  persona.PortalAccess
		item    string
		threads []string
		want    bool
	}{
		{"priya", member, "asset:mine", []string{"t-mine"}, true},
		{"lena", member, "asset:mine", []string{"t-mine"}, false},
		{"priya", member, "asset:theirs", []string{"t-theirs"}, false},
		{"priya", member, "asset:gone", []string{"t-gone"}, false},
		{"zoe", member, "knowledge_page:kp", []string{"t-page"}, true},
		{"zoe", member, "knowledge_page:no-such", []string{"t-page"}, false},
		{"zoe", member, "nothing:kp", []string{"t-page"}, false},
		{"zoe", member, "kp", nil, false},
		{"guest", guest, "asset:mine", []string{"t-mine"}, false},
		{"guest", guest, "asset:mine", []string{"t-mine", "t-open"}, true},
		{"priya", persona.PortalAccess{Feedback: &no}, "asset:mine", []string{"t-mine"}, false},
	} {
		may, err := f.api.MayHear(as(c.who, c.rights), c.item, c.threads)
		require.NoError(t, err, "%s of %s", c.who, c.item)
		assert.Equal(t, c.want, may, "%s of %s %v", c.who, c.item, c.threads)
	}
	may, err := f.api.MayHear(context.Background(), "asset:mine", []string{"t-mine"})
	require.NoError(t, err)
	assert.False(t, may, "nobody is signed in")
	require.NoError(t, f.db.Close())
	_, err = f.api.MayHear(as("priya", member), "knowledge_page:kp", []string{"t-page"})
	assert.Error(t, err, "a check that could not be made is no answer")
}
