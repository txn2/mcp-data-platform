//go:build integration

package assetwire

import (
	"context"
	"io"
	"net/http"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/httpserver/resourcesharewire"
	"github.com/txn2/mcp-data-platform/internal/listquery"
	"github.com/txn2/mcp-data-platform/internal/platform/resourcetrash"
	"github.com/txn2/mcp-data-platform/internal/portal/access"
	"github.com/txn2/mcp-data-platform/internal/portal/externalfiles"
	"github.com/txn2/mcp-data-platform/internal/portal/filelist"
	"github.com/txn2/mcp-data-platform/internal/portal/itembulk"
	"github.com/txn2/mcp-data-platform/internal/portal/resourceshare"
	"github.com/txn2/mcp-data-platform/internal/portal/whocan"
	"github.com/txn2/mcp-data-platform/internal/savedat"
	"github.com/txn2/mcp-data-platform/internal/testdb"
	"github.com/txn2/mcp-data-platform/internal/undo"
	"github.com/txn2/mcp-data-platform/internal/undo/undotest"
	"github.com/txn2/mcp-data-platform/pkg/persona"
	"github.com/txn2/mcp-data-platform/pkg/portal"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// blobs is storage for files nobody reads the content of.
type blobs struct{}

func (blobs) PutObject(context.Context, string, string, []byte, string) error { return nil }

func (blobs) PutObjectStream(context.Context, string, string, io.Reader, string) (int64, error) {
	return 0, nil
}

func (blobs) GetObject(context.Context, string, string) (body []byte, contentType string, err error) {
	return []byte("a,b\n"), "text/csv", nil
}

func (blobs) DeleteObject(context.Context, string, string) error { return nil }

// newFiles is the pages of Resources and the resources API over a database:
// ann and bob are analysts, kim is too and sees files from outside, boss
// administers, and nora is from outside.
func newFiles(t *testing.T) *site {
	t.Helper()
	s := &site{db: testdb.New(t), mux: http.NewServeMux(), as: person("ann")}
	signed := func(h http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h.ServeHTTP(w, r.WithContext(access.ContextWithUser(r.Context(), s.as)))
		})
	}
	steps := undo.New(s.db)
	steps.Mount(s.mux, undo.Portal{SignedIn: signed, Gate: undotest.Open, Who: func(*http.Request) string { return s.as.Email }})
	reg := persona.NewRegistry()
	for _, p := range []*persona.Persona{
		{Name: "analyst", Roles: []string{"ann", "bob"}, Priority: 1},
		{Name: "keeper", Roles: []string{"kim"}, Priority: 2, Portal: &persona.PortalAccess{ExternalFiles: persona.PortalView}},
		{Name: "admin", Roles: []string{"boss"}, Priority: 9},
		{Name: "supplier", DisplayName: "Supplier", Roles: []string{"nora"}, External: true},
	} {
		require.NoError(t, reg.Register(p))
	}
	claims := func(r *http.Request) (*resource.Claims, error) {
		p, _ := reg.GetForRoles(s.as.Roles)
		c := resource.BuildClaims(s.as.UserID, s.as.Email, p.Name, s.as.Roles, p.Name == "admin")
		c.NoGlobal = p.External
		*r = *r.WithContext(savedat.ActingAs(r.Context(), s.as.Email))
		return &c, nil
	}
	store := resource.NewPostgresStore(s.db)
	shares := resourceshare.New(resourceshare.Deps{
		Shares: resourceshare.NewStore(s.db), Resources: store, Caller: resourcesharewire.CallerOf(reg),
		Claims: resource.ClaimsExtractor(claims),
	})
	shares.Register(s.mux)
	bound := externalfiles.New(externalfiles.NewStore(s.db), reg.GetForRoles).Bind(func(r *http.Request) (*resource.Claims, error) {
		c, err := claims(r)
		c.Shared = shares.Lookup(r.Context(), c, resourcesharewire.CallerOf(reg)(c.Roles))
		return c, err
	})
	s.mux.Handle("/api/v1/resources/", resource.NewHandler(resource.Deps{
		Store: store, S3Client: blobs{}, S3Bucket: "b", URIScheme: "mcp", Trash: resourcetrash.New(s.db, blobs{}, "b"), Versions: store.(resource.VersionStore),
	}, bound, nil))
	s.mux.HandleFunc("POST /api/v1/portal/projects/{id}/links", func(w http.ResponseWriter, r *http.Request) {
		s.runIn(r.Context(), t, `INSERT INTO project_links (project_id, kind, item_id, linked_by) SELECT $1, 'resource', id, $2 FROM resources LIMIT 1`, r.PathValue("id"), s.as.Email)
		w.WriteHeader(http.StatusNoContent)
	})
	pages := resources{db: s.db, files: store, personas: reg, who: whocan.Reader{DB: s.db, Members: func(_ context.Context, name string) []string {
		return map[string][]string{"analyst": {"ann@example.com", "bob@example.com"}}[name]
	}}, with: Shared{Claims: claims, Undo: steps, Projects: s.mux}}
	s.mux.Handle("/", portal.NewHandler(portal.Deps{AdminRoles: []string{"boss"}, Mounts: []func(*http.ServeMux, *access.Checker){pages.mount()}}, signed))

	for _, name := range []string{"ann", "bob", "kim", "boss", "nora"} {
		added := ""
		if name == "nora" {
			added = "kim@example.com"
		}
		s.run(t, `INSERT INTO users (email, first_name, last_name, confirmed, added_by, roles) VALUES ($1, $2, 'Lind', TRUE, $3, jsonb_build_array($4::text))
			ON CONFLICT (email) DO UPDATE SET roles = EXCLUDED.roles`, name+"@example.com", name, added, name)
		s.run(t, `INSERT INTO identity_subjects (address, subject, from_person) VALUES ($1, $2, TRUE)`, name+"@example.com", "sub-"+name)
	}
	return s
}

