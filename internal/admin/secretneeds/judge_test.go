package secretneeds

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/botcheck"
	"github.com/txn2/mcp-data-platform/internal/scripttoken"
	"github.com/txn2/mcp-data-platform/internal/secretstore"
	"github.com/txn2/mcp-data-platform/pkg/persona"
)

func TestWhyASecretCannotBeUsed(t *testing.T) {
	personas := persona.NewRegistry()
	admin, analyst := &persona.Persona{Name: "admin", DisplayName: "Administrator"}, &persona.Persona{Name: "analyst", DisplayName: "Analyst"}
	require.NoError(t, personas.Register(admin))
	require.NoError(t, personas.Register(analyst))
	rules := Rules{Personas: personas, AdminPersona: "admin"}
	conn := Use{Kind: KindConnection, through: []string{"shop"}, value: true}
	script := Use{Kind: KindAutomation, through: []string{"shop"}, value: true, actsAs: analyst}
	allowed := secretstore.Secret{Name: "k", Kind: secretstore.KindValue, AllowConnections: []string{"shop"}}
	limited, codes := allowed, allowed
	limited.AllowPersonas = []string{"finance"}
	codes.Kind = secretstore.KindTOTP
	adminScript := script
	adminScript.actsAs = admin
	unknown := script
	unknown.through = nil

	for name, tc := range map[string]struct {
		use  Use
		sec  secretstore.Secret
		want string
	}{
		"a connection it is allowed for":           {conn, allowed, ""},
		"another connection":                       {Use{Kind: KindConnection, through: []string{"crm"}, value: true}, allowed, "may not send it"},
		"a connection serves everybody":            {conn, limited, "serves everybody, and this secret is only for some personas"},
		"a connection and codes":                   {conn, codes, "cannot sign in with codes"},
		"an automation it is allowed for":          {script, allowed, ""},
		"an automation of another persona":         {script, limited, "acts as Analyst, which may not use it"},
		"an administrator's automation":            {adminScript, limited, ""},
		"an automation that writes the other text": {script, codes, "still uses the text for a value, so it has to use {{totp:k}} now"},
		"an automation through another connection": {Use{Kind: KindAutomation, through: []string{"crm"}, value: true}, allowed, "may not send it through crm"},
		"a connection worked out in the run":       {unknown, allowed, ""},
		"signing":                                  {Use{Kind: KindAutomation, through: []string{scripttoken.SecretUse}, signs: true, value: true}, allowed, "may not sign with it"},
		"a bot check":                              {Use{Kind: KindBotCheck, through: []string{botcheck.SecretUse}, value: true}, allowed, "may not use it"},
	} {
		got := rules.Judge([]Use{tc.use}, tc.sec, nil)[0]
		if tc.want == "" {
			assert.Empty(t, got.Cannot, name)
			continue
		}
		require.Len(t, got.Cannot, 1, name)
		assert.Equal(t, tc.want, got.Cannot[0].Text, name)
	}
}

func TestARefusalIsOfTheValueThatWasEnteredBefore(t *testing.T) {
	refused := time.Now()
	use := []Use{{Kind: KindConnection, through: []string{"shop"}, value: true, refusedAt: refused}}
	sec := secretstore.Secret{Kind: secretstore.KindValue, AllowConnections: []string{"shop"}}
	before, after := refused.Add(-time.Hour), refused.Add(time.Hour)
	assert.True(t, Rules{}.Judge(use, sec, &before)[0].Refused)
	assert.True(t, Rules{}.Judge(use, sec, nil)[0].Refused, "when the value was entered is not known")
	assert.False(t, Rules{}.Judge(use, sec, &after)[0].Refused, "a value entered since was not tried")
	sec.Waiting = true
	assert.False(t, Rules{}.Judge(use, sec, nil)[0].Refused)
}

func TestTheSecretsAnAutomationNames(t *testing.T) {
	got := Uses{}
	got.source(asksOf(`def main():
    platform.call("api_invoke_endpoint", {"connection": "shop", "method": "GET", "path": "/", "headers": {"A": "{{secret:shop-key}}", "B": "{{totp:shop-mfa}}"}})
    token = platform.mint_token({"sub": "x"}, 60, secret="signer")
`), Use{Kind: KindAutomation, ID: "1", Name: "Nightly"})
	require.Len(t, got["shop-key"], 1)
	assert.Equal(t, "shop", got["shop-key"][0].Through())
	assert.True(t, got["shop-mfa"][0].AsksForCode())
	require.Len(t, got["signer"], 1)
	assert.Equal(t, scripttoken.SecretUse, got["signer"][0].Through())
}
