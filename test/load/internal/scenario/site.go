package scenario

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/txn2/mcp-data-platform/test/load/internal/harness"
	"github.com/txn2/mcp-data-platform/test/load/internal/report"
)

// What a visitor asks a site for (#2965), and what the platform answers beside
// it while the sites are under load.
const (
	siteOpPage        = "site_page"
	siteOpSmall       = "site_page_small_sites"
	siteOpAsset       = "site_asset"
	siteOpConditional = "site_conditional"
	siteOpMissing     = "site_missing"
	siteOpMounted     = "site_mounted_json"
	siteOpPortal      = "platform_portal"
	siteOpSearch      = "platform_mcp_search"
	siteOpRefused     = "site_over_its_limit"
)

const (
	sitePages    = 400
	siteSmall    = 40
	sitePageSize = 6 << 10
	siteMedia    = "/content"
	// sitePublishAt is how many files one publish call carries.
	sitePublishAt = 100
	// probeEvery makes one worker in this many ask the platform rather than a
	// site, so a run reports both.
	probeEvery = 16
	// crowdPause is how long a refused one waits before it asks again.
	crowdPause = 250 * time.Millisecond
	// siteHeld is more requests than one site may have at once, and siteLarge
	// the size of the file they ask for.
	siteHeld, siteLarge = 300, 24 << 20
)

var errNotBusy = errors.New("site-busy setup: the site was never over its limit")

// siteServe requests pages, assets, unchanged files, paths that do not exist
// and a mounted file from one large public site and many small ones, with the
// portal and an MCP search measured beside them.
type siteServe struct {
	run  string
	big  string
	tag  string
	next atomic.Int64
	// platformOnly leaves the sites out, for the platform's idle figures.
	platformOnly bool
	// busy holds one site over its limit while the others are measured.
	busy  bool
	let   context.CancelFunc
	crowd sync.WaitGroup
}

func (s *siteServe) Name() string {
	switch {
	case s.platformOnly:
		return "site-idle"
	case s.busy:
		return "site-busy"
	default:
		return "site-serve"
	}
}

func (s *siteServe) Description() string {
	if s.platformOnly {
		return "the portal and MCP calls site-serve measures, with no site traffic"
	}
	if s.busy {
		return "many small public sites while one site is over its own request limit, held there by requests that read the object store"
	}
	return "public site pages, assets, unchanged files, missing paths and a mounted file, over one large site and many small ones"
}

func (s *siteServe) Defaults() harness.RunDefaults {
	if s.platformOnly {
		return harness.RunDefaults{Concurrency: 4, Duration: 30 * time.Second, Warmup: 5 * time.Second}
	}
	return harness.RunDefaults{Concurrency: 64, Duration: 30 * time.Second, Warmup: 10 * time.Second}
}

// Setup publishes the sites.
func (s *siteServe) Setup(ctx context.Context, env *harness.Env) error {
	if s.platformOnly {
		return nil
	}
	s.run = strconv.FormatInt(time.Now().Unix(), 36)
	s.big = "load-big-" + s.run
	session, err := env.MCP.Connect(ctx)
	if err != nil {
		return fmt.Errorf("site-serve setup: %w", err)
	}
	defer func() { _ = session.Close() }()
	if err := s.publish(ctx, env, session, s.big, sitePages); err != nil {
		return err
	}
	for i := range siteSmall {
		if err := s.publish(ctx, env, session, s.small(i), 3); err != nil {
			return err
		}
	}
	if err := s.mount(ctx, env, session); err != nil {
		return err
	}
	if err := s.check(ctx, env); err != nil {
		return err
	}
	if s.busy {
		return s.hold(ctx, env)
	}
	return nil
}

