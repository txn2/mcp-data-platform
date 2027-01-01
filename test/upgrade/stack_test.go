//go:build integration

// Package upgrade runs the last final release and the build of this tree
// against one database (#2715): one after the other, as an upgrade that stops
// the old release first, and side by side, as a rolling one. `make
// upgrade-test` builds the candidate and runs it; the release workflow runs it
// before a tag is built, and the E2E Nightly every night.
//
// The old release is its published image. The candidate is that same image with
// this tree's binary mounted over the old one, so nothing but the binary
// differs.
package upgrade

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// The services both releases use, the images docker-compose.e2e.yml pins.
const (
	postgresImage = "pgvector/pgvector:pg16@sha256:484e838076e04939d27d3e176e91c86eea96236126023be8d3059761122e579f"
	objectsImage  = "chrislusf/seaweedfs:3.88@sha256:98e034880fed76fdf508b20cae9de57b0e1f93f5910c89a94fe936af91c59abe"
	platformImage = "ghcr.io/txn2/mcp-data-platform:"
	binaryInImage = "/usr/local/bin/mcp-data-platform"
)

// startTimeout bounds a release's start: every migration from an empty
// database, on a shared runner.
const startTimeout = 3 * time.Minute

// pulled has the services' images pulled once: two pulls of one digest at the
// same time fail the second.
var pulled sync.Once

// stack is one deployment: a network, a database, object storage, the upstream
// its connection calls, and the releases started on it.
type stack struct {
	t         *testing.T
	name      string
	apiKey    string
	encKey    string
	secret    string // what the stored connection holds; never printed
	upstream  *upstream
	mu        sync.Mutex
	answers   bytes.Buffer // everything a release answered
	platforms []*platform
}

// platform is one running release.
type platform struct {
	stack     *stack
	container string
	base      string
}

func newStack(t *testing.T) *stack {
	t.Helper()
	s := &stack{
		t: t, name: "upgrade-" + random(t, 4), apiKey: random(t, 16), encKey: random(t, 32),
		// Characters JSON, URLs and base64 each write differently.
		secret: "s3cr&t/<" + random(t, 12) + ">+\"=",
	}
	s.upstream = newUpstream(t, s.secret)
	pulled.Do(func() {
		for _, image := range []string{postgresImage, objectsImage} {
			if s.try("image", "inspect", image) != nil {
				s.docker("pull", "-q", image)
			}
		}
	})
	s.docker("network", "create", s.name)
	t.Cleanup(func() {
		_ = exec.CommandContext(context.WithoutCancel(t.Context()), "docker", "network", "rm", s.name).Run()
	}) // #nosec G204 -- the network this stack made
	s.run("postgres", "-e", "POSTGRES_USER=platform", "-e", "POSTGRES_PASSWORD=platform", "-e", "POSTGRES_DB=platform",
		"--tmpfs", "/var/lib/postgresql/data", postgresImage, "-c", "fsync=off")
	s.run("objects", "-p", "127.0.0.1::8333", "-v", root(t, "test/e2e/init/seaweedfs/s3.json")+":/etc/seaweedfs/s3.json:ro", objectsImage,
		"server", "-s3", "-s3.port=8333", "-s3.config=/etc/seaweedfs/s3.json", "-dir=/data", "-volume.max=20", "-master.volumeSizeLimitMB=64")
	s.eventually("PostgreSQL accepts connections", time.Minute, func() error {
		// Over TCP: the image's own set-up server listens on the socket alone.
		return s.try("exec", s.name+"-postgres", "pg_isready", "-h", "127.0.0.1", "-U", "platform")
	})
	s.buckets("portal-assets", "managed-resources")
	return s
}

// run starts a container of the stack, removed with its volumes at the end.
func (s *stack) run(role string, args ...string) string {
	s.t.Helper()
	name := s.name + "-" + role
	s.docker(append([]string{"run", "-d", "--name", name, "--network", s.name, "--network-alias", role}, args...)...)
	s.t.Cleanup(func() {
		_ = exec.CommandContext(context.WithoutCancel(s.t.Context()), "docker", "rm", "-fv", name).Run() // #nosec G204 -- a container this stack made
	})
	return name
}

func (s *stack) try(args ...string) error {
	out, err := exec.CommandContext(s.t.Context(), "docker", args...).CombinedOutput() // #nosec G204 -- arguments of this package
	if err != nil {
		return fmt.Errorf("docker %s: %w: %s", args[0], err, bytes.TrimSpace(out))
	}
	return nil
}

