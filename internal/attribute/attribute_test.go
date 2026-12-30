package attribute_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/attribute"
	"github.com/txn2/mcp-data-platform/internal/attribute/attributetest"
	"github.com/txn2/mcp-data-platform/internal/secretscan"
)

// table is each person's level by item; "*" is every item.
type table map[string]map[string]attribute.Level

func (l table) Levels(_ context.Context, who attribute.Who, _ string, ids []string) (map[string]attribute.Level, error) {
	out := map[string]attribute.Level{}
	for _, id := range ids {
		level := max(l[who.Email][id], l[who.Email]["*"])
		if level != attribute.None {
			out[id] = level
		}
	}
	return out, nil
}

func (table) Every(context.Context, string) ([]string, error) { return []string{"a", "b"}, nil }

var (
	ctx      = context.Background()
	lead     = attribute.Who{Email: "lead@example.com"}
	member   = attribute.Who{Email: "member@example.com"}
	viewer   = attribute.Who{Email: "viewer@example.com"}
	stranger = attribute.Who{Email: "stranger@example.com"}
	outside  = attribute.Who{Email: "lead@example.com", External: true}
	people   = table{
		"admin@example.com":  {"*": attribute.Manage},
		"lead@example.com":   {"a": attribute.Manage, "b": attribute.Manage},
		"member@example.com": {"a": attribute.Write},
		"viewer@example.com": {"a": attribute.Read, "b": attribute.Read},
	}
)

const project = attribute.KindProject

func service(t *testing.T) (*attribute.Service, *attributetest.Memory) {
	t.Helper()
	return attributetest.Service(t, people)
}

func raw(s string) attribute.Edit { return attribute.Edit{Attributes: json.RawMessage(s)} }

func filled(t *testing.T) *attribute.Service {
	t.Helper()
	s, _ := service(t)
	in := raw(`{"client-project": {"billing-code": "ACME-2041", "email": "Dana@EXAMPLE.com", "rate": {"amount": "185.5", "currency": "usd"},
		"start": "2026-11-03", "service-level": "prio", "phone-numbers": {"value": "+1 (212) 555-0134", "label": "Mobile"}, "warehouse": "trino"}}`)
	in.AddGroup = "client-project"
	require.NoError(t, s.Set(ctx, lead, project, "a", in))
	return s
}

// shown is an item's values by attribute, as who sees them.
func shown(t *testing.T, s *attribute.Service, who attribute.Who, id string) map[string][]string {
	t.Helper()
	card, err := s.Of(ctx, who, project, id)
	require.NoError(t, err)
	out := map[string][]string{}
	for _, g := range card.Groups {
		for _, a := range g.Attributes {
			out[a.Key] = []string{}
			for _, v := range a.Values {
				out[a.Key] = append(out[a.Key], v.Text)
			}
		}
	}
	return out
}

