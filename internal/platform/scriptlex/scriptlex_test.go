package scriptlex

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScan_EachCheck pins every check to the line it reports and its severity.
func TestScan_EachCheck(t *testing.T) {
	cases := map[string]struct {
		source   string
		message  string
		severity string
		line     int
	}{
		"import":       {"x = 1\nimport os\n", "`import` is not available", SeverityError, 2},
		"try":          {"try:\n    x = 1\n", "`try`/`except` does not exist", SeverityError, 1},
		"f-string":     {"s = \"\"\"\na\n\"\"\"\nx = f\"{s}\"\n", "f-strings are not supported", SeverityWarning, 4},
		"clock":        {"x = datetime.now()\n", "no clock", SeverityWarning, 1},
		"random":       {"x = random.choice([1])\n", "no randomness", SeverityWarning, 1},
		"filesystem":   {"x = open(p)\n", "no filesystem or network", SeverityWarning, 1},
		"aws key":      {"k = \"AKIAABCDEFGHIJKLMNOP\"\n", "AWS access key id", SeverityError, 1},
		"a credential": {"\npassword = \"hunter2222\"\n", "credential-shaped assignment", SeverityWarning, 2},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := Scan(tc.source)
			require.Len(t, got, 1, "%+v", got)
			assert.Contains(t, got[0].Message, tc.message)
			assert.Equal(t, tc.severity, got[0].Severity)
			assert.Equal(t, tc.line, got[0].Line)
			assert.NotEmpty(t, got[0].Hint)
		})
	}
}

// TestScan_ReadsCodeNotStrings is #1853 at the package's own boundary: the
// author-facing checks never fire on string contents or comments.
func TestScan_ReadsCodeNotStrings(t *testing.T) {
	assert.Empty(t, Scan("q = {\"f\": r[\"f\"]}\nsql = \"SELECT datetime FROM t\" # open(x)\n"))
}

func TestLineOf_PastTheEndIsTheLastLine(t *testing.T) {
	assert.Equal(t, 2, lineOf("a\nb", 99))
	assert.Equal(t, 1, lineOf("a\nb", 0))
}

// TestDialectHint corrects the messages the dialect's restrictions produce,
// an undefined name listing what is predeclared.
func TestDialectHint(t *testing.T) {
	hint, ok := DialectHint("syntax error: got import, want primary expression", nil)
	require.True(t, ok)
	require.Contains(t, hint, "There is no `import`")
	hint, ok = DialectHint("undefined: foo", []string{"platform", "run"})
	require.True(t, ok)
	require.Contains(t, hint, "Only `platform` and `run` are available")
	_, ok = DialectHint("something else", nil)
	require.False(t, ok)
	require.True(t, HasDialectHint("function f called recursively"))
	require.Equal(t, "`a`, `b`, and `c`", QuotedList([]string{"a", "b", "c"}))
	require.Empty(t, QuotedList(nil))
}

// TestScan_EveryForm is one source for each form a pattern takes: Scan looks
// for a piece of each match first, and must not miss one by it.
func TestScan_EveryForm(t *testing.T) {
	for _, source := range []string{
		"from os import path\n", "except:\n", "finally:\n", "x = f'a'\n", "x = time.time()\n", "x = date.today()\n", "x = now()\n",
		"__import__(m)\n", "os.remove(p)\n", "requests.get(u)\n",
		"k = \"-----BEGIN RSA PRIVATE KEY-----\"\n", "k = \"xoxb-1234567890-abc\"\n", "u = \"HTTPS://me:hunter2@example.com\"\n",
		"k = \"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0In0.c2lnbmF0dXJlMTIz\"\n",
		"k = \"ghp_" + strings.Repeat("a", 20) + "\"\n", "k = \"gho_" + strings.Repeat("a", 20) + "\"\n", "k = \"ghu_" + strings.Repeat("a", 20) + "\"\n",
		"k = \"ghs_" + strings.Repeat("a", 20) + "\"\n", "k = \"ghr_" + strings.Repeat("a", 20) + "\"\n",
		"PASSWORD = \"hunter2222\"\n", "passwd = \"hunter2222\"\n", "Secret = \"hunter2222\"\n", "API_KEY = \"hunter2222\"\n", "access_token = \"hunter2222\"\n",
	} {
		assert.NotEmpty(t, Scan(source), source)
	}
}
