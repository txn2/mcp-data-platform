package middleware

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// --- mock store for middleware tests ---

type mockResourceStore struct {
	resources map[string]*resource.Resource
	deleted   []string // ids passed to Delete (records orphan prunes)
}

func newMockResourceStore() *mockResourceStore {
	return &mockResourceStore{resources: make(map[string]*resource.Resource)}
}

// Delete records the id and removes the row, so mockResourceStore satisfies the
// optional resourcePruner capability the read path uses to prune orphans.
func (m *mockResourceStore) Delete(_ context.Context, id string) error {
	m.deleted = append(m.deleted, id)
	delete(m.resources, id)
	return nil
}

// List answers the resources in the filter's scopes in the order of their ids,
// after AfterID and at most Limit of them, with the number there are after it.
func (m *mockResourceStore) List(_ context.Context, filter resource.Filter) ([]resource.Resource, int, error) {
	var result []resource.Resource
	for _, id := range slices.Sorted(maps.Keys(m.resources)) {
		r := m.resources[id]
		if id <= filter.AfterID {
			continue
		}
		for _, sf := range filter.Scopes {
			if sf.Scope == r.Scope && (sf.Scope == resource.ScopeGlobal || sf.ScopeID == r.ScopeID) {
				result = append(result, *r)
				break
			}
		}
	}
	total := len(result)
	if filter.Limit > 0 && total > filter.Limit {
		result = result[:filter.Limit]
	}
	return result, total, nil
}

func (m *mockResourceStore) GetByURI(_ context.Context, uri string) (*resource.Resource, error) {
	for _, r := range m.resources {
		if r.URI == uri {
			return r, nil
		}
	}
	return nil, fmt.Errorf("not found: %w", sql.ErrNoRows)
}

// --- mock S3 blob reader ---

type mockBlobReader struct {
	objects map[string][]byte
	getErr  error // when set, GetObject returns this regardless of objects
}

func newMockBlobReader() *mockBlobReader {
	return &mockBlobReader{objects: make(map[string][]byte)}
}

func (m *mockBlobReader) GetObject(_ context.Context, _, key string) (body []byte, ct string, err error) {
	if m.getErr != nil {
		return nil, "", m.getErr
	}
	data, ok := m.objects[key]
	if !ok {
		return nil, "", fmt.Errorf("s3 get: NoSuchKey: the specified key does not exist; status code: 404")
	}
	return data, "text/plain", nil
}

func TestReadParams(t *testing.T) {
	// Build a mock request matching resources/read format.
	reqData := map[string]any{
		"params": map[string]any{
			"uri": "mcp://global/samples/test.csv",
		},
	}
	raw, _ := json.Marshal(reqData)
	var req mcp.ReadResourceRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	params, err := readParams(&req)
	if err != nil {
		t.Fatalf("readParams error: %v", err)
	}
	if params.URI != "mcp://global/samples/test.csv" {
		t.Errorf("got %q, want %q", params.URI, "mcp://global/samples/test.csv")
	}
}

func TestReadParams_NilRequest(t *testing.T) {
	_, err := readParams(nil)
	if err == nil {
		t.Error("expected error for nil request")
	}
}

func TestReadParams_WrongParamsType(t *testing.T) {
	req := &mcp.ServerRequest[*mcp.ListResourcesParams]{Params: &mcp.ListResourcesParams{}}
	_, err := readParams(req)
	if err == nil {
		t.Error("expected error for wrong params type")
	}
}

func TestScopesFromPlatformContext(t *testing.T) {
	pc := &PlatformContext{
		UserID:      "user-1",
		Roles:       []string{"analyst"},
		PersonaName: "analyst",
	}

	cfg := ManagedResourceConfig{
		PersonasForRoles: func(_ []string) []string {
			return []string{"analyst", "viewer"}
		},
	}
	scopes := scopesFromPlatformContext(pc, cfg)

	// Should have: global + user/user-1 + persona/analyst + persona/viewer = 4
	if len(scopes) != 4 {
		t.Errorf("expected 4 scopes, got %d: %v", len(scopes), scopes)
	}
}

