//go:build integration

package people_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/platform/people"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/pkg/middleware"
)

// Somebody whose address is stated as not verified has an account of their
// own. No access given to it stops what they own under the stated address, too,
// and never what another account owns under it.
func TestNoAccessStopsWhatIsOwnedUnderTheStatedAddress_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	exec := func(query string) {
		t.Helper()
		_, err := db.ExecContext(ctx, query)
		require.NoError(t, err)
	}
	r := people.NewResolver(people.NewStore(db))
	runs := func(address string) bool {
		t.Helper()
		require.NoError(t, r.Reload(ctx))
		return r.RunRefusal(address) == ""
	}
	exec(`INSERT INTO users (email, confirmed) VALUES ('pat@example.com', true), ('pat-1@unverified.local', true), ('dana@example.com', true), ('dana-1@unverified.local', true);
		INSERT INTO user_aliases (alias, email, added_by) VALUES ('p@example.com', 'pat@example.com', 'x');
		INSERT INTO identity_subjects (address, subject, from_person, stated, doubted) VALUES
			('pat-1@unverified.local', 's-pat', TRUE, 'p@example.com', TRUE),
			('dana-1@unverified.local', 's-other', TRUE, 'dana@example.com', TRUE), ('dana@example.com', 's-dana', TRUE, '', FALSE)`)
	assert.True(t, runs("pat@example.com"))

	exec(`UPDATE users SET no_access = TRUE WHERE email LIKE '%@unverified.local'`)
	assert.False(t, runs("pat-1@unverified.local"))
	assert.False(t, runs("pat@example.com"))
	assert.False(t, runs("P@example.com"), "whichever of their addresses it names")
	assert.True(t, runs("dana@example.com"), "that is another account's")

	exec(`UPDATE identity_subjects SET doubted = FALSE; INSERT INTO identity_subjects (address, subject, from_person) VALUES ('p@example.com', 's-pat', TRUE)`)
	assert.False(t, runs("pat@example.com"), "nor once the address is verified")

	verified := func(subject string) *middleware.UserInfo {
		return r.Resolve(&middleware.UserInfo{UserID: subject, Email: "p@example.com", AuthType: middleware.AuthTypeOIDC, Claims: map[string]any{"email_verified": true}})
	}
	assert.True(t, verified("s-pat").NoAccess)
	assert.False(t, verified("s-new").NoAccess, "somebody else who signs in with it is not refused")
	exec(`UPDATE identity_subjects SET subject = 's-new' WHERE address = 'p@example.com'`)
	assert.True(t, runs("pat@example.com"), "and what is owned under it is theirs from then on")

	exec(`UPDATE users SET no_access = FALSE`)
	exec(`UPDATE identity_subjects SET subject = 's-pat' WHERE address = 'p@example.com'`)
	assert.True(t, runs("pat@example.com"))
}

// Where the provider's addresses are trusted, nobody recorded earlier as not
// verified is left out until they sign in again.
func TestTrustingAddressesCorrectsTheRecordedOnes_RealDB(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	_, err := db.ExecContext(ctx, `INSERT INTO users (email, confirmed, email_verified) VALUES
		('pat@example.com', true, false), ('dana@example.com', true, true), ('lee@example.com', true, NULL), ('pat-1@unverified.local', true, false)`)
	require.NoError(t, err)
	store := people.NewStore(db)
	require.NoError(t, store.TrustAddresses(ctx))
	list, err := store.People(ctx)
	require.NoError(t, err)
	var unverified []string
	for _, p := range list {
		if p.Unverified {
			unverified = append(unverified, p.Email)
		}
	}
	assert.Equal(t, []string{"pat-1@unverified.local"}, unverified)
	require.NoError(t, db.Close())
	assert.Error(t, store.TrustAddresses(ctx))
}
