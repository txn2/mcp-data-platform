package browsersession

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// OpenSession names the browser session a request is made in and says when it
// ends, "" and the zero time for a request without one (#3601). A connection that
// stays open is closed by them: at the end, and when that session is signed out
// of. The name is a digest of the cookie, which nobody can sign in with.
func (a *Authenticator) OpenSession(r *http.Request) (name string, ends time.Time) {
	if a == nil {
		return "", time.Time{}
	}
	cookie, err := r.Cookie(a.cfg.effectiveName())
	if err != nil {
		return "", time.Time{}
	}
	var claims jwt.RegisteredClaims
	if _, err := jwt.ParseWithClaims(cookie.Value, &claims, func(*jwt.Token) (any, error) { return a.cfg.Key, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired()); err != nil {
		return "", time.Time{}
	}
	digest := sha256.Sum256([]byte(cookie.Value))
	return hex.EncodeToString(digest[:]), claims.ExpiresAt.Time
}