func TestClaimsFromPC(t *testing.T) {
	pc := &PlatformContext{
		UserID:      "u1",
		Roles:       []string{"admin"},
		PersonaName: "admin",
	}

	// Without PersonasForRoles, falls back to PersonaName
	cfg := ManagedResourceConfig{}
	claims := claimsFromPC(pc, cfg)
	if claims.Sub != "u1" {
		t.Errorf("Sub = %q, want %q", claims.Sub, "u1")
	}
	if len(claims.Personas) != 1 || claims.Personas[0] != "admin" {
		t.Errorf("Personas = %v, want [admin]", claims.Personas)
	}

	// With PersonasForRoles
	cfg.PersonasForRoles = func(_ []string) []string { return []string{"a", "b"} }
	claims = claimsFromPC(pc, cfg)
	if len(claims.Personas) != 2 {
		t.Errorf("Personas = %v, want [a b]", claims.Personas)
	}

	// IsAdmin propagated from PlatformContext.
	pc.IsAdmin = true
	cfg.PersonasForRoles = nil
	claims = claimsFromPC(pc, cfg)
	if !claims.IsAdmin {
		t.Error("expected IsAdmin=true when PlatformContext.IsAdmin is true")
	}

	// IsAdmin=false propagated.
	pc.IsAdmin = false
	claims = claimsFromPC(pc, cfg)
	if claims.IsAdmin {
		t.Error("expected IsAdmin=false when PlatformContext.IsAdmin is false")
	}

	// The retired persona-admin role writes no persona folder (#2899).
	pc.Roles = []string{"dp_persona-admin:finance", "dp_analyst"}
	claims = claimsFromPC(pc, cfg)
	if len(claims.WritePersonas) != 0 {
		t.Errorf("WritePersonas = %v, want none", claims.WritePersonas)
	}
}

func TestGetOrAuthenticatePC(t *testing.T) {
	t.Run("returns existing PlatformContext", func(t *testing.T) {
		existing := &PlatformContext{UserID: "existing"}
		ctx := context.WithValue(context.Background(), platformContextKey, existing)
		got, _ := getOrAuthenticatePC(ctx, nil, nil, nil, nil)
		if got != existing {
			t.Error("should return existing PlatformContext")
		}
	})

	t.Run("authenticates when no PlatformContext", func(t *testing.T) {
		auth := &mockManagedAuth{
			user: &UserInfo{UserID: "u1", Email: "u1@example.com", Roles: []string{"dp_admin"}},
		}
		cfg := ManagedResourceConfig{
			Authenticator:    auth,
			AdminRule:        func(roles []string) bool { return slices.Contains(roles, "dp_admin") },
			PersonasForRoles: func(_ []string) []string { return []string{"admin"} },
		}
		// Pass a request so bridgeAuthToken is exercised.
		req := &mcp.ServerRequest[*mcp.ReadResourceParams]{
			Params: &mcp.ReadResourceParams{URI: "mcp://global/test/file.txt"},
		}
		got, _ := getOrAuthenticatePC(context.Background(), req, cfg.Authenticator, cfg.PersonasForRoles, cfg.AdminRule)
		if got == nil {
			t.Fatal("expected non-nil PlatformContext")
		}
		if got.UserID != "u1" {
			t.Errorf("UserID = %q, want u1", got.UserID)
		}
		if !got.IsAdmin {
			t.Error("expected IsAdmin=true for admin persona")
		}
	})

	// A person whose roles make them a member of the admin persona without
	// resolving to it is not an administrator (#2257): membership was the
	// rule here, and it differed from every other surface's.
	t.Run("membership of the admin persona is not admin", func(t *testing.T) {
		auth := &mockManagedAuth{user: &UserInfo{UserID: "u3", Roles: []string{"dp_analyst", "shared"}}}
		got, _ := getOrAuthenticatePC(context.Background(), nil, auth,
			func(_ []string) []string { return []string{"analyst", "admin"} },
			func(roles []string) bool { return slices.Contains(roles, "dp_admin") })
		if got == nil || got.IsAdmin {
			t.Fatalf("IsAdmin should follow the admin rule, got %+v", got)
		}
	})

	// A managed-script run reads a resource through resources/read on this
	// direct-authentication path. It acts for its author, as on the tool-call
	// path, so it reads its author's library and no one else's (#2616).
	t.Run("a run reads its author's library and no other", func(t *testing.T) {
		auth := &mockManagedAuth{user: &UserInfo{
			UserID: "script:report", Roles: []string{"dp_analyst"},
			OnBehalfOf: "owner@example.com", OnBehalfOfSub: "apikey:owner",
		}}
		pc, _ := getOrAuthenticatePC(context.Background(), nil, auth, func(_ []string) []string { return []string{"analyst"} }, nil)
		if pc == nil || pc.OnBehalfOfEmail != "owner@example.com" || pc.OnBehalfOfSub != "apikey:owner" {
			t.Fatalf("the run's author is not carried: %+v", pc)
		}
		claims := claimsFromPC(pc, ManagedResourceConfig{})
		if !resource.CanReadResource(claims, &resource.Resource{Scope: resource.ScopeUser, ScopeID: "apikey:owner"}) {
			t.Error("a run cannot read its author's own resource")
		}
		if resource.CanReadResource(claims, &resource.Resource{Scope: resource.ScopeUser, ScopeID: "apikey:peer"}) {
			t.Error("a run reads another person's resource")
		}
	})

	// A managed-script run's in-process session carries its user on the
	// server's context, as the tool-call path reads it; no token is sent.
	t.Run("a pre-authenticated user needs no authenticator", func(t *testing.T) {
		ctx := WithPreAuthenticatedUser(context.Background(), &UserInfo{
			UserID: "script:report", Roles: []string{"dp_analyst"}, AuthType: AuthTypeScript,
			OnBehalfOf: "owner@example.com", OnBehalfOfSub: "apikey:owner",
		})
		pc, _ := getOrAuthenticatePC(ctx, nil, &mockManagedAuth{err: errors.New("no token")}, func(_ []string) []string { return []string{"analyst"} }, nil)
		if pc == nil || pc.UserID != "script:report" || pc.OnBehalfOfSub != "apikey:owner" || pc.PersonaName != "analyst" {
			t.Fatalf("the pre-authenticated run is not the caller: %+v", pc)
		}
	})

	t.Run("returns nil when auth fails", func(t *testing.T) {
		auth := &mockManagedAuth{err: fmt.Errorf("unauthorized")}
		cfg := ManagedResourceConfig{Authenticator: auth}
		got, _ := getOrAuthenticatePC(context.Background(), nil, cfg.Authenticator, cfg.PersonasForRoles, cfg.AdminRule)
		if got != nil {
			t.Error("expected nil when auth fails")
		}
	})

	t.Run("returns nil when no authenticator", func(t *testing.T) {
		got, _ := getOrAuthenticatePC(context.Background(), nil, nil, nil, nil)
		if got != nil {
			t.Error("expected nil when no authenticator configured")
		}
	})

	t.Run("non-admin persona does not set IsAdmin", func(t *testing.T) {
		auth := &mockManagedAuth{
			user: &UserInfo{UserID: "u2", Roles: []string{"dp_analyst"}},
		}
		cfg := ManagedResourceConfig{
			Authenticator:    auth,
			AdminRule:        func(roles []string) bool { return slices.Contains(roles, "dp_admin") },
			PersonasForRoles: func(_ []string) []string { return []string{"analyst"} },
		}
		got, _ := getOrAuthenticatePC(context.Background(), nil, cfg.Authenticator, cfg.PersonasForRoles, cfg.AdminRule)
		if got == nil {
			t.Fatal("expected non-nil PlatformContext")
		}
		if got.IsAdmin {
			t.Error("expected IsAdmin=false for non-admin persona")
		}
		if got.PersonaName != "analyst" {
			t.Errorf("PersonaName = %q, want analyst", got.PersonaName)
		}
	})
}

