//go:build integration

package acceptance

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
)

// #3727: a path parameter's value reached the upstream with ":", "=", "&", "+",
// "$", "," and ";" as they are. OpenAPI has every character outside RFC 3986's
// unreserved set percent-encoded in a path parameter, and an upstream that
// checks answered 400.
//
// The threat model: the path a persona's route rules read must stay the one
// they were written against, or a rule stops matching when only the spelling
// of the request changes. The rules read the value as they did, so each of
// them answers as before, by operation and by method and path.
//
// The upstream and its connection are those of the #3728 criteria.
//
// Wire forms: operation_id, method and path are strings and path_params is an
// object of strings, the one form each schema admits. No criterion sends a
// body, the one parameter that admits two.

func shipment3727(ref string) map[string]any {
	return map[string]any{"operation_id": "listShipmentEvents", "path_params": map[string]any{"ref": ref}}
}

// Every reserved character of a value is percent-encoded, by every way a call
// names an operation, and the upstream reads the value that was given.
func TestIssue3727_EveryReservedCharacterOfAPathParameterIsPercentEncoded(t *testing.T) {
	u := newLogistics3728(t)
	const ref = "warehouse-7:a=b&c+d$e,f;g h/i"
	const sent = "warehouse-7%3Aa%3Db%26c%2Bd%24e%2Cf%3Bg%20h%2Fi"
	if read, err := url.PathUnescape(sent); err != nil || read != ref {
		t.Fatalf("%q reads as %q, %v", sent, read, err)
	}
	u.everyWay3728(shipment3727(ref), "/v2/shipments/"+sent+"/events")
	out := u.c.call("api_invoke_endpoint", u.args(shipment3727(ref)))
	body, _ := out["body"].(map[string]any)
	if body["path"] != "/v2/shipments/"+ref+"/events" {
		t.Errorf("the upstream read the path as %v", body["path"])
	}
	u.asked()
}

// The text of the path template is sent as it is: only the values are encoded.
func TestIssue3727_TheTemplatesOwnTextIsSentAsItIs(t *testing.T) {
	u := newLogistics3728(t)
	for _, tc := range []struct {
		operation string
		params    map[string]any
		want      string
	}{
		{"cancelJob", map[string]any{"id": "job:7"}, "/v2/jobs/job%3A7:cancel"},
		{"point", map[string]any{"lat": "34.05", "lon": "-118.24"}, "/v2/points/34.05,-118.24"},
	} {
		if refusal := u.invoke(u.c, map[string]any{"operation_id": tc.operation, "path_params": tc.params}); refusal != "" {
			t.Errorf("%s is refused: %s", tc.operation, refusal)
		}
		u.were(tc.operation, tc.want)
	}
}

// An email address is sent with %40, as since #3123, and a value that is
// already encoded is a value like any other.
func TestIssue3727_AnEmailAddressAndAnEncodedValue(t *testing.T) {
	u := newLogistics3728(t)
	for ref, want := range map[string]string{
		"ana@example.com": "/v2/shipments/ana%40example.com/events",
		"a%3Ab":           "/v2/shipments/a%253Ab/events",
	} {
		if refusal := u.invoke(u.c, shipment3727(ref)); refusal != "" {
			t.Errorf("%s is refused: %s", ref, refusal)
		}
		u.were(ref, want)
	}
}

// A route rule on a path with a colon in a parameter's value. One that allows
// answers as it did before the value was encoded, by operation and by method and
// path. One that denies refuses the path in every spelling an API reads as it.
func TestIssue3727_ARouteRuleHolds(t *testing.T) {
	u := newLogistics3728(t)
	o := &org2882{t: t, admin: u.c, stamp: strings.ToLower(unique1579())}
	byPath := func(path string) map[string]any { return map[string]any{"method": "GET", "path": path} }
	const readable, encoded = "/v2/shipments/wh:7/events", "/v2/shipments/wh%3A7/events"
	for label, rule := range map[string]struct {
		path             string
		op, plain, hexed bool // whether the rule allows each call
	}{
		"readable": {readable, true, true, false},
		"encoded":  {encoded, false, false, true},
		"glob":     {"/v2/shipments/wh:*/events", true, true, false},
		"template": {"/v2/shipments/{ref}/events", true, true, true},
	} {
		denied := u.ruled3728(o, label+"-denied", map[string]any{}, map[string]any{"paths": []string{rule.path}, "action": "deny"})
		allowed := u.ruled3728(o, label+"-allowed", map[string]any{"paths": []string{rule.path}})
		for how, call := range map[string]struct {
			args    map[string]any
			allowed bool
		}{
			"operation_id":                     {shipment3727("wh:7"), rule.op},
			"method and path":                  {byPath(readable), rule.plain},
			"method and path, percent-encoded": {byPath(encoded), rule.hexed},
		} {
			if u.invoke(denied, call.args) == "" {
				t.Errorf("a deny rule on %s lets a call by %s through", rule.path, how)
			}
			if refusal := u.invoke(allowed, call.args); (refusal == "") != call.allowed {
				t.Errorf("an allow rule on %s and a call by %s: %q; want it sent: %v", rule.path, how, refusal, call.allowed)
			}
		}
	}
}

// The tool's description of path_params says a value is given as it is.
func TestIssue3727_TheDescriptionSaysAValueIsGivenAsItIs(t *testing.T) {
	c := connect(t)
	for tool, properties := range properties3728(c, "api_invoke_endpoint", "api_export") {
		params, _ := properties["path_params"].(map[string]any)
		if said := fmt.Sprint(params["description"]); !strings.Contains(said, "not encoded") {
			t.Errorf("%s says of path_params: %s", tool, said)
		}
	}
}
