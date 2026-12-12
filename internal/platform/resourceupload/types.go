package resourceupload

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// linkTypes is the list of types a link is issued for (#3025), each spelled
// as the platform spells it, once, in the order given; empty for a link
// issued for one content_type. A list and a single type together are
// refused, since the one would say nothing the other did not.
func linkTypes(in IssueRequest) ([]string, error) {
	if len(in.ContentTypes) == 0 {
		return nil, nil
	}
	if strings.TrimSpace(in.ContentType) != "" {
		return nil, errors.New("pass content_type for one type or content_types for several, not both")
	}
	if len(in.ContentTypes) > maxContentTypes {
		return nil, fmt.Errorf("content_types lists %d types; a link takes at most %d", len(in.ContentTypes), maxContentTypes)
	}
	out := make([]string, 0, len(in.ContentTypes))
	for _, t := range in.ContentTypes {
		norm := contenttype.Normalize(t)
		if norm == "" {
			return nil, fmt.Errorf("content_types: %q is not a media type", t)
		}
		if err := resource.ValidateMIMEType(norm); err != nil {
			return nil, err //nolint:wrapcheck // the type rule's own sentence
		}
		if !slices.Contains(out, norm) {
			out = append(out, norm)
		}
	}
	return out, nil
}

// linkFileType is the type one PUT's file is filed under, and the type it
// was declared as. A link issued for one type files every PUT under it,
// detected against the file's name and bytes as before. A link issued for a
// list files it under the type the PUT states in Content-Type, or, when it
// states none or a generic one, the type its name and bytes are; and refuses
// a type not on the list, before and after detection, so the holder of the
// link chooses only among the types its issuer listed.
func linkFileType(l *link, sent string, prefix []byte) (mimeType, declared string, err error) {
	if len(l.ContentTypes) == 0 {
		return contenttype.DetectFile(l.ContentType, l.Filename, prefix), l.ContentType, nil
	}
	stated := contenttype.Normalize(sent)
	if stated != "" && !contenttype.IsGeneric(stated) && !slices.Contains(l.ContentTypes, stated) {
		return "", "", notListed(l, stated)
	}
	if contenttype.IsGeneric(stated) {
		stated = ""
	}
	mimeType = contenttype.DetectFile(stated, l.Filename, prefix)
	if !slices.Contains(l.ContentTypes, mimeType) {
		return "", "", notListed(l, mimeType)
	}
	return mimeType, stated, nil
}

// notListed is the refusal of a type the link does not take.
func notListed(l *link, ct string) error {
	return fmt.Errorf("this link takes %s, and %s is %s: send the file with one of those types in Content-Type: %w",
		strings.Join(l.ContentTypes, ", "), l.Filename, ct, ErrTypeNotListed)
}