// mockManagedAuth is a minimal Authenticator for resource middleware tests.
type mockManagedAuth struct {
	user *UserInfo
	err  error
}

func (m *mockManagedAuth) Authenticate(_ context.Context) (*UserInfo, error) {
	return m.user, m.err
}

// --- handleManagedList tests ---

// listOf runs one resources/list through the middleware over static, the SDK's
// own resources.
func listOf(ctx context.Context, t *testing.T, cfg ManagedResourceConfig, cursor string, static ...*mcp.Resource) (*mcp.ListResourcesResult, error) {
	t.Helper()
	handler := MCPManagedResourceMiddleware(cfg)(func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return &mcp.ListResourcesResult{Resources: slices.Clone(static)}, nil
	})
	result, err := handler(ctx, methodListResources, &mcp.ServerRequest[*mcp.ListResourcesParams]{Params: &mcp.ListResourcesParams{Cursor: cursor}})
	if err != nil {
		return nil, err
	}
	list, ok := result.(*mcp.ListResourcesResult)
	if !ok {
		t.Fatalf("result type = %T, want *mcp.ListResourcesResult", result)
	}
	return list, nil
}

// urisOf is the addresses of a page.
func urisOf(list *mcp.ListResourcesResult) []string {
	out := make([]string, 0, len(list.Resources))
	for _, r := range list.Resources {
		out = append(out, r.URI)
	}
	return out
}

// filed is a resource of a library, its address made of the library and the id.
func filed(id string, scope resource.Scope, owner string) *resource.Resource {
	return &resource.Resource{
		ID: id, Scope: scope, ScopeID: owner, URI: "mcp://" + string(scope) + "/" + owner + "/" + id,
		DisplayName: "File " + id, Description: "About " + id, MIMEType: "text/csv",
	}
}

var staticFile = &mcp.Resource{URI: "file:///static.txt", Name: "Static"}

