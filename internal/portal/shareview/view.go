package shareview

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/portal/assetrefs"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/internal/portal/publicviewer"
	"github.com/txn2/mcp-data-platform/pkg/contenttype"
)

// viewPrefix is where shared links live.
const viewPrefix = "/portal/view/"

// embedLimit is the most text a page carries in itself. A longer one is
// loaded by the page after it opened, so that a large file does not hold up
// everything around it (#3529).
const embedLimit = 2 << 20

// embedded reports a request for the content alone, for a frame.
func embedded(r *http.Request) bool { return r.URL.Query().Get("embedded") == "1" }

// staysHere reports a caller who asked for the shared page itself rather than
// for what it shows: the link back from the portal, which would otherwise send
// whoever pressed it straight back (#1473), and a frame.
func staysHere(r *http.Request) bool { return r.URL.Query().Get("public") == "1" || embedded(r) }

// portalPath is where the portal shows an item. token lets that page link back
// to the shared one; "" leaves it out.
func portalPath(kind, id, token string) string {
	section := "assets/"
	if kind == portaldomain.TargetTypeCollection {
		section = "collections/"
	}
	path := "/portal/" + section + url.PathEscape(id)
	if token == "" {
		return path
	}
	return path + "?" + url.Values{"share": {token}}.Encode()
}

// shared serves what the link itself opens.
func (p *Pages) shared(w http.ResponseWriter, r *http.Request) {
	if from(r).share.CollectionID != "" {
		p.collection(w, r)
		return
	}
	a, err := p.asset(r, from(r).share.AssetID)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	open, sent := p.arrive(w, r, object{portaldomain.TargetTypeAsset, a.ID, a.OwnerID, from(r).share})
	if sent {
		return
	}
	page, err := p.file(r, a, open)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	page.Image = assetImage(a, page.base+viewPrefix+page.token)
	p.write(w, r, page)
}

// arrive counts a visit and decides where the visitor goes. A signed-in reader
// who can open the item in their portal is sent there, where its versions, its
// feedback and its editing are (#1473); open is that address when they asked
// to stay. The redirect is a property of their session, so nothing keeps it: a
// stored one would answer the people the shared page is for.
func (p *Pages) arrive(w http.ResponseWriter, r *http.Request, o object) (open string, sent bool) {
	seen := from(r)
	go func() { // #nosec G118 -- counts the visit after the answer is sent
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		if err := p.Shares.IncrementAccess(ctx, seen.share.ID); err != nil {
			slog.Warn("shared page: counting a visit failed", "error", logsan.SanitizeForLog(err.Error()), "share_id", seen.share.ID)
		}
	}()
	if !p.opensInPortal(r.Context(), o, seen.viewer) {
		return "", false
	}
	if staysHere(r) {
		return portalPath(o.kind, o.id, ""), false
	}
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, portalPath(o.kind, o.id, seen.share.Token), http.StatusFound)
	return "", true
}

// Page is what a shared page is drawn from, in the page's own data. It holds
// nothing the reader may not see: no address of a person, no storage key, and
// no end date its owner hides.
type Page struct {
	Kind     string `json:"kind"`
	Embedded bool   `json:"embedded,omitempty"`
	Name     string `json:"name"`
	// Description is the item's own.
	Description string    `json:"description,omitempty"`
	Made        time.Time `json:"made"`
	Changed     time.Time `json:"changed"`
	// SharedBy is a name, "" for someone without one.
	SharedBy string `json:"sharedBy,omitempty"`
	// Until is when the link ends.
	Until  *time.Time `json:"until,omitempty"`
	Notice string     `json:"notice,omitempty"`
	Guest  bool       `json:"guest,omitempty"`
	// SignIn or Open is where feedback is written: neither for a guest or for
	// someone who cannot open the item in the portal.
	SignIn     string          `json:"signIn,omitempty"`
	Open       string          `json:"open,omitempty"`
	Portal     string          `json:"portal"`
	File       *File           `json:"file,omitempty"`
	Item       *Item           `json:"item,omitempty"`
	Collection *CollectionData `json:"collection,omitempty"`

	// Image is the picture a link preview shows, "" for none.
	Image string `json:"-"`
	token string
	base  string
}

// The kinds of page.
const (
	kindAsset      = "asset"
	kindItem       = "item"
	kindCollection = "collection"
)

// File is an asset's content.
type File struct {
	ContentType string   `json:"contentType"`
	SizeBytes   int64    `json:"sizeBytes"`
	Version     int      `json:"version,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// URL serves the bytes, by range for binary content.
	URL string `json:"url"`
	// Content is the text, when the page carries it.
	Content *string `json:"content,omitempty"`
	// Text marks text the page did not carry because it is long.
	Text bool `json:"text,omitempty"`
}

// page starts a page with what is the same for every one of them.
func (p *Pages) page(r *http.Request, kind, open string) *Page {
	seen := from(r)
	site := p.Guest.Site()
	page := &Page{
		Kind: kind, Embedded: embedded(r), SharedBy: p.Guest.NameOf(r.Context(), seen.share.CreatedBy), Notice: seen.share.NoticeText,
		Guest: seen.guest, Open: open, Portal: site.Name(), token: seen.share.Token, base: assetrefs.BaseURL(r, p.BaseURL),
	}
	if !seen.share.HideExpiration {
		page.Until = seen.share.ExpiresAt
	}
	if seen.viewer == nil && !seen.guest {
		page.SignIn = "/portal/auth/login?return_to=" + url.QueryEscape(r.URL.Path)
	}
	return page
}

// file starts the page of an asset, with its text when that is short enough
// to carry.
func (p *Pages) file(r *http.Request, a *portaldomain.Asset, open string) (*Page, error) {
	page := p.page(r, kindAsset, open)
	page.Name, page.Description, page.Made, page.Changed = a.Name, a.Description, a.CreatedAt.UTC(), a.UpdatedAt.UTC()
	page.File = &File{
		ContentType: a.ContentType, SizeBytes: a.SizeBytes, Version: a.CurrentVersion, Tags: a.Tags,
		URL: viewPrefix + url.PathEscape(page.token) + "/content",
	}
	if from(r).share.AssetID != a.ID {
		page.File.URL = itemPath(page.token, a.ID) + "/content"
	}
	switch {
	case !contenttype.IsTextual(a.ContentType):
	case a.SizeBytes > embedLimit:
		page.File.Text = true
	default:
		data, err := p.read(r, a)
		if err != nil {
			return nil, err
		}
		text := string(data)
		page.File.Content = &text
	}
	return page, nil
}

// itemPath is where an item of a shared collection lives.
func itemPath(token, id string) string {
	return viewPrefix + url.PathEscape(token) + "/items/" + url.PathEscape(id)
}

// assetImage is the picture of an asset for a link preview: the asset itself
// when it is one, else its thumbnail.
func assetImage(a *portaldomain.Asset, at string) string {
	switch {
	case contenttype.IsImage(a.ContentType):
		return at + "/content"
	case a.ThumbnailS3Key != "":
		return at + "/thumbnail"
	}
	return ""
}

// write draws the page.
func (p *Pages) write(w http.ResponseWriter, r *http.Request, page *Page) {
	var hosts []string
	if p.EmbedHosts != nil {
		hosts = p.EmbedHosts(r)
	}
	h := w.Header()
	h.Set("Content-Security-Policy", publicviewer.CSP(hosts))
	h.Set("Content-Type", "text/html; charset=utf-8")
	if err := draw(w, p.Guest.Site(), page); err != nil {
		slog.Warn("shared page: drawing it failed", "error", logsan.SanitizeForLog(err.Error()))
	}
}
