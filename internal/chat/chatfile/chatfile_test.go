package chatfile

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/pkg/platform/fieldcrypt"
)

func TestName(t *testing.T) {
	long := strings.Repeat("é", 300)
	for given, want := range map[string]string{
		"plan.pdf": "plan.pdf", `C:\Users\dana\plan.pdf`: "plan.pdf", "../../etc/passwd": "passwd", "": "file",
		"a\r\nb:\"c\".txt": "a--b--c-.txt", "plan\x7f.txt": "plan-.txt", long + ".pdf": strings.Repeat("é", 196) + ".pdf",
		"a." + long: "a." + strings.Repeat("é", 198),
	} {
		assert.Equal(t, want, Name(given), "%q", given)
	}
	assert.Equal(t, "file", Name(" .. "))
}

func TestTypeOf(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	for name, c := range map[string]struct {
		file string
		data []byte
		want string
	}{
		"a picture whatever its name":   {"page.html", png, "image/png"},
		"no picture that only says so":  {"photo.png", []byte("<script>"), OctetStream},
		"by its name":                   {"plan.pdf", []byte("%PDF-1.7"), "application/pdf"},
		"nothing that is known":         {"plan.zzz", []byte("x"), OctetStream},
		"a drawing is not shown as one": {"logo.svg", []byte("<svg/>"), "image/svg+xml"},
	} {
		got := TypeOf(c.file, c.data)
		assert.Equal(t, c.want, got, name)
		assert.Equal(t, c.want == "image/png", IsPicture(got), name)
	}
}

func TestAStoredFileOpensWholeOrNotAtAll(t *testing.T) {
	key, err := fieldcrypt.NewFieldEncryptor([]byte(strings.Repeat("k", 32)))
	require.NoError(t, err)
	seal := fieldcrypt.NewRestFieldEncryptor(key)
	data := bytes.Repeat([]byte("the plan "), 300_000)
	stored, err := io.ReadAll(Seal(seal, "file 1", data))
	require.NoError(t, err)
	assert.NotContains(t, string(stored), "the plan")
	got, err := Open(seal, "file 1", stored, len(data))
	require.NoError(t, err)
	assert.True(t, bytes.Equal(data, got))

	lines := bytes.SplitAfter(bytes.TrimSuffix(stored, []byte("\n")), []byte("\n"))
	require.Len(t, lines, 3)
	moved := bytes.Join([][]byte{lines[1], lines[0], lines[2]}, nil)
	for name, c := range map[string]struct {
		binding string
		stored  []byte
		size    int
	}{
		"of another file": {"file 2", stored, len(data)}, "with pieces moved": {"file 1", moved, len(data)},
		"without its end": {"file 1", bytes.Join(lines[:2], nil), len(data)}, "twice": {"file 1", append(bytes.Clone(stored), stored...), len(data)},
		"of another size": {"file 1", stored, len(data) - 1}, "empty": {"file 1", nil, len(data)},
	} {
		got, err := Open(seal, c.binding, c.stored, c.size)
		require.Error(t, err, name)
		assert.Nil(t, got, name)
	}
	none, err := io.ReadAll(Seal(seal, "file 1", nil))
	require.NoError(t, err)
	assert.Empty(t, none)
}

type failing struct{ Sealer }

func (failing) SealBound(string, string) (string, error) { return "", errors.New("no key") }

func TestAFileThatCannotBeEncryptedIsNotStored(t *testing.T) {
	_, err := io.ReadAll(Seal(failing{}, "file 1", []byte("the plan")))
	assert.ErrorContains(t, err, "no key")
}
