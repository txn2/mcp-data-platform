package feedbackapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/portaldomain"
	"github.com/txn2/mcp-data-platform/pkg/portal/threads"
)

// A thread's lifecycle past its messages (#2908): who changes its status,
// the notice a change sends, asking the author to validate, and what the
// caller may do.

// statusNotifier is the platform notifier's lifecycle half.
type statusNotifier struct {
	messageNotifier
	notices   []threads.StatusNotice
	withdrawn []string
	asked     []*threads.Thread
	askedBy   []string
	answers   []answered
}

func (n *statusNotifier) NotifyThreadStatus(_ context.Context, sn threads.StatusNotice) threads.StatusTold {
	n.notices = append(n.notices, sn)
	return threads.StatusTold{Author: true, Others: 2, At: sn.At.Add(threads.StatusUndoWindow)}
}

func (n *statusNotifier) WithdrawThreadStatus(_ context.Context, eventID string) {
	n.withdrawn = append(n.withdrawn, eventID)
}

func (n *statusNotifier) NotifyValidationRequest(_ context.Context, sn threads.StatusNotice) {
	n.asked = append(n.asked, sn.Thread)
	n.askedBy = append(n.askedBy, sn.ActorEmail)
}

func (n *statusNotifier) NotifyValidationAnswer(_ context.Context, sn threads.StatusNotice, to, reason string) {
	n.answers = append(n.answers, answered{sn, to, reason})
}

type answered struct {
	threads.StatusNotice
	to, reason string
}

// applyingStore applies a PATCH's status and a validation request to the
// thread it serves, as the database does.
type applyingStore struct{ *mockThreadStore }

func (s *applyingStore) UpdateThread(ctx context.Context, id string, u threads.ThreadUpdate, actorID, actorEmail string) error {
	if err := s.mockThreadStore.UpdateThread(ctx, id, u, actorID, actorEmail); err != nil {
		return err
	}
	if u.Status != nil {
		next := *s.getResult
		next.Status = *u.Status
		s.getResult = &next
	}
	return nil
}

func (s *applyingStore) RequestValidation(ctx context.Context, id, actorID, actorEmail string) error {
	if err := s.mockThreadStore.RequestValidation(ctx, id, actorID, actorEmail); err != nil {
		return err
	}
	next := *s.getResult
	next.ValidationState = threads.ValidationStatePending
	s.getResult = &next
	return nil
}

const (
	ownerAddr  = "owner@example.com"
	threadPath = "/api/v1/portal/threads/thr_1"
)

var ownerUser = &access.User{UserID: ownerID, Email: ownerAddr}

// lifecycleServer serves an asset thread authored by authorAddr on an asset
// ownerID owns; authorCanOpen shares the asset with its author.
type lifecycleServer struct {
	h        http.Handler
	store    *mockThreadStore
	notifier *statusNotifier
	audit    *recordingAudit
}

func newLifecycleServer(t *testing.T, user *access.User, thread *threads.Thread, authorCanOpen bool, general []string) lifecycleServer {
	t.Helper()
	store := &mockThreadStore{getResult: thread}
	shares := &mockShareStore{}
	if authorCanOpen {
		shares = authorShares()
	}
	s := lifecycleServer{store: store, notifier: &statusNotifier{}, audit: &recordingAudit{}}
	cfg := Config{
		Assets:   &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: ownerID, OwnerEmail: ownerAddr}},
		Shares:   shares,
		Threads:  &applyingStore{store},
		Notifier: s.notifier,
		Audit:    s.audit,
	}
	if general != nil {
		cfg.GeneralPeople = func(context.Context) []string { return general }
	}
	s.h = newTestServer(cfg, user)
	return s
}

// authorShares shares asset_1 with the thread's author.
func authorShares() *mockShareStore {
	return &mockShareStore{listByAsset: []portaldomain.Share{
		{ID: "s1", AssetID: "asset_1", SharedWithEmail: authorAddr, Permission: portaldomain.PermissionViewer},
		{ID: "s2", AssetID: "asset_1", SharedWithEmail: sharedAdminAddr, Permission: portaldomain.PermissionViewer},
	}}
}

// sharedAdminAddr is an administrator asset_1 is shared with: being an
// administrator opens no asset on its own (#3100).
const sharedAdminAddr = "admin@example.com"

