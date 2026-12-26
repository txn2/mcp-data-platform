package foldermove

import (
	"fmt"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// Readers is who can open the files of a library's folder, with the people the
// sites serving it reach.
func Readers(claims resource.Claims, lib resource.ScopeFilter, sites Sites) string {
	return libraryReaders(claims, lib) + siteReaders(sites)
}

func libraryReaders(claims resource.Claims, lib resource.ScopeFilter) string {
	switch lib.Scope {
	case resource.ScopeGlobal:
		return "everyone signed in, except people of an external persona"
	case resource.ScopePersona:
		return "everyone in the " + lib.ScopeID + " persona, and administrators"
	case resource.ScopeProject:
		return "everyone on the project's team, and administrators"
	default:
		if lib.ScopeID != "" && lib.ScopeID == claims.Sub {
			return "only you, and administrators"
		}
		return "only the person whose library it is, and administrators"
	}
}

func siteReaders(sites Sites) string {
	if !sites.any() {
		return ""
	}
	return ", and everyone who can open " + siteList(sites)
}

// siteList is "the site docs", "the sites docs and shop", or a count of the
// ones that cannot be named.
func siteList(sites Sites) string {
	parts := []string{}
	switch n := len(sites.Names); {
	case n == 1:
		parts = append(parts, "the site "+sites.Names[0])
	case n > 1:
		parts = append(parts, "the sites "+strings.Join(sites.Names, ", "))
	}
	switch {
	case sites.Others == 1:
		parts = append(parts, "1 site you do not have access to")
	case sites.Others > 1:
		parts = append(parts, fmt.Sprintf("%d sites you do not have access to", sites.Others))
	}
	return strings.Join(parts, " and ")
}

// ConflictWords is why a plan with a name taken cannot be carried out.
func ConflictWords(p *Answer) string {
	first := p.Conflicts[0]
	name := "a file you do not have access to"
	if first.Name != "" {
		name = fmt.Sprintf("%q", first.Name)
	}
	more := ""
	if p.ConflictCount > 1 {
		more = fmt.Sprintf(", and %d more names are taken", p.ConflictCount-1)
	}
	return fmt.Sprintf("%s already answers at %s%s; nothing was moved. Move or rename what is there, or move the folder to another path",
		name, first.URI, more)
}

// SiteWords is why a plan of a folder a site serves is not carried out yet.
func SiteWords(p *Answer) string {
	return fmt.Sprintf("files of this folder are served by %s, and stop being served when it moves: a site names the library and "+
		"path of a folder, and that is not changed. Nothing was moved. To move it anyway, send the same move with confirm %q", siteList(p.Sites), p.Confirm)
}
