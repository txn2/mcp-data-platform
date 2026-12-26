package filescan

import (
	"bytes"
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
)

// storedFile is data as a stored file, read in the parts a scan asks for.
func storedFile(data []byte) File {
	f := held(data)
	f.Name = "cad-export.zip"
	return f
}

func TestScanFile_SendsTheWholeFileInParts(t *testing.T) {
	want := bytes.Repeat([]byte("0123456789abcdef"), int(2*partBytes/16)+1)
	copy(want[len(want)-40:], filescantest.Marker)
	var got atomic.Pointer[[]byte]
	s := New(nil, Config{Address: filescantest.Start(t, func(data []byte) string {
		got.Store(&data)
		return filescantest.Detecting(data)
	})})
	f := storedFile(want)
	var asked []int64
	read := f.Part
	f.Part = func(ctx context.Context, offset, length int64) ([]byte, error) {
		asked = append(asked, length)
		return read(ctx, offset, length)
	}
	if res := s.ScanFile(t.Context(), SourceScript, f); res != (Result{Verdict: VerdictInfected, Signature: "Test.File"}) {
		t.Fatalf("ScanFile = %+v", res)
	}
	if !bytes.Equal(*got.Load(), want) {
		t.Errorf("the scanner was sent %d bytes of %d", len(*got.Load()), len(want))
	}
	if len(asked) != 3 || asked[0] != partBytes || asked[2] != 16 {
		t.Errorf("read in parts of %v, want no part over %d", asked, partBytes)
	}
}

// A file that could not be read whole, or is no longer the one that was read,
// is an error, whatever the scanner would have said of it, and the scanner is
// never told it had the whole file.
func TestScanFile_NeverCleanByAccident(t *testing.T) {
	big := make([]byte, partBytes+10)
	changed := func(context.Context) error { return ErrChanged }
	for name, tc := range map[string]struct {
		edit func(*File)
		want string
		sent bool
	}{
		"a part cut short": {func(f *File) {
			f.Part = func(_ context.Context, offset, length int64) ([]byte, error) {
				if offset > 0 {
					return big[:length-1], nil
				}
				return big[:length], nil
			}
		}, msgChanged, false},
		"a part too long": {func(f *File) {
			f.Part = func(_ context.Context, _, length int64) ([]byte, error) { return make([]byte, length+1), nil }
		}, msgChanged, false},
		"storage that fails": {func(f *File) {
			f.Part = func(context.Context, int64, int64) ([]byte, error) { return nil, errors.New("storage down") }
		}, msgUnreadable, false},
		"an object replaced": {func(f *File) {
			f.Part = func(context.Context, int64, int64) ([]byte, error) { return nil, ErrChanged }
		}, msgChanged, false},
		"replaced after the last part": {func(f *File) { f.Unchanged = changed }, msgChanged, true},
		"a record that cannot be read": {func(f *File) {
			f.Unchanged = func(context.Context) error { return errors.New("database down") }
		}, msgUnreadable, true},
	} {
		t.Run(name, func(t *testing.T) {
			var whole atomic.Bool
			s := New(nil, Config{Address: filescantest.Start(t, func([]byte) string { whole.Store(true); return filescantest.Clean })})
			f := storedFile(big)
			tc.edit(&f)
			res := s.ScanFile(t.Context(), SourceScript, f)
			if res != (Result{Verdict: VerdictError, Message: tc.want}) {
				t.Errorf("ScanFile = %+v, want the error %q", res, tc.want)
			}
			if whole.Load() != tc.sent {
				t.Errorf("the scanner was told it had the whole file: %v", whole.Load())
			}
		})
	}
	t.Run("a scanner that hangs up", func(t *testing.T) {
		s := New(nil, Config{Address: filescantest.Start(t, filescantest.Says(""))})
		if res := s.ScanFile(t.Context(), SourceScript, storedFile(big)); res.Verdict != VerdictError {
			t.Errorf("ScanFile = %+v", res)
		}
	})
	t.Run("a file that did not change", func(t *testing.T) {
		s := New(nil, Config{Address: filescantest.Start(t, filescantest.Says(filescantest.Clean))})
		f := storedFile(big)
		f.Unchanged = func(context.Context) error { return nil }
		if res := s.ScanFile(t.Context(), SourceScript, f); res != (Result{Verdict: VerdictClean}) {
			t.Errorf("ScanFile = %+v", res)
		}
	})
}