// TestMCPManagedResourceMiddleware_ListIsWhatTheCallerCanOpen: the files come
// from the store, those of the caller's own libraries, their personas' and the
// global one, and nobody else's (#3615).
func TestMCPManagedResourceMiddleware_ListIsWhatTheCallerCanOpen(t *testing.T) {
	store := newMockResourceStore()
	for _, r := range []*resource.Resource{
		filed("r1", resource.ScopeGlobal, ""), filed("r2", resource.ScopeUser, "u1"), filed("r3", resource.ScopeUser, "u2"),
		filed("r4", resource.ScopePersona, "analyst"), filed("r5", resource.ScopePersona, "finance"),
	} {
		store.resources[r.ID] = r
	}
	cfg := ManagedResourceConfig{
		Store: store, URIScheme: "mcp",
		PersonasForRoles: func([]string) []string { return []string{"analyst"} },
	}
	want := []string{staticFile.URI, "mcp://global//r1", "mcp://user/u1/r2", "mcp://persona/analyst/r4"}

	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "u1"})
	list, err := listOf(ctx, t, cfg, "", staticFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := urisOf(list); !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
	if r := list.Resources[1]; r.Name != "File r1" || r.Description != "About r1" || r.MIMEType != "text/csv" {
		t.Errorf("a managed file is listed as %+v", r)
	}

	// resources/list runs without a tool call's context: the middleware finds
	// out itself who asks.
	cfg.Authenticator = &mockManagedAuth{user: &UserInfo{UserID: "u1", Roles: []string{"dp_analyst"}}}
	list, err = listOf(context.Background(), t, cfg, "", staticFile)
	if err != nil {
		t.Fatal(err)
	}
	if got := urisOf(list); !slices.Equal(got, want) {
		t.Errorf("without a context listed %v, want %v", got, want)
	}
}

// Who has not signed in is given the server's own resources alone, also with
// the cursor of somebody who has.
func TestMCPManagedResourceMiddleware_ListNoAuthReturnsStaticOnly(t *testing.T) {
	store := newMockResourceStore()
	store.resources["r1"] = filed("r1", resource.ScopeGlobal, "")
	cfg := ManagedResourceConfig{Store: store, URIScheme: "mcp"}
	for cursor, want := range map[string][]string{"": {staticFile.URI}, managedCursor + "r0": {}} {
		list, err := listOf(context.Background(), t, cfg, cursor, staticFile)
		if err != nil {
			t.Fatal(err)
		}
		if got := urisOf(list); !slices.Equal(got, want) || list.NextCursor != "" {
			t.Errorf("cursor %q: listed %v and goes on at %q, want %v", cursor, got, list.NextCursor, want)
		}
	}
}

func TestMCPManagedResourceMiddleware_ListNoStore(t *testing.T) {
	for cursor, want := range map[string][]string{"": {staticFile.URI}, managedCursor + "r0": {}} {
		list, err := listOf(context.Background(), t, ManagedResourceConfig{}, cursor, staticFile)
		if err != nil {
			t.Fatal(err)
		}
		if got := urisOf(list); !slices.Equal(got, want) {
			t.Errorf("cursor %q: listed %v, want %v", cursor, got, want)
		}
	}
}

// TestMCPManagedResourceMiddleware_ListStoreErrorIsAnError: a client would keep
// a list without the files as the whole one.
func TestMCPManagedResourceMiddleware_ListStoreErrorIsAnError(t *testing.T) {
	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "u1"})
	_, err := listOf(ctx, t, ManagedResourceConfig{Store: &errorResourceStore{}, URIScheme: "mcp"}, "", staticFile)
	if err == nil || strings.Contains(err.Error(), "database error") {
		t.Errorf("error = %v, want one that does not name the store's", err)
	}
}

// TestMCPManagedResourceMiddleware_ListPages: two replicas answer the pages in
// turn, a file is deleted and another added meanwhile, and every file that was
// there throughout is given once.
func TestMCPManagedResourceMiddleware_ListPages(t *testing.T) {
	store := newMockResourceStore()
	const files = 2*resource.MaxListLimit + 50
	for i := range files {
		id := fmt.Sprintf("r%04d", i)
		store.resources[id] = filed(id, resource.ScopeUser, "u1")
	}
	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "u1"})
	given, pages := map[string]int{}, 0
	for cursor := ""; pages == 0 || cursor != ""; pages++ {
		// Each replica is a middleware of its own; it knows nothing of the
		// page before.
		list, err := listOf(ctx, t, ManagedResourceConfig{Store: store, URIScheme: "mcp"}, cursor, staticFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, uri := range urisOf(list) {
			given[uri]++
		}
		cursor = list.NextCursor
		if pages == 0 {
			delete(store.resources, "r0000")
			store.resources["r0000a"] = filed("r0000a", resource.ScopeUser, "u1")
		}
	}
	if pages != 3 || len(given) != files+1 {
		t.Errorf("%d pages gave %d resources, want 3 and %d", pages, len(given), files+1)
	}
	for uri, n := range given {
		if n != 1 {
			t.Errorf("%s was given %d times", uri, n)
		}
	}
}

