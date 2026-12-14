package gates

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// TestGatesRemoveTheirDatabaseVolumes: a database image declares its data
// directory a volume, so a container removed without -v leaves the data
// behind. Each verify left five, until the disk was full.
func TestGatesRemoveTheirDatabaseVolumes(t *testing.T) {
	raw, err := os.ReadFile("../../Makefile")
	if err != nil {
		t.Fatal(err)
	}
	removal := regexp.MustCompile(`docker rm\s+(\S+)`)
	found := 0
	for i, line := range strings.Split(string(raw), "\n") {
		for _, m := range removal.FindAllStringSubmatch(line, -1) {
			found++
			if !strings.HasPrefix(m[1], "-") || !strings.Contains(m[1], "v") {
				t.Errorf("Makefile:%d removes a container and leaves its volumes: %s", i+1, strings.TrimSpace(line))
			}
		}
	}
	if found == 0 {
		t.Fatal("the Makefile removes no container; this test reads nothing")
	}
}
