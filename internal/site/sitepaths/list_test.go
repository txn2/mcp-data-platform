package sitepaths

import (
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

func TestRead(t *testing.T) {
	addresses, sitemap, repeated := Read("/a\n/b\n\n/a\n")
	assert.Equal(t, []string{"/a", "/b"}, addresses)
	assert.False(t, sitemap)
	assert.Equal(t, 1, repeated)
	addresses, sitemap, _ = Read(`<urlset><url><loc> https://example.com/a?b=1&amp;c=2 </loc></url><url><loc><![CDATA[/d]]></loc></url><url><loc></loc></url></urlset>`)
	assert.True(t, sitemap)
	assert.Equal(t, []string{"https://example.com/a?b=1&c=2", "/d"}, addresses)
}

func TestCheckList(t *testing.T) {
	c, s, r := fixture()
	s.st.Media = []site.Mount{{Prefix: "/photos/", Folder: "store-photos"}}
	r.failing["/photos/a.jpg"] = true
	told := []int{}
	ask := func(by, text string) *List {
		got, err := c.CheckList(t.Context(), sitesvc.Actor{Email: by}, ListRequest{
			Site: "marketing", Text: text, Similar: func(a string) string { return a + "-now" }, Progress: func(done, _ int) { told = append(told, done) },
		})
		require.NoError(t, err)
		return got
	}
	got := ask(owner, "/\n/gone\n/old\n/photos/a.jpg\n/old\n/"+strings.Repeat("é", 2048)+strings.Repeat("\n/p", 1))
	assert.Equal(t, 1, got.Repeated)
	assert.Equal(t, 4, got.Release)
	assert.Equal(t, Checked{Address: "/gone", Result: NotFound, Status: http.StatusNotFound, Similar: "/gone-now"}, got.Items[1])
	assert.Equal(t, "/new/", got.Items[2].Target)
	assert.Equal(t, "store-photos", got.Items[3].Folder)
	assert.Equal(t, Invalid, got.Items[4].Result)
	assert.Equal(t, map[string]int{Page: 2, NotFound: 1, Redirect: 1, Unreadable: 1, Invalid: 1}, got.Counts)
	assert.Equal(t, []int{6}, told)

	s.route.Status = site.EnvironmentStatus{Status: site.StatusOffline}
	got = ask(owner, "/")
	assert.True(t, got.AsOnline)
	assert.Equal(t, Page, got.Items[0].Result)
	got = ask("viewer@example.com", "/\n/photos/a.jpg")
	assert.False(t, got.AsOnline)
	assert.Equal(t, site.StatusOffline, got.Status)
	assert.Empty(t, got.Items[1].Folder, "the folders are for people who manage the site")
	assert.Equal(t, site.StatusOffline, s.route.Status.Status, "what the gateway holds is not changed")
}

func TestCheckList_Refusals(t *testing.T) {
	c, s, _ := fixture()
	for want, text := range map[string]string{"at least one address": " \n", "The limit is 5000": strings.Join(distinct(MaxPaths+1), "\n")} {
		_, err := c.CheckList(t.Context(), sitesvc.Actor{Email: owner}, ListRequest{Site: "marketing", Text: text})
		assert.ErrorContains(t, err, want)
	}
	_, err := c.CheckList(t.Context(), sitesvc.Actor{Email: "joe@example.com"}, ListRequest{Site: "marketing", Text: "/"})
	require.Error(t, err)
	s.route.Release = nil
	_, err = c.CheckList(t.Context(), sitesvc.Actor{Email: owner}, ListRequest{Site: "marketing", Text: "/"})
	assert.ErrorContains(t, err, "publish first")
	_, err = (*Checker)(nil).Admit(t.Context(), sitesvc.Actor{}, ListRequest{})
	assert.ErrorIs(t, err, errNoRouter)
}

func distinct(n int) []string {
	out := make([]string, n)
	for i := range out {
		out[i] = "/" + strings.Repeat("a", i%70+1) + strings.Repeat("b", i/70+1)
	}
	return out
}