// TestValues_ByType: what each type takes, in what form it is read back, and
// the words a wrong one is refused in, which never repeat what was sent.
func TestValues_ByType(t *testing.T) {
	for _, tc := range []struct {
		at, sent, want, refused string
	}{
		{at: "client-project.billing-code", sent: `" ACME-2041 "`, want: "ACME-2041"},
		{at: "client-project.billing-code", sent: `2041`, want: "2041"},
		{at: "client-project.billing-code", sent: `"two\nlines"`, refused: "one line"},
		{at: "client-project.billing-code", sent: `"` + strings.Repeat("planted", 100) + `"`, refused: "at most 500"},
		{at: "client-project.billing-code", sent: `["a", "b"]`, refused: "holds one value"},
		{at: "client-project.billing-code", sent: `{"nested": "planted"}`, refused: "takes one value"},
		{at: "client-project.billing-code", sent: `{"value": "a", "label": "planted"}`, refused: "takes no label"},
		{at: "client-project.email", sent: `"Dana@EXAMPLE.com"`, want: "Dana@example.com"},
		{at: "client-project.email", sent: `"planted at example"`, refused: "Email"},
		{at: "client-project.email", sent: `{"value": "a@example.com", "note": "planted"}`, refused: "an entry is"},
		{at: "client-project.email", sent: `{"value": "a@example.com", "label": "` + strings.Repeat("x", 41) + `"}`, refused: "label is at most 40"},
		{at: "client-project.phone-numbers", sent: `"+44 20 7946 0958"`, want: "+44 20 7946 0958"},
		{at: "client-project.phone-numbers", sent: `"212 555 0134"`, refused: "Phone numbers"},
		{at: "client-project.start", sent: `"2026-11-03"`, want: "2026-11-03"},
		{at: "client-project.start", sent: `"11/03/2026"`, refused: "Start"},
		{at: "client-project.service-level", sent: `"PRIO"`, want: "Priority"},
		{at: "client-project.service-level", sent: `"planted"`, refused: "Service level is one of: Standard, Priority"},
		{at: "client-project.rate", sent: `{"amount": 185, "currency": "USD"}`, want: "185.00 USD"},
		{at: "client-project.rate", sent: `"1200 jpy"`, want: "1200 JPY"},
		{at: "client-project.rate", sent: `185`, refused: "Rate"},
		{at: "client-project.rate", sent: `{"amount": "1.005", "currency": "USD"}`, refused: "Rate"},
		{at: "client-project.rate", sent: `{"amount": 1, "currency": "ZZZ"}`, refused: "Rate"},
		{at: "client-project.sponsor", sent: `"Dana@Example.com"`, want: "dana@example.com"},
		{at: "client-project.sponsor", sent: `"planted"`, refused: "Sponsor"},
		{at: "project-details.goal", sent: `"First.\n\nSecond."`, want: "First.\n\nSecond."},
		{at: "project-details.goal", sent: `"` + strings.Repeat("planted", 2000) + `"`, refused: "at most 10000"},
		{at: "project-details.seats", sent: `12`, want: "12 people"},
		{at: "project-details.seats", sent: `"12 people"`, want: "12 people"},
		{at: "project-details.seats", sent: `12.5`, refused: "whole number"},
		{at: "project-details.distance", sent: `12.50`, want: "12.5 km"},
		{at: "project-details.distance", sent: `"planted"`, refused: "is a number"},
		{at: "project-details.public", sent: `true`, want: "Yes"},
		{at: "project-details.public", sent: `"no"`, want: "No"},
		{at: "project-details.public", sent: `"planted"`, refused: "Public"},
		{at: "project-details.contract", sent: `"https://example.com/contract"`, want: "https://example.com/contract"},
		{at: "project-details.contract", sent: `"http://example.com/planted"`, refused: "Contract"},
		{at: "project-details.contract", sent: `"javascript:planted"`, refused: "Contract"},
	} {
		t.Run(tc.at+" "+tc.sent[:min(len(tc.sent), 40)], func(t *testing.T) {
			s, _ := service(t)
			require.NoError(t, s.Set(ctx, lead, project, "a", attribute.Edit{AddGroup: "client-project"}))
			group, key, _ := strings.Cut(tc.at, ".")
			err := s.Set(ctx, lead, project, "a", raw(`{"`+group+`": {"`+key+`": `+tc.sent+`}}`))
			if tc.refused != "" {
				var r *attribute.RefusedError
				require.ErrorAs(t, err, &r)
				assert.Contains(t, r.Msg, tc.refused)
				assert.NotContains(t, r.Msg, "planted")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{tc.want}, shown(t, s, lead, "a")[key])
		})
	}
}

