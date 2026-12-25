// Package siteshown says which files of a site are put into a page that is
// shown before it is published: those that are part of how it looks, and as
// many as there is room for.
package siteshown

import "strings"

const (
	// MaxFile is the largest file that is put into a page to show it.
	MaxFile = 1 << 20
	// Max is all of them together.
	Max = 8 << 20
)

// In reports whether a file of this type is part of how a page looks.
func In(contentType string) bool {
	return strings.HasPrefix(contentType, "text/css") || strings.HasPrefix(contentType, "image/") || strings.HasPrefix(contentType, "font/")
}

// Room answers, file by file, whether a page can show it: there is room for
// Max bytes in all.
func Room() func(contentType string, size int) bool {
	room := Max
	return func(contentType string, size int) bool {
		if size > min(room, MaxFile) || !In(contentType) {
			return false
		}
		room -= size
		return true
	}
}