func (s *site) file(t *testing.T, id, scope, scopeID, path, name, text, by string) {
	t.Helper()
	s.run(t, `INSERT INTO resources (id, scope, scope_id, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, tags, uploader_sub, uploader_email, content_text)
		VALUES ($1, $2, NULLIF($3, ''), $4, $1 || '.csv', $5, '', 'text/csv', 100, $1, 'mcp://' || $1, '{weekly}', 'sub-' || $6, $6 || '@example.com', $7)`,
		id, scope, scopeID, path, name, by, text)
}

func seedFiles(t *testing.T, s *site) {
	t.Helper()
	s.file(t, "mine1", "user", "sub-ann", "reports/weekly", "Lease of the store", "nothing", "ann")
	s.file(t, "mine2", "user", "ann@example.com", "reports", "Visit", "The landlord was there. Before the opening we need a new lease for the till.", "ann")
	s.file(t, "secret", "user", "sub-bob", "private/plans", "Lease plans", "lease", "bob")
	s.file(t, "team", "persona", "analyst", "checklists", "Opening list", "", "bob")
	s.file(t, "all", "global", "", "stores", "Hours", "", "boss")
	s.file(t, "ext1", "user", "sub-nora", "uploads", "Offer", "", "nora")
	s.file(t, "ext2", "user", "sub-nora", "uploads", "Prices", "", "nora")
}

func ids(p filelist.Page) []string {
	out := []string{}
	for _, r := range p.Items {
		out = append(out, r.ID)
	}
	return out
}

func (s *site) files(t *testing.T, query string) filelist.Page {
	t.Helper()
	var p filelist.Page
	s.do(t, http.MethodGet, "/api/v1/portal/resources/list?"+query, "", &p)
	return p
}

