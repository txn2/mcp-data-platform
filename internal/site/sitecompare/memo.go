package sitecompare

import (
	"slices"
	"sync"
)

const (
	// memoSize is how many comparisons are held, so following a list to its
	// end reads the site's files once.
	memoSize = 4
	// memoPages is the most paths the comparisons held have together: as many
	// as the largest release has files unless an administrator raised it.
	memoPages = 20_000
)

// memo holds the last few comparisons, newest last.
type memo struct {
	mu   sync.Mutex
	held []held
}

type held struct {
	key  string
	what *classified
}

func (m *memo) get(key string) *classified {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.held, func(h held) bool { return h.key == key })
	if i < 0 {
		return nil
	}
	h := m.held[i]
	m.held = append(slices.Delete(m.held, i, i+1), h)
	return h.what
}

func (m *memo) put(key string, c *classified) {
	if len(c.pages) > memoPages {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.held, func(h held) bool { return h.key == key }) {
		return
	}
	m.held = append(m.held, held{key, c})
	for len(m.held) > memoSize || m.pages() > memoPages {
		m.held = slices.Delete(m.held, 0, 1)
	}
}

// pages is how many paths are held.
func (m *memo) pages() int {
	n := 0
	for _, h := range m.held {
		n += len(h.what.pages)
	}
	return n
}
