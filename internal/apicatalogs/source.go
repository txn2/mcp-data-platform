package apicatalogs

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/txn2/mcp-data-platform/internal/apiknowledge"
	"github.com/txn2/mcp-data-platform/internal/untrusted"
	apicatalog "github.com/txn2/mcp-data-platform/pkg/toolkits/apigateway/catalog"
)

const (
	// MaxText is the longest text of a description, in bytes.
	MaxText = 10 << 20
	maxURL  = 2000
)

// Source is where the text of a description comes from: a web address, or the
// text itself.
type Source struct {
	//
	// The address of the description it replaces can be sent as the page shows
	// it: the masked values are those that are stored.
	URL     string `json:"url,omitempty" example:"https://api.courier.example/openapi.yaml"`
	Content string `json:"content,omitempty"`
	// File says that Content is that of a file and was not pasted.
	File bool `json:"file,omitempty"`
}

// Told is what a description says before it is saved.
type Told struct {
	Facts
	Kind       string `json:"kind" example:"openapi" enums:"openapi,swagger,wsdl,graphql"`
	Operations int    `json:"operations" example:"18"`
	// Difference is what it changes from the description in use, when one was
	// named to compare it with.
	Difference *Difference `json:"difference,omitempty"`
}

// Tell reads a description without saving it. catalog and spec name the one it
// is to replace, both empty for a new one.
func (s *Service) Tell(ctx context.Context, src Source, catalog, spec string) (Told, error) {
	var prev apicatalog.SpecEntry
	var err error
	if spec != "" {
		if prev, err = s.spec(ctx, catalog, spec); err != nil {
			return Told{}, err
		}
	}
	entry, err := s.open(ctx, src, prev.SourceURL)
	if err != nil {
		return Told{}, err
	}
	out := Told{Facts: FactsOf(entry), Kind: kindOf(entry.Format(), entry.OpenAPIContent != ""), Operations: entry.OperationCount}
	if spec == "" {
		return out, nil
	}
	out.Difference, err = s.difference(ctx, catalog, prev, entry)
	return out, err
}

// open reads the text a source names and prepares it for use. stored is the
// address of the description it replaces, "" for none.
func (s *Service) open(ctx context.Context, src Source, stored string) (apicatalog.SpecEntry, error) {
	entry := apicatalog.SpecEntry{SourceKind: apicatalog.SourceInline, Content: src.Content}
	if src.File {
		entry.SourceKind = apicatalog.SourceUpload
	}
	switch {
	case src.Content == "":
		var err error
		if entry, err = s.fetch(ctx, apiknowledge.Unmasked(src.URL, stored)); err != nil {
			return entry, err
		}
	case len(src.Content) > MaxText && src.File:
		return entry, refuse(http.StatusRequestEntityTooLarge, "file", "This file is larger than 10 MB. Choose a smaller file.")
	case len(src.Content) > MaxText:
		return entry, refuse(http.StatusRequestEntityTooLarge, "content", "The text is larger than 10 MB.")
	}
	entry.SpecFormat = Detect(entry.Content)
	if err := s.Prepare(&entry); err != nil {
		return entry, refuse(http.StatusBadRequest, fieldOf(src), "The API description could not be read. %s", whyUnread(err))
	}
	return entry, nil
}

// fieldURL is the field an address is typed in.
const fieldURL = "url"

func fieldOf(src Source) string {
	switch {
	case src.Content == "":
		return fieldURL
	case src.File:
		return "file"
	}
	return "content"
}

func (s *Service) fetch(ctx context.Context, address string) (apicatalog.SpecEntry, error) {
	entry := apicatalog.SpecEntry{SourceKind: apicatalog.SourceURL, SourceURL: address}
	if err := checkURL(fieldURL, address); err != nil {
		return entry, err
	}
	res, err := s.Fetch(ctx, address, apicatalog.FetchOptions{MaxBytes: MaxText})
	if err != nil {
		return entry, notOpened(err)
	}
	entry.Content, entry.ETag, entry.LastFetchedAt = res.Content, res.ETag, res.FetchedAt
	return entry, nil
}

func checkURL(field, address string) error {
	u, err := url.Parse(address)
	switch {
	case address == "":
		return refuse(http.StatusBadRequest, field, "Enter the URL.")
	case utf8.RuneCountInString(address) > maxURL:
		return refuse(http.StatusBadRequest, field, "The URL can have up to %s characters.", "2,000")
	case apiknowledge.IsMasked(address):
		return refuse(http.StatusBadRequest, field, "Part of this URL is hidden. Enter the full URL.")
	case err != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http":
		return refuse(http.StatusBadRequest, field, "Enter a URL that starts with https://.")
	}
	return nil
}

// notOpened says why an address was not read. The cause itself may name
// addresses inside the network, so it is not repeated.
func notOpened(err error) error {
	var dns *net.DNSError
	switch {
	case errors.Is(err, apicatalog.ErrTooLarge):
		return refuse(http.StatusRequestEntityTooLarge, fieldURL, "The API description at this URL is larger than 10 MB. Use a smaller one.")
	case errors.Is(err, apicatalog.ErrUpstream):
		return refuse(http.StatusServiceUnavailable, fieldURL, "%s. Check the URL, or upload a file.", upperFirst(Why(err.Error())))
	case strings.Contains(err.Error(), "scheme must be https"):
		return refuse(http.StatusBadRequest, fieldURL, "Enter a URL that starts with https://.")
	case errors.Is(err, apicatalog.ErrSSRFBlocked) && !errors.As(err, &dns):
		return refuse(http.StatusBadRequest, fieldURL,
			"The server is not allowed to open URLs in the internal network. Upload a file, or contact the server administrator.")
	}
	return refuse(http.StatusServiceUnavailable, fieldURL, "The URL did not respond. Check the URL, or upload a file.")
}

var answered = regexp.MustCompile(`status (\d{3}): catalog: upstream returned non-2xx status`)

// Why says in words what a look for changes failed of.
func Why(text string) string {
	if _, cause, ok := strings.Cut(text, "fetching the upstream of "); ok {
		if _, cause, ok = strings.Cut(cause, ": "); ok {
			text = cause
		}
	}
	if m := answered.FindStringSubmatch(text); m != nil {
		code, _ := strconv.Atoi(m[1]) // three digits
		return strings.TrimSpace("the server responded with " + m[1] + " " + http.StatusText(code))
	}
	return text
}

func upperFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// whyUnread is what is wrong with a text, without the names the checks have for
// themselves.
func whyUnread(err error) string {
	const most = 300
	text := err.Error()
	for _, mark := range []string{apicatalog.ErrInvalidContent.Error() + ": ", "graphql_export and a schema registry both write SDL: "} {
		if _, rest, ok := strings.Cut(text, mark); ok {
			text = rest
		}
	}
	text = upperFirst(cut(untrusted.Line(text), most))
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
