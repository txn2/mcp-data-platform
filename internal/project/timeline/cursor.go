package timeline

import (
	"encoding/base64"
	"encoding/json"
	"time"
)

// place is a row's place in the order: its time, in the microseconds the
// database keeps, and its key.
type place struct {
	At  int64  `json:"t"`
	Key string `json:"k"`
}

// cursor names r's place, which the next page starts after.
func (r *row) cursor() string {
	b, _ := json.Marshal(place{At: r.at.UnixMicro(), Key: r.key}) // two plain fields always encode
	return base64.RawURLEncoding.EncodeToString(b)
}

// readCursor reads a next_cursor; the place of "" has no key, and is the start.
func readCursor(s string) (place, error) {
	var p place
	if s == "" {
		return p, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err != nil || p.Key == "" || p.At < 0 {
		return place{}, refused("cursor is not one this answers as next_cursor")
	}
	return p, nil
}

func (p place) time() time.Time { return time.UnixMicro(p.At).UTC() }