func TestRealDB_FileList(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)

	p := s.files(t, "sort=name")
	assert.Equal(t, []string{"all", "mine1", "team", "mine2"}, ids(p), "own, persona's and Global")
	assert.Equal(t, 4, p.All)
	assert.Equal(t, []listquery.Value{{Value: "tables", Label: "Tables", Count: 4}}, p.Filters["group"])
	for _, r := range p.Items {
		assert.Equal(t, slices.Contains([]string{"mine1", "mine2"}, r.ID), r.MayMove, r.ID)
	}
	people := p.Filters["person"]
	assert.NotContains(t, []string{people[0].Value, people[len(people)-1].Value}, "nora@example.com", "the person of a hidden file is not counted")

	// By place, with its subfolders and without.
	assert.ElementsMatch(t, []string{"mine1", "mine2"}, ids(s.files(t, "library=mine&path=reports")))
	assert.Equal(t, []string{"mine2"}, ids(s.files(t, "library=mine&path=reports&direct=true")))
	assert.Equal(t, []string{"team"}, ids(s.files(t, "library=persona:analyst")))
	for _, closed := range []string{"user:bob@example.com", "user:sub-bob", "user:nobody@example.com", "persona:keeper", "project:p1", "colleagues", "elsewhere"} {
		assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/list?library="+closed, "", nil), closed)
	}
	assert.Empty(t, s.files(t, "library=outside").Items)
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodGet, "/api/v1/portal/resources/list?f.unopened=30d", "", nil), "for administrators")

	// The word in the name first, then in the text, with the text around it.
	p = s.files(t, "q=lease")
	require.Equal(t, []string{"mine1", "mine2"}, ids(p))
	assert.Nil(t, p.Items[0].Found)
	require.NotNil(t, p.Items[1].Found)
	var hit string
	for _, part := range p.Items[1].Found.Parts {
		if part.Match {
			hit = part.Text
		}
	}
	assert.Equal(t, "lease", hit)

	var at listquery.Place
	s.do(t, http.MethodGet, "/api/v1/portal/resources/mine2/place?q=lease", "", &at)
	assert.Equal(t, listquery.Place{Previous: "mine1", Position: 2, Total: 2}, at)
	at = listquery.Place{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/place", "", &at)
	assert.Zero(t, at.Position)

	s.as = person("boss")
	p = s.files(t, "library=colleagues&sort=-name")
	assert.Equal(t, []string{"mine2", "secret", "mine1"}, ids(p))
	assert.Equal(t, "bob Lind", p.Items[1].LibraryName)
	assert.Len(t, s.files(t, "f.unopened=30d").Items, 7)
	assert.Equal(t, []string{"secret"}, ids(s.files(t, "library=user:bob@example.com")))
}

// TestRealDB_TheTopLevelHasOnlyItsOwnFiles: with direct and no folder, a
// library lists the files at its top level, and its numbers and the places of
// files are those of that list (#3636).
func TestRealDB_TheTopLevelHasOnlyItsOwnFiles(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)
	for _, library := range []string{"mine", "global", "persona:analyst"} {
		p := s.files(t, "direct=true&library="+library)
		assert.Empty(t, p.Items, library)
		assert.Zero(t, p.Total, library)
		assert.Empty(t, p.Filters["group"], library)
		assert.NotEmpty(t, s.files(t, "library="+library).Items, library)
	}
	s.file(t, "top", "user", "sub-ann", "", "At the top", "", "ann")
	s.file(t, "atop", "user", "sub-ann", "", "Another", "", "ann")
	s.file(t, "theirs", "user", "sub-bob", "", "Of somebody else", "", "bob")
	p := s.files(t, "direct=true&library=mine&sort=name")
	assert.Equal(t, []string{"atop", "top"}, ids(p))
	assert.Equal(t, []listquery.Value{{Value: "tables", Label: "Tables", Count: 2}}, p.Filters["group"])
	assert.Len(t, s.files(t, "library=mine").Items, 4, "without direct, at every depth")

	var at listquery.Place
	s.do(t, http.MethodGet, "/api/v1/portal/resources/top/place?direct=true&library=mine&sort=name", "", &at)
	assert.Equal(t, listquery.Place{Previous: "atop", Position: 2, Total: 2}, at)
	at = listquery.Place{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/mine1/place?direct=true&library=mine", "", &at)
	assert.Zero(t, at.Position, "a file of a folder is not at the top level")

	// What is shared has no folders to the reader, so direct leaves none of it
	// out, and does not tell that a file is at the top level of its library.
	s.as = person("bob")
	for _, id := range []string{"secret", "theirs"} {
		require.Equal(t, http.StatusCreated, s.do(t, http.MethodPost, "/api/v1/resources/"+id+"/shares", `{"shared_with_email":"ann@example.com","notify":false}`, nil))
	}
	s.as = person("ann")
	assert.ElementsMatch(t, []string{"secret", "theirs"}, ids(s.files(t, "direct=true&library=shared")))
	assert.ElementsMatch(t, []string{"top", "atop"}, ids(s.files(t, "direct=true")))
}

