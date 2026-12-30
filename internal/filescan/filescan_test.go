package filescan

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/txn2/mcp-data-platform/internal/adminchange"
	"github.com/txn2/mcp-data-platform/internal/filescan/filescantest"
	"github.com/txn2/mcp-data-platform/internal/platform/settingsjson"
)

func scanWith(t *testing.T, addr string, data []byte) Result {
	t.Helper()
	return New(nil, Config{Address: addr}).Scan(t.Context(), SourceScript, data)
}

func TestScan_SendsTheWholeFile(t *testing.T) {
	want := bytes.Repeat([]byte("0123456789abcdef"), 3*chunkBytes/16+5)
	var got atomic.Pointer[[]byte]
	addr := filescantest.Start(t, func(data []byte) string { got.Store(&data); return "stream: OK\x00" })
	if res := scanWith(t, addr, want); res != (Result{Verdict: VerdictClean}) {
		t.Fatalf("Scan = %+v", res)
	}
	if !bytes.Equal(*got.Load(), want) {
		t.Errorf("the scanner was sent %d bytes of %d", len(*got.Load()), len(want))
	}
}

// Only "stream: OK" is clean. Everything else a scanner can say, or not say,
// is infected or an error.
func TestScan_OnlyAVerdictIsClean(t *testing.T) {
	for name, tc := range map[string]struct {
		answer, verdict, signature string
	}{
		"infected":               {"stream: Eicar-Test-Signature FOUND\x00", VerdictInfected, "Eicar-Test-Signature"},
		"a signature to clean":   {"stream: Bad\n<script>\x1b[31m FOUND\x00", VerdictInfected, "Bad__script___31m"},
		"a long signature":       {"stream: " + strings.Repeat("A", 900) + " FOUND\x00", VerdictInfected, strings.Repeat("A", maxSignature)},
		"found with no name":     {"stream:  FOUND\x00", VerdictError, ""},
		"hung up":                {"", VerdictError, ""},
		"cut off":                {"stream: OK", VerdictError, ""},
		"an error":               {"INSTREAM: Can't allocate memory ERROR\x00", VerdictError, ""},
		"the size limit":         {"INSTREAM size limit exceeded. ERROR\x00", VerdictError, ""},
		"not clamd":              {"HTTP/1.1 200 OK\x00", VerdictError, ""},
		"OK and more":            {"stream: OK maybe\x00", VerdictError, ""},
		"OK without the stream":  {"OK\x00", VerdictError, ""},
		"an answer with no end":  {strings.Repeat("stream: OK ", 2000), VerdictError, ""},
		"a name ending in error": {"stream: lstat() failed ERROR\x00", VerdictError, ""},
	} {
		t.Run(name, func(t *testing.T) {
			res := scanWith(t, filescantest.Start(t, filescantest.Says(tc.answer)), []byte("file"))
			if res.Verdict != tc.verdict || res.Signature != tc.signature {
				t.Errorf("Scan = %+v, want %s %q", res, tc.verdict, tc.signature)
			}
			if (res.Message == "") != (tc.verdict != VerdictError) {
				t.Errorf("message %q with verdict %s", res.Message, res.Verdict)
			}
		})
	}
}

func TestScan_Errors(t *testing.T) {
	t.Run("no scanner set", func(t *testing.T) {
		if res := scanWith(t, "", []byte("x")); res.Verdict != VerdictError || res.Message != msgNotSet {
			t.Errorf("Scan = %+v", res)
		}
		var none *Scanner
		if res := none.Scan(t.Context(), SourceScript, nil); res.Verdict != VerdictError || res.Message != msgNotSet {
			t.Errorf("a nil scanner: %+v", res)
		}
	})
	t.Run("down", func(t *testing.T) {
		res := scanWith(t, filescantest.Down(t), []byte("x"))
		if res.Verdict != VerdictError || res.Message != msgUnreachable {
			t.Errorf("Scan = %+v", res)
		}
	})
	t.Run("over max_bytes is never sent", func(t *testing.T) {
		var asked atomic.Bool
		addr := filescantest.Start(t, func([]byte) string { asked.Store(true); return "stream: OK\x00" })
		res := New(nil, Config{Address: addr, MaxBytes: 4}).Scan(t.Context(), SourceScript, []byte("12345"))
		if res.Verdict != VerdictError || !res.TooLarge || asked.Load() {
			t.Errorf("Scan = %+v, asked %v", res, asked.Load())
		}
	})
	t.Run("silent past the timeout", func(t *testing.T) {
		block := make(chan struct{})
		t.Cleanup(func() { close(block) })
		addr := filescantest.Start(t, func([]byte) string { <-block; return "" })
		res, err := ask(t.Context(), Config{Address: addr, Timeout: 20 * time.Millisecond, MaxBytes: 10}, held([]byte("x")))
		if res.Verdict != VerdictError || res.Message != msgTimeout || err == nil {
			t.Errorf("ask = %+v, %v", res, err)
		}
	})
	t.Run("the settings cannot be read", func(t *testing.T) {
		s := &Scanner{store: &memStore{err: errors.New("down")}, config: Config{Address: filescantest.Start(t, filescantest.Says("stream: OK\x00"))}}
		if res := s.Scan(t.Context(), SourceScript, nil); res.Verdict != VerdictError || res.Message != msgSettings {
			t.Errorf("Scan = %+v", res)
		}
		if err := s.Admit(t.Context(), SourceForm, nil); err == nil {
			t.Error("a file was admitted with the settings unread")
		}
		if err := s.AdmitUnread(t.Context(), Unreadable); err == nil {
			t.Error("an oversize file was admitted with the settings unread")
		}
	})
}

