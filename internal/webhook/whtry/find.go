package whtry

import (
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/txn2/mcp-data-platform/internal/hmacsig"
	"github.com/txn2/mcp-data-platform/internal/webhook/whauth"
	"github.com/txn2/mcp-data-platform/internal/webhook/whsource"
)

// Fit are the settings of the signature an example fits, as a source's auth
// takes them. Sender is the known sender they are the convention of.
type Fit struct {
	Sender          string `json:"preset,omitempty" example:"github"`
	Algorithm       string `json:"algorithm,omitempty" example:"sha256"`
	SignatureHeader string `json:"signature_header,omitempty" example:"X-Signature"`
	Encoding        string `json:"encoding,omitempty" example:"hex"`
	Prefix          string `json:"prefix,omitempty" example:"sha256="`
	Signed          string `json:"signed,omitempty" example:"timestamp.body"`
	TimestampHeader string `json:"timestamp_header,omitempty" example:"X-Timestamp"`
	IDHeader        string `json:"id_header,omitempty" example:"X-Request-Id"`
	HeaderFormat    string `json:"header_format,omitempty" example:"stripe"`
	SecretEncoding  string `json:"secret_encoding,omitempty" example:"base64"`
}

// Bounds on what is tried for one example.
const (
	maxSignatures = 6
	maxNamed      = 4
	maxHeaders    = 100
)

// find tries the conventions of the known senders and then the usual ways to
// sign, with the secret the source has, and answers the first that fits.
func find(src whsource.Source, ex Example, now time.Time) *Fit {
	if len(ex.Header) > maxHeaders {
		return nil
	}
	try := func(a whsource.Auth) bool {
		a.Mode, a.Secret = whsource.AuthHMAC, src.Auth.Secret
		one := whsource.Source{Auth: a, Config: src.Config}.WithDefaults()
		one.Auth.ToleranceSeconds = src.Auth.ToleranceSeconds
		v, err := whauth.Compile(one)
		if err != nil {
			return false
		}
		return slices.ContainsFunc(bodies(ex.Body), func(body []byte) bool {
			return v.Verify(whauth.Request{Header: ex.Header, Body: body}, now) == nil
		})
	}
	if fit := knownSender(ex.Header, try); fit != nil {
		return fit
	}
	return usualWay(ex.Header, try)
}

// knownSender tries the conventions of the senders whose signature header h has.
func knownSender(h http.Header, try func(whsource.Auth) bool) *Fit {
	for _, name := range whsource.PresetNames() {
		if preset := (whsource.Source{Auth: whsource.Auth{Preset: name}}).WithDefaults().Auth; preset.Mode != whsource.AuthHMAC ||
			h.Get(preset.SignatureHeader) == "" {
			continue
		}
		if try(whsource.Auth{Preset: name}) {
			return &Fit{Sender: name}
		}
	}
	return nil
}

// usualWay tries the usual ways to sign, with the secret as text and as base64.
func usualWay(h http.Header, try func(whsource.Auth) bool) *Fit {
	for _, a := range usual(h) {
		for _, enc := range []string{hmacsig.SecretRaw, hmacsig.SecretBase64} {
			a.SecretEncoding = enc
			if try(a) {
				return &Fit{
					Algorithm: a.Algorithm, SignatureHeader: a.SignatureHeader, Encoding: a.Encoding, Prefix: a.Prefix, Signed: a.Signed,
					TimestampHeader: a.TimestampHeader, IDHeader: a.IDHeader, HeaderFormat: a.HeaderFormat, SecretEncoding: a.SecretEncoding,
				}
			}
		}
	}
	return nil
}

// usual are the settings worth trying for a request with these headers.
func usual(h http.Header) []whsource.Auth {
	var out []whsource.Auth
	times, ids := named(h, isTime), named(h, isID)
	for _, sig := range signatures(h) {
		if sig.HeaderFormat != "" {
			out = append(out, sig)
			continue
		}
		body := sig
		body.Signed = hmacsig.SignedBody
		out = append(out, body)
		for _, at := range times {
			for _, signed := range []string{hmacsig.SignedTimestampBody, "v0:{timestamp}:{body}", "{timestamp}:{body}", "{timestamp}{body}"} {
				timed := sig
				timed.Signed, timed.TimestampHeader = signed, at
				out = append(out, timed)
			}
			for _, id := range ids {
				full := sig
				full.Signed, full.TimestampHeader, full.IDHeader = hmacsig.SignedIDTimestampBody, at, id
				out = append(out, full)
			}
		}
	}
	return out
}

// signatures are the headers whose value could be a signature, with how it is
// written.
func signatures(h http.Header) []whsource.Auth {
	var out []whsource.Auth
	for _, name := range names(h) {
		value := strings.TrimSpace(h.Get(name))
		if strings.HasPrefix(value, "t=") && strings.Contains(value, ",v1=") {
			out = append(out, whsource.Auth{
				SignatureHeader: name, HeaderFormat: hmacsig.FormatStripe, Algorithm: hmacsig.AlgorithmSHA256,
				Encoding: hmacsig.EncodingHex, Signed: hmacsig.SignedTimestampBody,
			})
			continue
		}
		if a, ok := written(value); ok {
			a.SignatureHeader = name
			out = append(out, a)
		}
	}
	return out[:min(len(out), maxSignatures)]
}

// written reads a value as a signature: what stands before it, how it is
// encoded, and the algorithm its length belongs to.
func written(value string) (whsource.Auth, bool) {
	for _, prefix := range prefixes(value) {
		sig := strings.TrimPrefix(value, prefix)
		if raw, err := hex.DecodeString(sig); err == nil {
			if algorithm, ok := byLength[len(raw)]; ok {
				return whsource.Auth{Prefix: prefix, Encoding: hmacsig.EncodingHex, Algorithm: algorithm}, true
			}
		}
		if raw, err := base64.StdEncoding.DecodeString(sig); err == nil {
			if algorithm, ok := byLength[len(raw)]; ok {
				return whsource.Auth{Prefix: prefix, Encoding: hmacsig.EncodingBase64, Algorithm: algorithm}, true
			}
		}
	}
	return whsource.Auth{}, false
}

var byLength = map[int]string{20: hmacsig.AlgorithmSHA1, 32: hmacsig.AlgorithmSHA256, 64: hmacsig.AlgorithmSHA512}

// prefixes are nothing, and what ends with the first sign that sets a version
// or an algorithm apart from the signature.
func prefixes(value string) []string {
	out := []string{""}
	if at := strings.IndexAny(value, "=,: "); at > 0 && at < len(value)-1 {
		out = append(out, value[:at+1])
	}
	return out
}

// named are the headers whose name and value fit.
func named(h http.Header, fits func(name, value string) bool) []string {
	var out []string
	for _, name := range names(h) {
		if fits(strings.ToLower(name), strings.TrimSpace(h.Get(name))) {
			out = append(out, name)
		}
	}
	return out[:min(len(out), maxNamed)]
}

// A time is a decimal number: in seconds it has 10 digits, in milliseconds 13.
const (
	decimal      = 10
	int64Bits    = 64
	secondDigits = 10
	milliDigits  = 13
)

func isTime(_, value string) bool {
	n, err := strconv.ParseInt(value, decimal, int64Bits)
	return err == nil && len(value) >= secondDigits && len(value) <= milliDigits && n > 0
}

func isID(name, value string) bool {
	return value != "" && (strings.HasSuffix(name, "id") || strings.Contains(name, "delivery"))
}

func names(h http.Header) []string {
	out := make([]string, 0, len(h))
	for name := range h {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}