// The SDK's own pages come first: its cursor is passed on, and the files follow
// its last page.
func TestMCPManagedResourceMiddleware_ListFollowsTheServersOwnPages(t *testing.T) {
	store := newMockResourceStore()
	store.resources["r1"] = filed("r1", resource.ScopeGlobal, "")
	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "u1"})
	handler := MCPManagedResourceMiddleware(ManagedResourceConfig{Store: store})(func(_ context.Context, _ string, req mcp.Request) (mcp.Result, error) {
		if listCursor(req) == "" {
			return &mcp.ListResourcesResult{Resources: []*mcp.Resource{staticFile}, NextCursor: "c2Rr"}, nil
		}
		return &mcp.ListResourcesResult{Resources: []*mcp.Resource{{URI: "file:///second.txt"}}}, nil
	})
	var got [][]string
	for cursor := ""; len(got) == 0 || cursor != ""; {
		result, err := handler(ctx, methodListResources, &mcp.ServerRequest[*mcp.ListResourcesParams]{Params: &mcp.ListResourcesParams{Cursor: cursor}})
		if err != nil {
			t.Fatal(err)
		}
		list, ok := result.(*mcp.ListResourcesResult)
		if !ok {
			t.Fatalf("result type = %T", result)
		}
		got, cursor = append(got, urisOf(list)), list.NextCursor
	}
	if want := "[[file:///static.txt] [file:///second.txt mcp://global//r1]]"; fmt.Sprint(got) != want {
		t.Errorf("pages %v, want %s", got, want)
	}
}

// TestMCPManagedResourceMiddleware_ListLeavesOut: an address that does not parse
// (a mailbox attachment filed before its name was made safe, #3119) and what
// the platform adds for a moment to have the SDK notify its sessions.
func TestMCPManagedResourceMiddleware_ListLeavesOut(t *testing.T) {
	store := newMockResourceStore()
	store.resources["r1"] = filed("r1", resource.ScopeGlobal, "")
	store.resources["r2"] = &resource.Resource{ID: "r2", Scope: resource.ScopeGlobal, URI: "mcp://global/mail/Top 10% on FB.png"}
	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "u1"})
	list, err := listOf(ctx, t, ManagedResourceConfig{Store: store, HiddenURI: "listchanged://resources"}, "", &mcp.Resource{URI: "listchanged://resources"}, staticFile)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := urisOf(list), []string{staticFile.URI, "mcp://global//r1"}; !slices.Equal(got, want) {
		t.Errorf("listed %v, want %v", got, want)
	}
}

func TestListCursor(t *testing.T) {
	for name, req := range map[string]mcp.Request{
		"no request": nil,
		"no params":  &mcp.ServerRequest[*mcp.ListResourcesParams]{},
		"other":      &mcp.ServerRequest[*mcp.ReadResourceParams]{Params: &mcp.ReadResourceParams{}},
	} {
		if got := listCursor(req); got != "" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// errorResourceStore always returns an error for List.
type errorResourceStore struct{}

func (*errorResourceStore) List(_ context.Context, _ resource.Filter) ([]resource.Resource, int, error) {
	return nil, 0, fmt.Errorf("database error")
}

func (*errorResourceStore) GetByURI(_ context.Context, _ string) (*resource.Resource, error) {
	return nil, fmt.Errorf("not found")
}

func TestManagedURIPrefix_Default(t *testing.T) {
	cfg := ManagedResourceConfig{} // no URIScheme set
	if got := managedURIPrefix(cfg); got != "mcp://" {
		t.Errorf("managedURIPrefix() = %q, want mcp://", got)
	}
}

// --- handleManagedRead tests ---

func makeReadRequest(t *testing.T, uri string) *mcp.ReadResourceRequest {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{
		"params": map[string]any{"uri": uri},
	})
	var req mcp.ReadResourceRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("unmarshal read request: %v", err)
	}
	return &req
}