// A scan that failed to send reads as the limit only when clamd said so, and
// is never clean, whatever else was answered.
func TestExchange_AFailedSendIsAnError(t *testing.T) {
	addr := filescantest.Start(t, filescantest.Says("stream: OK\x00"))
	answer, err := exchange(t.Context(), addr, func(c net.Conn) error {
		if err := sendStream(t.Context(), c, held([]byte("x"))); err != nil {
			return err
		}
		return errors.New("broken pipe")
	})
	if err == nil || answer != "stream: OK" {
		t.Errorf("exchange = %q, %v", answer, err)
	}
}

func TestAdmit(t *testing.T) {
	clean, bad := filescantest.Start(t, filescantest.Says("stream: OK\x00")), filescantest.Start(t, filescantest.Says("stream: X.Y FOUND\x00"))
	for name, tc := range map[string]struct {
		addr, want string
		retry      bool
	}{
		"clean":          {clean, "", false},
		"no scanner set": {"", "", false},
		"infected":       {bad, "the file is infected: X.Y", false},
		"down":           {filescantest.Down(t), "the file was not scanned: " + msgUnreachable, true},
	} {
		t.Run(name, func(t *testing.T) {
			err := New(nil, Config{Address: tc.addr}).Admit(t.Context(), SourceForm, []byte("x"))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("Admit = %v", err)
				}
				return
			}
			refusal, ok := errors.AsType[*RefusedError](err)
			if !ok || refusal.Error() != tc.want || refusal.Retry() != tc.retry {
				t.Errorf("Admit = %v", err)
			}
		})
		t.Run(name+", a stored file", func(t *testing.T) {
			stored := File{Name: "x", Size: 1, Part: func(context.Context, int64, int64) ([]byte, error) { return []byte("x"), nil }}
			err := New(nil, Config{Address: tc.addr}).AdmitFile(t.Context(), SourceDiscussion, stored)
			if got := fmt.Sprint(err); tc.want == "" && err != nil || tc.want != "" && got != tc.want {
				t.Errorf("AdmitFile = %v", err)
			}
		})
	}
	if err := New(nil, Config{}).AdmitUnread(t.Context(), Oversize); err != nil {
		t.Errorf("no scanner, oversize: %v", err)
	}
	refusal, ok := errors.AsType[*RefusedError](New(nil, Config{Address: clean}).AdmitUnread(t.Context(), Oversize))
	if !ok || refusal.Retry() {
		t.Errorf("oversize: %v", refusal)
	}
}

// No log line of a scan carries the file's bytes.
func TestScan_LogsNoContent(t *testing.T) {
	var out bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&out, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })
	secret := []byte("the-file-says-this")
	scanWith(t, filescantest.Start(t, filescantest.Says("stream: X FOUND\x00")), secret)
	scanWith(t, filescantest.Start(t, func(b []byte) string { return string(b) + "\x00" }), secret)
	scanWith(t, filescantest.Down(t), secret)
	if strings.Contains(out.String(), string(secret)) {
		t.Errorf("a log line carries the file: %s", out.String())
	}
	if n := strings.Count(out.String(), "file scan:"); n != 3 {
		t.Errorf("%d log lines for 3 scans that were not clean: %s", n, out.String())
	}
}

