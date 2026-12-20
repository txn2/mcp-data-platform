package filescan

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strings"
	"time"
)

// clamd's commands in their NUL-terminated form, whose answers end in a NUL.
const (
	cmdInstream = "zINSTREAM\x00"
	cmdPing     = "zPING\x00"
	answerPong  = "PONG"
)

// What an INSTREAM answer is made of.
const (
	answerPrefix = "stream:"
	answerClean  = "OK"
	answerFound  = " FOUND"
	answerLimit  = "size limit exceeded"
)

const (
	// chunkBytes is how much of a file one INSTREAM chunk carries.
	chunkBytes = 64 << 10
	// maxAnswer bounds what is read of an answer: clamd's are a line.
	maxAnswer = 4 << 10
)

// Failures of one exchange with clamd.
var (
	errOverLimit = errors.New("the scanner's own size limit is lower than the file")
	errAnswer    = errors.New("the scanner did not answer with a verdict")
)

// instream sends f to the clamd at addr and returns the signature it
// matched, empty for a clean file. Every other end is an error: a connection
// that closes early, an answer that is not exactly a verdict, and a verdict on
// a file that was not sent whole.
func instream(ctx context.Context, addr string, f File) (string, error) {
	answer, err := exchange(ctx, addr, func(conn net.Conn) error { return sendStream(ctx, conn, f) })
	if strings.Contains(answer, answerLimit) {
		// clamd answers and closes as soon as the limit is passed, so the
		// rest of the file usually fails to send as well.
		return "", errOverLimit
	}
	if err != nil {
		return "", err
	}
	return readVerdict(answer)
}

// readVerdict is the signature an answer names, empty for "stream: OK".
func readVerdict(answer string) (string, error) {
	rest, ok := strings.CutPrefix(answer, answerPrefix)
	if !ok {
		return "", errAnswer
	}
	rest = strings.TrimSpace(rest)
	if rest == answerClean {
		return "", nil
	}
	name, found := strings.CutSuffix(rest, answerFound)
	if !found || strings.TrimSpace(name) == "" {
		return "", errAnswer
	}
	return cleanSignature(name), nil
}

// ping asks the clamd at addr whether it is there.
func ping(ctx context.Context, addr string) error {
	answer, err := exchange(ctx, addr, func(conn net.Conn) error {
		_, err := io.WriteString(conn, cmdPing)
		return err //nolint:wrapcheck // exchange names the step
	})
	if err != nil {
		return err
	}
	if answer != answerPong {
		return errors.New("what answers there is not clamd")
	}
	return nil
}

// exchange opens one connection, sends a command and reads its answer, all
// before ctx ends. The answer is returned beside a send that failed, because
// clamd may say why it stopped reading.
func exchange(ctx context.Context, addr string, send func(net.Conn) error) (string, error) {
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("connecting: %w", err)
	}
	defer func() { _ = conn.Close() }()
	// Ending ctx ends a read or a write in progress.
	stop := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Unix(1, 0)) })
	defer stop()
	sendErr := send(conn)
	answer, readErr := bufio.NewReader(io.LimitReader(conn, maxAnswer)).ReadString(0)
	answer = strings.TrimRight(answer, "\x00")
	switch {
	case sendErr != nil:
		return answer, fmt.Errorf("sending: %w", sendErr)
	case readErr != nil:
		return answer, fmt.Errorf("reading the answer: %w", readErr)
	}
	return answer, nil
}

// sendStream writes f as an INSTREAM body: chunks that each carry their
// length, ended by one of length zero. That end is sent only after every byte
// of the file, so a file that could not be read whole gets no verdict; the
// connection is closed on it, since a clamd still waiting for the rest has
// nothing to say.
func sendStream(ctx context.Context, conn net.Conn, f File) error {
	if _, err := io.WriteString(conn, cmdInstream); err != nil {
		return err //nolint:wrapcheck // exchange names the step
	}
	for offset := int64(0); offset < f.Size; offset += partBytes {
		part, err := f.part(ctx, offset)
		if err != nil {
			_ = conn.Close()
			return err
		}
		for chunk := range slices.Chunk(part, chunkBytes) {
			if err := sendChunk(conn, chunk); err != nil {
				return err
			}
		}
	}
	return sendChunk(conn, nil)
}

// sendChunk writes one length-prefixed chunk.
func sendChunk(conn net.Conn, chunk []byte) error {
	size := min(len(chunk), chunkBytes)
	if err := binary.Write(conn, binary.BigEndian, uint32(size)); err != nil {
		return err //nolint:wrapcheck // exchange names the step
	}
	_, err := conn.Write(chunk[:size])
	return err //nolint:wrapcheck // exchange names the step
}

// maxSignature bounds a signature name; ClamAV's are well under it.
const maxSignature = 128

// cleanSignature is a signature name as it may be stored, logged and shown:
// bounded, and only the characters ClamAV writes names in.
func cleanSignature(name string) string {
	name = strings.TrimSpace(name)
	if len(name) > maxSignature {
		name = name[:maxSignature]
	}
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', strings.ContainsRune("._-:/()+", r):
			return r
		}
		return '_'
	}, name)
}
