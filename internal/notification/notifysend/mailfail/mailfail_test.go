package mailfail

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/textproto"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	mail "github.com/wneessen/go-mail"
)

func TestKinds(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want Kind
	}{
		"sender refused":        {&mail.SendError{Reason: mail.ErrSMTPMailFrom}, Sender},
		"no sender":             {&mail.SendError{Reason: mail.ErrGetSender}, Sender},
		"recipient refused":     {&mail.SendError{Reason: mail.ErrSMTPRcptTo}, Recipient},
		"no recipient":          {&mail.SendError{Reason: mail.ErrGetRcpts}, Recipient},
		"message refused":       {&mail.SendError{Reason: mail.ErrSMTPData}, Other},
		"wrong password":        {fmt.Errorf("dial: %w", &textproto.Error{Code: 535, Msg: "5.7.8 no"}), SignIn},
		"sign-in not offered":   {errors.New("server does not support SMTP AUTH type"), SignIn},
		"another answer":        {&textproto.Error{Code: 421, Msg: "busy"}, Other},
		"no such host":          {&net.OpError{Op: "dial", Err: &net.DNSError{Name: "mail.example.com", IsNotFound: true}}, Unreachable},
		"nothing listens":       {&net.OpError{Op: "dial", Err: errors.New("connection refused")}, Unreachable},
		"broken while reading":  {&net.OpError{Op: "read", Err: errors.New("connection reset")}, Other},
		"too slow":              {fmt.Errorf("sending: %w", context.DeadlineExceeded), TooLong},
		"unknown authority":     {x509.UnknownAuthorityError{}, Encryption},
		"wrong name":            {&tls.CertificateVerificationError{Err: x509.HostnameError{Host: "mail.example.com", Certificate: &x509.Certificate{}}}, Encryption},
		"no protection offered": {errors.New("STARTTLS is not supported"), Encryption},
	} {
		t.Run(name, func(t *testing.T) {
			err := Wrap(c.err)
			var failed *Error
			require.ErrorAs(t, err, &failed)
			assert.Equal(t, c.want, failed.Kind)
			assert.Equal(t, c.want.Sentence(), err.Error())
			assert.ErrorIs(t, err, c.err)
		})
	}
	assert.NoError(t, Wrap(nil))
}

// What the server answered reaches the log and not a person.
func TestRawIsOnlyForTheLog(t *testing.T) {
	err := fmt.Errorf("sending to one person: %w", Wrap(&textproto.Error{Code: 535, Msg: "user mailer@example.com unknown"}))
	assert.NotContains(t, err.Error(), "mailer@example.com")
	assert.Contains(t, Raw(err), "sending to one person")
	assert.Contains(t, Raw(err), "mailer@example.com")
	assert.Equal(t, "queue is full", Raw(errors.New("queue is full")))
	assert.Empty(t, Raw(nil))
}

// A failure that was kept as text is read back as its kind.
func TestOfKeptText(t *testing.T) {
	seen := map[string]Kind{}
	for _, k := range []Kind{Unreachable, SignIn, Sender, Recipient, Encryption, TooLong, Other} {
		assert.Equal(t, k, Of("attempt 3: "+k.Sentence()))
		assert.NotContains(t, seen, k.Sentence(), "each kind has its own sentence")
		seen[k.Sentence()] = k
	}
	assert.Equal(t, Other, Of("dial tcp 192.0.2.1:25: refused"))
	assert.Equal(t, Other.Sentence(), Kind("of a later version").Sentence())
}
