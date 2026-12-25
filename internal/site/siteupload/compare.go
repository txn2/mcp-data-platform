package siteupload

import (
	"context"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/internal/site"
	"github.com/txn2/mcp-data-platform/internal/site/siteconfig"
	"github.com/txn2/mcp-data-platform/internal/site/sitesvc"
)

const (
	// listed is how many files of each kind a comparison names.
	listed    = 200
	indexFile = "index.html"
)

var digest = regexp.MustCompile(`^[0-9a-f]{64}$`)

// File is a file somebody chose.
type File struct {
	Path string `json:"path" example:"img/logo.svg"`
	// SHA256 is the digest of its content, in hex.
	SHA256 string `json:"sha256" example:"2c26b46b68ffc68ff99b453c1d30413413422d706483bfa0f98a5e886266e7ae"`
	Size   int64  `json:"size" example:"3120"`
}

// Paths are some files by name.
type Paths struct {
	Total int      `json:"total" example:"3"`
	First []string `json:"first"`
}

func (p *Paths) add(name string) {
	p.Total++
	if len(p.First) < listed {
		p.First = append(p.First, name)
	}
}

// Problem is a file that no release can have.
type Problem struct {
	Path   string `json:"path" example:"video/tour.mp4"`
	Reason string `json:"reason" example:"It has 91 MB. A file can have at most 64 MB."`
}

// Compared is what a release made of the chosen files would change.
type Compared struct {
	// Release is the one dev has now, 0 for none.
	Release int   `json:"release" example:"19"`
	Files   int   `json:"files" example:"48"`
	Bytes   int64 `json:"bytes" example:"1843200"`
	New     Paths `json:"new"`
	Changed Paths `json:"changed"`
	Same    int   `json:"same" example:"41"`
	// Missing are files of the current release that are not among the chosen
	// ones: the new release would not have them.
	Missing Paths `json:"missing"`
	// HasStart is whether there is a start page.
	HasStart bool `json:"has_start"`
	// Problems say why the files cannot be published, the first 200 of
	// ProblemsTotal. None is sent then.
	Problems      []Problem `json:"problems"`
	ProblemsTotal int       `json:"problems_total" example:"0"`
	// Send are the digests of the files to send. The others are here already.
	Send []string `json:"send"`
}

func (c *Compared) refuse(name, reason string) {
	c.ProblemsTotal++
	if len(c.Problems) < listed {
		c.Problems = append(c.Problems, Problem{Path: name, Reason: reason})
	}
}

// TooMany says that no release can have this many files, "" when one can. It
// is asked before anything is done for each file.
func (s *Service) TooMany(files []File) string {
	most := s.Sites.Limits().MaxFiles
	if len(files) <= most {
		return ""
	}
	return fmt.Sprintf("There are %d files. A release can have at most %d.", len(files), most)
}

func compared(release int) *Compared {
	return &Compared{
		Release: release, Problems: []Problem{}, Send: []string{},
		New: Paths{First: []string{}}, Changed: Paths{First: []string{}}, Missing: Paths{First: []string{}},
	}
}

// Compare says what the chosen files would change in dev. Its files are read
// by the people who publish there only.
func (s *Service) Compare(ctx context.Context, actor sitesvc.Actor, ref string, files []File) (*Compared, error) {
	st, env, err := s.Sites.PublishTarget(ctx, actor, ref, site.EnvDev)
	if err != nil {
		return nil, err
	}
	if many := s.TooMany(files); many != "" {
		out := compared(env.Release)
		out.Files = len(files)
		out.refuse("", many)
		return out, nil
	}
	list, err := s.now(ctx, actor, st)
	if err != nil {
		return nil, err
	}
	here, err := s.here(ctx, st.ID)
	if err != nil {
		return nil, err
	}
	return s.compareWith(env, files, list, here), nil
}

// compareWith holds files against the release in env, whose files are list. here
// are the sizes of the files that arrived.
func (s *Service) compareWith(env *site.Environment, files []File, list []site.File, here map[string]int64) *Compared {
	now := make(map[string]site.File, len(list))
	for _, f := range list {
		now[f.Path] = f
		if f.StoredIn == "" {
			here[f.SHA256] = f.Size
		}
	}
	out := compared(env.Release)
	chosen := out.place(files, now, here, s.Sites.Limits())
	for name := range now {
		if !chosen[name] {
			out.Missing.add(name)
		}
	}
	for _, p := range []*Paths{&out.New, &out.Changed, &out.Missing} {
		slices.Sort(p.First)
	}
	out.Send = missing(files, here)
	return out
}