func TestConfig_Validate(t *testing.T) {
	for name, tc := range map[string]struct {
		cfg Config
		ok  bool
	}{
		"empty":            {Config{}, true},
		"an address":       {Config{Address: " clamd:3310 "}, true},
		"IPv6":             {Config{Address: "[::1]:3310"}, true},
		"no port":          {Config{Address: "clamd"}, false},
		"a URL":            {Config{Address: "tcp://clamd:3310"}, false},
		"no host":          {Config{Address: ":3310"}, false},
		"port zero":        {Config{Address: "clamd:0"}, false},
		"a service name":   {Config{Address: "clamd:http"}, false},
		"user info":        {Config{Address: "a@clamd:3310"}, false},
		"too long":         {Config{Address: strings.Repeat("a", 300) + ":3310"}, false},
		"a short timeout":  {Config{Timeout: time.Millisecond}, false},
		"a long timeout":   {Config{Timeout: time.Hour}, false},
		"a negative limit": {Config{MaxBytes: -1}, false},
		"a huge limit":     {Config{MaxBytes: 1 << 40}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if err := tc.cfg.Validate(); (err == nil) != tc.ok {
				t.Errorf("Validate = %v", err)
			}
		})
	}
}

// memStore is the settings section in memory.
type memStore struct {
	saved settingsjson.Stored[Settings]
	err   error
}

func (m *memStore) Get(context.Context) (settingsjson.Stored[Settings], error) {
	if m.err == nil && m.saved.UpdatedAt.IsZero() {
		return m.saved, settingsjson.ErrNotFound
	}
	return m.saved, m.err
}

func (m *memStore) Set(_ context.Context, v Settings, author string) error {
	if m.err != nil {
		return m.err
	}
	m.saved = settingsjson.Stored[Settings]{Value: v, UpdatedBy: author, UpdatedAt: time.Unix(1, 0)}
	return nil
}

// request sends one request to the settings routes of s.
func request(t *testing.T, s *Scanner, method, body string) (status int, out Response, raw string) {
	t.Helper()
	mux := http.NewServeMux()
	RegisterSettings(mux, func(h http.Handler) http.Handler { return h }, s, func(*http.Request) string { return "admin@example.com" }, adminchange.Trail{})
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), method, settingsPath, strings.NewReader(body)))
	raw = rec.Body.String()
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, out, raw
}

func TestSettingsRoutes(t *testing.T) {
	up, down := filescantest.Start(t, filescantest.Says("stream: OK\x00")), filescantest.Down(t)
	s := &Scanner{store: &memStore{}, config: Config{}.withDefaults()}

	if code, got, _ := request(t, s, http.MethodGet, ""); code != 200 || got.Status != StatusNotSet || got.MaxBytes != DefaultMaxBytes || got.TimeoutSeconds != 15 || got.UpdatedAt != nil {
		t.Fatalf("nothing set: %d %+v", code, got)
	}
	code, got, _ := request(t, s, http.MethodPut, `{"address":"`+up+`"}`)
	if code != 200 || got.Address != up || got.Status != StatusAnswering || got.UpdatedBy != "admin@example.com" || got.TimeoutSeconds != 15 {
		t.Fatalf("an answering scanner: %d %+v", code, got)
	}
	if res := s.Scan(t.Context(), SourceScript, nil); res.Verdict != VerdictClean {
		t.Errorf("a saved scanner was not used: %+v", res)
	}
	code, got, _ = request(t, s, http.MethodPut, `{"address":"`+down+`","timeout_seconds":2,"max_bytes":10}`)
	if code != 200 || got.Status != StatusUnreachable || got.StatusKind != FailRefused || got.StatusMessage != FailRefused.Sentence() || got.TimeoutSeconds != 2 || got.MaxBytes != 10 {
		t.Errorf("a scanner that is down: %d %+v", code, got)
	}
	for _, body := range []string{`[]`, `{"address":"nope"}`, `{"timeout_seconds":-1}`, `{"timeout_seconds":9223372036854775807}`, `{"max_bytes":-5}`} {
		if code, _, raw := request(t, s, http.MethodPut, body); code != http.StatusBadRequest {
			t.Errorf("PUT %s = %d %s", body, code, raw)
		}
	}
	if _, got, _ := request(t, s, http.MethodGet, ""); got.Address != down {
		t.Errorf("a refused save changed the settings: %+v", got)
	}

	s.store = &memStore{err: errors.New("pq: down")}
	for _, method := range []string{http.MethodGet, http.MethodPut} {
		if code, _, raw := request(t, s, method, `{}`); code != 500 || strings.Contains(raw, "pq:") {
			t.Errorf("%s with no database = %d %s", method, code, raw)
		}
	}
}

