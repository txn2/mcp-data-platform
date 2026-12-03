package apiknowledge

import (
	"errors"
	"net/url"
	"sort"
	"strings"
)

// mask stands for a query value wherever a knowledge URL is shown.
const mask = "••••••"

// ValidateURL refuses a knowledge URL that is not an absolute http(s)
// address with a host. Whether http and a private host are allowed is the
// fetch's guard to decide, as it decides for a spec URL.
func ValidateURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("a knowledge URL is an https address of the vendor's archive")
	}
	if u.User != nil {
		return errors.New("a knowledge URL may not carry a user name or password; put a key in its query instead")
	}
	return nil
}

// DisplayURL is the URL without its query, user and fragment: what an error
// says the archive was fetched from.
func DisplayURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host + u.EscapedPath()
}

// MaskedURL is the URL an administrator is shown: its query's names, each
// value masked. A name with no value may be the key itself (?<token>), so it
// is masked whole.
func MaskedURL(raw string) string {
	base := DisplayURL(raw)
	u, err := url.Parse(raw)
	if base == "" || err != nil || u.RawQuery == "" {
		return base
	}
	names := make([]string, 0)
	for name, values := range u.Query() {
		if strings.Join(values, "") == "" {
			names = append(names, mask)
			continue
		}
		names = append(names, url.QueryEscape(name)+"="+mask)
	}
	sort.Strings(names)
	return base + "?" + strings.Join(names, "&")
}

// minScrubbed is the shortest secret Scrub replaces: a shorter one would
// mask ordinary words of the text.
const minScrubbed = 3

// Scrub removes the knowledge URL's query, and each value in it as written
// and escaped, from text, leaving the URL as DisplayURL writes it. Every
// sentence a check stores or shows passes through it.
func Scrub(text, raw string) string {
	if raw == "" {
		return text
	}
	display := DisplayURL(raw)
	u, err := url.Parse(raw)
	forms := []string{raw}
	if err == nil {
		forms = append(forms, u.String(), u.Redacted())
	}
	for _, f := range forms {
		text = strings.ReplaceAll(text, f, display)
	}
	if err != nil {
		return text
	}
	secrets := []string{u.RawQuery, u.Fragment}
	for _, values := range u.Query() {
		secrets = append(secrets, values...)
	}
	if u.User != nil {
		pw, _ := u.User.Password()
		secrets = append(secrets, u.User.String(), pw)
	}
	for _, v := range secrets {
		if len(v) < minScrubbed {
			continue
		}
		for _, form := range []string{v, url.QueryEscape(v), url.PathEscape(v)} {
			text = strings.ReplaceAll(text, form, mask)
		}
	}
	return text
}