func TestMCPManagedResourceMiddleware_ReadManaged(t *testing.T) {
	store := newMockResourceStore()
	blob := newMockBlobReader()

	store.resources["r1"] = &resource.Resource{
		ID:          "r1",
		Scope:       resource.ScopeGlobal,
		URI:         "mcp://global/samples/test.csv",
		DisplayName: "Test CSV",
		MIMEType:    "text/csv",
		S3Key:       "resources/global/r1/test.csv",
	}
	blob.objects["resources/global/r1/test.csv"] = []byte("col1,col2\na,b")

	cfg := ManagedResourceConfig{
		Store:     store,
		S3Client:  blob,
		S3Bucket:  "test-bucket",
		URIScheme: "mcp",
	}

	nextCalled := false
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		nextCalled = true
		return nil, fmt.Errorf("should not reach next")
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	// Create context with PlatformContext (needed for permission check).
	pc := &PlatformContext{UserID: "user-1", Roles: []string{"admin"}}
	ctx := WithPlatformContext(context.Background(), pc)

	req := makeReadRequest(t, "mcp://global/samples/test.csv")
	result, err := handler(ctx, methodReadResource, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if nextCalled {
		t.Error("next handler should not have been called for managed resource")
	}

	readResult, ok := result.(*mcp.ReadResourceResult)
	if !ok {
		t.Fatalf("result type = %T, want *mcp.ReadResourceResult", result)
	}

	if len(readResult.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(readResult.Contents))
	}
	content := readResult.Contents[0]
	if content.URI != "mcp://global/samples/test.csv" {
		t.Errorf("URI = %q", content.URI)
	}
	if content.Text != "col1,col2\na,b" {
		t.Errorf("Text = %q", content.Text)
	}
}

func TestMCPManagedResourceMiddleware_ReadFallsThrough(t *testing.T) {
	store := newMockResourceStore()

	cfg := ManagedResourceConfig{
		Store:     store,
		URIScheme: "mcp",
	}

	nextCalled := false
	expectedResult := &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:  "file:///some/file.txt",
			Text: "static content",
		}},
	}
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		nextCalled = true
		return expectedResult, nil
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	// URI with a different scheme should fall through.
	req := makeReadRequest(t, "file:///some/file.txt")
	result, err := handler(context.Background(), methodReadResource, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !nextCalled {
		t.Error("next handler should have been called for non-managed URI")
	}

	readResult, ok := result.(*mcp.ReadResourceResult)
	if !ok {
		t.Fatalf("result type = %T", result)
	}
	if len(readResult.Contents) != 1 || readResult.Contents[0].Text != "static content" {
		t.Errorf("unexpected result: %v", readResult)
	}
}

func TestMCPManagedResourceMiddleware_ReadURINotInStore(t *testing.T) {
	store := newMockResourceStore() // empty

	cfg := ManagedResourceConfig{
		Store:     store,
		URIScheme: "mcp",
	}

	nextCalled := false
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		nextCalled = true
		return &mcp.ReadResourceResult{}, nil
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	// URI matches scheme but not in store -- falls through to next.
	req := makeReadRequest(t, "mcp://global/nonexistent/file.txt")
	_, err := handler(context.Background(), methodReadResource, req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if !nextCalled {
		t.Error("next handler should have been called when URI not in store")
	}
}

// --- fetchResourceContent tests ---

func TestFetchResourceContent_TextInline(t *testing.T) {
	blob := newMockBlobReader()
	blob.objects["resources/global/r1/test.csv"] = []byte("col1,col2\na,b")

	cfg := ManagedResourceConfig{
		S3Client: blob,
		S3Bucket: "test-bucket",
	}
	res := &resource.Resource{
		URI:      "mcp://global/samples/test.csv",
		MIMEType: "text/csv",
		S3Key:    "resources/global/r1/test.csv",
	}

	result, err := fetchResourceContent(context.Background(), cfg, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(result.Contents))
	}
	c := result.Contents[0]
	if c.Text != "col1,col2\na,b" {
		t.Errorf("Text = %q", c.Text)
	}
	if c.Blob != nil {
		t.Error("expected nil Blob for text content")
	}
	if c.MIMEType != "text/csv" {
		t.Errorf("MIMEType = %q", c.MIMEType)
	}
}

// TestFetchResourceContent_TextThatIsNotUTF8IsABlob: a text file holding a
// byte that is not UTF-8 (a Latin-1 CSV) is sent as a blob, byte for byte,
// since a JSON string would replace that byte (#2616).
func TestFetchResourceContent_TextThatIsNotUTF8IsABlob(t *testing.T) {
	latin1 := []byte("name\nJos\xe9\n")
	blob := newMockBlobReader()
	blob.objects["resources/global/r1/people.csv"] = latin1
	cfg := ManagedResourceConfig{S3Client: blob, S3Bucket: "test-bucket"}
	res := &resource.Resource{URI: "mcp://global/people.csv", MIMEType: "text/csv", S3Key: "resources/global/r1/people.csv"}
	result, err := fetchResourceContent(context.Background(), cfg, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	c := result.Contents[0]
	if c.Text != "" || !bytes.Equal(c.Blob, latin1) {
		t.Errorf("Text = %q, Blob = %q; want the bytes as a blob", c.Text, c.Blob)
	}
}

func TestFetchResourceContent_BinaryBlob(t *testing.T) {
	blob := newMockBlobReader()
	binaryData := []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A} // PNG header
	blob.objects["resources/global/r1/image.png"] = binaryData

	cfg := ManagedResourceConfig{
		S3Client: blob,
		S3Bucket: "test-bucket",
	}
	res := &resource.Resource{
		URI:      "mcp://global/samples/image.png",
		MIMEType: "image/png",
		S3Key:    "resources/global/r1/image.png",
	}

	result, err := fetchResourceContent(context.Background(), cfg, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(result.Contents))
	}
	c := result.Contents[0]
	if c.Text != "" {
		t.Errorf("expected empty Text for binary, got %q", c.Text)
	}
	if len(c.Blob) != len(binaryData) {
		t.Errorf("Blob length = %d, want %d", len(c.Blob), len(binaryData))
	}
}