func TestRealDB_FilesSharedWithMe(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)
	s.as = person("bob")
	var made resourceshare.Granted
	require.Equal(t, http.StatusCreated, s.do(t, http.MethodPost, "/api/v1/resources/secret/shares", `{"shared_with_email":"ann@example.com","notify":false}`, &made))
	assert.Equal(t, "created", made.Outcome)

	s.as = person("ann")
	p := s.files(t, "library=shared")
	require.Equal(t, []string{"secret"}, ids(p))
	r := p.Items[0]
	assert.True(t, r.New)
	assert.Equal(t, []string{"shared", "", "read", "bob@example.com"}, []string{r.Library, r.Path, r.Shared.May, r.Shared.By}, "the folder is the owner's to know")
	assert.False(t, r.MayChange)
	assert.Equal(t, []string{"secret"}, ids(s.files(t, "library=shared&f.new=yes")))
	assert.Len(t, s.files(t, "").Items, 5)

	// Which folder it is in is told by nothing: not by the folders, a place, a
	// word of its name, nor by the file itself.
	s.run(t, `INSERT INTO resource_folders (scope, scope_id, path, description) VALUES ('user', 'sub-bob', 'private/plans', 'Merger')`)
	for _, query := range []string{"library=shared", "q=plans", "q=merger", "library=shared&q=private"} {
		var f filelist.Folders
		s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?"+query, "", &f)
		assert.Empty(t, f.Items, query)
		assert.Zero(t, f.Total, query)
	}
	for _, query := range []string{"library=shared&path=private", "path=private/plans", "q=private"} {
		assert.Empty(t, s.files(t, query).Items, query)
	}
	assert.Equal(t, []string{"secret"}, ids(s.files(t, "library=shared&q=plans")), "a word of its name finds it")
	assert.Equal(t, []string{"mine1"}, ids(s.files(t, "path=reports/weekly")))
	var file resource.Resource
	s.do(t, http.MethodGet, "/api/v1/resources/secret", "", &file)
	assert.Equal(t, "Lease plans", file.DisplayName)
	assert.Equal(t, []string{"", "", "", ""}, []string{string(file.Scope), file.ScopeID, file.Path, file.URI})
	var with resourceshare.SharedList
	s.do(t, http.MethodGet, "/api/v1/resources/shared-with-me", "", &with)
	require.Len(t, with.Resources, 1)
	file = with.Resources[0].Resource
	assert.Equal(t, "Lease plans", file.DisplayName)
	assert.Equal(t, []string{"", "", "", ""}, []string{string(file.Scope), file.ScopeID, file.Path, file.URI})
	file = resource.Resource{}
	s.do(t, http.MethodGet, "/api/v1/resources/team", "", &file)
	assert.Equal(t, []string{"persona", "analyst", "checklists", "mcp://team"}, []string{string(file.Scope), file.ScopeID, file.Path, file.URI})

	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodPost, "/api/v1/portal/resources/secret/opened", "", nil))
	assert.False(t, s.files(t, "library=shared").Items[0].New)
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodPost, "/api/v1/portal/resources/ext1/opened", "", nil))

	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/ended-share", "", nil), "it is shared still")
	s.as = person("bob")
	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodDelete, "/api/v1/resources/secret/shares/"+made.ID, "", nil))
	s.as = person("ann")
	assert.Empty(t, s.files(t, "library=shared").Items)
	var end filelist.EndedShare
	s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/ended-share", "", &end)
	assert.Equal(t, "Lease plans", end.Name)
	assert.Equal(t, "bob@example.com", end.EndedBy)
	s.run(t, `UPDATE resources SET display_name = 'Merger', updated_at = NOW() + INTERVAL '1 minute' WHERE id = 'secret'`)
	end = filelist.EndedShare{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/ended-share", "", &end)
	assert.Empty(t, end.Name, "a name given since is not told")
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/ext1/ended-share", "", nil))
}

