package notifysend

import (
	"bufio"
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/notification/notifyrender"
	"github.com/txn2/mcp-data-platform/internal/notification/notifysend/mailfail"
	"github.com/txn2/mcp-data-platform/pkg/notification/smtp"
)

// answeringServer is a mail server that answers each command by its prefix,
// and 250 to any other.
func answeringServer(t *testing.T, answers map[string]string) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { _ = ln.Close() })
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = conn.Close() }()
		_, _ = conn.Write([]byte("220 test ready\r\n"))
		in := bufio.NewScanner(conn)
		for in.Scan() {
			reply := "250 OK"
			for prefix, answer := range answers {
				if strings.HasPrefix(in.Text(), prefix) {
					reply = answer
				}
			}
			_, _ = conn.Write([]byte(reply + "\r\n"))
		}
	}()
	addr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)
	return addr.Port
}

// A person reads what kind of failure it was, and never what the server said,
// which the log keeps (#3504).
func TestSend_FailureKinds(t *testing.T) {
	closed := answeringServerClosed(t)
	signIn := smtp.Settings{Username: "mailer", Password: "secret"}
	for name, tc := range map[string]struct {
		answers  map[string]string
		settings smtp.Settings
		port     int
		want     mailfail.Kind
		said     string
	}{
		"nothing listens":     {port: closed, want: mailfail.Unreachable, said: "refused"},
		"sign-in refused":     {answers: map[string]string{"EHLO": "250-test\r\n250 AUTH CRAM-MD5", "AUTH": "535 5.7.8 Authentication failed"}, settings: signIn, want: mailfail.SignIn, said: "535"},
		"sign-in not offered": {settings: signIn, want: mailfail.SignIn, said: "AUTH"},
		"sender refused":      {answers: map[string]string{"MAIL FROM": "553 5.7.1 Sender address rejected"}, want: mailfail.Sender, said: "553"},
		"recipient refused":   {answers: map[string]string{"RCPT TO": "550 5.1.1 No such person"}, want: mailfail.Recipient, said: "550"},
		"no protection":       {settings: smtp.Settings{TLSMode: smtp.TLSModeStartTLS}, want: mailfail.Encryption, said: "STARTTLS"},
		"no TLS at the start": {settings: smtp.Settings{TLSMode: smtp.TLSModeImplicit}, want: mailfail.Encryption, said: "handshake"},
		"message refused":     {answers: map[string]string{"DATA": "554 5.6.0 refused"}, want: mailfail.Other, said: "554"},
	} {
		t.Run(name, func(t *testing.T) {
			s := tc.settings
			s.Host, s.From, s.Port = "127.0.0.1", "platform@example.com", tc.port
			if s.TLSMode == "" {
				s.TLSMode = smtp.TLSModeNone
			}
			if s.Port == 0 {
				s.Port = answeringServer(t, tc.answers)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 700*time.Millisecond)
			defer cancel()
			err := NewSMTPSender().Send(ctx, s, notifyrender.Email{To: "ana@example.com", Subject: "s", Text: "t", HTML: "<p>t</p>"})
			require.Error(t, err)
			var failed *mailfail.Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, tc.want, failed.Kind, mailfail.Raw(err))
			assert.Equal(t, "sending email to ana@example.com: "+tc.want.Sentence(), err.Error())
			assert.Equal(t, tc.want, mailfail.Of(err.Error()), "the kind is read back from the text that was kept")
			assert.Contains(t, mailfail.Raw(err), tc.said)
			assert.Contains(t, LogText(err), tc.said)
		})
	}
	assert.Equal(t, mailfail.Other, mailfail.Of("dial tcp: connection refused"), "a failure kept by an earlier version")
	slow := mailfail.Wrap(&net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded})
	assert.Equal(t, mailfail.TooLong, mailfail.Of(slow.Error()), "a server that says nothing")
	assert.NoError(t, mailfail.Wrap(nil))
	assert.Equal(t, "", mailfail.Raw(nil))
	assert.Equal(t, "plain", mailfail.Raw(assertError("plain")))
}

type assertError string

func (e assertError) Error() string { return string(e) }

func answeringServerClosed(t *testing.T) int {
	t.Helper()
	ln, err := (&net.ListenConfig{}).Listen(context.Background(), "tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr, ok := ln.Addr().(*net.TCPAddr)
	require.True(t, ok)
	require.NoError(t, ln.Close())
	return addr.Port
}