// TestSet_Forms: null, "" and [] clear a value; the argument is an object or a
// string holding one; anything else is refused whole.
func TestSet_Forms(t *testing.T) {
	for _, clear := range []string{`null`, `""`, `[]`} {
		s := filled(t)
		require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"billing-code": `+clear+`}}`)))
		assert.Empty(t, shown(t, s, member, "a")["billing-code"], clear)
	}
	s := filled(t)
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`"{\"client-project\": {\"billing-code\": \"X\"}}"`)))
	assert.Equal(t, []string{"X"}, shown(t, s, member, "a")["billing-code"])
	for _, bad := range []string{`[]`, `"nonsense"`, `{"client-project": "X"}`, `7`, `{`} {
		require.Error(t, s.Set(ctx, member, project, "a", raw(bad)), bad)
	}
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`""`)))
}

// TestLevels: what each level reads and sets. Someone who does not read the
// item is told there is none; an attribute one may not read is refused in the
// words a missing one is.
func TestLevels(t *testing.T) {
	s := filled(t)
	assert.Equal(t, []string{"185.50 USD"}, shown(t, s, lead, "a")["rate"])
	for _, who := range []attribute.Who{member, viewer} {
		assert.NotContains(t, shown(t, s, who, "a"), "rate")
	}
	for _, who := range []attribute.Who{stranger, outside} {
		_, err := s.Of(ctx, who, project, "a")
		require.ErrorIs(t, err, attribute.ErrNotFound)
		require.ErrorIs(t, s.Set(ctx, who, project, "a", raw(`{"client-project": {"billing-code": "X"}}`)), attribute.ErrNotFound)
		groups, err := s.Definitions(ctx, who, "")
		require.NoError(t, err)
		if who.External {
			assert.Empty(t, groups)
		}
	}
	require.ErrorIs(t, s.Set(ctx, viewer, project, "a", raw(`{"client-project": {"billing-code": "X"}}`)), attribute.ErrNotAllowed)
	require.ErrorIs(t, s.Set(ctx, member, project, "a", attribute.Edit{RemoveGroup: "client-project"}), attribute.ErrNotAllowed)

	hidden := s.Set(ctx, member, project, "a", raw(`{"client-project": {"rate": "1 USD"}}`))
	missing := s.Set(ctx, member, project, "a", raw(`{"client-project": {"none": "1 USD"}}`))
	require.Error(t, hidden)
	require.Error(t, missing)
	assert.Equal(t, strings.ReplaceAll(missing.Error(), "none", "rate"), hidden.Error())

	card, err := s.Of(ctx, lead, project, "b")
	require.NoError(t, err)
	assert.Equal(t, []attribute.GroupRef{{Key: "client-project", Label: "Client project", Description: "Work done for a client"}}, card.Addable)
	require.Len(t, card.Groups, 1, "the group on every project")
	card, err = s.Of(ctx, member, project, "a")
	require.NoError(t, err)
	assert.True(t, card.CanWrite)
	assert.False(t, card.CanManage)
	assert.Empty(t, card.Addable)
}

// TestGroups: adding and removing a group, whose values are kept unless they
// are cleared, and what each is refused for.
func TestGroups(t *testing.T) {
	s := filled(t)
	for _, tc := range []struct {
		in   attribute.Edit
		says string
	}{
		{attribute.Edit{AddGroup: "none"}, "there is no attribute group"},
		{attribute.Edit{AddGroup: "client-project"}, "already has"},
		{attribute.Edit{AddGroup: "project-details"}, "already has"},
		{attribute.Edit{RemoveGroup: "project-details"}, "on every project"},
		{attribute.Edit{RemoveGroup: "none"}, "does not have"},
	} {
		require.ErrorContains(t, s.Set(ctx, lead, project, "a", tc.in), tc.says)
	}
}

func TestGroups_KeepTheirValues(t *testing.T) {
	s := filled(t)
	remove, add := attribute.Edit{RemoveGroup: "client-project"}, attribute.Edit{AddGroup: "client-project"}
	require.NoError(t, s.Set(ctx, lead, project, "a", remove))
	assert.NotContains(t, shown(t, s, lead, "a"), "billing-code")
	require.NoError(t, s.Set(ctx, lead, project, "a", add))
	assert.Equal(t, []string{"ACME-2041"}, shown(t, s, lead, "a")["billing-code"])
	remove.Clear = true
	require.NoError(t, s.Set(ctx, lead, project, "a", remove))
	require.NoError(t, s.Set(ctx, lead, project, "a", add))
	assert.Empty(t, shown(t, s, lead, "a")["billing-code"])
}

func TestGroups_NamesTheKindsItAppliesTo(t *testing.T) {
	s, _ := service(t)
	err := s.Set(ctx, attributetest.Admin, "prompt", "x", attribute.Edit{AddGroup: "client-project"})
	require.ErrorContains(t, err, "can't be added to prompts; it applies to projects, sites and assets")
}

// TestSet_RefusesACredential: a value holding one is refused naming the
// attribute, and a person is someone in People.
func TestSet_RefusesACredential(t *testing.T) {
	s := filled(t)
	const planted = "kestrel-9f2c71aa04"
	s.Secrets = secretscan.Detector{Known: func(context.Context) ([]string, error) { return []string{planted}, nil }}
	for _, form := range []string{`{"billing-code": "` + planted + `"}`, `{"email": {"value": "a@example.com", "label": "` + planted + `"}}`} {
		err := s.Set(ctx, member, project, "a", raw(`{"client-project": `+form+`}`))
		require.Error(t, err, form)
		assert.NotContains(t, err.Error(), planted)
		assert.Contains(t, err.Error(), "not a place for a credential")
	}
	for _, form := range []string{
		`{"billing-code": "-----BEGIN PRIVATE KEY-----\nMIIEvQIBADANBgkq\n-----END PRIVATE KEY-----"}`,
		`{"email": "` + planted + `"}`,
		`{"email": {"value": "not an address", "label": "` + planted + `"}}`,
	} {
		err := s.Set(ctx, member, project, "a", raw(`{"client-project": `+form+`}`))
		require.ErrorContains(t, err, "not a place for a credential", "one the type would refuse too: "+form)
		assert.NotContains(t, err.Error(), planted)
	}
	s.Secrets = secretscan.Detector{}
	s.Person = func(_ context.Context, email string) (bool, error) {
		if email == "down@example.com" {
			return false, errors.New("down")
		}
		return email == "dana@example.com", nil
	}
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"sponsor": "dana@example.com"}}`)))
	require.ErrorContains(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"sponsor": "x@example.com"}}`)), "someone in People")
	require.ErrorContains(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"sponsor": "down@example.com"}}`)), "looking for a person")
	s.Person = func(context.Context, string) (bool, error) { return false, nil }
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"sponsor": "dana@example.com"}}`)), "one it holds stays")
}

// TestConnectionsSeen: a connection the reader does not see reads as set,
// without its name, and no filter finds it for them.
func TestConnectionsSeen(t *testing.T) {
	s := filled(t)
	card, err := s.Of(ctx, member, project, "a")
	require.NoError(t, err)
	i := slices.IndexFunc(card.Groups[0].Attributes, func(a attribute.View) bool { return a.Key == "warehouse" })
	assert.Equal(t, []attribute.ValueView{{Hidden: true}}, card.Groups[0].Attributes[i].Values)
	assert.Empty(t, holding(t, s, member, `{"client-project.warehouse": "trino"}`))
	s.ConnectionVisible = func(_ context.Context, _ attribute.Who, name string) bool { return name == "trino" }
	assert.Equal(t, []string{"trino"}, shown(t, s, member, "a")["warehouse"])
	assert.Equal(t, []string{"a"}, holding(t, s, member, `{"client-project.warehouse": "trino"}`))
}

func holding(t *testing.T, s *attribute.Service, who attribute.Who, filter string) []string {
	t.Helper()
	terms, err := s.Filter(ctx, who, json.RawMessage(filter))
	require.NoError(t, err, filter)
	return ids(t, s, who, terms)
}

func ids(t *testing.T, s *attribute.Service, who attribute.Who, terms []attribute.Term) []string {
	t.Helper()
	require.Len(t, terms, 1)
	got, err := s.Holding(ctx, who, terms[0])
	require.NoError(t, err)
	out := make([]string, 0, len(got))
	for _, m := range got {
		out = append(out, m.ItemID)
	}
	return out
}

// TestFilter_ManagersOnly: a filter on a managers-only attribute finds items
// for the people who manage them, and is refused to anyone else in the words
// an unknown attribute is, whatever it asks.
func TestFilter_ManagersOnly(t *testing.T) {
	s := filled(t)
	assert.Equal(t, []string{"a"}, holding(t, s, lead, `{"client-project.rate": "185.50 USD"}`))
	for _, who := range []attribute.Who{member, viewer, stranger, outside} {
		for _, test := range []string{`"185.50 USD"`, `{"op": "set"}`, `{"op": "not_set"}`, `{"op": "after", "value": "1 USD"}`} {
			_, refused := s.Filter(ctx, who, json.RawMessage(`{"client-project.rate": `+test+`}`))
			_, unknown := s.Filter(ctx, who, json.RawMessage(`{"client-project.none": `+test+`}`))
			require.Error(t, refused)
			require.Error(t, unknown)
			assert.Equal(t, strings.ReplaceAll(unknown.Error(), "none", "rate"), refused.Error())
		}
		groups, err := s.Definitions(ctx, who, "")
		require.NoError(t, err)
		text, err := json.Marshal(groups)
		require.NoError(t, err)
		assert.NotContains(t, string(text), `"rate"`)
	}
	groups, err := s.Definitions(ctx, lead, "site")
	require.NoError(t, err)
	require.Len(t, groups, 1)
	assert.True(t, slices.ContainsFunc(groups[0].Attributes, func(a attribute.Attribute) bool { return a.Key == "rate" }))
}

// TestNameInARefusal: a value sent where a name goes is not repeated, since a
// refusal is kept in the audit log, and a name is.
func TestNameInARefusal(t *testing.T) {
	s := filled(t)
	for _, raw := range []string{`{"dana@example.com": "x"}`, `{"client-project.+1 555 0100": "x"}`, `{"dana@example.com": {"op": "is", "for": 1}}`} {
		_, err := s.Filter(ctx, lead, json.RawMessage(raw))
		require.ErrorContains(t, err, "(not a name)")
		assert.NotContains(t, err.Error(), "dana")
		assert.NotContains(t, err.Error(), "555")
	}
	for _, in := range []attribute.Edit{
		{Attributes: json.RawMessage(`{"client-project": {"dana@example.com": "x"}}`)},
		{Attributes: json.RawMessage(`{"dana@example.com": {"email": "x"}}`)},
		{AddGroup: "dana@example.com"},
		{RemoveGroup: "dana@example.com"},
	} {
		err := s.Set(ctx, lead, "project", "a", in)
		require.ErrorContains(t, err, "(not a name)")
		assert.NotContains(t, err.Error(), "dana")
	}
	_, err := s.Filter(ctx, lead, json.RawMessage(`{"client-project.none": "x"}`))
	require.ErrorContains(t, err, `"client-project.none" is not an attribute`)
}

// TestFilter_Refusals: what a filter is refused for, without the value.
func TestFilter_Refusals(t *testing.T) {
	s := filled(t)
	for filter, says := range map[string]string{
		`[]`:                              "attributes is an object",
		`"nonsense"`:                      "attributes is an object",
		`{"client-project.start": "now"}`: "Start",
		`{"client-project.start": {"op": "near", "value": "x"}}`:                                            "op is one of",
		`{"client-project.start": {"op": "is", "until": "x"}}`:                                              "a test takes",
		`{"client-project.start": {"op": "between"}}`:                                                       "to compare with",
		`{"client-project.start": {"op": "contains", "value": "20"}}`:                                       "by its value",
		`{"client-project.billing-code": {"op": "contains", "value": ""}}`:                                  "the text to find",
		`{"client-project.billing-code": {"op": "after", "value": "A"}}`:                                    "no order",
		`{"client-project.billing-code": ""}`:                                                               "names a value",
		`{"client-project.service-level": "planted"}`:                                                       "is one of",
		`{"project-details.goal": "x"}`:                                                                     "found by its words",
		`{"project-details.seats": [1, 2]}`:                                                                 "one value, or between two",
		`{"client-project.rate": {"op": "between", "from": "1 USD", "to": "2 EUR"}}`:                        "one currency",
		`{"a.a":1,"a.b":1,"a.c":1,"a.d":1,"a.e":1,"a.f":1,"a.g":1,"a.h":1,"a.i":1,"a.j":1,"a.k":1,"a.l":1}`: "at most 10",
	} {
		_, err := s.Filter(ctx, lead, json.RawMessage(filter))
		require.ErrorContains(t, err, says, filter)
		assert.NotContains(t, err.Error(), "planted")
	}
	terms, err := s.Filter(ctx, lead, nil)
	require.NoError(t, err)
	assert.Empty(t, terms)
}

// TestNotSet finds the items carrying the group that hold no value, only among
// the ones the caller reads.
func TestNotSet(t *testing.T) {
	s := filled(t)
	assert.Equal(t, []string{"a", "b"}, holding(t, s, lead, `{"project-details.goal": {"op": "not_set"}}`))
	assert.Equal(t, []string{"a"}, holding(t, s, member, `{"project-details.goal": {"op": "not_set"}}`))
	assert.Equal(t, []string{"a"}, holding(t, s, lead, `{"client-project.sponsor": {"op": "not_set"}}`), "b does not carry the group")
	assert.Empty(t, holding(t, s, lead, `{"client-project.billing-code": {"op": "not_set"}}`))
}

// TestAddress: an address spells out a value every reader sees and names any
// other by its id, which finds nothing more than the value would.
func TestAddress(t *testing.T) {
	s := filled(t)
	at := func(who attribute.Who, parts ...string) []string {
		t.Helper()
		terms, err := s.Address(ctx, who, parts)
		require.NoError(t, err, parts)
		return ids(t, s, who, terms)
	}
	assert.Equal(t, []string{"a"}, at(member, "client-project.billing-code:is:acme-2041"))
	assert.Equal(t, []string{"a"}, at(member, "client-project.start:between:2026-11-01..2026-12-01"))
	assert.Equal(t, []string{"a"}, at(member, "client-project.service-level:is:standard|priority"))
	assert.Equal(t, []string{"a"}, at(member, "client-project.start:set:"))
	for _, spelled := range []string{
		"client-project.email:is:dana@example.com", "client-project.phone-numbers:is:+12125550134", "client-project.rate:is:185.50 USD", "client-project.email:contains:dana",
		"client-project.rate:between:185.50 USD..185.50 USD", "client-project.rate:after:100 USD", "client-project.rate:before:200 USD",
	} {
		_, err := s.Address(ctx, lead, []string{spelled})
		require.ErrorContains(t, err, "by its id")
	}
	email, err := s.ValueID(ctx, member, "client-project.email", "dana@example.com")
	require.NoError(t, err)
	require.NotEmpty(t, email)
	assert.Equal(t, []string{"a"}, at(member, "client-project.email:id:"+email))
	rate, err := s.ValueID(ctx, lead, "client-project.rate", "185.50 USD")
	require.NoError(t, err)
	assert.Equal(t, []string{"a"}, at(lead, "client-project.rate:id:"+rate))
	assert.Equal(t, []string{"a"}, at(lead, "client-project.rate:set:"))
	_, err = s.ValueID(ctx, member, "client-project.rate", "185.50 USD")
	require.Error(t, err)
	none, err := s.ValueID(ctx, stranger, "client-project.email", "dana@example.com")
	require.NoError(t, err)
	assert.Empty(t, none, "a value on no item the caller sees has no id to give")
	assert.Empty(t, at(member, "client-project.email:id:"+rate), "another attribute's value")
	assert.Empty(t, at(member, "client-project.email:id:atv_none"))
	_, err = s.Address(ctx, lead, []string{"project-details.goal:id:atv_x"})
	require.ErrorContains(t, err, "found by its words")
}

// TestFound: a search's words find readers-level values, options by any of
// their spellings, on the items its caller reads.
func TestFound(t *testing.T) {
	s := filled(t)
	find := func(who attribute.Who, words string) []attribute.Match {
		got, err := s.Found(ctx, who, words, 10)
		require.NoError(t, err)
		return got
	}
	require.Len(t, find(viewer, "acme-2041"), 1)
	assert.Equal(t, "Billing code", find(viewer, "acme-2041")[0].Label)
	assert.Equal(t, "Priority", find(viewer, "the prio clients")[0].Text)
	for _, none := range []struct {
		who   attribute.Who
		words string
	}{{stranger, "acme-2041"}, {outside, "acme-2041"}, {lead, " "}, {lead, "185.50"}} {
		assert.Empty(t, find(none.who, none.words), none.words)
	}
}

// TestFound_AmongItemsNotRead: matching values on items the searcher does not
// read never crowd out the one on an item they do, and no more than the limit
// are answered.
func TestFound_AmongItemsNotRead(t *testing.T) {
	s, _ := service(t)
	edit := raw(`{"client-project": {"billing-code": "acme"}}`)
	edit.AddGroup = "client-project"
	for i := range 40 {
		require.NoError(t, s.Set(ctx, attributetest.Admin, project, fmt.Sprintf("other-%d", i), edit))
	}
	require.NoError(t, s.Set(ctx, lead, project, "a", edit))
	got, err := s.Found(ctx, viewer, "acme", 5)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "a", got[0].ItemID)
	got, err = s.Found(ctx, attributetest.Admin, "acme", 5)
	require.NoError(t, err)
	assert.Len(t, got, 5)
}

// TestRecords: the audit record and an item's history name what changed and
// hold no value.
func TestRecords(t *testing.T) {
	s, _ := service(t)
	var told []string
	var history []attribute.Changed
	s.Record = func(_ context.Context, _ attribute.Who, action string, detail map[string]any) {
		text, err := json.Marshal(detail)
		assert.NoError(t, err)
		told = append(told, action+" "+string(text))
	}
	s.History = func(_ attribute.Who, c attribute.Changed) func(context.Context, *sql.Tx) error {
		history = append(history, c)
		return nil
	}
	require.NoError(t, s.Set(ctx, lead, project, "a", attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"billing-code": "planted", "rate": "77 USD"}}`)}))
	require.NoError(t, s.Set(ctx, lead, project, "a", attribute.Edit{RemoveGroup: "client-project", Clear: true}))
	require.NoError(t, s.Set(ctx, lead, project, "a", attribute.Edit{}))
	require.NoError(t, s.Set(ctx, lead, project, "a", raw(`"{}"`)))
	require.NoError(t, s.Set(ctx, lead, project, "a", raw(`{"client-project": {}}`)))
	require.Len(t, told, 2, "an edit that changes nothing records nothing")
	assert.Equal(t, `set_attributes {"attributes_set":["client-project.billing-code","client-project.rate"],"group_added":"client-project","item":"a","kind":"project"}`, told[0])
	assert.Equal(t, `set_attributes {"cleared":true,"group_removed":"client-project","item":"a","kind":"project"}`, told[1])
	require.Len(t, history, 2)
	assert.True(t, history[0].Attributes[1].ManagersOnly)
	text, err := json.Marshal(history)
	require.NoError(t, err)
	assert.NotContains(t, string(text)+strings.Join(told, ""), "planted")
}