// TestRealDB_AFolderOfManyFolders: a place lists every folder in it, at any
// depth, and counts what each holds with what is below it.
func TestRealDB_AFolderOfManyFolders(t *testing.T) {
	s := newFiles(t)
	s.run(t, `INSERT INTO resources (id, scope, path, filename, display_name, description, mime_type, size_bytes, s3_key, uri, uploader_sub, uploader_email)
		SELECT 'm' || g || '-' || k, 'global', 'mail/day/' || g || CASE k WHEN 2 THEN '/more/deep' ELSE '' END, k || '.csv', 'f', '', 'text/csv', 10, 'k', 'mcp://m/' || g || '/' || k, 'x', 'x@example.com'
		FROM generate_series(1, 1200) g, generate_series(1, 2) k`)
	s.file(t, "here", "global", "", "mail/day", "In the day itself", "", "ann")
	s.file(t, "root", "global", "", "", "In no folder", "", "ann")
	s.run(t, `INSERT INTO resource_folders (scope, path, description) VALUES ('global', 'mail/day', 'The day'), ('global', 'mail/day/none', 'Nothing in it'), ('global', 'mailbox', '')`)
	read := func(query string) (f filelist.Folders) {
		s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?library=global"+query, "", &f)
		return f
	}
	top := read("")
	assert.Nil(t, top.Folder)
	require.Len(t, top.Items, 2)
	assert.Equal(t, []any{"mail", 2401, "mailbox", 0}, []any{top.Items[0].Path, top.Items[0].Files, top.Items[1].Path, top.Items[1].Files})

	day := read("&path=mail/day")
	require.NotNil(t, day.Folder)
	assert.Equal(t, []any{"The day", 2401, int64(24100)}, []any{day.Folder.Description, day.Folder.Files, day.Folder.SizeBytes})
	assert.Equal(t, 1201, day.Total)
	require.Len(t, day.Items, 1201)
	for _, f := range day.Items {
		if f.Name == "none" {
			assert.Equal(t, []any{0, "Nothing in it"}, []any{f.Files, f.Description})
			assert.Nil(t, f.NewestAt)
			continue
		}
		require.Equal(t, 2, f.Files, f.Path)
	}
	one := read("&path=mail/day/7")
	require.Len(t, one.Items, 1)
	assert.Equal(t, []any{"mail/day/7/more", 1}, []any{one.Items[0].Path, one.Items[0].Files})
	assert.Equal(t, 2, one.Folder.Files)
	assert.Nil(t, read("&path=mail/night").Folder)

	found := read("&path=mail&q=more")
	assert.Equal(t, 1200, found.Total)
	assert.Len(t, found.Items, 500, "a search ends sooner")
}

func TestRealDB_LibrariesFoldersPeople(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)
	s.run(t, `INSERT INTO resource_folders (scope, scope_id, path, description) VALUES ('user', 'sub-ann', 'empty', ''), ('user', 'sub-ann', 'reports', 'Monthly reports'), ('user', 'sub-bob', 'private/lease', '')`)

	var libs filelist.Libraries
	s.do(t, http.MethodGet, "/api/v1/portal/resources/libraries", "", &libs)
	held := map[string]int{}
	for _, l := range libs.Items {
		held[l.Library] = l.Files
	}
	assert.Equal(t, map[string]int{"mine": 2, "shared": 0, "global": 1, "persona:analyst": 1}, held)

	var f filelist.Folders
	s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?library=mine", "", &f)
	require.Len(t, f.Items, 2)
	assert.Equal(t, 2, f.Total)
	assert.Equal(t, "empty", f.Items[0].Path)
	assert.Equal(t, 2, f.Items[1].Files, "with the files of its subfolders, under both ids of the person")
	assert.Equal(t, "Monthly reports", f.Items[1].Description)
	assert.True(t, f.Items[1].MayChange)
	f = filelist.Folders{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?library=mine&path=reports", "", &f)
	require.NotNil(t, f.Folder)
	assert.Equal(t, 2, f.Folder.Files)
	require.Len(t, f.Items, 1)
	assert.Equal(t, "weekly", f.Items[0].Name)
	f = filelist.Folders{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?q=re", "", &f)
	assert.Len(t, f.Items, 2, "reports by its name, stores by its name; not bob's")
	f = filelist.Folders{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/folders?q=lease", "", &f)
	assert.Zero(t, f.Total)
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/people?of=outside", "", nil))

	s.as = person("kim")
	var who filelist.PeoplePage
	s.do(t, http.MethodGet, "/api/v1/portal/resources/people?of=outside", "", &who)
	require.Len(t, who.Items, 1)
	n := who.Items[0]
	assert.Equal(t, []string{"user:nora@example.com", "nora Lind", "Supplier", "kim@example.com"}, []string{n.Library, n.Name, n.PersonaName, n.Responsible})
	assert.Equal(t, []int{2, 2}, []int{n.Files, n.New})
	require.Equal(t, http.StatusNoContent, s.do(t, http.MethodPost, "/api/v1/portal/resources/ext1/opened", "", nil))
	assert.Equal(t, []string{"ext2"}, ids(s.files(t, "library=user:nora@example.com&f.new=yes")))
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodGet, "/api/v1/portal/resources/people?of=colleagues", "", nil))

	s.as = person("boss")
	who = filelist.PeoplePage{}
	s.do(t, http.MethodGet, "/api/v1/portal/resources/people?of=colleagues&sort=name", "", &who)
	require.Len(t, who.Items, 2)
	assert.Equal(t, "ann@example.com", who.Items[0].Email)
	assert.Equal(t, 2, who.Items[0].Files)

	var open whocan.Answer
	s.do(t, http.MethodGet, "/api/v1/portal/resources/team/who-can-open", "", &open)
	assert.Equal(t, 2, open.Total)
	s.do(t, http.MethodGet, "/api/v1/portal/resources/secret/who-can-open", "", &open)
	require.Len(t, open.People, 1)
	assert.Equal(t, "bob@example.com", open.People[0].Email)
}