// Turned off, the address stays and nothing is sent to it; turned on again, it
// is used as before (#3524).
func TestSettingsRoutes_OffKeepsTheAddress(t *testing.T) {
	up := filescantest.Start(t, filescantest.Says("stream: Eicar FOUND\x00"))
	s := &Scanner{store: &memStore{}, config: Config{}.withDefaults()}
	code, got, _ := request(t, s, http.MethodPut, `{"address":"`+up+`","enabled":false}`)
	if code != 200 || got.Address != up || got.Status != StatusOff || got.Enabled == nil || *got.Enabled {
		t.Fatalf("turned off: %d %+v", code, got)
	}
	if err := s.Admit(t.Context(), SourceForm, []byte("x")); err != nil {
		t.Errorf("a file was refused while nothing scans: %v", err)
	}
	if _, got, _ = request(t, s, http.MethodPut, `{"address":"`+up+`","enabled":true}`); got.Status != StatusAnswering || !*got.Enabled {
		t.Errorf("turned on again: %+v", got)
	}
	if err := s.Admit(t.Context(), SourceForm, []byte("x")); err == nil {
		t.Error("an infected file was taken")
	}
}

func TestSettingsRoutes_TestSavesNothing(t *testing.T) {
	up, down := filescantest.Start(t, filescantest.Says("stream: OK\x00")), filescantest.Down(t)
	store := &memStore{}
	s := &Scanner{store: store, config: Config{}.withDefaults()}
	mux := http.NewServeMux()
	RegisterSettings(mux, func(h http.Handler) http.Handler { return h }, s, func(*http.Request) string { return "admin@example.com" }, adminchange.Trail{})
	test := func(body string) (int, TestResult) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, settingsPath+"/test", strings.NewReader(body)))
		var out TestResult
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, got := test(`{"address":"` + up + `"}`); code != 200 || !got.Answers || got.Reason != "" {
		t.Errorf("an answering scanner: %d %+v", code, got)
	}
	if code, got := test(`{"address":"` + down + `"}`); code != 200 || got.Answers || got.Reason == "" {
		t.Errorf("one that is down: %d %+v", code, got)
	}
	for _, body := range []string{`{}`, `{"address":"clamd"}`, `{"address":"clamd:3310","timeout_seconds":90}`, `[`} {
		if code, _ := test(body); code != http.StatusBadRequest {
			t.Errorf("%s = %d", body, code)
		}
	}
	if !store.saved.UpdatedAt.IsZero() {
		t.Error("a test saved the address")
	}
}

func TestRegisterSettings_MountsNothingWithNowhereToSave(t *testing.T) {
	if code, _, _ := request(t, New(nil, Config{}), http.MethodGet, ""); code != http.StatusNotFound {
		t.Errorf("GET = %d", code)
	}
	if New(new(sql.DB), Config{}).store == nil {
		t.Error("a scanner with a database saves nothing")
	}
}

func TestPing_NotClamd(t *testing.T) {
	ln, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_, _ = io.ReadFull(conn, make([]byte, len(cmdPing)))
		_, _ = io.WriteString(conn, "220 mail\x00")
		_ = conn.Close()
	}()
	if err := ping(t.Context(), ln.Addr().String()); failOf(err) != FailNotAScanner {
		t.Errorf("a server that is not clamd: %v", err)
	}
}

// The page is told a kind and a sentence, never the error (#3524).
func TestFailOf(t *testing.T) {
	for want, err := range map[FailKind]error{
		FailNoName:  fmt.Errorf("connecting: %w", &net.OpError{Op: "dial", Err: &net.DNSError{Err: "no such host", Name: "clamd", IsNotFound: true}}),
		FailRefused: fmt.Errorf("connecting: %w", &net.OpError{Op: "dial", Err: syscall.ECONNREFUSED}),
		FailTooLong: fmt.Errorf("reading the answer: %w", &net.OpError{Op: "read", Err: os.ErrDeadlineExceeded}),
		FailOther:   fmt.Errorf("reading the answer: %w", io.EOF),
	} {
		kind, says := unreachable(t.Context(), err)
		if kind != want || says == "" || strings.Contains(says, "answer:") {
			t.Errorf("%v: %s, %q", err, kind, says)
		}
	}
}

// failAfter takes n writes and refuses the rest, as a connection clamd closed.
type failAfter struct {
	net.Conn
	n int
}

func (w *failAfter) Write(p []byte) (int, error) {
	w.n--
	if w.n < 0 {
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

// A stream that breaks off anywhere is an error, whichever part was being
// sent: the command, a chunk's length, its bytes or the end.
func TestSendStream_ABrokenConnectionIsAnError(t *testing.T) {
	const writes = 4
	for n := range writes {
		if err := sendStream(t.Context(), &failAfter{n: n}, held([]byte("x"))); !errors.Is(err, io.ErrClosedPipe) {
			t.Errorf("broken after %d writes: %v", n, err)
		}
	}
	if err := sendStream(t.Context(), &failAfter{n: writes + 1}, held([]byte("x"))); err != nil {
		t.Errorf("an unbroken stream: %v", err)
	}
}
