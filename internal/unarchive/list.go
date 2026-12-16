package unarchive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"strings"
)

// FormatTar is an uncompressed tar. List reads one; Open does not, so a tar is
// listed and not extracted.
const FormatTar Format = "tar"

// The bounds of a listing (#3092).
const (
	// DefaultListMembers is how many members a listing names.
	DefaultListMembers = 200
	// DefaultListBytes is how many decompressed bytes a tar.gz listing reads
	// before it stops: a tar names its members between their contents, so
	// counting them means reading through what they hold.
	DefaultListBytes = 32 << 20
	// maxListedName is the most of one member's name a listing carries. A tar
	// name in an extended header can be a megabyte, and the listing is read
	// into an answer.
	maxListedName = 1024
)

// ListLimits bound one listing. Zero is the default for each.
type ListLimits struct {
	Members      int
	Decompressed int64
}

// Listing is the members an archive holds: their names and sizes, the first
// up to a bound, and how many there are in all.
type Listing struct {
	Format Format
	// Members is the first members, in archive order, directories left out.
	Members []ListedMember
	// Total is how many members the archive holds, or, when StoppedEarly, how
	// many were counted before the listing stopped.
	Total int
	// StoppedEarly is set when the listing stopped before the archive's end:
	// at the decompressed bound, or at a part it could not read.
	StoppedEarly bool
}

// ListedMember is one member: its name as the archive records it and its size
// uncompressed.
type ListedMember struct {
	Name string
	Size int64
}

// List reads the members of a zip, a tar or a gzipped tar held whole in body,
// as its first bytes say it is. ok is false for anything else. A zip is read
// from its central directory, so nothing is decompressed; a tar.gz is read
// only up to the decompressed bound.
func List(body []byte, lim ListLimits) (listing Listing, ok bool) {
	if lim.Members <= 0 {
		lim.Members = DefaultListMembers
	}
	if lim.Decompressed <= 0 {
		lim.Decompressed = DefaultListBytes
	}
	switch {
	case isZip(body):
		return listZip(body, lim)
	case isTar(body):
		l := listTar(bytes.NewReader(body), lim)
		l.Format = FormatTar
		return l, true
	case bytes.HasPrefix(body, gzipMagic):
		return listTarGz(body, lim)
	}
	return Listing{}, false
}

func listZip(body []byte, lim ListLimits) (Listing, bool) {
	zr, err := zip.NewReader(bytes.NewReader(body), int64(len(body)))
	if err != nil {
		return Listing{}, false
	}
	l := Listing{Format: FormatZip, Members: []ListedMember{}}
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		l.add(ListedMember{Name: f.Name, Size: clampInt64(f.UncompressedSize64)}, lim)
	}
	return l, true
}

// listTarGz lists a gzip that holds a tar. A gzip of one file is not an
// archive of members, and ok is false for it.
func listTarGz(body []byte, lim ListLimits) (Listing, bool) {
	gz, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return Listing{}, false
	}
	bounded := &boundedReader{r: gz, left: lim.Decompressed}
	head := make([]byte, tarHeaderLen)
	n, _ := io.ReadFull(bounded, head)
	if !isTar(head[:n]) {
		return Listing{}, false
	}
	l := listTar(io.MultiReader(bytes.NewReader(head[:n]), bounded), lim)
	l.Format = FormatTarGz
	l.StoppedEarly = l.StoppedEarly || bounded.hit
	return l, true
}

// listTar counts a tar's members up to its end, or to the first part it
// cannot read.
func listTar(r io.Reader, lim ListLimits) Listing {
	l := Listing{Members: []ListedMember{}}
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return l
		}
		if err != nil {
			l.StoppedEarly = true
			return l
		}
		if hdr.Typeflag == tar.TypeDir {
			continue
		}
		l.add(ListedMember{Name: hdr.Name, Size: hdr.Size}, lim)
	}
}

// add counts a member, and names it while the listing has room.
func (l *Listing) add(m ListedMember, lim ListLimits) {
	l.Total++
	if len(l.Members) < lim.Members {
		if len(m.Name) > maxListedName {
			m.Name = strings.ToValidUTF8(m.Name[:maxListedName], "") + "..."
		}
		l.Members = append(l.Members, m)
	}
}

// isTar reports whether head opens with a POSIX tar header.
func isTar(head []byte) bool {
	return len(head) >= tarMagicAt+len(tarMagic) && bytes.Equal(head[tarMagicAt:tarMagicAt+len(tarMagic)], tarMagic)
}

// boundedReader reads at most left bytes, and records that the bound, not the
// stream, ended the read.
type boundedReader struct {
	r    io.Reader
	left int64
	hit  bool
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.left <= 0 {
		b.hit = true
		return 0, io.ErrUnexpectedEOF
	}
	if int64(len(p)) > b.left {
		p = p[:b.left]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	return n, err //nolint:wrapcheck // the decompressor's own error ends the listing
}

// IsGzip reports whether body opens with a gzip header: a file Open reads.
func IsGzip(body []byte) bool { return bytes.HasPrefix(body, gzipMagic) }
