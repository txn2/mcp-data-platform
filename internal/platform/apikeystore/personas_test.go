package apikeystore

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/auth"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

// keyTable is the key store every replica reads.
type keyTable struct {
	NoopStore
	keys    []auth.APIKey
	err     error
	onRead  func()
	digests map[string]string
}

func (s *keyTable) HashedKeys(context.Context) ([]auth.APIKey, error) {
	if s.onRead != nil {
		s.onRead()
	}
	return s.keys, s.err
}

func (*keyTable) HoldsKey(context.Context, string, string) (bool, error) { return true, nil }

// recordingTable is a keyTable that keeps digests.
type recordingTable struct{ keyTable }

func (s *recordingTable) RecordKeyDigest(_ context.Context, name, _, digest string) error {
	s.digests[name] = digest
	return s.err
}

// answeredBy is the platform's own question of its registry.
func answeredBy(reg *persona.Registry) func([]string) bool {
	return func(roles []string) bool {
		_, ok := reg.GetForRoles(roles)
		return ok
	}
}

// TestWithPersonas_APeersKeyIsItsPersonaAtOnce: a key and its persona are
// stored by a peer, and this replica has been told of neither. The first
// request with the key is authenticated and its roles name the persona.
func TestWithPersonas_APeersKeyIsItsPersonaAtOnce(t *testing.T) {
	generated := strings.Repeat("ab", 32) // the form of a key the admin API makes
	reg := persona.NewRegistry()
	table := &keyTable{keys: []auth.APIKey{{Name: "feed", Roles: []string{"feed_role"}, KeyHash: "h", KeyDigest: auth.DigestKey(generated)}}}
	var within context.Context
	a := auth.NewAPIKeyAuthenticator(auth.APIKeyConfig{})
	a.SetHashedKeySource(WithPersonas(table, answeredBy(reg), func(ctx context.Context) {
		within = ctx
		require.NoError(t, reg.Register(&persona.Persona{Name: "feed", Roles: []string{"feed_role"}}))
	}))

	user, err := a.Authenticate(auth.WithToken(context.Background(), generated))
	require.NoError(t, err)
	got, ok := reg.GetForRoles(user.Roles)
	require.True(t, ok, "the key's role is answered by the persona stored with it")
	assert.Equal(t, "feed", got.Name)
	_, bounded := within.Deadline()
	assert.True(t, bounded, "the personas are read within the key lookup's own time limit")
}

// TestWithPersonas_ReadsThePersonasOnlyForAnUnansweredRole: the personas
// are read when a key in use holds a role none answers to, and after the keys.
func TestWithPersonas_ReadsThePersonasOnlyForAnUnansweredRole(t *testing.T) {
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, tc := range []struct {
		name string
		keys []auth.APIKey
		err  error
		want []string
	}{
		{"every role answered", []auth.APIKey{{Roles: []string{"known"}}}, nil, []string{"keys"}},
		{"a person's key has none", []auth.APIKey{{UserEmail: "a@example.com"}}, nil, []string{"keys"}},
		{"an expired key", []auth.APIKey{{Roles: []string{"new"}, ExpiresAt: &past}}, nil, []string{"keys"}},
		{"a role none answers to, after others", []auth.APIKey{{}, {Roles: []string{"known"}}, {Roles: []string{"new"}, ExpiresAt: &future}}, nil, []string{"keys", "personas"}},
		{"keys that cannot be read", []auth.APIKey{{Roles: []string{"new"}}}, errors.New("down"), []string{"keys"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			reg := persona.NewRegistry()
			require.NoError(t, reg.Register(&persona.Persona{Name: "known", Roles: []string{"known"}}))
			var read []string
			table := &keyTable{keys: tc.keys, err: tc.err, onRead: func() { read = append(read, "keys") }}
			keys, err := WithPersonas(table, answeredBy(reg), func(context.Context) { read = append(read, "personas") }).HashedKeys(context.Background())
			assert.ErrorIs(t, err, tc.err)
			assert.Equal(t, tc.want, read)
			if tc.err == nil {
				assert.Equal(t, tc.keys, keys)
			}
		})
	}
}

// TestWithPersonas_PassesDigestsOn: a store that keeps digests is still
// given them, and one that does not is left alone.
func TestWithPersonas_PassesDigestsOn(t *testing.T) {
	store := &recordingTable{keyTable{digests: map[string]string{}}}
	rec, ok := WithPersonas(store, nil, nil).(auth.DigestRecorder)
	require.True(t, ok)
	require.NoError(t, rec.RecordKeyDigest(context.Background(), "feed", "h", "d"))
	assert.Equal(t, map[string]string{"feed": "d"}, store.digests)
	store.err = errors.New("down")
	require.ErrorIs(t, rec.RecordKeyDigest(context.Background(), "feed", "h", "d"), store.err)

	plain, ok := WithPersonas(&keyTable{}, nil, nil).(auth.DigestRecorder)
	require.True(t, ok)
	assert.NoError(t, plain.RecordKeyDigest(context.Background(), "feed", "h", "d"))
}
