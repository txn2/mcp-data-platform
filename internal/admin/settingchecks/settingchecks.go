// Package settingchecks answers what an administrator asks before saving a
// section of Settings (#3514, #3516, #3517): whether a cluster's disks can be
// read, which buckets a connection has, whether a domain leads to this portal,
// and what a new limit deletes. Nothing is stored. A check that leaves the
// platform is in the audit log.
package settingchecks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/logsan"
	"github.com/txn2/mcp-data-platform/internal/platform/storagecap"
	"github.com/txn2/mcp-data-platform/internal/reqlog"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/portalproof"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/pkg/notification"
)

const (
	settings = "/api/v1/admin/settings/"

	maxBody = 16 << 10
	maxKeep = 100_000
	// wait bounds a check.
	wait = 10 * time.Second
	// probe is the name looked up under a pages domain: every name under it
	// leads to the same place.
	probe = "check."
)

// The tool names a check is audited under.
const (
	auditDisks   = "storage_disks_check"
	auditDomain  = "pages_domain_check"
	auditBuckets = "map_buckets_list"
	auditChats   = "chat_channels_list"
)

// paramConnection names the connection that is asked, also in the audit log.
const paramConnection = "connection"

// ErrNoConnection is what Buckets and Chats answer for a connection there is
// not.
var ErrNoConnection = errors.New("there is no such connection")

// Resolver resolves a name. net.DefaultResolver is one.
type Resolver interface {
	LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
}

// Deps is what the checks ask.
type Deps struct {
	Wrap  func(http.Handler) http.Handler
	Actor func(*http.Request) string
	Trail adminchange.Trail
	// Disks reads a cluster's disks through the client the samples use; nil
	// mounts no check of them.
	Disks func(ctx context.Context, cfg storagecap.SeaweedFS) (storagecap.ClusterCapacity, error)
	// Buckets are the buckets of a storage connection; nil mounts no list.
	Buckets func(ctx context.Context, connection string) ([]string, error)
	// Chats are the chat channels the bot of a connection is in; nil mounts no
	// list.
	Chats func(ctx context.Context, kind, connection string) ([]notification.ChatTarget, error)
	// WouldPrune is how many releases of how many sites a limit deletes; nil
	// mounts no preview.
	WouldPrune func(ctx context.Context, keep int) (releases, sites int, err error)
	Resolver   Resolver
	// Ask is what answers at a host, where portal are the addresses of the
	// portal's own name.
	Ask func(ctx context.Context, host string, portal []string) (portalproof.Outcome, error)
	// PortalHost is the host of the portal, and Addresses what the settings
	// say site domains point to.
	PortalHost string
	Addresses  func() []string
}

// Mount registers the checks behind the administrators' sign-in.
func Mount(mux *http.ServeMux, d Deps) {
	if d.Wrap == nil {
		return
	}
	if d.Disks != nil {
		mux.Handle("POST "+settings+"storage/check-disks", d.Wrap(http.HandlerFunc(d.disks)))
	}
	if d.Buckets != nil {
		mux.Handle("GET "+settings+"maps/buckets", d.Wrap(http.HandlerFunc(d.buckets)))
	}
	if d.Chats != nil {
		mux.Handle("GET "+settings+"channels/chats", d.Wrap(http.HandlerFunc(d.chats)))
	}
	if d.WouldPrune != nil {
		mux.Handle("GET "+settings+"sites/keep-preview", d.Wrap(http.HandlerFunc(d.keep)))
	}
	if d.Resolver != nil && d.Ask != nil {
		mux.Handle("POST "+settings+"sites/check-domain", d.Wrap(http.HandlerFunc(d.domain)))
	}
}

func (d Deps) record(r *http.Request, tool string, params map[string]any, failed string) {
	var err error
	if failed != "" {
		err = errors.New(failed)
	}
	d.Trail.Record(r.Context(), d.Actor(r), tool, params, err)
}

func decode(w http.ResponseWriter, r *http.Request, into any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "The request body is not the JSON this route reads.")
		return false
	}
	return true
}

// Disks is what a cluster answered.
type Disks struct {
	Answers bool `json:"answers"`
	storagecap.ClusterCapacity
}

