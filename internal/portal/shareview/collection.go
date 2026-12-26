package shareview

import (
	"net/http"

	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
)

// CollectionData is what a collection's page lists.
type CollectionData struct {
	// CardSize is large, medium, small or none.
	CardSize string    `json:"cardSize"`
	Sections []Section `json:"sections"`
}

// Section is one part of a collection.
type Section struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Items       []Card `json:"items"`
	// Deleted is how many of its items are gone. They are not named: whoever
	// owned them took them away.
	Deleted int `json:"deleted,omitempty"`
}

// Card is one item.
type Card struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	ContentType string `json:"contentType"`
	URL         string `json:"url"`
	Picture     string `json:"picture,omitempty"`

	id string
}

// Item is where an item stands in its collection.
type Item struct {
	Section  string `json:"section,omitempty"`
	Position int    `json:"position"`
	Count    int    `json:"count"`
	Previous string `json:"previous,omitempty"`
	Next     string `json:"next,omitempty"`
	// Back is the collection's page, and BackTo its name.
	Back   string `json:"back"`
	BackTo string `json:"backTo"`
}

// readCollection reads the collection the link shares.
func (p *Pages) readCollection(r *http.Request) (*portaldomain.Collection, error) {
	if p.Collections == nil {
		return nil, &problem{status: http.StatusServiceUnavailable, message: "Collections are not available.", cause: errNoCollections}
	}
	c, err := p.Collections.Get(r.Context(), from(r).share.CollectionID)
	if err != nil {
		return nil, unread("Collection not found.", err)
	}
	if c.DeletedAt != nil {
		return nil, &problem{status: http.StatusGone, message: "This collection has been deleted.", gone: true}
	}
	return c, nil
}

// collectionOf is the shared collection for a request for one of its items. It
// writes the refusal itself when there is none, or when the item is not in it.
func (p *Pages) collectionOf(w http.ResponseWriter, r *http.Request) (*portaldomain.Collection, bool) {
	id := r.PathValue(pathAsset)
	if id == "" || from(r).share.CollectionID == "" {
		p.unknown(w, r, http.StatusNotFound, "404 page not found")
		return nil, false
	}
	c, err := p.readCollection(r)
	if err != nil {
		p.fail(w, r, err)
		return nil, false
	}
	for _, s := range c.Sections {
		for _, i := range s.Items {
			if i.AssetID == id {
				return c, true
			}
		}
	}
	p.Guest.NotInCollection(w, r, from(r).share.Token, "This asset is not in the collection.")
	return nil, false
}

// list is the collection's sections with the items that are still there.
func (p *Pages) list(r *http.Request, c *portaldomain.Collection) ([]Section, error) {
	var ids []string
	for _, s := range c.Sections {
		for _, i := range s.Items {
			ids = append(ids, i.AssetID)
		}
	}
	assets, err := p.Assets.GetByIDs(r.Context(), ids)
	if err != nil {
		return nil, &problem{status: http.StatusInternalServerError, message: msgRetrieveFailed, cause: err}
	}
	token := from(r).share.Token
	out := make([]Section, 0, len(c.Sections))
	for _, s := range c.Sections {
		sec := Section{Title: s.Title, Description: s.Description, Items: make([]Card, 0, len(s.Items))}
		for _, i := range s.Items {
			a := assets[i.AssetID]
			if a == nil || a.DeletedAt != nil {
				sec.Deleted++
				continue
			}
			card := Card{Name: a.Name, Description: a.Description, ContentType: a.ContentType, URL: itemPath(token, a.ID) + "/view", id: a.ID}
			if a.ThumbnailS3Key != "" {
				card.Picture = itemPath(token, a.ID) + "/thumbnail"
			}
			sec.Items = append(sec.Items, card)
		}
		out = append(out, sec)
	}
	return out, nil
}

func (p *Pages) collection(w http.ResponseWriter, r *http.Request) {
	c, err := p.readCollection(r)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	open, sent := p.arrive(w, r, object{portaldomain.TargetTypeCollection, c.ID, c.OwnerID, from(r).share})
	if sent {
		return
	}
	sections, err := p.list(r, c)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	page := p.page(r, kindCollection, open)
	page.Name, page.Description, page.Made, page.Changed = c.Name, c.Description, c.CreatedAt.UTC(), c.UpdatedAt.UTC()
	size := c.Config.ThumbnailSize
	if size == "" {
		size = "large"
	}
	page.Collection = &CollectionData{CardSize: size, Sections: sections}
	page.Image = collectionImage(c, sections, page.base, page.token)
	p.write(w, r, page)
}

// collectionImage is a collection's picture for a link preview: its own, else
// that of the first item that has one.
func collectionImage(c *portaldomain.Collection, sections []Section, base, token string) string {
	if c.ThumbnailS3Key != "" {
		return base + viewPrefix + token + "/collection-thumbnail"
	}
	for _, s := range sections {
		for _, i := range s.Items {
			if i.Picture != "" {
				return base + i.Picture
			}
		}
	}
	return ""
}

// item serves the page of one item, with the way to the ones beside it. What
// admitted the reader is a share of the collection, so that is what the portal
// opens for them.
func (p *Pages) item(w http.ResponseWriter, r *http.Request) {
	c, ok := p.collectionOf(w, r)
	if !ok {
		return
	}
	a, err := p.asset(r, r.PathValue(pathAsset))
	if err != nil {
		p.fail(w, r, err)
		return
	}
	open := ""
	if p.opensInPortal(r.Context(), object{portaldomain.TargetTypeCollection, c.ID, c.OwnerID, from(r).share}, from(r).viewer) {
		open = portalPath(portaldomain.TargetTypeCollection, c.ID, "")
	}
	page, err := p.file(r, a, open)
	if err != nil {
		p.fail(w, r, err)
		return
	}
	if !page.Embedded {
		page.Kind = kindItem
		sections, err := p.list(r, c)
		if err != nil {
			p.fail(w, r, err)
			return
		}
		page.Item = place(sections, a.ID, page.token, c.Name)
	}
	page.Image = assetImage(a, page.base+itemPath(page.token, a.ID))
	p.write(w, r, page)
}

// place finds an item among the ones that are still there. An item that is in
// the collection twice stands where it is first.
func place(sections []Section, id, token, collection string) *Item {
	it := &Item{Back: viewPrefix + token, BackTo: collection}
	last := ""
	for _, s := range sections {
		for _, c := range s.Items {
			it.Count++
			switch {
			case it.Position == 0 && c.id == id:
				it.Position, it.Section, it.Previous = it.Count, s.Title, last
			case it.Position == it.Count-1 && it.Position > 0:
				it.Next = c.URL
			}
			last = c.URL
		}
	}
	return it
}
