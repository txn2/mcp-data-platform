package sitegw

import (
	"net/http"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/txn2/mcp-data-platform/internal/httpobs"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitetraffic"
	"github.com/txn2/mcp-data-platform/pkg/observability"
)

// What a request the gateway answered is counted as (#2597).
const (
	kindSite  = "site"
	kindPages = "pages"
)

// observedWriter counts one request answered for a resolved route: its status
// and how long it took, under the route's kind, name and environment, never
// anything the request carried.
type observedWriter struct {
	http.ResponseWriter
	g               *Gateway
	r               *http.Request
	kind, name, env string
	// subject is what the traffic tally counts under: the site's id, which a
	// rename leaves alone, or the application's name.
	subject string
	start   time.Time
	status  int
	// slot is the limiter's name for the site, "" once given back.
	slot            string
	cached, refused bool
}

// observe names the request on its server span and returns the writer that
// counts it; done records it.
func (g *Gateway) observe(w http.ResponseWriter, r *http.Request, route *site.Route) *observedWriter {
	o := &observedWriter{ResponseWriter: w, g: g, r: r, kind: kindSite, name: route.Site, env: route.Environment, subject: route.SiteID, start: time.Now()}
	if route.Application != "" {
		httpobs.SetRoute(r, httpobs.RoutePages)
		o.kind, o.name, o.env, o.subject = kindPages, route.Application, "", route.Application
	}
	trace.SpanFromContext(r.Context()).SetAttributes(
		attribute.String("site.kind", o.kind), attribute.String("site.name", o.name), attribute.String("site.environment", o.env))
	return o
}

// WriteHeader records the status before passing it on.
func (o *observedWriter) WriteHeader(code int) {
	if o.status == 0 {
		o.status = code
	}
	o.giveBack()
	o.ResponseWriter.WriteHeader(code)
}

// Write records an implicit 200 before passing the body on.
func (o *observedWriter) Write(b []byte) (int, error) {
	if o.status == 0 {
		o.status = http.StatusOK
	}
	o.giveBack()
	return o.ResponseWriter.Write(b) //nolint:wrapcheck // the writer's own error, passed through
}

// Flush passes through, so a page origin's streamed answer still streams.
func (o *observedWriter) Flush() {
	_ = http.NewResponseController(o.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (o *observedWriter) Unwrap() http.ResponseWriter { return o.ResponseWriter }

// take admits the request, or answers it 503 over a limit (#2965). The work is
// what is limited, not the sending: a request's place is given back when its
// answer begins, so a site's slow readers do not fill it.
func (o *observedWriter) take(r *http.Request) bool {
	slot := o.kind + pathSep + o.subject
	if o.g.limiter.Take(slot) {
		o.slot = slot
		return true
	}
	o.refused = true
	h := o.Header()
	h.Set("Retry-After", "1")
	h.Set(hdrCache, "no-store")
	cards := o.g.deps.Cards
	cards.Refuse(o, r, http.StatusServiceUnavailable, cards.Busy(r), func() {
		http.Error(o, "this site is very busy; try again in a moment", http.StatusServiceUnavailable)
	})
	return false
}

func (o *observedWriter) giveBack() {
	if o.slot != "" {
		o.g.limiter.Done(o.slot)
		o.slot = ""
	}
}

// fromCache counts the request w answers as answered with a file this replica
// held.
func fromCache(w http.ResponseWriter) {
	if o, ok := w.(*observedWriter); ok {
		o.cached = true
	}
}

func (o *observedWriter) done() {
	o.giveBack()
	status := o.status
	if status == 0 {
		status = http.StatusOK
	}
	took := time.Since(o.start)
	o.g.deps.Metrics.RecordSiteRequest(o.r.Context(), o.kind, o.name, o.env, observability.HTTPStatusClass(status), took)
	// The tally's key is the route's and nothing the request carried.
	o.g.deps.Traffic.Record(sitetraffic.Key{Kind: o.kind, Subject: o.subject, Environment: o.env},
		sitetraffic.Answer{Status: status, Took: took, Cached: o.cached, Refused: o.refused})
}
