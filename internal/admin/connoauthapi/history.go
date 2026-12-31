package connoauthapi

import (
	"cmp"
	"encoding/json"
	"net/http"
	"time"

	"github.com/txn2/mcp-data-platform/internal/httpjson"
	"github.com/txn2/mcp-data-platform/internal/listanswer"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/pkg/authevents"
)

// historyRead is how many events the history reads. The newest ones are kept
// for 90 days, and a connection renewed every ten minutes has as many.
const historyRead = 10000

// What a line of the history is, for the filter.
const (
	lineSignedIn = "signed_in"
	lineRenewed  = "renewed"
	lineFailed   = "failed"
	lineEnded    = "ended"
	lineOther    = "other"
)

var historyKinds = map[authevents.Type]string{
	authevents.TypeConnectCompleted:                 lineSignedIn,
	authevents.TypeRefreshSucceeded:                 lineRenewed,
	authevents.TypeConnectFailed:                    lineFailed,
	authevents.TypeRefreshFailedTransient:           lineFailed,
	authevents.TypeRefreshRotationPersistenceFailed: lineFailed,
	authevents.TypeRefreshFailedRevoked:             lineEnded,
	authevents.TypeRefreshSkippedExpired:            lineEnded,
	authevents.TypeRefreshSkippedNoToken:            lineEnded,
	authevents.TypeTokenDeletedRevoked:              lineEnded,
	authevents.TypeTokenDeletedAdmin:                lineEnded,
}

// HistoryLine is one thing that happened to a sign-in, or several renewals in
// a row.
type HistoryLine struct {
	ID string `json:"id"`
	// Type is the event, and Kind what a filter calls it.
	Type authevents.Type `json:"type" example:"refresh_succeeded"`
	Kind string          `json:"kind" enums:"signed_in,renewed,failed,ended,other" example:"renewed"`
	At   time.Time       `json:"at"`
	// Since is the first of Count renewals in a row; At is the last one.
	Since *time.Time `json:"since,omitempty"`
	Count int        `json:"count" example:"41"`
	// By is the person, empty for what the portal did by itself.
	By      string `json:"by,omitempty" example:"dana@example.com"`
	Service string `json:"service,omitempty" example:"login.example.com"`
	// Reason is the service's own word for a refusal, or the portal's.
	Reason string `json:"reason,omitempty" example:"invalid_grant"`
}

// History is the sign-in history of a connection, the newest first.
type History struct {
	Items []HistoryLine `json:"items"`
	listquery.Counts
	// Whole is false when there are older events than the ones that were read.
	Whole bool `json:"whole"`
}

var historyList = listquery.Memory[HistoryLine]{
	Text:    func(l HistoryLine) []string { return []string{l.Service, l.Reason} },
	Owners:  func(l HistoryLine) []listquery.Owner { return []listquery.Owner{{Address: l.By}} },
	Filters: map[string]func(HistoryLine) []string{"kind": func(l HistoryLine) []string { return []string{l.Kind} }},
	Times:   map[string]func(HistoryLine) time.Time{"at": func(l HistoryLine) time.Time { return l.At }},
	Default: func(a, b HistoryLine) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(b.ID, a.ID)) },
}

// signInHistory handles GET /api/v1/admin/connections/{kind}/{name}/sign-in-history.
//
// @Summary      List what happened to a connection's sign-in
// @Description  Returns the sign-ins, renewals, failures and ends of the last 90 days, the newest first. Renewals in a row are one line with their number. f.kind takes signed_in, renewed, failed, ended or other, and f.at a time (#3462).
// @Tags         Connections
// @Produce      json
// @Param        kind      path   string  true   "Connection kind"
// @Param        name      path   string  true   "Connection name"
// @Param        q         query  string  false  "Search in the person, the service and the reason"
// @Param        f.kind    query  string  false  "What happened"
// @Param        f.at      query  string  false  "When"
// @Param        page      query  int     false  "Page, from 1"
// @Param        per_page  query  int     false  "Lines on a page, 50 unless it is set, at most 200"
// @Success      200  {object}  History
// @Failure      400  {object}  httpjson.ProblemDetail
// @Failure      500  {object}  httpjson.ProblemDetail
// @Security     ApiKeyAuth
// @Security     BearerAuth
// @Router       /admin/connections/{kind}/{name}/sign-in-history [get]
func (h *handler) signInHistory(w http.ResponseWriter, r *http.Request) {
	req, err := listquery.Read(r, historyList.Fields())
	if err != nil {
		listanswer.Failed(w, r, "the sign-in history", err)
		return
	}
	var events []authevents.Event
	if h.cfg.AuthEventStore != nil {
		events, err = h.cfg.AuthEventStore.List(r.Context(), authevents.Filter{Kind: r.PathValue(pathKeyKind), Name: r.PathValue(pathKeyName), Limit: historyRead})
		if err != nil {
			listanswer.Failed(w, r, "the sign-in history", err)
			return
		}
	}
	out := History{Whole: len(events) < historyRead}
	out.Items, out.Counts = historyList.Of(historyLines(events), req)
	httpjson.WriteJSON(w, http.StatusOK, out)
}

// historyLines puts renewals that follow each other on one line.
func historyLines(events []authevents.Event) []HistoryLine {
	out := make([]HistoryLine, 0, len(events))
	for _, e := range events {
		if last := len(out) - 1; e.Type == authevents.TypeRefreshSucceeded && last >= 0 && out[last].Type == e.Type {
			since := e.OccurredAt
			out[last].Since, out[last].Count = &since, out[last].Count+1
			continue
		}
		line := HistoryLine{
			ID: e.ID, Type: e.Type, Kind: cmp.Or(historyKinds[e.Type], lineOther), At: e.OccurredAt, Count: 1, Service: e.IDPHost, Reason: eventReason(e.Detail),
		}
		if e.Actor != authevents.SystemBackgroundRefresh && e.Actor != authevents.SystemToolCall {
			line.By = e.Actor
		}
		out = append(out, line)
	}
	return out
}

func eventReason(detail json.RawMessage) string {
	var d struct {
		Code   string `json:"idp_error_code"`
		Reason string `json:"reason"`
		Class  string `json:"error_class"`
	}
	if json.Unmarshal(detail, &d) != nil {
		return ""
	}
	return cmp.Or(d.Code, d.Reason, d.Class)
}
