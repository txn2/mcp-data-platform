package knowledgepage

import "testing"

func TestPortalURLs(t *testing.T) {
	tests := []struct {
		name, got, want string
	}{
		{"project", ProjectPortalURL("https://portal.example.com/", "prj_1"), "https://portal.example.com/portal/projects/prj_1"},
		{"project, no base", ProjectPortalURL("", "prj_1"), ""},
		{"project, no id", ProjectPortalURL("https://portal.example.com", ""), ""},
		{"project page", PagePortalURL("https://portal.example.com", "prj_1", "kp_2"), "https://portal.example.com/portal/projects/prj_1/knowledge/kp_2"},
		{"org page", PagePortalURL("https://portal.example.com", "", "kp_2"), "https://portal.example.com/portal/knowledge/pages/kp_2"},
		{"escaped", PagePortalURL("https://portal.example.com", "a/b", "c d"), "https://portal.example.com/portal/projects/a%2Fb/knowledge/c%20d"},
		{"page, no base", PagePortalURL("", "prj_1", "kp_2"), ""},
		{"page, no id", PagePortalURL("https://portal.example.com", "prj_1", ""), ""},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s: got %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}
