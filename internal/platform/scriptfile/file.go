// Package scriptfile is the stored file a script reads with
// platform.read_resource: its bytes, its text, their hash, and what the
// library says of it (#2616, #3225).
package scriptfile

import (
	"encoding/base64"
	"fmt"
	"path"
	"strings"
	"unicode/utf8"

	"go.starlark.net/starlark"
	"go.starlark.net/starlarkstruct"
	"go.starlark.net/syntax"
)

// The fields of a read that its text is made from.
const (
	fieldBytes       = "bytes"
	fieldText        = "text"
	fieldContentType = "content_type"
	fieldFilename    = "filename"
)

// byteOrderMark is the mark some programs write at the head of a UTF-8 file. It
// is no part of the text, and json.decode refuses it.
const byteOrderMark = "\ufeff"

// File is what platform.read_resource answers: the read's fields, and text,
// the content as a string. text is made when a script asks for it, so one that
// sends a file on reads the bytes of a file that is no text (#3225).
type File struct {
	fields starlark.StringDict
}

var (
	_ starlark.HasAttrs   = (*File)(nil)
	_ starlark.Comparable = (*File)(nil)
)

// Of is the file a resource read's answer describes: its content in base64,
// its address, its content type and its hash.
func Of(answer map[string]any) (*File, error) {
	encoded, _ := answer["content"].(string)
	body, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("the answer's content is not readable: %w", err)
	}
	uri, _ := answer["uri"].(string)
	contentType, _ := answer[fieldContentType].(string)
	sum, _ := answer["sha256"].(string)
	return &File{fields: starlark.StringDict{
		fieldBytes:       starlark.Bytes(body),
		"sha256":         starlark.String(sum),
		fieldContentType: starlark.String(contentType),
		"size":           starlark.MakeInt(len(body)),
		fieldFilename:    starlark.String(path.Base(uri)),
		"uri":            starlark.String(uri),
	}}, nil
}

// Held is the fields the file holds, for the run's memory meter. text is the
// bytes read as a string, and holds nothing of its own.
func (f *File) Held() starlark.StringDict { return f.fields }

// record is the fields as a struct, which prints and compares them.
func (f *File) record() *starlarkstruct.Struct {
	return starlarkstruct.FromStringDict(starlarkstruct.Default, f.fields)
}

// String is the file as a script prints it.
func (f *File) String() string { return f.record().String() }

// Type is the name of the file's type.
func (*File) Type() string { return "resource" }

// Freeze has nothing to freeze: no field can be changed.
func (*File) Freeze() {}

// Truth is always true: there is a file.
func (*File) Truth() starlark.Bool { return starlark.True }

// Hash refuses: a file is not a dict key, and its sha256 is.
func (f *File) Hash() (uint32, error) { return 0, fmt.Errorf("unhashable type: %s", f.Type()) }

// CompareSameType compares two files by their fields.
func (f *File) CompareSameType(op syntax.Token, y starlark.Value, depth int) (bool, error) {
	other, ok := y.(*File)
	if !ok || (op != syntax.EQL && op != syntax.NEQ) {
		return false, fmt.Errorf("comparing %s %s %s is not implemented", f.Type(), op, y.Type())
	}
	equal, err := starlark.EqualDepth(f.record(), other.record(), depth)
	if err != nil {
		return false, fmt.Errorf("comparing two files: %w", err)
	}
	return equal == (op == syntax.EQL), nil
}

// AttrNames is the fields and text, sorted.
func (f *File) AttrNames() []string {
	names := starlark.StringDict{fieldText: nil}
	for name := range f.fields {
		names[name] = nil
	}
	return names.Keys()
}

// Attr is one field, or the text. A name that is neither has no value, which
// the interpreter words.
func (f *File) Attr(name string) (starlark.Value, error) {
	if name == fieldText {
		return f.text()
	}
	return f.fields[name], nil
}

// text is the content as a string, without a leading byte order mark. A file
// that is not UTF-8 is refused by name: read as text it would lose bytes with
// nothing said.
func (f *File) text() (starlark.Value, error) {
	body, _ := f.fields[fieldBytes].(starlark.Bytes)
	if !utf8.ValidString(string(body)) {
		name, _ := starlark.AsString(f.fields[fieldFilename])
		contentType, _ := starlark.AsString(f.fields[fieldContentType])
		return nil, fmt.Errorf("the file %s (%s) is not UTF-8 text, so it has no .text: read its content as .bytes", name, contentType)
	}
	return starlark.String(strings.TrimPrefix(string(body), byteOrderMark)), nil
}
