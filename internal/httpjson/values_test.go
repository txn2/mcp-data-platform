package httpjson

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestValues(t *testing.T) {
	tests := []struct {
		name string
		url  string
		key  string
		want []string
	}{
		{"absent", "/x", "sources", nil},
		{"single", "/x?sources=catalog", "sources", []string{"catalog"}},
		{"comma-separated", "/x?sources=catalog,memory", "sources", []string{"catalog", "memory"}},
		{"repeated", "/x?sources=catalog&sources=memory", "sources", []string{"catalog", "memory"}},
		{"a reference's own commas kept", "/x?sources=mcp:dataset:(a,b,c.d),memory", "sources", []string{"mcp:dataset:(a,b,c.d)", "memory"}},
		{"blanks dropped", "/x?sources=,%20,catalog", "sources", []string{"catalog"}},
		{"all blank collapses to nil", "/x?sources=,%20,", "sources", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := httptest.NewRequestWithContext(t.Context(), "GET", tt.url, http.NoBody)
			got := Values(r, tt.key)
			if len(got) != len(tt.want) {
				t.Fatalf("Values = %v, want %v", got, tt.want)
			}
			for i := range got {
				if got[i] != tt.want[i] {
					t.Errorf("Values[%d] = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}