// hold keeps more requests at the large site than it may have at once, each
// reading the object store, and waits until the site refuses one.
func (s *siteServe) hold(ctx context.Context, env *harness.Env) error {
	held, cancel := context.WithCancel(context.WithoutCancel(ctx))
	s.let = cancel
	for range siteHeld {
		s.crowd.Go(func() {
			for held.Err() == nil {
				if s.crowdOnce(held, env) == http.StatusServiceUnavailable {
					pause(held, crowdPause)
				}
			}
		})
	}
	for range 100 {
		if s.crowdOnce(ctx, env) == http.StatusServiceUnavailable {
			return nil
		}
		pause(ctx, 100*time.Millisecond)
	}
	return errNotBusy
}

// crowdOnce asks the large site about a file too large to hold in memory, and
// returns the status.
func (s *siteServe) crowdOnce(ctx context.Context, env *harness.Env) int {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, env.Target.URL(siteMedia+"/large.bin"), http.NoBody)
	if err != nil {
		return 0
	}
	req.Host = siteHost(s.big)
	res, err := env.Anon.Do(req)
	if err != nil {
		return 0
	}
	_ = res.Body.Close()
	return res.StatusCode
}

func pause(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

func (s *siteServe) small(i int) string { return "load-small-" + strconv.Itoa(i) + "-" + s.run }

// siteHost is the public domain a site answers on.
func siteHost(name string) string { return name + ".example.test" }

// publish makes a site of n pages, public on a domain of its own.
func (*siteServe) publish(ctx context.Context, env *harness.Env, session *mcp.ClientSession, name string, n int) error {
	if _, err := call(ctx, session, "manage_site", map[string]any{"command": "create", "name": name, "description": "Load test"}); err != nil {
		return err
	}
	files := []map[string]any{
		{"path": "index.html", "content": sitePage(name)},
		{"path": "404.html", "content": "<h1>nothing here</h1>"},
		{"path": "assets/site.3f2a9c1b.css", "content": strings.Repeat(".rule { color: #123456; padding: 1rem }\n", 500)},
	}
	for i := range n {
		files = append(files, map[string]any{"path": fmt.Sprintf("posts/%d/index.html", i), "content": sitePage(strconv.Itoa(i))})
	}
	for release := 0; len(files) > 0; release++ {
		upTo := min(len(files), sitePublishAt)
		args := map[string]any{"command": "publish", "site": name, "files": files[:upTo]}
		if release > 0 {
			args["base"] = release
		}
		if _, err := call(ctx, session, "manage_site", args); err != nil {
			return err
		}
		files = files[upTo:]
	}
	at := "/api/v1/portal/sites/" + name
	for _, step := range []struct {
		method, path string
		body         map[string]any
	}{
		{http.MethodPost, at + "/promote", map[string]any{"from": "dev", "to": "prod"}},
		{http.MethodPost, at + "/domains", map[string]any{"hostname": siteHost(name), "environment": "prod"}},
		{http.MethodPut, at + "/domains/" + siteHost(name), map[string]any{"public": true}},
	} {
		if _, err := portalJSON(ctx, env, step.method, step.path, step.body); err != nil {
			return err
		}
	}
	return nil
}

// sitePage is one page's HTML, the size of a short article.
func sitePage(title string) string {
	var b strings.Builder
	b.WriteString("<!doctype html><title>" + title + "</title><h1>" + title + "</h1>")
	for i := 0; b.Len() < sitePageSize; i++ {
		fmt.Fprintf(&b, "<p>Paragraph %d of %s, about what happened on day %d.</p>\n", i, title, i*7)
	}
	return b.String()
}

// mount puts a data file of about 100 KB behind the large site's address.
func (s *siteServe) mount(ctx context.Context, env *harness.Env, session *mcp.ClientSession) error {
	me, err := portalJSON(ctx, env, http.MethodGet, "/api/v1/portal/me", nil)
	if err != nil {
		return err
	}
	folder, owner := "load-"+s.run, fmt.Sprint(me["user_id"])
	rows := make([]map[string]any, 0, 1000)
	for i := range 1000 {
		rows = append(rows, map[string]any{"id": i, "title": "Story " + strconv.Itoa(i), "summary": "What happened on day " + strconv.Itoa(i), "section": i % 12})
	}
	news, err := json.Marshal(rows)
	if err != nil {
		return fmt.Errorf("site-serve setup: %w", err)
	}
	if err := upload(ctx, env, owner, folder, "news.json", "application/json", news); err != nil {
		return err
	}
	if s.busy {
		if err := upload(ctx, env, owner, folder, "large.bin", "application/octet-stream", make([]byte, siteLarge)); err != nil {
			return err
		}
	}
	_, err = call(ctx, session, "manage_site", map[string]any{
		"command": "update", "site": s.big,
		"media": []map[string]any{{"prefix": siteMedia, "scope": "user", "scope_id": owner, "folder": folder}},
	})
	return err
}

// upload saves a file to the caller's own library.
func upload(ctx context.Context, env *harness.Env, owner, folder, name, contentType string, body []byte) error {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for k, v := range map[string]string{
		"scope": "user", "scope_id": owner, "path": folder, "display_name": name,
		"description": "Load test", "category": "other", "content_type": contentType,
	} {
		if err := form.WriteField(k, v); err != nil {
			return fmt.Errorf("site-serve setup: %w", err)
		}
	}
	part, err := form.CreateFormFile("file", name)
	if err != nil {
		return fmt.Errorf("site-serve setup: %w", err)
	}
	if _, err := part.Write(body); err != nil {
		return fmt.Errorf("site-serve setup: %w", err)
	}
	_ = form.Close()
	_, err = portalDo(ctx, env, http.MethodPost, "/api/v1/resources", form.FormDataContentType(), &buf)
	return err
}

// check reads one of everything before a run counts it, and keeps the page's
// validator for the conditional requests.
func (s *siteServe) check(ctx context.Context, env *harness.Env) error {
	for path, want := range map[string]int{"/posts/0/": http.StatusOK, siteMedia + "/news.json": http.StatusOK, "/no/such/page": http.StatusNotFound} {
		if _, err := s.get(ctx, env, s.big, path, "", want); err != nil {
			return fmt.Errorf("site-serve setup: %s: %w", path, err)
		}
	}
	tag, err := s.get(ctx, env, s.big, "/", "", http.StatusOK)
	if err != nil {
		return fmt.Errorf("site-serve setup: %w", err)
	}
	s.tag = tag
	return nil
}

// get requests a path of a site as a browser does, holds the answer to a
// status, and returns its validator.
func (*siteServe) get(ctx context.Context, env *harness.Env, site, path, tag string, want int) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, env.Target.URL(path), http.NoBody)
	if err != nil {
		return "", fmt.Errorf("building the request: %w", err)
	}
	req.Host = siteHost(site)
	req.Header.Set("Accept-Encoding", "br, gzip")
	if tag != "" {
		req.Header.Set("If-None-Match", tag)
	}
	res, err := env.Anon.Do(req)
	if err != nil {
		return "", fmt.Errorf("sending the request: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	if _, err := io.Copy(io.Discard, res.Body); err != nil {
		return "", fmt.Errorf("reading the response: %w", err)
	}
	if res.StatusCode != want {
		return "", fmt.Errorf("%w: %d", errEndpointStatus, res.StatusCode)
	}
	return res.Header.Get("ETag"), nil
}