// A file over the limit is refused by its size, before any of it is read, and
// the answer names both sizes and where the limit is set.
func TestScanFile_OverTheLimit(t *testing.T) {
	s := New(nil, Config{Address: filescantest.Down(t), MaxBytes: 500 << 20})
	f := File{Name: "cad-export.zip", Size: 812 << 20, Part: func(context.Context, int64, int64) ([]byte, error) {
		t.Error("the file was read")
		return nil, nil
	}}
	res := s.ScanFile(t.Context(), SourceScript, f)
	want := "cad-export.zip is 812 MiB and this deployment scans files up to 500 MiB (Admin > Settings > Virus scanner)"
	if res != (Result{Verdict: VerdictError, Message: want, TooLarge: true}) {
		t.Errorf("ScanFile = %+v", res)
	}
	for _, tc := range []struct {
		n     int64
		round func(float64) float64
		want  string
	}{
		{50<<20 + 1, math.Ceil, "50.1 MiB"}, {50 << 20, math.Floor, "50 MiB"}, {26_000_000, math.Floor, "24.7 MiB"}, {1000, math.Floor, "1000 bytes"},
	} {
		if got := megabytes(tc.n, tc.round); got != tc.want {
			t.Errorf("megabytes(%d) = %q, want %q", tc.n, got, tc.want)
		}
	}
}

func TestScanFile_WithoutAScanner(t *testing.T) {
	var none *Scanner
	for name, s := range map[string]*Scanner{"nil": none, "no address": New(nil, Config{})} {
		if res := s.ScanFile(t.Context(), SourceScript, storedFile(nil)); res != (Result{Verdict: VerdictError, Message: msgNotSet}) {
			t.Errorf("%s: %+v", name, res)
		}
	}
	s := New(nil, Config{})
	s.store = &memStore{err: errors.New("down")}
	if res := s.ScanFile(t.Context(), SourceScript, storedFile(nil)); res.Message != msgSettings {
		t.Errorf("the settings cannot be read: %+v", res)
	}
}

// Ten files asked for at once are scanned a few at a time: the rest wait, and
// one whose caller's time runs out first is an error and is never read.
func TestScanFile_BoundsTheScansUnderWay(t *testing.T) {
	var (
		mu          sync.Mutex
		under, most int
	)
	release := make(chan struct{})
	started := make(chan struct{}, 10)
	s := New(nil, Config{Address: filescantest.Start(t, filescantest.Says(filescantest.Clean))})
	f := storedFile([]byte("x"))
	f.Unchanged = func(context.Context) error {
		mu.Lock()
		under++
		most = max(most, under)
		mu.Unlock()
		started <- struct{}{}
		<-release
		mu.Lock()
		under--
		mu.Unlock()
		return nil
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			if res := s.ScanFile(t.Context(), SourceScript, f); res.Verdict != VerdictClean {
				t.Errorf("ScanFile = %+v", res)
			}
		})
	}
	for range maxStoredScans {
		<-started
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	late := storedFile([]byte("x"))
	late.Part = func(context.Context, int64, int64) ([]byte, error) {
		t.Error("a file was read out of turn")
		return nil, nil
	}
	if res := s.ScanFile(ctx, SourceScript, late); res != (Result{Verdict: VerdictError, Message: msgBusy}) {
		t.Errorf("a run out of time: %+v", res)
	}
	close(release)
	wg.Wait()
	if most != maxStoredScans {
		t.Errorf("%d scans were under way at once, want %d", most, maxStoredScans)
	}
}

// The largest limit that can be set is 2 GiB, and one past it is refused.
func TestConfig_LargestFile(t *testing.T) {
	if err := (Config{MaxBytes: 2 << 30}).Validate(); err != nil {
		t.Error(err)
	}
	if err := (Config{MaxBytes: 2<<30 + 1}).Validate(); err == nil || !strings.Contains(err.Error(), "2147483648") {
		t.Errorf("Validate = %v", err)
	}
	if got := (Config{}).withDefaults(); got.MaxBytes != 25<<20 || got.Timeout != 15*time.Second {
		t.Errorf("defaults = %+v", got)
	}
}
