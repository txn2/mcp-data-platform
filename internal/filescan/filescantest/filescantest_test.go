package filescantest

import (
	"io"
	"net"
	"testing"
)

// ask sends raw to the clamd at addr and returns what it answers.
func ask(t *testing.T, addr, raw string) string {
	t.Helper()
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	if _, err := io.WriteString(conn, raw); err != nil {
		t.Fatal(err)
	}
	if tcp, ok := conn.(*net.TCPConn); ok {
		_ = tcp.CloseWrite()
	}
	answer, _ := io.ReadAll(conn)
	return string(answer)
}

func TestStart(t *testing.T) {
	addr := Start(t, Detecting)
	for name, tc := range map[string]struct{ raw, want string }{
		"a ping":          {ping, "PONG\x00"},
		"a clean file":    {instream + "\x00\x00\x00\x02ok\x00\x00\x00\x00", Clean},
		"an infected one": {instream + "\x00\x00\x00\x12" + Marker + "\x00\x00\x00\x00", Infected},
		"cut off":         {instream + "\x00\x00\x00\x09ok", ""},
		"no length":       {instream + "\x00", ""},
		"no command":      {"z", ""},
		"half a command":  {"zINSTR", ""},
	} {
		if got := ask(t, addr, tc.raw); got != tc.want {
			t.Errorf("%s answered %q, want %q", name, got, tc.want)
		}
	}
	if conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", Down(t)); err == nil {
		_ = conn.Close()
		t.Error("something answers at Down")
	}
}
