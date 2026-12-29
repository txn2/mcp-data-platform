//go:build integration

package acceptance

import "github.com/txn2/mcp-data-platform/pkg/contenttype"

// isPicture reports whether data is an image a tile can be.
func isPicture(data []byte) bool { return contenttype.OfPicture(data) != "" }
