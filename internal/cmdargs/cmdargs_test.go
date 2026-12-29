package cmdargs

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRefusal(t *testing.T) {
	table := Table{"name": {"set", "run", "get"}, "dry_run": {"patch"}, "environment": {"set", "call"}}
	for sent, want := range map[string]string{
		``:                               "",
		`[]`:                             "",
		`{"command":"run","name":"x"}`:   "",
		`{"dry_run":null}`:               "",
		`{"later":1}`:                    "",
		`{"dry_run":false}`:              "run does not take dry_run, which is for patch. Nothing was done: send the call again without it.",
		`{"environment":"s3cret-value"}`: "run does not take environment, which is for call and set. Nothing was done: send the call again without it.",
		`{"environment":"", "dry_run":true}`: "run does not take dry_run, which is for patch; run does not take environment, which is for call and set. " +
			"Nothing was done: send the call again without it.",
	} {
		assert.Equal(t, want, table.Refusal("run", json.RawMessage(sent)), sent)
	}
	assert.Contains(t, table.Refusal("other", json.RawMessage(`{"name":"x"}`)), "for get, run and set")
}

func TestOnly(t *testing.T) {
	reads, schema := []string{"command", "site", "find"}, []string{"command", "site", "find", "hostname", "media"}
	for sent, want := range map[string]string{
		``:                                 "",
		`[]`:                               "",
		`{"command":"locate","site":"a"}`:  "",
		`{"hostname":null,"session_id":1}`: "",
		`{"media":[],"hostname":"s3cret"}`: "locate does not take hostname and media; it takes command, find and site. Nothing was done: send the call again without it.",
	} {
		assert.Equal(t, want, Only("locate", reads, schema, json.RawMessage(sent)), sent)
	}
}
