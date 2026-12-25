// Package portalproof lets a deployment recognize itself at an address
// (#3517): it asks the address a question only a process of this deployment
// answers, and answers one only when this deployment asked it. Anybody else
// gets what the address answers for a path that is not there.
//
// The question is signed with a key of the deployment, names the host it is
// for and is good for a minute, so every replica can answer it and nothing is
// stored. Neither the question nor the answer says which portal it is.
package portalproof

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/egressguard"
	"github.com/txn2/mcp-data-platform/internal/outbound"
	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/pkg/portal/shareguest"
)

const (
	path     = "/.well-known/mcp-data-platform-check"
	keyLabel = "portal-proof-v1"
	// goodFor is how long a question may be answered.
	goodFor = time.Minute
	// maxQuestion bounds a question that is read, and maxAnswer an answer.
	maxQuestion = 256
	maxAnswer   = 256
	wait        = 5 * time.Second
	nonceBytes  = 16
	decimal     = 10
	unixBits    = 64
)

// What signs a question and an answer, so that neither passes for the other.
const (
	asQuestion = "question"
	asAnswer   = "answer"
)

// Outcome is what an address answered.
type Outcome string

// The outcomes.
const (
	// This is this deployment.
	This Outcome = "this"
	// Another is something else that answered.
	Another Outcome = "another"
	// NoCertificate is an address without a valid certificate for the name.
	NoCertificate Outcome = "no_certificate"
	// Silent is an address that did not answer, or that is not asked.
	Silent Outcome = "silent"
)

// Prover asks and answers for one deployment.
type Prover struct {
	key []byte
	now func() time.Time
}

// New is a Prover over the deployment's signing key. Without one, the key is
// this process's own, and another replica of the deployment is not recognized.
func New(master []byte) *Prover {
	if len(master) == 0 {
		master = []byte(rand.Text())
	}
	return &Prover{key: shareguest.DeriveKey(master, keyLabel), now: time.Now}
}

func (p *Prover) sign(as, text string) string {
	mac := hmac.New(sha256.New, p.key)
	_, _ = io.WriteString(mac, as+"\n"+text)
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// question is a new question for host: until when it is good, something never
// asked before, and the signature over both and the host.
func (p *Prover) question(host string) string {
	nonce := make([]byte, nonceBytes)
	_, _ = rand.Read(nonce)
	text := strconv.FormatInt(p.now().Add(goodFor).Unix(), decimal) + "." + base64.RawURLEncoding.EncodeToString(nonce)
	return text + "." + p.sign(asQuestion, host+"\n"+text)
}

// ours reports whether this deployment asked q of host, and may still be
// answered.
func (p *Prover) ours(q, host string) bool {
	at := strings.LastIndexByte(q, '.')
	if len(q) > maxQuestion || at < 0 {
		return false
	}
	text, sig := q[:at], q[at+1:]
	if !hmac.Equal([]byte(sig), []byte(p.sign(asQuestion, host+"\n"+text))) {
		return false
	}
	until, _, _ := strings.Cut(text, ".")
	unix, err := strconv.ParseInt(until, decimal, unixBits)
	return err == nil && p.now().Unix() <= unix
}

// Middleware answers this deployment's own questions, on whatever host they
// arrive, and hands every other request on.
func (p *Prover) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path || r.Method != http.MethodGet {
			next.ServeHTTP(w, r)
			return
		}
		q := r.URL.Query().Get("q")
		if !p.ours(q, site.NormalizeHost(r.Host)) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, p.sign(asAnswer, q))
	})
}

// Ask is what answers at host over scheme and port, "" for the scheme's own.
// portal are the addresses of the portal's own name, which may be in the
// network the platform runs in; every other address is reached only where the
// platform's fetches may go. The error says why nothing was learned, for the
// log.
func (p *Prover) Ask(ctx context.Context, scheme, host, port string, portal []string) (Outcome, error) {
	client, err := clientFor(portal)
	if err != nil {
		return Silent, err
	}
	return p.askOver(ctx, client, scheme, host, port)
}

func clientFor(portal []string) (*http.Client, error) {
	own := make([]string, 0, len(portal))
	for _, a := range portal {
		if addr, err := netip.ParseAddr(a); err == nil {
			own = append(own, netip.PrefixFrom(addr, addr.BitLen()).String())
		}
	}
	guard, err := egressguard.New(own)
	if err != nil {
		return nil, fmt.Errorf("the portal's own addresses: %w", err)
	}
	transport := guard.Transport()
	transport.DisableKeepAlives = true
	return outbound.NewClient(outbound.Options{Kind: outbound.KindSite, Base: transport, Timeout: wait, NoPropagation: true}), nil
}

func (p *Prover) askOver(ctx context.Context, client *http.Client, scheme, host, port string) (Outcome, error) {
	q := p.question(host)
	at := url.URL{Scheme: scheme, Host: host, Path: path, RawQuery: url.Values{"q": {q}}.Encode()}
	if port != "" {
		at.Host += ":" + port
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), http.NoBody)
	if err != nil {
		return Silent, fmt.Errorf("asking %s: %w", host, err)
	}
	resp, err := client.Do(req)
	if err != nil {
		if _, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
			return NoCertificate, fmt.Errorf("asking %s: %w", host, err)
		}
		return Silent, fmt.Errorf("asking %s: %w", host, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadGateway && resp.StatusCode <= http.StatusGatewayTimeout {
		return Silent, fmt.Errorf("asking %s: HTTP %d", host, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return Silent, fmt.Errorf("reading what %s answered: %w", host, err)
	}
	if resp.StatusCode == http.StatusOK && hmac.Equal(body, []byte(p.sign(asAnswer, q))) {
		return This, nil
	}
	return Another, nil
}