// missing are the digests of the files that are not here, each once.
func missing(files []File, here map[string]int64) []string {
	out, named := []string{}, map[string]bool{}
	for _, f := range files {
		if _, is := here[f.SHA256]; !is && !named[f.SHA256] && digest.MatchString(f.SHA256) {
			named[f.SHA256] = true
			out = append(out, f.SHA256)
		}
	}
	return out
}

// now are the files dev has.
func (s *Service) now(ctx context.Context, actor sitesvc.Actor, st *site.Site) ([]site.File, error) {
	if e := st.Environment(site.EnvDev); e == nil || e.Release == 0 {
		return nil, nil
	}
	w, err := s.Sites.Working(ctx, actor, site.Ref{Site: st.Name, Environment: site.EnvDev})
	if err != nil {
		return nil, err
	}
	return w.Files, nil
}

// place sorts the chosen files into what they are to the release, and names
// those that cannot be in one. A file that is here has the size it is stored
// with, whatever the list says.
func (c *Compared) place(files []File, now map[string]site.File, here map[string]int64, limits siteconfig.Config) map[string]bool {
	chosen := map[string]bool{}
	for _, f := range files {
		if size, is := here[f.SHA256]; is {
			f.Size = size
		}
		name, wrong := checked(f)
		if wrong == "" && f.Size > limits.MaxFileBytes {
			c.refuse(f.Path, fmt.Sprintf("It has %d MB. A file can have at most %d MB.", megabytes(f.Size), megabytes(limits.MaxFileBytes)))
		}
		if wrong != "" {
			c.refuse(f.Path, wrong)
			continue
		}
		chosen[name] = true
		c.Files++
		c.Bytes += f.Size
		c.HasStart = c.HasStart || strings.TrimSuffix(name, path.Ext(name))+".html" == indexFile
		was, had := now[name]
		c.count(name, had, was.SHA256 == f.SHA256)
	}
	if c.Bytes > limits.MaxReleaseBytes {
		c.refuse("", tooMuch(c.Bytes, limits.MaxReleaseBytes))
	}
	return chosen
}

// count adds a file to the new, the changed or the same ones.
func (c *Compared) count(name string, had, same bool) {
	switch {
	case !had:
		c.New.add(name)
	case !same:
		c.Changed.add(name)
	default:
		c.Same++
	}
}

// checked is the path a file has in a release, or why it cannot be in one.
func checked(f File) (name, wrong string) {
	name, err := sitesvc.CleanPath(f.Path)
	switch {
	case err != nil:
		return "", err.Error()
	case !digest.MatchString(f.SHA256):
		return "", "Its digest is not a SHA-256 in hex."
	case f.Size < 0:
		return "", "Its size is not a number of bytes."
	}
	return name, ""
}

func tooMuch(size, most int64) string {
	return fmt.Sprintf("The files have %d MB together. A release can have at most %d MB.", megabytes(size), megabytes(most))
}

// megabyteBits is a megabyte as a power of two.
const megabyteBits = 20

// megabytes is n bytes in megabytes, rounded up.
func megabytes(n int64) int64 { return (n + 1<<megabyteBits - 1) >> megabyteBits }

// whole refuses a set of files that cannot be published as it is.
func (c *Compared) whole(files int) error {
	switch {
	case files == 0:
		return &sitesvc.RefusedError{Msg: "No file was chosen."}
	case len(c.Problems) > 0 && c.Problems[0].Path == "":
		return &sitesvc.RefusedError{Msg: c.Problems[0].Reason}
	case len(c.Problems) > 0:
		return &sitesvc.RefusedError{Msg: c.Problems[0].Path + " cannot be published. " + c.Problems[0].Reason}
	case len(c.Send) > 0:
		return &sitesvc.RefusedError{Msg: fmt.Sprintf("%d files have not arrived. Send them, then publish again.", len(c.Send))}
	}
	return nil
}
