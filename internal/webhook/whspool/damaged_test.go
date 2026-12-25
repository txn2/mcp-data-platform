package whspool

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// overwrite puts data in a file of the spool, as a fault of the disk would.
func overwrite(t *testing.T, path string, data []byte) {
	t.Helper()
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(dir.WriteFile(filepath.Base(path), data, 0o600), dir.Close()); err != nil {
		t.Fatal(err)
	}
}

// contentOf is what a file holds.
func contentOf(t *testing.T, path string) []byte {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// A cut part is written in the spool's directory alone: a link that leads out
// of it is not followed, and the damaged part stays in its file.
func TestADamagedPartIsNotWrittenThroughALink(t *testing.T) {
	dir, outside := t.TempDir(), filepath.Join(t.TempDir(), "other")
	s := openSpool(t, dir)
	_, err := s.Append("orders", rec("1", t0))
	if err := errors.Join(err, s.Close(), os.WriteFile(outside, []byte("mine"), 0o600)); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "orders", "*"+fileExt))
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	data = append(data, "half a record"...)
	overwrite(t, files[0], data)
	if err := os.Symlink(outside, strings.TrimSuffix(files[0], fileExt)+restExt); err != nil {
		t.Fatal(err)
	}
	_ = openSpool(t, dir).Close()
	if got := contentOf(t, outside); string(got) != "mine" {
		t.Errorf("a file outside the spool now holds %q", got)
	}
	if left, _ := os.ReadFile(files[0]); !bytes.Equal(left, data) {
		t.Errorf("%d bytes of %d are left", len(left), len(data))
	}
}
