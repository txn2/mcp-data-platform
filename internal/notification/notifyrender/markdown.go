package notifyrender

import (
	"bytes"
	htmltemplate "html/template"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdown converts a channel document's body to HTML for its email.
//
// It is goldmark with the GFM table and strikethrough extensions and the
// default renderer. The default renderer does not emit raw HTML -- an HTML
// block or inline tag in the source is written as an omission comment -- and
// drops a link whose destination is a script URL, so a sender's markdown
// cannot put markup of its own into the message. html.WithUnsafe is never set
// here, and this is the one place a document body becomes HTML.
var markdown = goldmark.New(goldmark.WithExtensions(extension.Table, extension.Strikethrough),
	goldmark.WithParserOptions(parser.WithASTTransformers(util.Prioritized(pictureLinks{}, 100))))

// markdownHTML renders source to the HTML an email item shows. The result is
// typed template.HTML so the template writes it unescaped; it is safe to do so
// because the renderer above is the only thing that produces it.
func markdownHTML(source string) htmltemplate.HTML {
	if strings.TrimSpace(source) == "" {
		return ""
	}
	var buf bytes.Buffer
	if err := markdown.Convert([]byte(source), &buf); err != nil {
		// goldmark writes into a bytes.Buffer, which cannot fail. Were it to,
		// no HTML is returned and the template shows the item's Body,
		// escaped, in its place.
		return ""
	}
	return htmltemplate.HTML(buf.String()) // #nosec G203 -- goldmark's default renderer emits no raw HTML from the source
}

// firstParagraph returns a markdown body's first paragraph: what a digest or
// a bulletin shows of each document, with the link carrying the rest.
func firstParagraph(source string) string {
	head, _, _ := strings.Cut(strings.TrimSpace(source), "\n\n")
	return strings.TrimSpace(head)
}

// textOf is the text inside a node.
func textOf(node ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(node, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := n.(*ast.Text); ok && entering {
			_, _ = b.Write(t.Segment.Value(source))
			if t.SoftLineBreak() || t.HardLineBreak() {
				_ = b.WriteByte(' ')
			}
		}
		if s, ok := n.(*ast.String); ok && entering {
			_, _ = b.Write(s.Value)
		}
		if !entering && n.Type() == ast.TypeBlock {
			_ = b.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	return oneLine(b.String())
}

// plainMarkdown is what a paragraph of markdown says, on one line and without
// its marks.
func plainMarkdown(source string) string {
	src := []byte(source)
	return textOf(markdown.Parser().Parse(text.NewReader(src)), src)
}

// plainText keeps a name from being read as the markdown around it.
func plainText(s string) string { return markdownMarks.Replace(s) }

// markdownMarks escapes the characters markdown gives a meaning to.
var markdownMarks = strings.NewReplacer(`\`, `\\`, "`", "\\`", "*", `\*`, "[", `\[`, "]", `\]`,
	"<", `\<`, "!", `\!`, "~", `\~`, "|", `\|`)

// pictureLinks writes a picture of a document as a link to it. An email loads
// nothing from another host: it would tell that host who opened it and when.
type pictureLinks struct{}

// Transform puts a link in the place of each picture.
func (pictureLinks) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	var pictures []*ast.Image
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if img, ok := n.(*ast.Image); ok && entering {
			pictures = append(pictures, img)
		}
		return ast.WalkContinue, nil
	})
	for _, img := range pictures {
		parent := img.Parent()
		link := ast.NewLink()
		link.Destination = img.Destination
		link.AppendChild(link, ast.NewString([]byte("Picture: "+firstOf(textOf(img, reader.Source()), "open it"))))
		if parent.Kind() == ast.KindLink {
			parent.ReplaceChild(parent, img, link.FirstChild())
			continue
		}
		parent.ReplaceChild(parent, img, link)
	}
}
