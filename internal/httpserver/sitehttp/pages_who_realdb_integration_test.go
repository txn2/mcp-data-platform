//go:build integration

package sitehttp

import (
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/portal"
)

// asked is one route under a site as the table asks for it: with what, and how
// it answers somebody who can view prod and no other environment. A manager
// and an administrator are never told that there is no such site, and refused
// only what is the owner's.
type asked struct {
	// path is what follows the site, where it differs from the route's.
	path   string
	body   any
	viewer int
	// owner is set where a manager is refused.
	owner bool
	// off is a route this fixture has no service for, which it says of every
	// site before it looks for one.
	off bool
}

type fields = map[string]any

const refusedToViewers = http.StatusForbidden

// whoMayAsk is every route under a site.
func whoMayAsk() map[string]asked {
	none := strings.Repeat("0", 64)
	return map[string]asked{
		"PATCH ":                        {body: fields{"description": "x"}, viewer: refusedToViewers, owner: true},
		"DELETE ":                       {viewer: refusedToViewers, owner: true},
		"GET /access":                   {viewer: refusedToViewers},
		"PUT /access":                   {body: fields{"email": "x@example.com", "level": "view", "environments": []string{"qa"}}, viewer: refusedToViewers},
		"DELETE /access":                {path: "/access?email=x@example.com", viewer: refusedToViewers},
		"GET /access/list":              {viewer: refusedToViewers},
		"GET /access/person":            {path: "/access/person?email=vi@client.example", viewer: refusedToViewers},
		"GET /access/team":              {path: "/access/team?project=" + sale, viewer: refusedToViewers},
		"GET /access/without":           {path: "/access/without?email=vi@client.example", viewer: refusedToViewers},
		"POST /access/change":           {body: fields{"email": "x@example.com", "level": "view"}, viewer: refusedToViewers},
		"POST /access/remove":           {body: fields{"email": "x@example.com"}, viewer: refusedToViewers},
		"POST /access/share":            {body: fields{"emails": []string{"x@example.com"}, "level": "view", "environments": []string{"qa"}}, viewer: refusedToViewers},
		"GET /team-grants":              {viewer: refusedToViewers},
		"PUT /team-grants/{project}":    {path: "/team-grants/" + sale, body: fields{"level": "view"}, viewer: refusedToViewers},
		"DELETE /team-grants/{project}": {path: "/team-grants/" + sale, viewer: refusedToViewers},

		"POST /addresses/redirects":                   {body: fields{"redirects": []fields{{"from": "/a", "to": "/"}}}, viewer: refusedToViewers},
		"POST /environments/{name}/addresses/check":   {path: "/environments/prod/addresses/check", body: fields{"addresses": []string{"/a"}}, viewer: http.StatusUnprocessableEntity},
		"POST /environments/{name}/check-paths":       {path: "/environments/prod/check-paths", body: fields{"paths": []string{"/a"}}, viewer: http.StatusUnprocessableEntity, off: true},
		"GET /environments/{name}/page-elements":      {path: "/environments/prod/page-elements?path=/", viewer: http.StatusUnprocessableEntity},
		"GET /environments/{name}/earlier":            {path: "/environments/prod/earlier", viewer: refusedToViewers},
		"GET /environments/{name}/tile":               {path: "/environments/prod/tile", viewer: http.StatusNotFound},
		"PUT /environments/{name}":                    {path: "/environments/prod", body: fields{"who_may_release": "nobody"}, viewer: refusedToViewers},
		"DELETE /environments/{name}":                 {path: "/environments/qa", viewer: refusedToViewers},
		"POST /environments/{name}/tile":              {path: "/environments/prod/tile", viewer: refusedToViewers},
		"POST /environments/{name}/capture":           {path: "/environments/prod/capture", body: fields{"path": "/"}, viewer: http.StatusUnprocessableEntity},
		"POST /environments/{name}/captures":          {path: "/environments/prod/captures", body: fields{"path": "/"}, viewer: http.StatusAccepted},
		"GET /environments/{name}/capture-account":    {path: "/environments/prod/capture-account", viewer: http.StatusOK},
		"DELETE /environments/{name}/capture-account": {path: "/environments/prod/capture-account", viewer: http.StatusNoContent},
		"PUT /main-environment":                       {body: fields{"environment": "prod"}, viewer: refusedToViewers, owner: true},

		"GET /captures":                        {viewer: http.StatusOK},
		"GET /captures/{id}":                   {path: "/captures/none", viewer: http.StatusNotFound},
		"DELETE /captures/{id}":                {path: "/captures/none", viewer: http.StatusNotFound},
		"GET /captures/{id}/download":          {path: "/captures/none/download", viewer: http.StatusNotFound},
		"GET /captures/{id}/pictures/{number}": {path: "/captures/none/pictures/1", viewer: http.StatusNotFound},
		"POST /captures/{id}/restore":          {path: "/captures/none/restore", viewer: http.StatusNotFound},

		"GET /branches":                {viewer: refusedToViewers},
		"GET /branches/list":           {viewer: refusedToViewers},
		"GET /branches/plan":           {viewer: refusedToViewers},
		"POST /branches":               {body: fields{"name": "9"}, viewer: refusedToViewers},
		"GET /copies/plan":             {viewer: refusedToViewers},
		"POST /copies":                 {body: fields{"name": "9"}, viewer: refusedToViewers},
		"GET /branch/check":            {viewer: refusedToViewers},
		"POST /branch/copy":            {body: fields{}, viewer: refusedToViewers},
		"POST /branch/redirects":       {body: fields{}, viewer: refusedToViewers},
		"PUT /branch/redirects/chosen": {body: fields{}, viewer: refusedToViewers},
		"PUT /branch/left-gone":        {body: fields{}, viewer: refusedToViewers},
		"POST /branch/release":         {body: fields{}, viewer: refusedToViewers},
		"POST /branch/close":           {viewer: refusedToViewers},

		"GET /compare":            {path: "/compare?from=1&to=1", viewer: refusedToViewers},
		"GET /compare-pages":      {path: "/compare-pages?from=prod&to=prod", viewer: http.StatusOK},
		"GET /compare-pages/diff": {path: "/compare-pages/diff?from=prod&to=prod&path=index.html", viewer: http.StatusOK},

		"GET /dns-instructions":           {path: "/dns-instructions?hostname=www.example.org", viewer: refusedToViewers},
		"POST /domains":                   {body: fields{"hostname": "a.example.org", "environment": "dev"}, viewer: refusedToViewers},
		"PUT /domains/{hostname}":         {path: "/domains/stage.example.org", body: fields{"mode": "x"}, viewer: http.StatusNotFound},
		"DELETE /domains/{hostname}":      {path: "/domains/none.example.org", viewer: http.StatusNotFound},
		"POST /domains/{hostname}/check":  {path: "/domains/stage.example.org/check", viewer: http.StatusNotFound},
		"POST /domains/{hostname}/change": {path: "/domains/stage.example.org/change", body: fields{"mode": "x"}, viewer: refusedToViewers},
		"POST /domains/{hostname}/move":   {path: "/domains/stage.example.org/move", body: fields{"environment": "qa"}, viewer: refusedToViewers},
		"POST /domains/{hostname}/remove": {path: "/domains/none.example.org/remove", viewer: refusedToViewers},
		"POST /domains/add":               {body: fields{"hostname": "a.example.org", "environment": "dev"}, viewer: refusedToViewers},
		"GET /domains/check":              {path: "/domains/check?hostname=a.example.org", viewer: refusedToViewers},
		"GET /domains/list":               {viewer: http.StatusOK},
		"POST /routing/retry":             {viewer: http.StatusNotFound},

		"GET /file":            {path: "/file?path=index.html", viewer: refusedToViewers},
		"PUT /file":            {body: fields{"path": "../x", "content": "x", "base": 1}, viewer: refusedToViewers},
		"DELETE /file":         {path: "/file?path=none.html&base=1", viewer: refusedToViewers},
		"GET /file/content":    {path: "/file/content?path=index.html", viewer: refusedToViewers},
		"GET /file/diff":       {path: "/file/diff?path=index.html&to=1", viewer: refusedToViewers},
		"GET /files":           {viewer: refusedToViewers},
		"POST /files":          {body: fields{}, viewer: refusedToViewers},
		"GET /files/folder":    {viewer: refusedToViewers},
		"GET /files/search":    {path: "/files/search?q=index", viewer: refusedToViewers},
		"GET /files/uses":      {path: "/files/uses?path=index.html", viewer: refusedToViewers},
		"POST /files/move":     {body: fields{"from": "none.html", "to": "b.html", "base": 1}, viewer: refusedToViewers},
		"POST /files/preview":  {body: fields{"path": "none.html", "content": "x", "base": 1}, viewer: refusedToViewers},
		"POST /files/remove":   {body: fields{"path": "none.html", "base": 1}, viewer: refusedToViewers},
		"GET /pages":           {viewer: refusedToViewers},
		"GET /folders":         {viewer: refusedToViewers},
		"POST /folders/add":    {body: fields{"prefix": "x"}, viewer: refusedToViewers},
		"POST /folders/change": {body: fields{"prefix": "x"}, viewer: refusedToViewers},
		"POST /folders/remove": {body: fields{"prefix": "x"}, viewer: refusedToViewers},
		"GET /forms":           {viewer: refusedToViewers},
		"POST /forms/replace":  {body: fields{"pages": []string{"none.html"}, "form": "none", "base": 1}, viewer: refusedToViewers},

		"GET /facts":                    {viewer: http.StatusOK},
		"GET /history/list":             {viewer: http.StatusOK},
		"GET /deployments":              {viewer: http.StatusOK},
		"GET /traffic":                  {viewer: http.StatusOK},
		"GET /traffic/figures":          {viewer: http.StatusOK},
		"GET /jobs":                     {viewer: http.StatusOK},
		"GET /jobs/results":             {viewer: refusedToViewers},
		"GET /jobs/{id}":                {path: "/jobs/none", viewer: http.StatusNotFound},
		"POST /jobs/{id}/seen":          {path: "/jobs/none/seen", viewer: refusedToViewers},
		"POST /jobs/{id}/stop":          {path: "/jobs/none/stop", viewer: http.StatusNotFound},
		"GET /typechecks":               {viewer: refusedToViewers},
		"GET /requests":                 {viewer: http.StatusOK},
		"POST /requests/{id}/carry-out": {path: "/requests/none/carry-out", viewer: refusedToViewers},
		"PUT /requests/{id}/hidden":     {path: "/requests/none/hidden", viewer: refusedToViewers},
		"DELETE /requests/{id}/hidden":  {path: "/requests/none/hidden", viewer: refusedToViewers},

		"GET /releases":                         {viewer: http.StatusOK},
		"GET /releases/list":                    {viewer: http.StatusOK},
		"GET /releases/{number}":                {path: "/releases/1", viewer: http.StatusOK},
		"GET /releases/{number}/facts":          {path: "/releases/1/facts", viewer: http.StatusOK},
		"GET /releases/{number}/picture":        {path: "/releases/1/picture", viewer: http.StatusNotFound},
		"GET /releases/{number}/changes/list":   {path: "/releases/1/changes/list", viewer: refusedToViewers},
		"GET /releases/{number}/files/list":     {path: "/releases/1/files/list", viewer: refusedToViewers},
		"GET /releases/{number}/redirects/list": {path: "/releases/1/redirects/list", viewer: refusedToViewers},
		"GET /releases/{number}/gone":           {path: "/releases/1/gone", viewer: refusedToViewers},
		"GET /releases/{number}/download":       {path: "/releases/1/download", viewer: refusedToViewers},
		"POST /releases/{number}/export":        {path: "/releases/9/export", body: fields{}, viewer: http.StatusUnprocessableEntity, off: true},
		"GET /releases/{number}/typecheck":      {path: "/releases/1/typecheck", viewer: refusedToViewers},
		"POST /releases/{number}/typecheck":     {path: "/releases/9/typecheck", viewer: refusedToViewers},

		"POST /publish":            {body: fields{"archive": "a", "environment": "prod"}, viewer: refusedToViewers},
		"POST /copy":               {body: fields{"url": "https://a.example/", "environment": "prod"}, viewer: refusedToViewers},
		"POST /promote":            {body: fields{"to": "qa", "release": 1}, viewer: refusedToViewers},
		"POST /rollback":           {body: fields{"environment": "qa"}, viewer: refusedToViewers},
		"PUT /uploads/{sha256}":    {path: "/uploads/" + none, body: fields{}, viewer: refusedToViewers},
		"POST /uploads/compare":    {body: fields{"files": []fields{}}, viewer: refusedToViewers},
		"POST /uploads/publish":    {body: fields{"files": []fields{}}, viewer: refusedToViewers},
		"GET /sources/buckets":     {path: "/sources/buckets?connection=none", viewer: refusedToViewers},
		"GET /sources/connections": {viewer: refusedToViewers},
		"GET /sources/folders":     {viewer: refusedToViewers},
	}
}