func TestRealDB_FileBulk(t *testing.T) {
	s := newFiles(t)
	seedFiles(t, s)
	bulk := func(body string) itembulk.Done {
		var out itembulk.Done
		s.do(t, http.MethodPost, "/api/v1/portal/resources/bulk", body, &out)
		return out
	}
	back := func(d itembulk.Done) {
		require.NotNil(t, d.Undo)
		require.Less(t, s.do(t, http.MethodPost, "/api/v1/portal/undo/"+d.Undo.ID, "", nil), 300)
	}

	d := bulk(`{"action":"move","ids":["mine1","mine2","team","secret"],"args":{"library":"mine","path":"archive/2026"}}`)
	assert.ElementsMatch(t, []string{"mine1", "mine2"}, d.Applied)
	require.Len(t, d.Skipped, 2)
	assert.Contains(t, []string{d.Skipped[0].Reason, d.Skipped[1].Reason}, "You do not have permission to edit this file")
	assert.Equal(t, "2", s.one(t, `SELECT COUNT(*) FROM resources WHERE scope_id = 'sub-ann' AND path = 'archive/2026'`))
	back(d)
	assert.Equal(t, "reports/weekly", s.one(t, `SELECT path FROM resources WHERE id = 'mine1'`))
	assert.Equal(t, "ann@example.com", s.one(t, `SELECT scope_id FROM resources WHERE id = 'mine2'`))
	assert.Equal(t, http.StatusNotFound, s.do(t, http.MethodPost, "/api/v1/portal/resources/bulk", `{"action":"move","ids":["mine1"],"args":{"library":"user:sub-bob","path":"x"}}`, nil))

	d = bulk(`{"action":"remove_tags","ids":["mine1"],"args":{"tags":["WEEKLY"]}}`)
	require.Equal(t, []string{"mine1"}, d.Applied, d.Skipped)
	assert.Equal(t, "{}", s.one(t, `SELECT tags::text FROM resources WHERE id = 'mine1'`))
	back(d)
	assert.Equal(t, "{weekly}", s.one(t, `SELECT tags::text FROM resources WHERE id = 'mine1'`))
	d = bulk(`{"action":"add_tags","ids":["mine1","mine2"],"args":{"tags":["lease"]}}`)
	assert.Len(t, d.Applied, 2)

	d = bulk(`{"action":"share","ids":["mine1","mine2"],"args":{"shares":[{"shared_with_email":"bob@example.com","permission":"editor"},{"shared_with_persona":"supplier"}]}}`)
	assert.Len(t, d.Applied, 2, d.Skipped)
	assert.Equal(t, "4", s.one(t, `SELECT COUNT(*) FROM portal_shares WHERE NOT revoked`))
	back(d)
	assert.Equal(t, "0", s.one(t, `SELECT COUNT(*) FROM portal_shares WHERE NOT revoked`))

	d = bulk(`{"action":"trash","ids":["mine1","ext1"]}`)
	assert.Equal(t, []string{"mine1"}, d.Applied)
	assert.Equal(t, "1", s.one(t, `SELECT COUNT(*) FROM resources WHERE deleted_at IS NOT NULL`))
	assert.Equal(t, http.StatusBadRequest, s.do(t, http.MethodPost, "/api/v1/portal/resources/bulk", `{"action":"burn","ids":["mine1"]}`, nil))
}
