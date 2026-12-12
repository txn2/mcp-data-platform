package blobserve

import (
	"mime"
	"testing"
)

// TestFilenameParams_RFC6266 holds the Content-Disposition filename to
// RFC 6266 (#3026): an ASCII name is quoted as it is, keeping its case, and
// a name with anything else carries a filename* that a client decodes back to
// the name, with only printable ASCII in the quoted fallback.
func TestFilenameParams_RFC6266(t *testing.T) {
	tests := []struct {
		name, give, wantHeader, wantDecoded string
	}{
		{"ascii keeps its case", "SKILL.md", `attachment; filename="SKILL.md"`, "SKILL.md"},
		{"makefile", "Makefile", `attachment; filename="Makefile"`, "Makefile"},
		{
			"non-ascii gets filename*", "Résumé;x.pdf",
			`attachment; filename="R_sum_;x.pdf"; filename*=UTF-8''R%C3%A9sum%C3%A9%3Bx.pdf`, "Résumé;x.pdf",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := disposition("application/octet-stream", Options{Name: tc.give, ForceAttachment: true})
			if got != tc.wantHeader {
				t.Fatalf("header = %q, want %q", got, tc.wantHeader)
			}
			_, params, err := mime.ParseMediaType(got)
			if err != nil {
				t.Fatalf("a client cannot parse %q: %v", got, err)
			}
			if params["filename"] != tc.wantDecoded {
				t.Errorf("decoded filename = %q, want %q", params["filename"], tc.wantDecoded)
			}
		})
	}
}

// TestExtValue_EncodesEveryNonAttrChar checks no byte that would end the
// parameter survives unencoded.
func TestExtValue_EncodesEveryNonAttrChar(t *testing.T) {
	if got := extValue(`a b"';=\é`); got != "a%20b%22%27%3B%3D%5C%C3%A9" {
		t.Errorf("extValue = %q", got)
	}
}
