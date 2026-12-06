package settingsapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const resolvePath = "/api/v1/admin/settings/alert-recipients/resolve"

// fakeDirectory holds the ops persona (one member), the empty night-shift
// persona, and one account.
type fakeDirectory struct{}

func (fakeDirectory) Personas(context.Context) []PersonaOption {
	return []PersonaOption{{Name: "night-shift", DisplayName: "Night shift"}, {Name: "ops", DisplayName: "Operations", People: 1}}
}

func (fakeDirectory) HasAccount(_ context.Context, email string) bool {
	return email == "lee@example.com"
}

// TestResolveRecipients is the recipients control's preview (#2909): who is
// told now, how many channels deliver, every persona with its people, and
// each problem a recipient can have; nothing is stored.
func TestResolveRecipients(t *testing.T) {
	store := opsChannelStore()
	store.channels["muted"] = notification.Channel{Name: "muted", Kind: notification.ChannelKindMattermost, Enabled: false}
	mux := testMux(Config{Channels: store, Recipients: recipientsChecker(t), Directory: fakeDirectory{}})

	res := doJSON(t, mux, http.MethodPost, resolvePath, map[string]any{
		"people":   []string{"Lee <LEE@example.com>", "vendor@partner.example"},
		"personas": []string{"ops", "night-shift", "old-ops"},
		"channels": []string{"ops", "muted", "gone"},
	})
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var v RecipientsView
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &v))
	assert.Equal(t, []string{"lee@example.com", "vendor@partner.example", "ana@example.com"}, v.People,
		"the addresses named and each persona member, once each")
	assert.Equal(t, 1, v.Channels)
	assert.Equal(t, []string{"old-ops"}, v.UnknownPersonas)
	assert.Equal(t, []string{"night-shift"}, v.EmptyPersonas)
	assert.Equal(t, []string{"gone"}, v.UnknownChannels)
	assert.Equal(t, []string{"muted"}, v.DisabledChannels)
	assert.Equal(t, []string{"vendor@partner.example"}, v.NoAccount)
	assert.Len(t, v.PersonaOptions, 2)

	res = doJSON(t, mux, http.MethodPost, resolvePath, map[string]any{})
	require.Equal(t, http.StatusOK, res.Code)
	assert.NotContains(t, res.Body.String(), "null", "every list is [], never null")

	assert.Equal(t, http.StatusBadRequest, doJSON(t, mux, http.MethodPost, resolvePath, map[string]any{"people": []string{"nope"}}).Code)
	assert.Equal(t, http.StatusBadRequest, doJSON(t, mux, http.MethodPost, resolvePath, map[string]any{"persons": []string{}}).Code)

	broken := newFakeChannels()
	broken.getErr = errors.New("db down")
	res = doJSON(t, testMux(Config{Channels: broken, Directory: fakeDirectory{}}), http.MethodPost, resolvePath, map[string]any{"channels": []string{"ops"}})
	assert.Equal(t, http.StatusInternalServerError, res.Code)

	res = doJSON(t, testMux(Config{Directory: fakeDirectory{}}), http.MethodPost, resolvePath, map[string]any{"people": []string{"a@example.com"}, "channels": []string{"ops"}})
	require.Equal(t, http.StatusOK, res.Code)
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &v))
	assert.Equal(t, []string{"a@example.com"}, v.People, "with no checker the addresses alone are told")
	assert.Equal(t, []string{"ops"}, v.UnknownChannels, "with no channel store no channel exists")

	assert.Equal(t, http.StatusNotFound, doJSON(t, testMux(Config{}), http.MethodPost, resolvePath, map[string]any{}).Code,
		"no directory, no preview")
}
