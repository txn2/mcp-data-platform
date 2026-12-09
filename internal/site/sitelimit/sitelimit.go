// Package sitelimit bounds the site requests a replica works on at once, in
// all and for any one site (#2965): sites cannot take the platform's share of
// the process, and one site cannot take the others'.
package sitelimit

import "sync"

// Limiter counts requests being worked on.
type Limiter struct {
	total, each int

	mu    sync.Mutex
	inUse int
	by    map[string]int
}

// New takes at most total requests at once, and each for any one site.
func New(total, each int) *Limiter {
	return &Limiter{total: total, each: each, by: map[string]int{}}
}

// Take admits a request for a site, false when it is over a limit. One
// admitted is given back with Done.
func (l *Limiter) Take(site string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.inUse >= l.total || l.by[site] >= l.each {
		return false
	}
	l.inUse++
	l.by[site]++
	return true
}

// Done gives back a request Take admitted.
func (l *Limiter) Done(site string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.inUse--
	l.by[site]--
	if l.by[site] <= 0 {
		delete(l.by, site)
	}
}