func (s *stack) docker(args ...string) string {
	s.t.Helper()
	var stderr bytes.Buffer
	cmd := exec.CommandContext(s.t.Context(), "docker", args...) // #nosec G204 -- arguments of this package
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		s.t.Fatalf("docker %s: %v: %s", args[0], err, stderr.String())
	}
	return strings.TrimSpace(string(out))
}

// psql runs a statement in the platform's database and answers its rows.
func (s *stack) psql(query string) string {
	s.t.Helper()
	return s.docker("exec", s.name+"-postgres", "psql", "-U", "platform", "-Atc", query)
}

// restoresFromADump puts a dump of the database into an empty one and fails on
// the first statement that is refused, as a restore after a loss would.
func (s *stack) restoresFromADump() {
	s.t.Helper()
	in := func(command string) string {
		return s.docker("exec", s.name+"-postgres", "bash", "-c", "set -e; "+command)
	}
	in(`psql -U platform -d platform -Xqc "CREATE DATABASE restored TEMPLATE template0"
		pg_dump -U platform -Fc -f /tmp/platform.dump platform
		pg_restore -U platform -d restored --exit-on-error /tmp/platform.dump`)
	const version = `psql -U platform -XAtc "SELECT version FROM schema_migrations" -d `
	if was, is := in(version+"platform"), in(version+"restored"); was == "" || was != is {
		s.t.Errorf("the restored database is at migration %q, the dumped one at %q", is, was)
	}
}

// published is the loopback address a container's port is reached at.
func (s *stack) published(container, port string) string {
	s.t.Helper()
	first, _, _ := strings.Cut(s.docker("port", container, port+"/tcp"), "\n")
	return first
}

func (s *stack) buckets(names ...string) {
	s.t.Helper()
	client := s3.New(s3.Options{
		Region: "us-east-1", UsePathStyle: true, BaseEndpoint: aws.String("http://" + s.published(s.name+"-objects", "8333")),
		Credentials: credentials.NewStaticCredentialsProvider("admin", "admin_secret", ""),
	})
	for _, name := range names {
		s.eventually("bucket "+name, time.Minute, func() error {
			_, err := client.CreateBucket(s.t.Context(), &s3.CreateBucketInput{Bucket: aws.String(name)})
			return err
		})
	}
}

// start starts a release on the stack and waits until it is ready. binary,
// when not empty, is mounted over the image's own.
func (s *stack) start(role, tag, binary string) *platform {
	s.t.Helper()
	p := s.launch(role, tag, binary)
	p.awaitReady()
	return p
}

func (s *stack) launch(role, tag, binary string) *platform {
	s.t.Helper()
	args := []string{
		"-p", "127.0.0.1::8080", "--add-host", "host.docker.internal:host-gateway", "--tmpfs", "/tmp:mode=1777",
		"-e", "UPGRADE_API_KEY=" + s.apiKey, "-e", "ENCRYPTION_KEY=" + s.encKey,
		"-v", root(s.t, "test/upgrade/testdata/platform.yaml") + ":/etc/platform.yaml:ro",
	}
	if binary != "" {
		args = append(args, "-v", binary+":"+binaryInImage+":ro")
	}
	p := &platform{stack: s, container: s.run(role, append(args, platformImage+tag, "--config", "/etc/platform.yaml")...)}
	p.base = "http://" + s.published(p.container, "8080")
	s.platforms = append(s.platforms, p)
	return p
}

func (p *platform) awaitReady() {
	p.stack.t.Helper()
	p.stack.eventually(p.container+" is ready", startTimeout, func() error {
		if p.stack.docker("inspect", "-f", "{{.State.Running}}", p.container) != "true" {
			p.stack.t.Fatalf("%s exited: %s", p.container, p.lastLines())
		}
		req, err := http.NewRequestWithContext(p.stack.t.Context(), http.MethodGet, p.base+"/readyz", http.NoBody)
		if err != nil {
			return err
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = res.Body.Close() }()
		if res.StatusCode != http.StatusOK {
			return fmt.Errorf("HTTP %d", res.StatusCode)
		}
		return nil
	})
}

