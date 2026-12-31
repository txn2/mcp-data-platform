package pathtemplate

import (
	"net/url"
	"slices"
	"testing"
)

// TestReadAddress_AnEscapedLetterIsTheLetter: the two are one path, so every
// rule reads one text, and it is the text sent. An escaped reserved character
// stays as it was written: decoded it can be another path.
func TestReadAddress_AnEscapedLetterIsTheLetter(t *testing.T) {
	for written, want := range map[string]string{
		"/v1/%61dmin/keys":        "/v1/admin/keys",
		"/v1/%41%7a%30%2D%5f%7E":  "/v1/Az0-_~",
		"/v1/a%2Fb%3Ac%20d":       "/v1/a%2Fb%3Ac%20d",
		"/v1/%2561dmin":           "/v1/%2561dmin",
		"/v1/100%":                "/v1/100%",
		"/v1/%zz/%6":              "/v1/%zz/%6",
		"/v1/orders?name=%61dmin": "/v1/orders",
	} {
		if got := ReadAddress(written).Path; got != want {
			t.Errorf("ReadAddress(%q).Path = %q; want %q", written, got, want)
		}
	}
	if got := ReadAddress("/v1/orders?name=%61dmin").Query; got != "name=%61dmin" {
		t.Errorf("the query is changed: %q", got)
	}
	link, err := url.Parse("https://api.example.com/v1/%61dmin/keys")
	if err != nil {
		t.Fatal(err)
	}
	if got := AddressOf(link).Path; got != "/v1/admin/keys" {
		t.Errorf("a followed link reads as %q", got)
	}
}

func TestReadings(t *testing.T) {
	for path, want := range map[string][]string{
		"/v1/admin/keys":       nil,
		"/v1/admin/":           {"/v1/admin"},
		"/v1/admin%2Fkeys":     {"/v1/admin/keys"},
		"/v1/items/42%3Astop":  {"/v1/items/42:stop"},
		"/v1/admin;a=b/keys;c": {"/v1/admin/keys"},
		`/v1%5Cadmin`:          {`/v1\admin`, "/v1/admin"},
		"/v1/x%2F..%2Fadmin":   {"/v1/admin"},
		"/v1/bad%zz":           nil,
	} {
		if got := Readings(path); !slices.Equal(got, want) {
			t.Errorf("Readings(%q) = %q; want %q", path, got, want)
		}
	}
}

func TestValidateCallerPath_ClimbsBetweenEscapedSlashes(t *testing.T) {
	for _, path := range []string{"/v1/x%2F..%2Fadmin", "/v1/x%2f%2e%2e%2fadmin", "/v1/x%5C..%5Cadmin", "/v1/..%2Fadmin"} {
		if ValidateCallerPath(path) == nil {
			t.Errorf("%s is sent", path)
		}
	}
	for _, path := range []string{"/v1/a..b", "/v1/a%2Fb..c", "/v1/v1.2%2Fnotes...md"} {
		if err := ValidateCallerPath(path); err != nil {
			t.Errorf("%s is refused: %v", path, err)
		}
	}
}
