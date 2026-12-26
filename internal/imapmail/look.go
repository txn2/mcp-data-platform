package imapmail

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/emersion/go-imap/v2"
)

// maxFolders bounds the folders of a mailbox that are listed, and with them
// the number of questions one listing asks the server.
const maxFolders = 200

// Folder is one folder of a mailbox and how many messages it holds.
type Folder struct {
	Name     string `json:"name"`
	Messages uint32 `json:"messages"`
}

// Folders lists the folders that can be opened, INBOX first and the rest by
// name, with their number of messages (#3492). more reports that the mailbox
// has more of them than are listed.
func (s *Session) Folders() (folders []Folder, more bool, err error) {
	names, err := s.folderNames()
	if err != nil {
		return nil, false, err
	}
	if len(names) > maxFolders {
		names, more = names[:maxFolders], true
	}
	folders = make([]Folder, 0, len(names))
	for _, name := range names {
		st, err := s.c.Status(name, &imap.StatusOptions{NumMessages: true}).Wait()
		if err != nil {
			var refused *imap.Error
			if errors.As(err, &refused) && !s.closed() {
				continue // one folder the server does not count
			}
			return nil, false, fmt.Errorf("imapmail: counting the messages of %s: %w", name, err)
		}
		f := Folder{Name: name}
		if st.NumMessages != nil {
			f.Messages = *st.NumMessages
		}
		folders = append(folders, f)
	}
	return folders, more, nil
}

// folderNames are the folders that can be opened, INBOX first.
func (s *Session) folderNames() ([]string, error) {
	list, err := s.c.List("", "*", nil).Collect()
	if err != nil {
		return nil, fmt.Errorf("imapmail: listing the folders: %w", err)
	}
	names := make([]string, 0, len(list))
	for _, l := range list {
		if !slices.Contains(l.Attrs, imap.MailboxAttrNoSelect) && !slices.Contains(l.Attrs, imap.MailboxAttrNonExistent) {
			names = append(names, l.Mailbox)
		}
	}
	rest := func(name string) int {
		if strings.EqualFold(name, inbox) {
			return 0
		}
		return 1
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(rest(a)-rest(b), strings.Compare(strings.ToLower(a), strings.ToLower(b)))
	})
	return names, nil
}

// inbox is the one folder name every server has.
const inbox = "INBOX"

// NameSeen is the name the receiving server signs its check of the sender
// with, read from the newest messages of the examined folder (#3492): the name
// on top of the most of them, how many carry it there, and how many were read.
type NameSeen struct {
	Name string `json:"name"`
	In   int    `json:"in"`
	Of   int    `json:"of"`
}

// newestRead is how many of a folder's newest messages ServerName reads.
const newestRead = 20

// ServerName reads the name from the messages that arrived last. The server
// that delivers a message writes its header above every other, so only the
// first header of a message counts: one further down came with the message.
func (s *Session) ServerName() (NameSeen, error) {
	uids, err := s.Search(Criteria{})
	if err != nil {
		return NameSeen{}, err
	}
	uids = uids[max(0, len(uids)-newestRead):]
	envs, _, err := s.Headers(uids)
	if err != nil {
		return NameSeen{}, err
	}
	seen := map[string]int{}
	out := NameSeen{Of: len(envs)}
	for _, env := range envs {
		h, err := ReadHeaders(env.Header)
		if err != nil || len(h.AuthResults) == 0 {
			continue
		}
		name := firstName(h.AuthResults[0])
		if name == "" {
			continue
		}
		seen[name]++
		if n := seen[name]; n > out.In || (n == out.In && name < out.Name) {
			out.Name, out.In = name, n
		}
	}
	return out, nil
}

// maxServerName is the longest name taken from a header, that of a host.
const maxServerName = 253

// firstName is the server's name in an Authentication-Results header: its
// first word, without the version that may follow it.
func firstName(header string) string {
	name, _, _ := strings.Cut(header, ";")
	words := strings.Fields(name)
	if len(words) == 0 || len(words[0]) > maxServerName {
		return ""
	}
	for _, r := range words[0] {
		if r <= ' ' || r > '~' {
			return ""
		}
	}
	return strings.ToLower(words[0])
}
