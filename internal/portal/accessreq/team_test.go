package accessreq

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	fileRoute     = "/api/v1/portal/resources/pf/access-request"
	requestsRoute = "/api/v1/portal/access-requests/"
)

// askedFile is a fixture with a file "owner" uploaded and these may give access
// to now. Others are asked when the uploader is not one of them.
func askedFile(givers ...string) *fixture {
	f := newFixture()
	f.givers = givers
	f.file = Target{Name: "plan.csv", OwnerEmail: "owner@example.com"}
	if !slices.Contains(givers, "owner") {
		f.file.OwnerOut, f.file.Others = true, []string{"lena@example.com", "lou@example.com"}
	}
	return f
}

// Whoever may give access to a file now answers for it, with a yes or a no:
// having uploaded it is not enough.
func TestAFileIsAnsweredForByWhoMayGiveIt(t *testing.T) {
	for _, tc := range []struct {
		who    string
		givers []string
		want   int
	}{
		{"owner", []string{"owner"}, http.StatusOK},
		{"owner", []string{"lena"}, http.StatusNotFound},
		{"lena", []string{"lena"}, http.StatusOK},
		{"mo", []string{"lena"}, http.StatusNotFound},
		{"admin", nil, http.StatusOK},
	} {
		for _, how := range []string{"/approve", "/decline"} {
			f := askedFile(tc.givers...)
			w, req := f.do("reader", http.MethodPost, fileRoute+"s", "")
			require.Equal(t, http.StatusCreated, w.Code, w.Body.String())
			id, _ := req["id"].(string)
			body := map[string]string{"/approve": `{"permission":"viewer"}`}[how]
			w, _ = f.do(tc.who, http.MethodPost, requestsRoute+id+how, body)
			assert.Equal(t, tc.want, w.Code, "%+v %s", tc, how)
			assert.Len(t, f.shared, map[bool]int{true: 1}[tc.want == http.StatusOK && how == "/approve"], "%+v %s", tc, how)
		}
	}
}

// The right to answer is asked at the time of the answer, not of the request.
func TestAFileIsAnsweredForByWhoMayNow(t *testing.T) {
	f := askedFile("owner")
	_, req := f.do("reader", http.MethodPost, fileRoute+"s", "")
	id, _ := req["id"].(string)
	f.givers = nil
	for _, how := range []string{"/approve", "/decline"} {
		w, _ := f.do("owner", http.MethodPost, requestsRoute+id+how, "")
		assert.Equal(t, http.StatusNotFound, w.Code, how)
	}
	assert.Empty(t, f.shared)
}

// Nobody answers their own request, whatever it is for and whatever they may
// do by now, an administrator neither. They do not find it among the ones that
// wait for them.
func TestNobodyAnswersTheirOwnRequest(t *testing.T) {
	for _, who := range []string{"owner", "admin"} {
		f := askedFile("owner", "admin")
		for i, r := range []Request{
			{TargetType: TargetAsset, TargetID: "a1"},
			{TargetType: TargetCollection, TargetID: "c1"},
			{TargetType: TargetPrompt, TargetID: "p1"},
			{TargetType: TargetSite, TargetID: "s1"},
			{TargetType: TargetResource, TargetID: "pf"},
			{TargetType: TargetAsset, TargetID: "missing"},
			{TargetType: TargetPortal, TargetID: TargetPortal},
			{TargetType: TargetSection, TargetID: "sites"},
		} {
			r.ID, r.Status, r.OwnerEmail = "r"+strconv.Itoa(i), StatusPending, "owner@example.com"
			byID, byEmail := r, r
			byID.RequesterID, byEmail.ID, byEmail.RequesterEmail = who, "e"+r.ID, strings.ToUpper(who)+"@example.com"
			f.store.rows = append(f.store.rows, &byID, &byEmail)
		}
		for _, r := range f.store.rows {
			for _, how := range []string{"/approve", "/decline"} {
				w, _ := f.do(who, http.MethodPost, requestsRoute+r.ID+how, "")
				assert.Equal(t, http.StatusNotFound, w.Code, "%s %s %s", who, r.TargetType, how)
			}
			assert.Equal(t, StatusPending, r.Status)
		}
	}
}

// Everybody who may give access to an item sees the requests for it on its
// page, and nobody else does.
func TestRequestsOfOneItem(t *testing.T) {
	f := askedFile("mo")
	_, _ = f.do("reader", http.MethodPost, fileRoute+"s", "")
	for who, want := range map[string]int{"mo": 1, "owner": 0, "reader": 0, "admin": 1} {
		_, out := f.do(who, http.MethodGet, "/api/v1/portal/access-requests?target_type=resource&target_id=pf", "")
		assert.Len(t, out["requests"], want, who)
	}
	_, out := f.do("mo", http.MethodGet, "/api/v1/portal/access-requests", "")
	assert.Empty(t, out["requests"], "who may answer is not asked by that")
	_, out = f.do("mo", http.MethodGet, "/api/v1/portal/access-requests?target_id=pf", "")
	assert.Empty(t, out["requests"])
}

// Others are asked for a file whose uploader may not give access to it, and
// the administrators where there is nobody else.
func TestAFileAsksOthers(t *testing.T) {
	f := askedFile("owner")
	_, page := f.do("reader", http.MethodGet, fileRoute, "")
	assert.Equal(t, "owner@example.com", page["owner_email"])
	f.do("reader", http.MethodPost, fileRoute+"s", "")
	assert.Equal(t, []string{"owner@example.com"}, f.asked)

	f = askedFile("lena")
	_, page = f.do("reader", http.MethodGet, fileRoute, "")
	assert.Equal(t, "lena@example.com", page["owner_email"])
	assert.Nil(t, page["owner_left"])
	_, req := f.do("reader", http.MethodPost, fileRoute+"s", "")
	assert.Equal(t, "lena@example.com", req["owner_email"])
	assert.Equal(t, []string{"lena@example.com", "lou@example.com"}, f.asked)

	f = askedFile("lena")
	f.file.Others = nil
	_, page = f.do("reader", http.MethodGet, fileRoute, "")
	assert.Empty(t, page["owner_email"])
	assert.Equal(t, true, page["owner_left"])
	f.do("reader", http.MethodPost, fileRoute+"s", "")
	assert.Empty(t, f.asked, "nobody is named, so administrators are told")
}

// A prompt that belongs to everybody has nothing to share.
func TestPublicPromptIsNotShared(t *testing.T) {
	f := newFixture()
	f.file = Target{Name: "Weekly", OwnerEmail: "owner@example.com", Public: true}
	_, req := f.do("reader", http.MethodPost, "/api/v1/portal/prompts/pf/access-requests", "")
	id, _ := req["id"].(string)
	w, out := f.do("owner", http.MethodPost, requestsRoute+id+"/approve", `{"permission":"viewer"}`)
	assert.Equal(t, http.StatusConflict, w.Code)
	assert.Contains(t, out["detail"], "can only be declined")
	assert.Empty(t, f.shared)
	w, _ = f.do("owner", http.MethodPost, requestsRoute+id+"/decline", "")
	assert.Equal(t, http.StatusOK, w.Code)
}