// lastLines is the end of a release's log, or word that it holds the secret,
// which this test never prints.
func (p *platform) lastLines() string {
	text := p.logs()
	if form := holds(text, p.stack.secret); form != "" {
		return "its log holds the stored secret (" + form + "), so it is not shown"
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.Join(lines[max(0, len(lines)-15):], "\n")
}

func (p *platform) logs() string {
	out, err := exec.CommandContext(context.WithoutCancel(p.stack.t.Context()), "docker", "logs", p.container).CombinedOutput() // #nosec G204 -- a container this stack made
	if err != nil {
		p.stack.t.Errorf("reading the log of %s: %v", p.container, err)
	}
	return string(out)
}

// stop ends a release the way a deployment does: SIGTERM, then its drain.
func (p *platform) stop() {
	p.stack.t.Helper()
	p.stack.docker("stop", "-t", "60", p.container)
}

func (s *stack) eventually(what string, within time.Duration, try func() error) {
	s.t.Helper()
	deadline := time.Now().Add(within)
	for {
		err := try()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			for _, p := range s.platforms {
				s.t.Logf("%s:\n%s", p.container, p.lastLines())
			}
			s.t.Fatalf("%s: not within %s: %v", what, within, err)
		}
		time.Sleep(300 * time.Millisecond)
	}
}

// heard keeps an answer, to be searched for the secret at the end.
func (s *stack) heard(answer []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers.Write(answer)
	s.answers.WriteByte('\n')
}

// schemaVersion is the migration the database is at.
func (s *stack) schemaVersion() string {
	s.t.Helper()
	return s.psql("SELECT version FROM schema_migrations")
}

// searchForSecret fails when the stored secret, in any form a sink writes it
// in, is in a release's log, anything it answered, or the database. The logs
// are kept in build/upgrade once they are known not to hold it.
func (s *stack) searchForSecret() {
	s.t.Helper()
	s.mu.Lock()
	sinks := map[string]string{"answers": s.answers.String()}
	s.mu.Unlock()
	sinks["the database"] = s.docker("exec", s.name+"-postgres", "pg_dump", "-U", "platform", "--data-only", "platform")
	for _, p := range s.platforms {
		sinks["the log of "+p.container] = p.logs()
	}
	for name, text := range sinks {
		if len(text) < 100 {
			s.t.Errorf("%s holds %d bytes: there is nothing to search", name, len(text))
		}
		if form := holds(text, s.secret); form != "" {
			s.t.Errorf("%s holds the stored secret (%s)", name, form)
			continue
		}
		if p, ok := strings.CutPrefix(name, "the log of "); ok {
			dir := root(s.t, "build/upgrade")
			if err := os.MkdirAll(dir, 0o750); err != nil {
				s.t.Error(err)
			}
			// Named for the test and the release, so a run writes over the last.
			file := s.t.Name() + strings.TrimPrefix(p, s.name) + ".log"
			if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
				s.t.Error(err)
			}
		}
	}
}

// holds names the form text carries secret in, "" for none.
func holds(text, secret string) string {
	quoted, _ := json.Marshal(secret) //nolint:errcheck // a string always encodes
	var plain bytes.Buffer
	enc := json.NewEncoder(&plain)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(secret) //nolint:errcheck // a string always encodes
	for form, v := range map[string]string{
		"as written": secret, "base64": base64.StdEncoding.EncodeToString([]byte(secret)), "base64url": base64.RawURLEncoding.EncodeToString([]byte(secret)),
		"hex": hex.EncodeToString([]byte(secret)), "query-escaped": url.QueryEscape(secret), "path-escaped": url.PathEscape(secret),
		"JSON-escaped": strings.Trim(string(quoted), `"`), "JSON-escaped, HTML kept": strings.Trim(strings.TrimSpace(plain.String()), `"`),
	} {
		if strings.Contains(text, strings.TrimRight(v, "=")) {
			return form
		}
	}
	return ""
}

// upstream is the API the stored connection calls. It says whether a call
// carried the connection's secret, and never what the call carried.
type upstream struct {
	port      string
	good, bad atomic.Int64
}

func newUpstream(t *testing.T, secret string) *upstream {
	t.Helper()
	u := &upstream{}
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", ":0") // #nosec G102 -- a container reaches the host's gateway address, not loopback
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "Bearer "+secret {
			u.bad.Add(1)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"authorized":false}`))
			return
		}
		u.good.Add(1)
		_, _ = w.Write([]byte(`{"authorized":true}`))
	}))
	_ = srv.Listener.Close()
	srv.Listener = listener
	srv.Start()
	t.Cleanup(srv.Close)
	_, u.port, err = net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func (u *upstream) url() string { return "http://host.docker.internal:" + u.port }

func random(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

// root is a path of this repository, absolute, as a bind mount needs.
func root(t *testing.T, path string) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", path))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
