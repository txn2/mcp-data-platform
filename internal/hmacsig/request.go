package hmacsig

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
)

// RequestBody opens the bytes req will send, for HeaderFrom to sign, leaving
// the request able to send them, and reports whether there are none. A body
// that can be opened again (GetBody) is read as a stream and never held, which
// is how a stored file is signed; any other is read and replaced.
func RequestBody(req *http.Request) (body io.ReadCloser, empty bool, err error) {
	none := req.Body == nil || req.Body == http.NoBody
	if req.GetBody == nil {
		if none {
			return http.NoBody, true, nil
		}
		held, err := io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, false, fmt.Errorf("reading the body: %w", err)
		}
		if len(held) == 0 {
			req.Body = http.NoBody
			return http.NoBody, true, nil
		}
		req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(held)), nil }
		req.Body, _ = req.GetBody()
	}
	if body, err = req.GetBody(); err != nil {
		return nil, false, fmt.Errorf("opening the body: %w", err)
	}
	return body, none, nil
}
