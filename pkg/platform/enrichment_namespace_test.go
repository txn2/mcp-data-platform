package platform

import "testing"

// The enrichment's table namespace resolves a connection through the live
// Trino toolkits (#3018): a platform with none resolves nothing, and a bare
// table name is then left as written.
func TestEnrichmentTableNamespaceWithoutTrino(t *testing.T) {
	p, err := New(WithConfig(&Config{Server: ServerConfig{Name: testServerName}}))
	if err != nil {
		t.Fatalf(testNewErrFmt, err)
	}
	ns := p.buildEnrichmentConfig().TableNamespace
	if ns == nil {
		t.Fatal("no table namespace resolver wired")
	}
	if catalog, schema, ok := ns("warehouse"); ok || catalog != "" || schema != "" {
		t.Errorf("namespace = %q %q %v; want nothing resolved", catalog, schema, ok)
	}
}
