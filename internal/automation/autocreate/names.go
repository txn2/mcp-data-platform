package autocreate

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"

	"github.com/txn2/mcp-data-platform/pkg/script"
)

const (
	// MaxDescription is the most characters a new automation's description has.
	MaxDescription = 2000

	maxCode = 100
)

// RefusedError is why a name or a request is not taken, in words for the person.
type RefusedError struct{ Msg string }

// Error implements error.
func (e *RefusedError) Error() string { return e.Msg }

// nameTaken is said while the name is typed, and when somebody took it since.
const nameTaken = "An automation with this name exists. Choose another name."

// Names answers whether a name is free.
type Names struct{ DB *sql.DB }

// Free is the name for code and links that owner's new automation called
// display gets, or a *RefusedError.
func (n Names) Free(ctx context.Context, owner, display string) (string, error) {
	display = strings.TrimSpace(display)
	if err := nameFits(display); err != nil {
		return "", err
	}
	code := CodeName(display)
	used, err := n.used(ctx, owner, display, code)
	if err != nil {
		return "", err
	}
	free := code
	for i := 2; slices.Contains(used, free); i++ {
		free = fmt.Sprintf("%s-%d", code, i)
	}
	return free, nil
}

// nameFits refuses a name that is empty, too long or only signs.
func nameFits(display string) error {
	switch {
	case display == "":
		return &RefusedError{"Type a name."}
	case utf8.RuneCountInString(display) > script.MaxDisplayNameLen:
		return &RefusedError{fmt.Sprintf("The name has more than %d characters.", script.MaxDisplayNameLen)}
	case !strings.ContainsFunc(display, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }):
		return &RefusedError{"Use at least one letter or number."}
	}
	return nil
}

// used is the names in code that owner's automations have and that begin with
// code. An automation called display already is a *RefusedError.
func (n Names) used(ctx context.Context, owner, display, code string) ([]string, error) {
	rows, err := n.DB.QueryContext(ctx, `SELECT name, lower(COALESCE(NULLIF(display_name, ''), name)) = lower($1)
		  FROM scripts
		 WHERE lower(COALESCE(NULLIF(display_name, ''), name)) = lower($1) OR (owner_email = $2 AND starts_with(name, $3))`, display, owner, code)
	if err != nil {
		return nil, fmt.Errorf("reading the names in use: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var used []string
	for rows.Next() {
		var name string
		var same bool
		if err := rows.Scan(&name, &same); err != nil {
			return nil, fmt.Errorf("reading a name in use: %w", err)
		}
		if same {
			return nil, &RefusedError{nameTaken}
		}
		used = append(used, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("reading the names in use: %w", err)
	}
	return used, nil
}

// CodeName is display as a name in code and links: lowercase letters, digits
// and hyphens, accents left out.
func CodeName(display string) string {
	plain, _, err := transform.String(transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn))), display)
	if err != nil {
		plain = display
	}
	var b strings.Builder
	for _, r := range strings.ToLower(plain) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			_, _ = b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			_ = b.WriteByte('-')
		}
		if b.Len() >= maxCode {
			break
		}
	}
	if code := strings.Trim(b.String(), "-"); code != "" {
		return code
	}
	return "automation"
}
