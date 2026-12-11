package scriptrun

import (
	"reflect"
	"testing"
)

// TestValidate_ConnectionViaNamesWhatReachesEach: each connection carries
// the member or tool that reaches it, so a reader tells a Trino
// "warehouse" from an S3 "warehouse" (#2999).
func TestValidate_ConnectionViaNamesWhatReachesEach(t *testing.T) {
	src := `
def main():
    platform.query("SELECT 1", connection="warehouse")
    platform.call("s3_list", {"connection": "bucket"})
    platform.call("trino_query", {"connection": "warehouse", "sql": "SELECT 2"})
    platform.transaction("appdb", lambda tx: None)
    t = "x" + "y"
    platform.call(t, {"connection": "computed"})
`
	got := Validate(src).ConnectionVia
	want := map[string][]string{
		"warehouse": {CapabilityQuery, "trino_query"},
		"bucket":    {"s3_list"},
		"appdb":     {"platform.transaction"},
		"computed":  {""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ConnectionVia = %v, want %v", got, want)
	}
}