func portalJSON(ctx context.Context, env *harness.Env, method, path string, body map[string]any) (map[string]any, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("site-serve setup: %w", err)
	}
	return portalDo(ctx, env, method, path, "application/json", bytes.NewReader(raw))
}

func portalDo(ctx context.Context, env *harness.Env, method, path, contentType string, body io.Reader) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, method, env.Target.URL(path), body)
	if err != nil {
		return nil, fmt.Errorf("building the request: %w", err)
	}
	req.Header.Set("Content-Type", contentType)
	res, err := env.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("sending the request: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("reading the response: %w", err)
	}
	if res.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("%w: %s %s: %d %s", errEndpointStatus, method, path, res.StatusCode, raw)
	}
	out := map[string]any{}
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

func (s *siteServe) Teardown(context.Context, *harness.Env) {
	if s.let != nil {
		s.let()
		s.crowd.Wait()
	}
}

// NewWorker is a visitor, or one of the few asking the platform beside them.
func (s *siteServe) NewWorker(ctx context.Context, env *harness.Env, id int) (harness.Worker, error) {
	if !s.platformOnly && id%probeEvery != 0 {
		return &visitor{s: s, env: env}, nil
	}
	session, err := env.MCP.Connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("connecting: %w", err)
	}
	return &prober{env: env, session: session}, nil
}