func TestFetchResourceContent_NoS3(t *testing.T) {
	cfg := ManagedResourceConfig{
		S3Client: nil, // no S3 configured
	}
	res := &resource.Resource{
		URI:      "mcp://global/samples/test.csv",
		MIMEType: "text/csv",
		S3Key:    "resources/global/r1/test.csv",
	}

	result, err := fetchResourceContent(context.Background(), cfg, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result.Contents) != 1 {
		t.Fatalf("expected 1 content, got %d", len(result.Contents))
	}
	c := result.Contents[0]
	if c.Text != "(blob storage not configured)" {
		t.Errorf("Text = %q, want placeholder", c.Text)
	}
}

// TestMCPManagedResourceMiddleware_ReadOrphaned_Prunes is the #576 self-heal:
// reading a managed resource whose backing object is gone returns an actionable
// "missing/orphaned" error AND prunes the dead row, so it stops appearing in
// resources/list.
func TestMCPManagedResourceMiddleware_ReadOrphaned_Prunes(t *testing.T) {
	store := newMockResourceStore()
	blob := newMockBlobReader() // empty -> GetObject returns NoSuchKey/404

	store.resources["r1"] = &resource.Resource{
		ID:       "r1",
		Scope:    resource.ScopeGlobal,
		URI:      "mcp://global/samples/orphan.csv",
		MIMEType: "text/csv",
		S3Key:    "resources/global/r1/orphan.csv", // no matching blob object
	}

	cfg := ManagedResourceConfig{Store: store, S3Client: blob, S3Bucket: "test-bucket", URIScheme: "mcp"}
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return nil, fmt.Errorf("should not reach next")
	}
	handler := MCPManagedResourceMiddleware(cfg)(next)

	ctx := WithPlatformContext(context.Background(), &PlatformContext{UserID: "user-1", Roles: []string{"admin"}})
	_, err := handler(ctx, methodReadResource, makeReadRequest(t, "mcp://global/samples/orphan.csv"))

	if err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("expected an actionable missing/orphaned error, got: %v", err)
	}
	// The orphaned row was pruned so it will not reappear in list.
	if len(store.deleted) != 1 || store.deleted[0] != "r1" {
		t.Errorf("expected orphaned resource r1 to be pruned, deleted=%v", store.deleted)
	}
}

func TestFetchResourceContent_MissingBlobIsActionable(t *testing.T) {
	blob := newMockBlobReader() // empty -> GetObject returns a NoSuchKey/404 error

	cfg := ManagedResourceConfig{S3Client: blob, S3Bucket: "test-bucket"}
	res := &resource.Resource{
		URI:      "mcp://global/samples/test.csv",
		MIMEType: "text/csv",
		S3Key:    "resources/global/r1/missing.csv",
	}

	_, err := fetchResourceContent(context.Background(), cfg, res)
	if err == nil {
		t.Fatal("expected error for missing S3 object")
	}
	// The error names the resource and identifies it as orphaned/missing, not an
	// opaque "error reading resource content".
	if !strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), res.URI) {
		t.Errorf("missing-blob error must be actionable and name the URI, got: %q", err.Error())
	}
}

func TestFetchResourceContent_TransientErrorIsGeneric(t *testing.T) {
	blob := &mockBlobReader{getErr: fmt.Errorf("connection reset by peer")}

	cfg := ManagedResourceConfig{S3Client: blob, S3Bucket: "test-bucket"}
	res := &resource.Resource{URI: "mcp://global/samples/test.csv", S3Key: "k"}

	_, err := fetchResourceContent(context.Background(), cfg, res)
	if err == nil {
		t.Fatal("expected error for transient S3 failure")
	}
	// A transient failure must NOT be reported as orphaned/missing.
	if strings.Contains(err.Error(), "missing") || strings.Contains(err.Error(), "orphaned") {
		t.Errorf("transient error must not be reported as missing/orphaned, got: %q", err.Error())
	}
}

// --- handleManagedList error path ---

