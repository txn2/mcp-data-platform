// Package refusedapi answers whether the platform would connect to an address
// for a person, an automation, a document or a site, and which rule refuses it
// (#3525). It asks the rules and the resolver those fetches use and connects to
// nothing. Administrators only, and each lookup is in the audit log.
package refusedapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
)

const (
	checkPath = "/api/v1/admin/settings/refused-addresses/check"
	auditTool = "address_check"

	maxBody = 4 << 10
	// maxInput is the longest thing that can be asked about: a web address.
	maxInput = 2000
	// maxHost is the longest a host name can be.
	maxHost = 253
	// maxLabel is the longest a part of it between two dots can be.
	maxLabel = 63
	// wait bounds the lookup of a name.
	wait = 5 * time.Second
)

// Input is what to look up.
type Input struct {
	// Address is a host name, an IP address or a whole web address.
	Address string `json:"address" example:"www.example.com"`
}

// Result is what the rules say of it.
type Result struct {
	Host string `json:"host" example:"intranet.example.com"`
	// Address is what the name leads to, empty for a name refused as it is
	// written.
	Address string `json:"address,omitempty" example:"10.4.0.9"`
	Refused bool   `json:"refused"`
	// Reason is the rule that refuses it: denied for the range in
	// egress.deny_cidrs, or one of the reasons the platform always has.
	Reason string `json:"reason,omitempty" enums:"denied,loopback,private,cgnat,link_local,multicast,unspecified,embedded_ipv4,internal_hostname" example:"private"`
	Range  string `json:"range,omitempty" example:"10.0.0.0/8"`
	// Allowable is whether the configuration file can allow it for one purpose.
	Allowable bool `json:"allowable"`
	// NotFound is a name that leads nowhere.
	NotFound bool `json:"not_found"`
	// Says is the answer in one or more sentences.
	Says string `json:"says" example:"intranet.example.com is refused. It leads to 10.4.0.9. It is in your own network. Only the configuration file can allow it."`
}

type handler struct {
	trail   adminchange.Trail
	actor   func(*http.Request) string
	explain func(ctx context.Context, host string) (egressguard.Verdict, error)
}

// Mount registers the route behind wrap, which admits administrators only.
func Mount(mux *http.ServeMux, wrap func(http.Handler) http.Handler, trail adminchange.Trail, actor func(*http.Request) string) {
	register(mux, wrap, &handler{trail: trail, actor: actor, explain: egressguard.Explain})
}

func register(mux *http.ServeMux, wrap func(http.Handler) http.Handler, h *handler) {
	if wrap == nil {
		return
	}
	mux.Handle("POST "+checkPath, wrap(http.HandlerFunc(h.check)))
}

// check handles POST /api/v1/admin/settings/refused-addresses/check.
//
// @Summary      Look up whether an address is refused
// @Description  Says whether the platform refuses to connect to a host name, an IP address or a web address when it fetches something for a person, an automation, a document or a site, what the name leads to and which rule refuses it (#3525). The same rules and resolver as those fetches are asked, and nothing is connected to. A name with several addresses is refused when each of them is. Administrators only; the lookup is in the audit log.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  refusedapi.Input  true  "The address"
// @Success      200  {object}  refusedapi.Result
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/refused-addresses/check [post]
func (h *handler) check(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&in); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request body is not valid JSON.")
		return
	}
	host, ok := hostOf(in.Address)
	if !ok {
		httpjson.WriteError(w, http.StatusBadRequest, "This is not an address. It should look like www.example.com or 203.0.113.24.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	found, err := h.explain(ctx, host)
	var dns *net.DNSError
	missing := errors.As(err, &dns) && dns.IsNotFound
	if err != nil && !missing {
		h.trail.Record(r.Context(), h.actor(r), auditTool, map[string]any{"address": host}, errors.New("the lookup failed"))
		reqlog.Failed(r, "settings: looking up an address failed", err)
		httpjson.WriteError(w, http.StatusServiceUnavailable, "It could not be checked, because the name service did not answer. Try again.")
		return
	}
	out := result(found, missing)
	h.trail.Record(r.Context(), h.actor(r), auditTool, map[string]any{"address": host, "refused": out.Refused, "not_found": missing}, nil)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// hostOf is the host of what somebody typed.
func hostOf(typed string) (string, bool) {
	typed = strings.TrimSpace(typed)
	if typed == "" || len(typed) > maxInput {
		return "", false
	}
	if a, err := netip.ParseAddr(strings.Trim(typed, "[]")); err == nil {
		return a.WithZone("").String(), true
	}
	if !strings.Contains(typed, "://") {
		typed = "//" + typed
	}
	u, err := url.Parse(typed)
	if err != nil {
		return "", false
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if a, err := netip.ParseAddr(host); err == nil {
		return a.WithZone("").String(), true
	}
	return strings.ToLower(host), isName(host)
}

// isName reports whether host is written as a name. localhost is the only one
// of a single label, and a last label of digits is a mistyped IP address.
func isName(host string) bool {
	labels := strings.Split(host, ".")
	if len(host) > maxHost || (len(labels) < 2 && !strings.EqualFold(host, "localhost")) {
		return false
	}
	for _, l := range labels {
		if l == "" || len(l) > maxLabel || strings.Trim(l, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") != "" {
			return false
		}
	}
	return strings.Trim(labels[len(labels)-1], "0123456789") != ""
}

// where says what the addresses of a reason are.
var where = map[string]string{
	egressguard.ClassLoopback:         "It is this computer itself.",
	egressguard.ClassPrivate:          "It is in your own network.",
	egressguard.ClassCGNAT:            "It is in a shared network of a provider, which some private networks use too.",
	egressguard.ClassLinkLocal:        "Cloud servers hand out their own keys at such addresses.",
	egressguard.ClassMulticast:        "It is an address of many computers at once.",
	egressguard.ClassUnspecified:      "It is an address of no computer.",
	egressguard.ClassEmbeddedIPv4:     "It hides another address, which could be in your own network.",
	egressguard.ClassInternalHostname: "It is a name inside a network.",
}

func result(v egressguard.Verdict, missing bool) Result {
	out := Result{
		Host: v.Host, Address: v.Address, Refused: v.Refused, Reason: v.Class, Range: v.Range, NotFound: missing,
		Allowable: v.Refused && v.Class != egressguard.ClassDenied,
	}
	leads := ""
	if v.Address != "" && v.Address != v.Host {
		leads = " It leads to " + v.Address + "."
	}
	switch {
	case missing:
		out.Says = v.Host + " was not found, so the portal cannot reach it. Check how it is written."
	case !v.Refused:
		out.Says = v.Host + " is not refused." + leads + " If something still fails, the reason is another one."
	case v.Class == egressguard.ClassDenied:
		out.Says = v.Host + " is refused." + leads + " It is in the range " + v.Range + ", which this platform refuses."
		if v.Range == "" { // the address inside it is
			out.Says = v.Host + " is refused." + leads + " It carries an address that this platform refuses."
		}
	default:
		out.Says = v.Host + " is refused." + leads + " " + where[v.Class] + " Only the configuration file can allow it."
	}
	return out
}
