package siteportalwire

import (
	"testing"

	"github.com/txn2/mcp-data-platform/pkg/platform"
)

// A deployment with no platform, or no sites, binds nothing and does not
// fail (#3093).
func TestBindExports_NothingToBind(_ *testing.T) {
	BindExports(nil, nil)
	BindExports(&platform.Platform{}, nil)
}
