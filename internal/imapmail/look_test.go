package imapmail

import (
	"context"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func checked(id, server string) []byte {
	head := []string{}
	if server != "" {
		head = append(head, "Authentication-Results: "+server+"; dmarc=pass header.from=vendor.example")
	}
	return crlf(append(head,
		"Authentication-Results: forged.example; dmarc=pass header.from=vendor.example",
		"From: Dana <dana@vendor.example>", "Message-ID: <"+id+"@vendor.example>", "", "text")...)
}

// TestLook: the folders come with their messages, INBOX first, and the
// receiving server's name is the one on top of the newest messages (#3492).
func TestLook(t *testing.T) {
	srv := startServer(t, checked("1", "mx.example.com 1"), checked("2", "mx.example.com"), checked("3", "mx.example.com"))
	require.NoError(t, srv.user.Create("INBOX", nil))
	require.NoError(t, srv.user.Create("archive", nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, srv.account("app-password"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()

	folders, more, err := s.Folders()
	require.NoError(t, err)
	assert.False(t, more)
	assert.Equal(t, []Folder{{Name: "INBOX"}, {Name: "archive"}, {Name: "Platform", Messages: 3}}, folders)

	_, _, err = s.Examine("Platform")
	require.NoError(t, err)
	got, err := s.ServerName()
	require.NoError(t, err)
	assert.Equal(t, NameSeen{Name: "mx.example.com", In: 3, Of: 3}, got)

	_, _, err = s.Examine("INBOX")
	require.NoError(t, err)
	none, err := s.ServerName()
	require.NoError(t, err)
	assert.Equal(t, NameSeen{}, none, "an empty folder says nothing")
}

func TestArrivals(t *testing.T) {
	srv := startServer(t)
	day := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	for i, at := range []time.Time{day.Add(time.Hour), day.Add(-48 * time.Hour), day} {
		_, err := srv.user.Append("Platform", literal(checked(string(rune('a'+i)), "")), &imap.AppendOptions{Time: at})
		require.NoError(t, err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	s, err := Open(ctx, srv.account("app-password"))
	require.NoError(t, err)
	defer func() { _ = s.Close() }()
	_, _, err = s.Examine("Platform")
	require.NoError(t, err)
	got, err := s.Arrivals([]uint32{1, 2, 3})
	require.NoError(t, err)
	uids := make([]uint32, 0, len(got))
	for _, a := range got {
		uids = append(uids, a.UID)
	}
	assert.Equal(t, []uint32{2, 3, 1}, uids, "the oldest first, whatever order the folder holds them in")
}

func TestFirstName(t *testing.T) {
	assert.Equal(t, "mx.example.com", firstName(" MX.example.com 1; spf=pass"))
	assert.Empty(t, firstName("; spf=pass"))
	assert.Empty(t, firstName("m\x01x; spf=pass"))
}