func assetThread() *threads.Thread {
	return &threads.Thread{
		ID: "thr_1", Kind: threads.ThreadKindComment, TargetType: portaldomain.TargetTypeAsset, AssetID: "asset_1",
		AuthorID: authorID, AuthorEmail: authorAddr, Status: threads.ThreadStatusOpen,
	}
}

func generalThread() *threads.Thread {
	return &threads.Thread{
		ID: "thr_1", Kind: threads.ThreadKindComment, TargetType: portaldomain.TargetTypeStandalone,
		AuthorID: authorID, AuthorEmail: authorAddr, Status: threads.ThreadStatusOpen,
	}
}

func decodeBody(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var m map[string]any
	require.NoError(t, json.Unmarshal(raw, &m))
	return m
}

func statusBody(status string) map[string]any { return map[string]any{"status": status} }

// TestUpdateThread_TellsWhoTheStatusChangeReaches holds #2908's notice: a
// status change is handed to the notifier with the id of the event the
// change records, so an undo can withdraw it, and the answer says who it
// reaches and when.
func TestUpdateThread_TellsWhoTheStatusChangeReaches(t *testing.T) {
	s := newLifecycleServer(t, ownerUser, assetThread(), true, nil)
	before := time.Now()
	rec := doThreadReq(t, s.h, http.MethodPatch, threadPath, statusBody(threads.ThreadStatusResolved))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	require.Len(t, s.notifier.notices, 1)
	sn := s.notifier.notices[0]
	require.NotNil(t, s.store.lastUpdate)
	assert.True(t, strings.HasPrefix(s.store.lastUpdate.StatusEventID, "evt"), s.store.lastUpdate.StatusEventID)
	assert.Equal(t, s.store.lastUpdate.StatusEventID, sn.EventID, "the notice names the event the change records")
	assert.Equal(t, threads.ThreadStatusResolved, sn.Status)
	assert.Equal(t, ownerAddr, sn.ActorEmail)
	assert.False(t, sn.At.Before(before))

	body := decodeBody(t, rec.Body.Bytes())
	assert.Equal(t, threads.ThreadStatusResolved, body["status"])
	notice, ok := body["status_notice"].(map[string]any)
	require.True(t, ok, "%v", body)
	assert.Equal(t, true, notice["author"])
	assert.Equal(t, 2.0, notice["others"])
	atText, ok := notice["at"].(string)
	require.True(t, ok, "%v", notice)
	at, err := time.Parse(time.RFC3339Nano, atText)
	require.NoError(t, err)
	assert.WithinDuration(t, sn.At.Add(threads.StatusUndoWindow), at, time.Second)
}

// Each change that names what the caller read last is compared by the store,
// and a refused one answers with what was written and tells nobody.
func TestAChangeSomebodyElseWasFasterThan(t *testing.T) {
	refused := &threads.OvertakenError{Last: threads.ThreadEvent{ID: "evt_8", Body: "done already"}, Newest: "evt_9", Status: threads.ThreadStatusAnswered}
	for _, call := range []struct{ method, path, body string }{
		{http.MethodPatch, threadPath, `{"status":"resolved","after":"evt_1"}`},
		{http.MethodPost, threadPath + "/events", `{"body":"me too","after":"evt_1"}`},
		{http.MethodPost, threadPath + "/validation-request?after=evt_1", `null`},
	} {
		s := newLifecycleServer(t, ownerUser, assetThread(), true, nil)
		s.store.updateErr, s.store.appendErr, s.store.validateErr = refused, refused, refused
		rec := doThreadReq(t, s.h, call.method, call.path, json.RawMessage(call.body))
		require.Equal(t, http.StatusConflict, rec.Code, "%s %s", call.path, rec.Body.String())
		body := decodeBody(t, rec.Body.Bytes())
		assert.Equal(t, "evt_9", body["newest"], call.path)
		assert.Equal(t, threads.ThreadStatusAnswered, body["thread_status"], call.path)
		event, ok := body["event"].(map[string]any)
		require.True(t, ok, call.path)
		assert.Equal(t, "done already", event["body"], call.path)
		assert.Equal(t, "evt_1", s.store.reader.After, call.path)
		assert.Equal(t, ownerUser.Email, s.store.reader.Email, call.path)
		assert.Empty(t, s.notifier.notices)
		assert.Empty(t, s.notifier.asked)
	}
}

