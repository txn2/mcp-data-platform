// Package pgproto holds what PostgreSQL's protocol and its documentation fix:
// the SCRAM-SHA-256 verifier a login role's password is stored as, and the
// condition names of its SQLSTATEs. The application database toolkit reads
// both; they are kept apart from it because neither needs a connection.
package pgproto

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
)

// scramIterations is the PBKDF2 iteration count of a role's verifier,
// PostgreSQL's own default.
const scramIterations = 4096

// NewPassword generates a login role's password, 32 random bytes, and
// the SCRAM-SHA-256 verifier PostgreSQL stores for it (RFC 7677, in
// PostgreSQL's SCRAM-SHA-256$<iterations>:<salt>$<StoredKey>:<ServerKey>
// form). Holding the verifier does not let anyone log in.
func NewPassword() (password, verifier string, err error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("generating a password: %w", err)
	}
	password = base64.RawURLEncoding.EncodeToString(raw)
	verifier, err = scramVerifier(password)
	return password, verifier, err
}

// scramVerifier is password's SCRAM-SHA-256 verifier with a fresh salt.
func scramVerifier(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generating a salt: %w", err)
	}
	salted, err := pbkdf2.Key(sha256.New, password, salt, scramIterations, sha256.Size)
	if err != nil {
		return "", fmt.Errorf("deriving the verifier: %w", err)
	}
	mac := func(key []byte, msg string) []byte {
		h := hmac.New(sha256.New, key)
		_, _ = h.Write([]byte(msg))
		return h.Sum(nil)
	}
	stored := sha256.Sum256(mac(salted, "Client Key"))
	server := mac(salted, "Server Key")
	enc := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", scramIterations, enc(salt), enc(stored[:]), enc(server)), nil
}