// routesUnderASite are the routes the handlers' own descriptions name.
func routesUnderASite(t *testing.T) []string {
	t.Helper()
	named := regexp.MustCompile(`(?m)^// @Router\s+/portal/sites/\{site\}(\S*) \[(\w+)\]`)
	here := os.DirFS(".")
	var out []string
	require.NoError(t, fs.WalkDir(here, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		src, err := fs.ReadFile(here, path)
		for _, m := range named.FindAllStringSubmatch(string(src), -1) {
			out = append(out, strings.ToUpper(m[2])+" "+m[1])
		}
		return err
	}))
	return out
}

// TestWhoMayAskOfASite_RealDB: to somebody who can open nothing of a site,
// every route under it answers as for a site that is not there; one read alone
// tells them its name and its owner. Somebody who can open an environment is
// answered of that environment, and a manager and an administrator of it all.
func TestWhoMayAskOfASite_RealDB(t *testing.T) {
	p := newPages(t)
	p.publish("shop", map[string]string{"index.html": "<h1>Harbor plans</h1>", "plans.html": "<p>x</p>"})
	p.add(userOwner, fields{"hostname": "stage.example.org", "environment": "stage"})
	for _, env := range []string{"stage", envProd} {
		p.ok(userAdmin, http.MethodPost, shop+"/promote", fields{"to": env, "release": 1})
	}

	table := whoMayAsk()
	documented := routesUnderASite(t)
	for _, r := range documented {
		if _, ok := table[r]; !ok && r != "GET " {
			t.Errorf("%q has no row in the table", r)
		}
	}
	assert.Len(t, documented, len(table)+1)

	for route, a := range table {
		method, path, _ := strings.Cut(route, " ")
		if a.path != "" {
			path = a.path
		}
		t.Run(route, func(t *testing.T) {
			is := func(u *portal.User, of string) (int, string) {
				w := p.do(u, method, of+path, a.body)
				return w.Code, w.Body.String()
			}
			status, said := is(userStranger, shop)
			missing, nothing := is(userStranger, base+"/nope")
			if !a.off {
				assert.Equal(t, http.StatusNotFound, status, said)
			}
			assert.Equal(t, missing, status)
			assert.Equal(t, nothing, said, "to a stranger the site is not there")

			status, said = is(userViewer, shop)
			assert.Equal(t, a.viewer, status, said)
			assert.NotContains(t, said, "this site does not exist")
			assert.NotContains(t, said, "stage", "an environment they cannot open")
			if strings.Contains(route, "releases") {
				assert.NotContains(t, said, "plans.html", "a name of a file")
			}

			if route == "DELETE " {
				return
			}
			status, said = is(userManager, shop)
			assert.Equal(t, a.owner, status == http.StatusForbidden, "%d %s", status, said)
			assert.NotContains(t, said, "this site does not exist")
			status, said = is(userAdmin, shop)
			assert.NotEqual(t, http.StatusForbidden, status, said)
			assert.NotContains(t, said, "this site does not exist")
		})
	}

	// The one read that tells of the site, of a private one its name and owner.
	got := decodeBody[SiteView](t, p.ok(userStranger, http.MethodGet, shop, nil))
	assert.Equal(t, named(&site.Site{Name: "shop", OwnerEmail: userOwner.Email}), got)
	p.refused(userStranger, http.StatusNotFound, http.MethodGet, base+"/nope", nil)
	seen := decodeBody[SiteView](t, p.ok(userViewer, http.MethodGet, shop, nil))
	require.Len(t, seen.Environments, 1)
	assert.Empty(t, seen.Domains)
	assert.Len(t, decodeBody[SiteView](t, p.ok(userManager, http.MethodGet, shop, nil)).Environments, 3)

	// The list and its counts, the older one and the page's.
	for u, want := range map[*portal.User]int{userStranger: 0, userViewer: 1, userManager: 1, userAdmin: 1} {
		for _, query := range []string{"", "?q=shop"} {
			assert.Equal(t, want, decodeBody[SiteList](t, p.ok(u, http.MethodGet, base+query, nil)).Total, "%s %s", u.Email, query)
			assert.Equal(t, want, decodeBody[struct{ Total int }](t, p.ok(u, http.MethodGet, base+"/list"+query, nil)).Total, "%s %s", u.Email, query)
		}
	}
	for u, want := range map[*portal.User]int{userViewer: 0, userManager: 1} {
		assert.Equal(t, want, decodeBody[SiteList](t, p.ok(u, http.MethodGet, base+"?q=stage.example.org", nil)).Total, "a domain of an environment they cannot open finds nothing")
	}
}