// disks handles POST /api/v1/admin/settings/storage/check-disks.
//
// @Summary      Check the SeaweedFS disks before saving
// @Description  Asks a SeaweedFS master, saved or not, for its volume servers and each of them for its disks, and answers how many servers answered, their room in all, and the ones that did not (#3514). answers is false when the master or every volume server did not. The same client as the measurements is used and nothing is stored. The check is in the audit log.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  storagecap.SeaweedFS  true  "The addresses"
// @Success      200  {object}  settingchecks.Disks
// @Failure      400  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/storage/check-disks [post]
func (d Deps) disks(w http.ResponseWriter, r *http.Request) {
	var in storagecap.SeaweedFS
	if !decode(w, r, &in) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	got, err := d.Disks(ctx, in)
	if invalid, ok := errors.AsType[*storagecap.InvalidClusterError](err); ok {
		httpjson.WriteError(w, http.StatusBadRequest, invalid.Msg)
		return
	}
	params := map[string]any{"master_url": in.MasterURL, "volume_urls": in.VolumeURLs, "servers": got.Servers}
	if err != nil {
		reqlog.Failed(r, "settings: the disks of the file storage did not answer", err)
		d.record(r, auditDisks, params, "it did not answer")
		httpjson.WriteJSON(w, http.StatusOK, Disks{Unreached: []string{}})
		return
	}
	d.record(r, auditDisks, params, "")
	if got.Unreached == nil {
		got.Unreached = []string{}
	}
	httpjson.WriteJSON(w, http.StatusOK, Disks{Answers: got.Servers > 0, ClusterCapacity: got})
}

// Buckets is what a storage connection's credentials list.
type Buckets struct {
	Buckets []string `json:"buckets" example:"portal-files,map-tiles"`
}

