package resourcewrite

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/txn2/mcp-data-platform/pkg/contenttype"
	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// maxExtensionTypes bounds the map an extract takes; a delivery holds a
// handful of kinds of file.
const maxExtensionTypes = 50

// ExtensionTypes checks the type an extract was asked to file members under
// by extension (#3025) and returns it keyed by lowercased extension, each
// type spelled as the platform spells it. Every key is an extension with its
// dot, and every type is one a create may store and agrees with its
// extension: a type the extension names, or one the extension table would
// give the same extension. An extension the table does not know takes any
// passive type, never an active one, so an active type is filed only under
// the extension that names it.
func ExtensionTypes(in map[string]string) (map[string]string, error) {
	if len(in) == 0 {
		return map[string]string{}, nil
	}
	if len(in) > maxExtensionTypes {
		return nil, fmt.Errorf("content_types_by_extension names %d extensions; at most %d: %w",
			len(in), maxExtensionTypes, ErrExtractRefused)
	}
	out := make(map[string]string, len(in))
	for _, ext := range sortedKeys(in) {
		key, ct, err := extensionType(ext, in[ext])
		if err != nil {
			return nil, fmt.Errorf("content_types_by_extension %q: %w: %w", ext, err, ErrExtractRefused)
		}
		out[key] = ct
	}
	return out, nil
}

// extensionType is one entry of the map, checked.
func extensionType(ext, declared string) (key, ct string, err error) {
	key = strings.ToLower(strings.TrimSpace(ext))
	if len(key) < 2 || key[0] != '.' || strings.ContainsAny(key[1:], "./\\ ") {
		return "", "", errors.New("the key is an extension with its dot, for example .svg")
	}
	ct = contenttype.Normalize(declared)
	if ct == "" {
		return "", "", fmt.Errorf("the type %q is not a media type", declared)
	}
	if err := resource.ValidateMIMEType(ct); err != nil {
		return "", "", err //nolint:wrapcheck // the type rule's own sentence
	}
	if why := disagreement(key, ct); why != "" {
		return "", "", errors.New(why)
	}
	return key, ct, nil
}

// disagreement is why ct may not be filed under extension key, or "". The
// type's own extension agrees, which is how an active type is reached: the
// name-to-type table leaves every active type out, so .svg is named for
// image/svg+xml only through it. A type the extension names, or one the
// table gives the same extension, agrees. An extension the table does not
// know takes a passive type.
func disagreement(key, ct string) string {
	named := contenttype.TypeForFilename("member" + key)
	switch {
	case contenttype.Extension(ct) == key, named == ct,
		named != "" && contenttype.Extension(named) == contenttype.Extension(ct):
		return ""
	case named != "":
		return fmt.Sprintf("%s files are %s, not %s", key, named, ct)
	case contenttype.IsActive(ct) || contenttype.IsScriptableDocument(ct):
		return fmt.Sprintf("%s is a type a browser runs, and %s files are not named for it", ct, key)
	}
	return ""
}

// sortedKeys is the map's keys in order, so a refusal names the same entry
// every time.
func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
