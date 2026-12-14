// Package filescantest is the clamd a test scans files with (#3032): the
// INSTREAM and PING commands over a socket of the test's own, answering what
// the test says.
package filescantest

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
)

// The commands, as a client sends them.
const (
	ping     = "zPING\x00"
	instream = "zINSTREAM\x00"
)

// Clean and Infected are clamd's two verdicts on a file.
const (
	Clean    = "stream: OK\x00"
	Infected = "stream: Test.File FOUND\x00"
)

// Marker is what Detecting finds a file infected by.
const Marker = "INFECTED-TEST-FILE"

// Says answers every file the same way; "" hangs up.
func Says(s string) func([]byte) string { return func([]byte) string { return s } }

// Detecting finds a file that holds Marker infected, and any other clean.
func Detecting(data []byte) string {
	if strings.Contains(string(data), Marker) {
		return Infected
	}
	return Clean
}

// Start runs a clamd until the test ends and returns its address. answer is
// what it says of each file it is sent.
func Start(tb testing.TB, answer func(data []byte) string) string {
	tb.Helper()
	ln, err := (&net.ListenConfig{}).Listen(tb.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serve(conn, answer)
		}
	}()
	return ln.Addr().String()
}

// Down is an address nothing listens on.
func Down(tb testing.TB) string {
	tb.Helper()
	ln, err := (&net.ListenConfig{}).Listen(tb.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		tb.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

// serve answers one connection's one command.
func serve(conn net.Conn, answer func([]byte) string) {
	defer func() { _ = conn.Close() }()
	cmd := make([]byte, len(ping))
	if _, err := io.ReadFull(conn, cmd); err != nil {
		return
	}
	if string(cmd) == ping {
		_, _ = io.WriteString(conn, "PONG\x00")
		return
	}
	if _, err := io.CopyN(io.Discard, conn, int64(len(instream)-len(ping))); err != nil {
		return
	}
	if data, err := readStream(conn); err == nil {
		_, _ = io.WriteString(conn, answer(data))
	}
}

// readStream reads an INSTREAM body: chunks with their length before them,
// ended by one of length zero.
func readStream(r io.Reader) ([]byte, error) {
	var data bytes.Buffer
	for {
		var n uint32
		if err := binary.Read(r, binary.BigEndian, &n); err != nil {
			return nil, err //nolint:wrapcheck // a test's connection
		}
		if n == 0 {
			return data.Bytes(), nil
		}
		if _, err := io.CopyN(&data, r, int64(n)); err != nil {
			return nil, err //nolint:wrapcheck // a test's connection
		}
	}
}