// buckets handles GET /api/v1/admin/settings/maps/buckets.
//
// @Summary      List the buckets of a storage connection
// @Description  The buckets the connection's credentials list, by name, to choose where the maps are kept (#3516). A connection may use a bucket its credentials do not list. The question is in the audit log.
// @Tags         Settings
// @Produce      json
// @Param        connection  query  string  true  "The storage connection"
// @Success      200  {object}  settingchecks.Buckets
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/maps/buckets [get]
func (d Deps) buckets(w http.ResponseWriter, r *http.Request) {
	connection := r.URL.Query().Get(paramConnection)
	if connection == "" {
		httpjson.WriteError(w, http.StatusBadRequest, "Choose a storage connection.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	names, err := d.Buckets(ctx, connection)
	if err != nil {
		if noConnection(w, err, "storage", connection) {
			return
		}
		reqlog.Failed(r, "settings: listing the buckets of a connection failed", err)
		d.record(r, auditBuckets, map[string]any{paramConnection: connection}, "it did not answer")
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The buckets of this connection could not be read. Type the name of the bucket.")
		return
	}
	d.record(r, auditBuckets, map[string]any{paramConnection: connection, "buckets": len(names)}, "")
	names = append([]string{}, names...)
	slices.Sort(names)
	httpjson.WriteJSON(w, http.StatusOK, Buckets{Buckets: names})
}

// noConnection answers for a connection there is not, and says whether it did.
func noConnection(w http.ResponseWriter, err error, sort, connection string) bool {
	if !errors.Is(err, ErrNoConnection) {
		return false
	}
	httpjson.WriteError(w, http.StatusBadRequest, fmt.Sprintf("There is no %s connection “%s”.", sort, connection))
	return true
}

// Chats is the chat channels a bot is in.
type Chats struct {
	Chats []notification.ChatTarget `json:"chats"`
}

// chats handles GET /api/v1/admin/settings/channels/chats.
//
// @Summary      List the chat channels a bot is in
// @Description  The channels of Slack or Mattermost that the bot of a connection is in, by name, for a notification channel that is being written (#3505). They are read from the service now, so one the bot was invited to a moment ago is listed. The question is in the audit log.
// @Tags         Settings
// @Produce      json
// @Param        kind        query  string  true  "The service"  Enums(slack, mattermost)
// @Param        connection  query  string  true  "The API connection with the bot's token"
// @Success      200  {object}  settingchecks.Chats
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/channels/chats [get]
func (d Deps) chats(w http.ResponseWriter, r *http.Request) {
	kind, connection := r.URL.Query().Get("kind"), r.URL.Query().Get(paramConnection)
	if connection == "" || (kind != notification.ChannelKindSlack && kind != notification.ChannelKindMattermost) {
		httpjson.WriteError(w, http.StatusBadRequest, "Choose Slack or Mattermost, and an API connection.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	found, err := d.Chats(ctx, kind, connection)
	if err != nil {
		if noConnection(w, err, "API", connection) {
			return
		}
		reqlog.Failed(r, "settings: listing the chat channels of a connection failed", err)
		d.record(r, auditChats, map[string]any{paramConnection: connection, "kind": kind}, "it did not answer")
		httpjson.WriteError(w, http.StatusServiceUnavailable, "The channels of this connection could not be read. Type the channel.")
		return
	}
	d.record(r, auditChats, map[string]any{paramConnection: connection, "kind": kind, "chats": len(found)}, "")
	httpjson.WriteJSON(w, http.StatusOK, Chats{Chats: append([]notification.ChatTarget{}, found...)})
}

// Kept is what the next cleanup deletes under a limit.
type Kept struct {
	Releases int `json:"releases" example:"212"`
	Sites    int `json:"sites" example:"14"`
}

// keep handles GET /api/v1/admin/settings/sites/keep-preview.
//
// @Summary      Count the releases a limit deletes
// @Description  How many releases of how many sites the next cleanup deletes when every site and environment without a limit of its own keeps this many (#3517). A release in use, pinned by an application or waiting for approval is never counted. 0 keeps every release. Nothing is changed.
// @Tags         Settings
// @Produce      json
// @Param        keep  query  int  true  "Releases to keep, 0 for all of them"
// @Success      200  {object}  settingchecks.Kept
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sites/keep-preview [get]
func (d Deps) keep(w http.ResponseWriter, r *http.Request) {
	n, err := strconv.Atoi(r.URL.Query().Get("keep"))
	if err != nil || n < 0 || n > maxKeep {
		httpjson.WriteError(w, http.StatusBadRequest, "Releases to keep can be from 1 to 100,000, or 0 for all of them.")
		return
	}
	var out Kept
	if out.Releases, out.Sites, err = d.WouldPrune(r.Context(), n); err != nil {
		reqlog.Failed(r, "settings: counting the releases of a limit failed", err)
		httpjson.WriteError(w, http.StatusInternalServerError, "The releases could not be counted.")
		return
	}
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// DomainInput is a pages domain that may not be saved yet.
type DomainInput struct {
	Domain string `json:"domain" example:"pages.example.net"`
}

// Domain is where the addresses under a pages domain lead.
type Domain struct {
	Domain string `json:"domain" example:"pages.example.net"`
	// State is here when this portal answered there itself, another when
	// something else answers at the address of this portal, unconfirmed when
	// nothing could be asked there, elsewhere when they lead to another
	// address, nowhere when the name is not known, and holds_portal when the
	// portal itself is under it.
	State string `json:"state" enums:"here,another,unconfirmed,elsewhere,nowhere,holds_portal" example:"here"`
	// Addresses are the IP addresses they lead to.
	Addresses []string `json:"addresses" example:"203.0.113.10"`
	// Portal are the IP addresses of this portal they were compared with.
	Portal []string `json:"portal" example:"203.0.113.10"`
	Says   string   `json:"says" example:"Addresses under it lead to this portal."`
}

// domain handles POST /api/v1/admin/settings/sites/check-domain.
//
// @Summary      Check where a pages domain leads
// @Description  Looks up a name under the domain, saved or not, asks what answers there whether it is this portal, and compares its IP addresses with those of the portal's own name and with the saved addresses that domains of sites point to (#3517). here is only answered when this portal answered there itself, so another portal at the same address is told apart: another. unconfirmed says why nothing could be asked, such as a missing certificate. addresses is what the page offers for the domains of sites. Administrators only; the check is in the audit log, and what the address answered is not returned.
// @Tags         Settings
// @Accept       json
// @Produce      json
// @Param        body  body  settingchecks.DomainInput  true  "The domain"
// @Success      200  {object}  settingchecks.Domain
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      503  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/settings/sites/check-domain [post]
func (d Deps) domain(w http.ResponseWriter, r *http.Request) {
	var in DomainInput
	if !decode(w, r, &in) {
		return
	}
	out := Domain{Domain: strings.TrimSuffix(strings.ToLower(strings.TrimSpace(in.Domain)), "."), Addresses: []string{}, Portal: []string{}}
	if site.ValidateHostname(out.Domain) != nil {
		httpjson.WriteError(w, http.StatusBadRequest, "This is not a domain. It should look like pages.example.net.")
		return
	}
	if msg := (siteconfig.Settings{PagesDomain: out.Domain}).Refused(d.PortalHost); msg != "" {
		out.State, out.Says = "holds_portal", msg
		httpjson.WriteJSON(w, http.StatusOK, out)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), wait)
	defer cancel()
	own, err := d.lookUp(ctx, &out)
	if err != nil {
		reqlog.Failed(r, "settings: looking up a pages domain failed", err)
		d.record(r, auditDomain, map[string]any{"domain": out.Domain}, "the lookup failed")
		httpjson.WriteError(w, http.StatusServiceUnavailable, "It could not be checked, because the name service did not answer. Try again.")
		return
	}
	out.State, out.Says = judge(out, d.asked(ctx, out, own))
	d.record(r, auditDomain, map[string]any{"domain": out.Domain, "state": out.State}, "")
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// asked is what answers under a domain that leads somewhere.
func (d Deps) asked(ctx context.Context, out Domain, portal []string) portalproof.Outcome {
	if len(out.Addresses) == 0 {
		return portalproof.Silent
	}
	got, err := d.Ask(ctx, probe+out.Domain, portal)
	if err != nil {
		slog.InfoContext(ctx, "settings: a pages domain did not say who answers", "domain", logsan.SanitizeForLog(out.Domain), "error", logsan.SanitizeForLog(err.Error()))
	}
	return got
}

// lookUp fills in where the domain and the portal lead, and returns where the
// portal's own name does. That may be a name only this network knows, so that
// it is not found is no failure.
func (d Deps) lookUp(ctx context.Context, out *Domain) (own []string, err error) {
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) {
		out.Addresses, err = d.addresses(gctx, probe+out.Domain)
		return err
	})
	if d.PortalHost != "" {
		g.Go(func() (err error) {
			own, err = d.addresses(gctx, d.PortalHost)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		return nil, fmt.Errorf("the domain %s: %w", out.Domain, err)
	}
	portal := slices.Clone(own)
	if d.Addresses != nil {
		portal = append(portal, d.Addresses()...)
	}
	slices.Sort(portal)
	out.Portal = append(out.Portal, slices.Compact(portal)...)
	return own, nil
}

func (d Deps) addresses(ctx context.Context, host string) ([]string, error) {
	found, err := d.Resolver.LookupNetIP(ctx, "ip", host)
	if dns, ok := errors.AsType[*net.DNSError](err); ok && dns.IsNotFound {
		return []string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("looking up %s: %w", host, err)
	}
	out := make([]string, 0, len(found))
	for _, a := range found {
		out = append(out, a.Unmap().String())
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// judge says where a domain leads. Only the portal's own answer shows that it
// is this portal: an address may serve more than one.
func judge(d Domain, got portalproof.Outcome) (state, says string) {
	shared := slices.ContainsFunc(d.Addresses, func(a string) bool { return slices.Contains(d.Portal, a) })
	switch {
	case len(d.Addresses) == 0:
		return "nowhere", "Addresses under it lead nowhere yet. Add a record for *." + d.Domain + " where the domain is managed."
	case got == portalproof.This:
		return "here", "Addresses under it lead to this portal."
	case !shared:
		return "elsewhere", "Addresses under it lead somewhere else, to " + strings.Join(d.Addresses, " and ") + "."
	case got == portalproof.Another:
		return "another", "Something else answers at addresses under it, although they lead to the address of this portal. " +
			"It is another portal, or a server in front of this one that does not pass on this domain yet."
	case got == portalproof.NoCertificate:
		return "unconfirmed", "Addresses under it lead to the address of this portal. Whether it is this portal that answers could not be checked, because there is no valid certificate for *." + d.Domain + " yet."
	default:
		return "unconfirmed", "Addresses under it lead to the address of this portal. Whether it is this portal that answers could not be checked, because nothing answered. Open an address under it to see."
	}
}
