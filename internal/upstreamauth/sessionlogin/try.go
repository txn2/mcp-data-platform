package sessionlogin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strconv"
)

// Bounds of what a tried sign-in lists of its answer.
const (
	maxPlaces     = 200
	maxPlaceDepth = 8
)

// Place is one value in the answer to a sign-in, where a session's token may
// be. A text is told by its length alone: it may be the token.
type Place struct {
	// Source is what session_token_source and session_capture take.
	Source string `json:"source" example:"body:credentials.token"`
	Kind   string `json:"kind" example:"text" enums:"text,number,yes_no"`
	Length int    `json:"length,omitempty" example:"212"`
	Value  string `json:"value,omitempty" example:"3600"`
}

// kindText is a Place that holds a text.
const kindText = "text"

// Try signs in once and says where the values of the answer are (#3471). A
// token found at cfg's place is signed out again.
func Try(ctx context.Context, cfg Config, prefix string, login http.RoundTripper) ([]Place, error) {
	t := newSessionTransport(cfg, prefix, login, login)
	header, raw, err := t.answer(ctx)
	if err != nil {
		return nil, err
	}
	if cfg.TokenSource != "" && cfg.LogoutURL != "" {
		if token, _, err := t.readSession(header, raw); err == nil {
			t.signOut(token)
		}
	}
	places := headerPlaces(header)
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if err := dec.Decode(&doc); err != nil {
		if len(places) > 0 {
			return places, nil
		}
		return nil, errors.New("it answered, but not with JSON: a system that answers XML often answers JSON when the header Accept is application/json")
	}
	return bodyPlaces(places, "", doc, 0), nil
}

// ordinary are headers that never hold a session.
var ordinary = map[string]bool{
	"Date": true, "Server": true, "Content-Type": true, "Content-Length": true, "Connection": true, "Vary": true,
	"Cache-Control": true, "Expires": true, "Pragma": true, "Strict-Transport-Security": true, "Keep-Alive": true,
	"X-Content-Type-Options": true, "X-Frame-Options": true, "Content-Security-Policy": true, "Referrer-Policy": true,
}

func headerPlaces(header http.Header) []Place {
	places := []Place{}
	for _, name := range slices.Sorted(maps.Keys(header)) {
		if !ordinary[name] && header.Get(name) != "" && len(places) < maxPlaces {
			places = append(places, Place{Source: sessionSourceHeader + ":" + name, Kind: kindText, Length: len(header.Get(name))})
		}
	}
	return places
}

func bodyPlaces(places []Place, path string, v any, depth int) []Place {
	if depth > maxPlaceDepth || len(places) >= maxPlaces {
		return places
	}
	switch v := v.(type) {
	case map[string]any:
		for _, name := range slices.Sorted(maps.Keys(v)) {
			places = bodyPlaces(places, under(path, name), v[name], depth+1)
		}
		return places
	case []any:
		for i, item := range v {
			places = bodyPlaces(places, under(path, strconv.Itoa(i)), item, depth+1)
		}
		return places
	}
	if at, ok := valueAt(path, v); ok {
		return append(places, at)
	}
	return places
}

func under(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

// valueAt is one value of the answer, and whether it is one to choose.
func valueAt(path string, v any) (Place, bool) {
	at := Place{Source: sessionSourceBody + ":" + path}
	switch v := v.(type) {
	case string:
		at.Kind, at.Length = kindText, len([]rune(v))
	case json.Number:
		at.Kind, at.Value = "number", v.String()
	case bool:
		at.Kind, at.Value = "yes_no", strconv.FormatBool(v)
	}
	return at, path != "" && at.Kind != "" && (at.Kind != kindText || at.Length > 0)
}