// TestViews: several items at once, each as its reader sees it, with only
// what they hold or only what lists show.
func TestViews(t *testing.T) {
	s := filled(t)
	views, err := s.Views(ctx, member, project, []string{"a", "b"})
	require.NoError(t, err)
	require.Len(t, views, 1, "b is not the member's to read")
	held := attribute.Held(views["a"])
	require.Len(t, held, 1)
	assert.Equal(t, 6, held[0].Held)
	assert.Len(t, held[0].Attributes, 6)
	list := attribute.InLists(views["a"])
	require.Len(t, list, 1)
	assert.Equal(t, "billing-code", list[0].Key)
	assert.Empty(t, attribute.Held(views["none"]))
	none, err := s.Views(ctx, member, project, nil)
	require.NoError(t, err)
	assert.Empty(t, none)
}

// TestPlanNew: an item about to be made is planned as its maker will manage
// it, and a plan that changes nothing writes nothing.
func TestPlanNew(t *testing.T) {
	s, _ := service(t)
	p, err := s.PlanNew(ctx, stranger, project, "new", attribute.Edit{AddGroup: "client-project", Attributes: json.RawMessage(`{"client-project": {"rate": "1 USD"}}`)})
	require.NoError(t, err)
	require.NoError(t, p.Write(ctx))
	assert.Equal(t, []string{"1.00 USD"}, shown(t, s, attributetest.Admin, "new")["rate"])
	p, err = s.PlanNew(ctx, stranger, project, "new", attribute.Edit{})
	require.NoError(t, err)
	require.NoError(t, p.Write(ctx))
	_, err = s.PlanNew(ctx, stranger, project, "new", raw(`{"none": {"x": 1}}`))
	require.Error(t, err)
	_, err = s.PlanNew(ctx, outside, project, "new", raw(`{"client-project": {"billing-code": "x"}}`))
	require.ErrorContains(t, err, "not available to you", "refused, never dropped in silence")
}