func TestMCPManagedResourceMiddleware_ListNextError(t *testing.T) {
	store := newMockResourceStore()
	cfg := ManagedResourceConfig{Store: store, URIScheme: "mcp"}

	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return nil, fmt.Errorf("next handler failed")
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	_, err := handler(context.Background(), methodListResources, &mcp.ListResourcesRequest{})
	if err == nil {
		t.Fatal("expected error from next handler")
	}
}

func TestMCPManagedResourceMiddleware_ListResultNotListType(t *testing.T) {
	store := newMockResourceStore()
	store.resources["r1"] = &resource.Resource{
		ID:    "r1",
		Scope: resource.ScopeGlobal,
		URI:   "mcp://global/samples/test.csv",
	}
	cfg := ManagedResourceConfig{Store: store, URIScheme: "mcp"}

	// Return a non-ListResourcesResult type.
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		return &mcp.ReadResourceResult{}, nil
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	result, err := handler(context.Background(), methodListResources, &mcp.ListResourcesRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should return as-is since type assertion fails.
	if _, ok := result.(*mcp.ReadResourceResult); !ok {
		t.Errorf("expected ReadResourceResult passthrough, got %T", result)
	}
}

func TestReadParams_EmptyParams(t *testing.T) {
	// A request with no params/uri field should return empty string.
	raw, _ := json.Marshal(map[string]any{"params": map[string]any{}})
	var req mcp.ReadResourceRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	params, err := readParams(&req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if params.URI != "" {
		t.Errorf("expected empty URI, got %q", params.URI)
	}
}

// --- middleware passthrough test ---

func TestMCPManagedResourceMiddleware_NonResourceMethod(t *testing.T) {
	store := newMockResourceStore()
	cfg := ManagedResourceConfig{Store: store}

	nextCalled := false
	next := func(_ context.Context, _ string, _ mcp.Request) (mcp.Result, error) {
		nextCalled = true
		return &mcp.ListResourcesResult{}, nil
	}

	mw := MCPManagedResourceMiddleware(cfg)
	handler := mw(next)

	// A non-resource method should pass through directly.
	_, err := handler(context.Background(), "tools/call", &mcp.ListResourcesRequest{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !nextCalled {
		t.Error("next should have been called for non-resource method")
	}
}

// The inline-vs-blob decision now runs through the shared classifier
// (contenttype.IsTextual) rather than a local MIME list, so the read path and
// the search `fetch` reference answer alike for the same file. This pins the
// classification at the boundary that serves agents, including the two cases the
// swap changed: an SVG is now served as readable text, and a declared alias
// normalizes before the family test.
func TestFetchResourceContent_SharedTextClassification(t *testing.T) {
	tests := []struct {
		name       string
		mime       string
		body       []byte
		wantInline bool
	}{
		{"markdown", "text/markdown", []byte("# title"), true},
		{"json alias", "text/json", []byte(`{"a":1}`), true},
		{"typescript", "application/typescript", []byte("export const a = 1"), true},
		{"svg is readable markup, not an opaque blob", "image/svg+xml", []byte("<svg/>"), true},
		{"csv with parameters", "text/csv; charset=utf-8", []byte("a,b"), true},
		{"png", "image/png", []byte{0x89, 'P', 'N', 'G'}, false},
		{"pdf", "application/pdf", []byte("%PDF-1.7"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			blob := newMockBlobReader()
			blob.objects["k"] = tt.body
			res := &resource.Resource{URI: "mcp://global/samples/f", MIMEType: tt.mime, S3Key: "k"}

			result, err := fetchResourceContent(context.Background(),
				ManagedResourceConfig{S3Client: blob, S3Bucket: "b"}, res)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			c := result.Contents[0]
			if tt.wantInline && (c.Text == "" || c.Blob != nil) {
				t.Errorf("%q should be served inline as text, got Text=%q Blob=%v", tt.mime, c.Text, c.Blob)
			}
			if !tt.wantInline && (c.Blob == nil || c.Text != "") {
				t.Errorf("%q should be served as a blob, got Text=%q Blob=%v", tt.mime, c.Text, c.Blob)
			}
		})
	}
}

// A text resource over the shared inline threshold falls back to the blob form,
// so an oversized file never lands in the model's context as text.
func TestFetchResourceContent_OversizedTextFallsBackToBlob(t *testing.T) {
	blob := newMockBlobReader()
	blob.objects["k"] = make([]byte, resource.MaxInlineContentBytes+1)
	res := &resource.Resource{URI: "mcp://global/samples/big.csv", MIMEType: "text/csv", S3Key: "k"}

	result, err := fetchResourceContent(context.Background(),
		ManagedResourceConfig{S3Client: blob, S3Bucket: "b"}, res)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.Contents[0].Blob == nil || result.Contents[0].Text != "" {
		t.Errorf("oversized text must be served as a blob, got Text len=%d", len(result.Contents[0].Text))
	}
}
