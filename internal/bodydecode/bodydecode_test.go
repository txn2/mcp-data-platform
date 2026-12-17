package bodydecode

import (
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func TestIsXML(t *testing.T) {
	for _, mt := range []string{"text/xml", "application/xml", "application/soap+xml", "application/atom+xml"} {
		if !IsXML(mt) {
			t.Errorf("%s is XML", mt)
		}
	}
	for _, mt := range []string{"", "application/json", "text/plain", "text/html", "application/xml-dtd"} {
		if IsXML(mt) {
			t.Errorf("%s is not XML", mt)
		}
	}
}

func TestMediaType(t *testing.T) {
	for in, want := range map[string]string{"Text/XML; charset=utf-8": "text/xml", "": "", "not a media type at all ;;;": ""} {
		if got := MediaType(in); got != want {
			t.Errorf("MediaType(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestJSON(t *testing.T) {
	v, ok, note := JSON([]byte(`{"a":1}`), true)
	if m, isMap := v.(map[string]any); !ok || note != "" || !isMap || m["a"] != float64(1) {
		t.Errorf("JSON = %v %v %q", v, ok, note)
	}
	if v, ok, note := JSON([]byte(`<a/>`), false); ok || note != "" || v != "<a/>" {
		t.Errorf("auto fallback = %v %v %q; want the text and no note", v, ok, note)
	}
	if _, _, note := JSON([]byte(`<a/>`), true); !strings.Contains(note, "Could not read the response as JSON") {
		t.Errorf("asked fallback note = %q", note)
	}
}

func TestXML(t *testing.T) {
	if _, root, note := XML([]byte(`<a>1</a>`)); root == nil || note != "" {
		t.Errorf("XML root %v note %q", root, note)
	}
	if v, root, note := XML([]byte(`{`)); root != nil || v != "{" || !strings.HasSuffix(note, "The body is returned as text instead.") {
		t.Errorf("not XML = %v %v %q", v, root, note)
	}
	deep := strings.Repeat("<a>", 5000) + strings.Repeat("</a>", 5000)
	if _, _, note := XML([]byte(deep)); !strings.Contains(note, "api_export") {
		t.Errorf("a document past the limits = %q; want the export steer", note)
	}
}

func TestSuccessContentTypes(t *testing.T) {
	resp := func(types ...string) *openapi3.ResponseRef {
		r := openapi3.NewResponse().WithDescription("ok")
		r.Content = openapi3.Content{}
		for _, mt := range types {
			r.Content[mt] = openapi3.NewMediaType()
		}
		return &openapi3.ResponseRef{Value: r}
	}
	rs := openapi3.NewResponses()
	rs.Set("200", resp("application/xml"))
	rs.Set("404", resp("text/html"))
	rs.Set("default", resp("application/problem+json"))
	rs.Set("2XX", resp("application/json"))
	rs.Set("201", &openapi3.ResponseRef{})
	if got := strings.Join(SuccessContentTypes(rs), ","); got != "application/json,application/xml" {
		t.Errorf("success types = %s", got)
	}
	onlyDefault := openapi3.NewResponses()
	onlyDefault.Delete("default")
	onlyDefault.Set("default", resp("text/xml"))
	if got := strings.Join(SuccessContentTypes(onlyDefault), ","); got != "text/xml" {
		t.Errorf("default fallback = %s", got)
	}
}