// TestStoreDown: every read and write answers the store's error.
func TestStoreDown(t *testing.T) {
	s, m := service(t)
	terms, err := s.Filter(ctx, lead, json.RawMessage(`{"client-project.billing-code": "x"}`))
	require.NoError(t, err)
	m.Err = errors.New("down")
	for what, call := range map[string]func() error{
		"of":      func() error { _, err := s.Of(ctx, lead, project, "a"); return err },
		"views":   func() error { _, err := s.Views(ctx, lead, project, []string{"a"}); return err },
		"set":     func() error { return s.Set(ctx, lead, project, "a", raw(`{"a": {"b": 1}}`)) },
		"filter":  func() error { _, err := s.Filter(ctx, lead, json.RawMessage(`{"a.b": 1}`)); return err },
		"holding": func() error { _, err := s.Holding(ctx, lead, terms[0]); return err },
		"found":   func() error { _, err := s.Found(ctx, lead, "x", 1); return err },
		"groups":  func() error { _, err := s.Definitions(ctx, lead, ""); return err },
		"catalog": func() error { _, err := s.Catalog(ctx, attributetest.Admin); return err },
		"group": func() error {
			_, err := s.SaveGroup(ctx, attributetest.Admin, attribute.Group{Label: "X", Kinds: []string{"site"}}, true)
			return err
		},
		"attribute": func() error {
			_, err := s.SaveConfirmed(ctx, attributetest.Admin, "client-project", attribute.Attribute{Label: "X", Type: "text"}, nil)
			return err
		},
		"merge": func() error {
			_, err := s.Merge(ctx, attributetest.Admin, "client-project.service-level", "a", "b")
			return err
		},
		"order":  func() error { return s.OrderGroups(ctx, attributetest.Admin, nil) },
		"order2": func() error { return s.OrderAttributes(ctx, attributetest.Admin, "client-project", nil) },
	} {
		require.ErrorIs(t, call(), m.Err, what)
	}
}

// TestAPersonWhoLeftIsSaidToHaveLeft (#3328): on a person, and not on an
// address that is kept as text for an email.
func TestAPersonWhoLeftIsSaidToHaveLeft(t *testing.T) {
	s := filled(t)
	require.NoError(t, s.Set(ctx, member, project, "a", raw(`{"client-project": {"sponsor": "gone@example.com", "email": "gone@example.com"}}`)))
	left := func() (out []string) {
		card, err := s.Of(ctx, member, project, "a")
		require.NoError(t, err)
		for _, a := range card.Groups[0].Attributes {
			for _, v := range a.Values {
				if v.Left {
					out = append(out, a.Key)
				}
			}
		}
		return out
	}
	assert.Empty(t, left(), "without a directory nobody has left")
	s.Left = func(email string) bool { return email == "gone@example.com" }
	assert.Equal(t, []string{"sponsor"}, left())
	s.Left = func(string) bool { return false }
	assert.Empty(t, left())
}
