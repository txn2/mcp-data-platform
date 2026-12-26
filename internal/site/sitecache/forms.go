package sitecache

import (
	"context"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/txn2/mcp-data-platform/internal/contentenc"
)

// Forms are the compressed forms of files that are stored as they are, made
// when one is first asked for and held beside the file.
type Forms struct {
	files *Files
	group singleflight.Group
	// one bounds the files compressed at once.
	one chan struct{}
}

// NewForms holds compressed forms in files.
func NewForms(files *Files) *Forms { return &Forms{files: files, one: make(chan struct{}, 1)} }

// formWait is how long a request waits for a file to be compressed before it is
// sent as it is.
const formWait = 250 * time.Millisecond

// For is body, held under key, in the form a request with this Accept-Encoding
// takes, and which that is: "br", "gz", or "" for body itself.
func (f *Forms) For(ctx context.Context, accept, key string, body []byte) (form []byte, enc string) {
	br, gz := contentenc.Accepted(accept)
	switch {
	case br:
		enc = "br"
	case gz:
		enc = "gz"
	default:
		return body, ""
	}
	if form := f.made(ctx, key+"/"+enc, enc, body); len(form) > 0 {
		return form, enc
	}
	return body, ""
}

// made is body in the form enc, empty when it is not worth sending so or not
// ready yet. A file is compressed once, whoever waits.
func (f *Forms) made(ctx context.Context, key, enc string, body []byte) []byte {
	if form, ok := f.files.Get(key); ok {
		return form
	}
	done := f.group.DoChan(key, func() (any, error) {
		f.one <- struct{}{}
		defer func() { <-f.one }()
		compress := contentenc.Gzip
		if enc == "br" {
			compress = contentenc.Brotli
		}
		form, err := compress(body)
		if err != nil || !contentenc.Worthwhile(len(body), len(form)) {
			form = []byte{} // held as not worth it
		}
		f.files.Put(key, form)
		return form, nil
	})
	timer := time.NewTimer(formWait)
	defer timer.Stop()
	select {
	case res := <-done:
		form, _ := res.Val.([]byte)
		return form
	case <-timer.C:
	case <-ctx.Done():
	}
	return nil
}