// Assess holds every request to its expected answer.
func (s *siteServe) Assess(_ *harness.Env, rep *report.Report) []report.Assertion {
	ops := []string{siteOpPortal, siteOpSearch}
	switch {
	case s.busy:
		ops = append(ops, siteOpSmall, siteOpRefused)
	case !s.platformOnly:
		ops = append(ops, siteOpPage, siteOpSmall, siteOpAsset, siteOpConditional, siteOpMissing, siteOpMounted)
	}
	out := make([]report.Assertion, 0, len(ops))
	for _, op := range ops {
		out = append(out, errorRateAssertion(rep, op, 0.001))
	}
	return out
}

// visitor asks for one thing at a time, in turn.
type visitor struct {
	s   *siteServe
	env *harness.Env
}

func (v *visitor) Iterate(ctx context.Context) {
	n := int(v.s.next.Add(1))
	if v.s.busy {
		v.besideABusySite(ctx, n)
		return
	}
	op, site, path, tag, want := siteOpPage, v.s.big, fmt.Sprintf("/posts/%d/", n%sitePages), "", http.StatusOK
	switch n % 6 {
	case 1:
		op, site, path = siteOpSmall, v.s.small(n/6%siteSmall), "/"
	case 2:
		op, path = siteOpAsset, "/assets/site.3f2a9c1b.css"
	case 3:
		op, path, tag, want = siteOpConditional, "/", v.s.tag, http.StatusNotModified
	case 4:
		op, path, want = siteOpMissing, fmt.Sprintf("/wp-admin/%d.php", n), http.StatusNotFound
	case 5:
		op, path = siteOpMounted, siteMedia+"/news.json"
	}
	_ = v.env.Timed(op, func() error {
		_, err := v.s.get(ctx, v.env, site, path, tag, want)
		return err
	})
}

// besideABusySite asks the small sites for a page, and now and then the site
// that is over its limit, which refuses.
func (v *visitor) besideABusySite(ctx context.Context, n int) {
	if n%100 == 0 {
		v.atTheBusySite(ctx)
		return
	}
	_ = v.env.Timed(siteOpSmall, func() error {
		_, err := v.s.get(ctx, v.env, v.s.small(n%siteSmall), "/", "", http.StatusOK)
		return err
	})
}

// atTheBusySite counts the requests the busy site refuses, with how long a
// refusal takes. One it has room for is not counted.
func (v *visitor) atTheBusySite(ctx context.Context) {
	from := time.Now()
	if v.s.crowdOnce(ctx, v.env) == http.StatusServiceUnavailable {
		v.env.Record(siteOpRefused, time.Since(from), nil)
	}
}

func (*visitor) Close() {}

// prober asks the platform what a person and an agent ask it, ten times a
// second at most: it measures the platform, and does not load it.
type prober struct {
	env     *harness.Env
	session *mcp.ClientSession
}

const probePause = 100 * time.Millisecond

func (p *prober) Iterate(ctx context.Context) {
	_ = p.env.Timed(siteOpPortal, func() error {
		_, err := portalJSON(ctx, p.env, http.MethodGet, "/api/v1/portal/me", nil)
		return err
	})
	_ = p.env.Timed(siteOpSearch, func() error {
		_, err := call(ctx, p.session, "search", map[string]any{"intent": "orders by day"})
		return err
	})
	pause(ctx, probePause)
}

func (p *prober) Close() { _ = p.session.Close() }