// TestUpdateThread_NoticeOnlyForAStatusChange: a PATCH that leaves the status
// as it is records no change event and tells nobody, and a notifier without
// the lifecycle half answers with no notice.
func TestUpdateThread_NoticeOnlyForAStatusChange(t *testing.T) {
	yes := true
	for name, body := range map[string]any{
		"same status":         statusBody(threads.ThreadStatusOpen),
		"requires_resolution": map[string]any{"requires_resolution": yes},
	} {
		s := newLifecycleServer(t, ownerUser, assetThread(), true, nil)
		rec := doThreadReq(t, s.h, http.MethodPatch, threadPath, body)
		require.Equal(t, http.StatusOK, rec.Code, name)
		assert.Empty(t, s.notifier.notices, name)
		require.NotNil(t, s.store.lastUpdate, name)
		assert.Empty(t, s.store.lastUpdate.StatusEventID, name)
		assert.NotContains(t, decodeBody(t, rec.Body.Bytes()), "status_notice", name)
	}

	store := &mockThreadStore{getResult: assetThread()}
	h := newTestServer(Config{
		Assets:   &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: ownerID}},
		Shares:   &mockShareStore{},
		Threads:  store,
		Notifier: &recordingNotifier{},
	}, ownerUser)
	rec := doThreadReq(t, h, http.MethodPatch, threadPath, statusBody(threads.ThreadStatusWontFix))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, decodeBody(t, rec.Body.Bytes()), "status_notice")
}

// TestUndoStatusChange_WithdrawsTheNotice holds #2908: a change undone inside
// its window sends nothing.
func TestUndoStatusChange_WithdrawsTheNotice(t *testing.T) {
	n := &statusNotifier{}
	srv := newTestServer(Config{
		Assets:   &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: ownerID, OwnerEmail: ownerAddr}},
		Shares:   authorShares(),
		Threads:  &undoingStore{editingStore: &editingStore{mockThreadStore: &mockThreadStore{getResult: assetThread()}}, restored: threads.ThreadStatusOpen},
		Notifier: n, Audit: &recordingAudit{},
	}, authorUser)
	rec := doThreadReq(t, srv, http.MethodPost, undoPath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, []string{"evt_1"}, n.withdrawn)

	// A refused undo withdraws nothing: the change stands.
	n = &statusNotifier{}
	srv = newTestServer(Config{
		Assets:   &mockAssetStore{getAsset: &portaldomain.Asset{ID: "asset_1", OwnerID: ownerID}},
		Shares:   authorShares(),
		Threads:  &undoingStore{editingStore: &editingStore{mockThreadStore: &mockThreadStore{getResult: assetThread()}}, err: threads.ErrUndoExpired},
		Notifier: n, Audit: &recordingAudit{},
	}, authorUser)
	rec = doThreadReq(t, srv, http.MethodPost, undoPath, nil)
	require.Equal(t, http.StatusConflict, rec.Code)
	assert.Empty(t, n.withdrawn)
}

// TestGeneralListPeopleChangeAGeneralThreadsStatus holds #2908 item 6: a
// person the General feedback list reaches changes a General thread's status
// and nothing else about it, and has no say over any other thread.
func TestGeneralListPeopleChangeAGeneralThreadsStatus(t *testing.T) {
	handler := &access.User{UserID: "h1", Email: "handler@example.com"}
	list := []string{" Handler@Example.com ", "other@example.com"}

	s := newLifecycleServer(t, handler, generalThread(), false, list)
	rec := doThreadReq(t, s.h, http.MethodPatch, threadPath, statusBody(threads.ThreadStatusResolved))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, s.notifier.notices, 1)

	yes, internal := true, "internal"
	for name, body := range map[string]any{
		"requires_resolution": map[string]any{"status": threads.ThreadStatusResolved, "requires_resolution": yes},
		"visibility":          map[string]any{"visibility": internal},
	} {
		s := newLifecycleServer(t, handler, generalThread(), false, list)
		rec := doThreadReq(t, s.h, http.MethodPatch, threadPath, body)
		assert.Equal(t, http.StatusForbidden, rec.Code, name)
		assert.Contains(t, rec.Body.String(), "can change only the status of a General thread", name)
		assert.Nil(t, s.store.lastUpdate, name)
	}

	for name, tc := range map[string]struct {
		user   *access.User
		thread *threads.Thread
		list   []string
	}{
		"not on the list":              {&access.User{UserID: "x1", Email: "x@example.com"}, generalThread(), list},
		"no list configured":           {handler, generalThread(), nil},
		"a thread that is not General": {handler, assetThread(), list},
	} {
		s := newLifecycleServer(t, tc.user, tc.thread, false, tc.list)
		rec := doThreadReq(t, s.h, http.MethodPatch, threadPath, statusBody(threads.ThreadStatusResolved))
		assert.Equal(t, http.StatusForbidden, rec.Code, name)
	}
}

