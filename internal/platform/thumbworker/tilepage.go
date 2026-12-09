package thumbworker

import (
	"encoding/json"
	"html"
	"net/http"
	"path"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/endpoint/epformcard"
	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/inproc"
	"github.com/txn2/mcp-data-platform/internal/thumbtypes"
)

const (
	// A tile is laid out at 400x300 CSS pixels, the size a card shows it at,
	// and stored at tileScale times that: an 800x600 image, so a card on a
	// high-density display is not stretching a picture half its size (#1789).
	tileWidth  = 400
	tileHeight = 300
	tileScale  = 2.0
	// A document that lays itself out at page size -- HTML, JSX -- is drawn at
	// 1280x960, which is how it looks in the viewer's frame, and reduced to the
	// same stored size.
	pageWidth  = 1280
	pageHeight = 960
	pageScale  = tileScale * tileWidth / pageWidth

	// contentPath is where the tile page loads a binary document's own bytes.
	contentPath = "/content"
)

// tileReady is the expression the renderer waits on. The tile entry sets
// window.__tileReady to a promise of "" once the tile is drawn, or of the
// reason it cannot be. The entry is a module that may not have run when the
// renderer first asks, so this waits for the promise to exist; a module that
// fails to load sets it itself, from the script's onerror.
const tileReady = `new Promise(function(resolve){
  var waited = 0;
  (function poll(){
    if (window.__tileReady) {
      window.__tileReady.then(function(v){ resolve(v || ""); }, function(e){ resolve(String((e && e.message) || e)); });
      return;
    }
    waited += 50;
    if (waited > 30000) { resolve("the tile renderer did not start"); return; }
    setTimeout(poll, 50);
  })();
})`

// inProcessPrefixes are the platform routes a tile page loads from: a
// document's declared references, the served slide and map runtimes and the
// SPA's own vendored files, the viewer bundle's chunks, and the basemap
// archives a map reads (#2068). Each answers without a session -- a reference
// is authorized by the token in its path -- so calling them in-process gives
// the page exactly what a reader's browser gets, and nothing else on the
// platform is reachable.
var inProcessPrefixes = []string{"/portal/refs/", "/portal/vendor/", "/portal/view/_assets/", "/portal/maps/"}

// tileSource is one document to draw one variant of.
type tileSource struct {
	contentType string
	// content is the document's bytes; a text document's references are
	// already rewritten to the platform's reference route.
	content []byte
	name    string
	dark    bool
}

// isBinary reports whether a document reaches the tile page by URL rather than
// inline: a raster image and a PDF cannot travel as a JSON string.
//
// A PDF is served this way for a second reason as well as that one: pdf.js is
// handed the URL and reads the file itself, so the bytes are never copied
// through a JavaScript string on the way (#1794).
func isBinary(contentType string) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "pdf") || strings.Contains(ct, "dotlottie") {
		// A dotLottie archive is a zip the tile page unpacks (#2308).
		return true
	}
	return strings.HasPrefix(ct, "image/") && !strings.Contains(ct, "svg")
}

// tilePage is the page a tile is drawn from: the viewer bundle's tile entry
// over one document, at the geometry its family is drawn at.
func (w *Worker) tilePage(src tileSource) headless.Page {
	binary := isBinary(src.contentType)
	data := map[string]any{
		"contentType":  src.contentType,
		"name":         src.name,
		"contentURL":   contentPath,
		"serveFromURL": binary,
	}
	extra := map[string]headless.File{}
	if binary {
		extra[contentPath] = headless.File{Body: src.content, ContentType: src.contentType}
	} else {
		data["content"] = string(src.content)
	}
	width, height, scale := tileWidth, tileHeight, tileScale
	if thumbtypes.DrawnAsDocument(src.contentType) {
		width, height, scale = pageWidth, pageHeight, pageScale
	}
	transparent := thumbtypes.IsTransparent(src.contentType)
	return headless.Page{
		Document:    tileDocument(data, src.dark, transparent, w.deps.TileEntryURL, w.deps.TileCSS),
		Files:       w.files(extra),
		Substitute:  epformcard.RenderedCard,
		Ready:       tileReady,
		Width:       width,
		Height:      height,
		Scale:       scale,
		Dark:        src.dark,
		Transparent: transparent,
		// A tile drawn without its stylesheet or module is a picture of
		// unstyled text stored as a good tile (#2122): the attempt is
		// retried instead.
		RequireSubresources: true,
	}
}

// tileDocument is the tile page's HTML. The payload is JSON inside a script
// element; encoding/json escapes <, > and &, so no document content can close
// the element early. A transparent page paints no background of its own, so
// the capture keeps the document's transparent areas (#1991).
func tileDocument(data map[string]any, dark, transparent bool, entryURL, css string) []byte {
	payload, err := json.Marshal(data)
	if err != nil {
		payload = []byte("{}")
	}
	theme := ` data-theme="light"`
	if dark {
		theme = ` class="dark" data-theme="dark"`
	}
	page := `html,body{margin:0;overflow:hidden}`
	if transparent {
		page = `html,body{margin:0;overflow:hidden;background:transparent}`
	}
	return []byte(strings.Join([]string{
		`<!DOCTYPE html><html lang="en"`, theme, `><head><meta charset="utf-8">`,
		`<style>`, strings.ReplaceAll(css, "</style", `<\/style`), `</style>`,
		`<style>`, page, `</style></head><body>`,
		`<script type="application/json" id="tile-data">`, string(payload), `</script><div id="tile-root"></div>`,
		`<script type="module" src="`, html.EscapeString(entryURL),
		`" onerror="window.__tileReady=Promise.resolve('the tile renderer did not load')"></script>`,
		`</body></html>`,
	}, ""))
}

// files answers a tile page's requests for its own origin: the bytes the page
// was handed, then the platform's public routes under inProcessPrefixes.
func (w *Worker) files(extra map[string]headless.File) func(string, http.Header) (headless.File, bool) {
	return func(p string, header http.Header) (headless.File, bool) {
		if f, ok := extra[p]; ok {
			return f, true
		}
		clean := path.Clean(p)
		if w.deps.Routes == nil || !servedInProcess(clean) {
			return headless.File{}, false
		}
		return serveInProcess(w.deps.Routes, clean, header)
	}
}

// PublicFiles answers a page's requests for the platform's own public routes
// from routes, for a page drawn outside the tile worker (#2949).
func PublicFiles(routes http.Handler) func(string, http.Header) (headless.File, bool) {
	return (&Worker{deps: Deps{Routes: routes}}).files(nil)
}

func servedInProcess(p string) bool {
	for _, prefix := range inProcessPrefixes {
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}

// serveInProcess calls routes for one GET and returns the answer when it is
// 200, or 206 for a ranged read, through the same in-process call the PDF
// export makes. A file the platform failed to serve -- a 5xx, or no answer
// in time -- is answered with that status, which fails the render to be
// tried again rather than drawn without it (#2218); one that is not there is
// the page's 404. One larger than headless.MaxFileBytes answers 413, and the
// page is drawn without it (#2721).
func serveInProcess(routes http.Handler, p string, header http.Header) (headless.File, bool) {
	res, ok := inproc.Read(routes, p, header, storageTimeout, headless.MaxFileBytes)
	if !ok {
		if res.Status >= http.StatusInternalServerError || res.Status == http.StatusRequestEntityTooLarge {
			return headless.File{Status: res.Status, ContentType: "text/plain; charset=utf-8", Body: []byte("not served")}, true
		}
		return headless.File{}, false
	}
	return headless.RouteFile(res.Status, res.Header, res.Body), true
}