// TestGetThread_SaysWhatTheCallerMayDo holds the permissions a client offers
// its actions by.
func TestGetThread_SaysWhatTheCallerMayDo(t *testing.T) {
	pending := assetThread()
	pending.ValidationState = threads.ValidationStatePending
	admin := &access.User{UserID: "admin1", Email: sharedAdminAddr, Roles: []string{"admin"}}
	viewer := &access.User{UserID: authorID + "-viewer", Email: authorAddr + ".viewer"}
	for name, tc := range map[string]struct {
		user    *access.User
		thread  *threads.Thread
		general []string
		want    threadPermissions
	}{
		"owner":                      {ownerUser, assetThread(), nil, threadPermissions{ChangeStatus: true, RequestValidation: true}},
		"owner while one is waiting": {ownerUser, pending, nil, threadPermissions{ChangeStatus: true}},
		"author":                     {authorUser, assetThread(), nil, threadPermissions{ChangeStatus: true}},
		"author asked to validate":   {authorUser, pending, nil, threadPermissions{ChangeStatus: true, RespondValidation: true}},
		"administrator, waiting":     {admin, pending, nil, threadPermissions{ChangeStatus: true, RespondValidation: true}},
		"General list person":        {&access.User{UserID: "h1", Email: "h@example.com"}, generalThread(), []string{"h@example.com"}, threadPermissions{ChangeStatus: true, RequestValidation: true}},
		"anyone on a General thread": {viewer, generalThread(), nil, threadPermissions{}},
	} {
		s := newLifecycleServer(t, tc.user, tc.thread, true, tc.general)
		rec := doThreadReq(t, s.h, http.MethodGet, threadPath, nil)
		require.Equal(t, http.StatusOK, rec.Code, "%s: %s", name, rec.Body.String())
		var got threadView
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got), name)
		assert.Equal(t, tc.want, got.Permissions, name)
		assert.Equal(t, "thr_1", got.ID, name)
	}

	// Without a share, an administrator opens the asset's page and so its
	// thread (#3626), and anybody else neither.
	for user, want := range map[*access.User]int{admin: http.StatusOK, viewer: http.StatusForbidden} {
		s := newLifecycleServer(t, user, pending, false, nil)
		rec := doThreadReq(t, s.h, http.MethodGet, threadPath, nil)
		assert.Equal(t, want, rec.Code, rec.Body.String())
	}
}

const validationRequestPath = threadPath + "/validation-request"

// TestRequestValidation_AsksTheAuthor holds #2908 item 3: the owner asks the
// author to validate from the portal; the thread waits on them, they are
// told, and the request is audited.
func TestRequestValidation_AsksTheAuthor(t *testing.T) {
	s := newLifecycleServer(t, ownerUser, assetThread(), true, nil)
	rec := doThreadReq(t, s.h, http.MethodPost, validationRequestPath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	assert.Equal(t, "thr_1", s.store.validatedThreadID)
	require.Len(t, s.notifier.asked, 1)
	assert.Equal(t, threads.ValidationStatePending, s.notifier.asked[0].ValidationState)
	assert.Equal(t, []string{ownerAddr}, s.notifier.askedBy)
	var got threadView
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, threads.ValidationStatePending, got.ValidationState)
	assert.Equal(t, threadPermissions{ChangeStatus: true}, got.Permissions, "a request is waiting, so no second one is offered")
	require.Len(t, s.audit.events, 1)
	assert.Equal(t, "request_validation", s.audit.events[0].Parameters["action"])
	assert.True(t, s.audit.events[0].Success)

	// A General list person asks a General thread's author.
	s = newLifecycleServer(t, &access.User{UserID: "h1", Email: "h@example.com"}, generalThread(), false, []string{"h@example.com"})
	rec = doThreadReq(t, s.h, http.MethodPost, validationRequestPath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.Len(t, s.notifier.asked, 1)
}

// TestRequestValidation_Refusals covers who cannot ask and when nobody may.
func TestRequestValidation_Refusals(t *testing.T) {
	viewer := &access.User{UserID: "v1", Email: "viewer@example.com"}
	for name, tc := range map[string]struct {
		user          *access.User
		thread        *threads.Thread
		authorCanOpen bool
		storeErr      error
		want          int
		says          string
	}{
		"the author":                {authorUser, assetThread(), true, nil, http.StatusForbidden, errValidateOwn},
		"a person with no standing": {viewer, assetThread(), true, nil, http.StatusForbidden, ""},
		"an author who cannot open": {ownerUser, assetThread(), false, nil, http.StatusConflict, errAuthorCannotOpen},
		"a store failure":           {ownerUser, assetThread(), true, assert.AnError, http.StatusInternalServerError, "failed to request validation"},
	} {
		s := newLifecycleServer(t, tc.user, tc.thread, tc.authorCanOpen, nil)
		s.store.validateErr = tc.storeErr
		rec := doThreadReq(t, s.h, http.MethodPost, validationRequestPath, nil)
		assert.Equal(t, tc.want, rec.Code, "%s: %s", name, rec.Body.String())
		assert.Contains(t, rec.Body.String(), tc.says, name)
		if tc.storeErr == nil {
			assert.Empty(t, s.store.validatedThreadID, name)
		}
		assert.Empty(t, s.notifier.asked, name)
	}
}

// TestListThreads_Filters holds the list filters manage_feedback passes
// through: validation_state and requires_resolution reach the store, and a
// requires_resolution that is not a boolean is ignored.
func TestListThreads_Filters(t *testing.T) {
	s := newLifecycleServer(t, ownerUser, assetThread(), true, nil)
	rec := doThreadReq(t, s.h, http.MethodGet, "/api/v1/portal/threads?asset_id=asset_1&validation_state=pending&requires_resolution=false", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	f := s.store.lastListFilter
	assert.Equal(t, threads.ValidationStatePending, f.ValidationState)
	require.NotNil(t, f.RequiresResolution)
	assert.False(t, *f.RequiresResolution)

	rec = doThreadReq(t, s.h, http.MethodGet, "/api/v1/portal/threads?asset_id=asset_1&requires_resolution=sometimes", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Nil(t, s.store.lastListFilter.RequiresResolution)
}

// TestPractitionerWorklist_GeneralThreadsForTheListsPeople holds #2908: the
// Worklist of a person the General feedback list reaches carries General
// threads, even with nothing of their own to act on; nobody else's does.
func TestPractitionerWorklist_GeneralThreadsForTheListsPeople(t *testing.T) {
	handler := &access.User{UserID: "h1", Email: "h@example.com"}
	s := newLifecycleServer(t, handler, generalThread(), false, []string{"h@example.com"})
	s.store.listResult = []threads.ThreadWithMeta{{Thread: *generalThread()}}
	s.store.listTotal = 1
	rec := doThreadReq(t, s.h, http.MethodGet, "/api/v1/portal/worklist/practitioner", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.True(t, s.store.lastListFilter.IncludeStandalone)
	assert.Equal(t, 1.0, decodeBody(t, rec.Body.Bytes())["total"])

	s = newLifecycleServer(t, &access.User{UserID: "x1", Email: "x@example.com"}, generalThread(), false, []string{"h@example.com"})
	rec = doThreadReq(t, s.h, http.MethodGet, "/api/v1/portal/worklist/practitioner", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, 0.0, decodeBody(t, rec.Body.Bytes())["total"])
	assert.False(t, s.store.lastListFilter.IncludeStandalone, "the store is not asked for a person with nothing to act on")
}
