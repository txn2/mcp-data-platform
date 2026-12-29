package thumbtypes

import "github.com/txn2/mcp-data-platform/pkg/contenttype"

// Smallest is the tile to store of a document: what was drawn, or a raster
// source as it is when that is smaller, so a tile never takes more than the
// image it previews (#3672).
func Smallest(drawn, source []byte, contentType string) []byte {
	if len(source) == 0 || len(source) >= len(drawn) || contenttype.OfPicture(source) == "" {
		return drawn
	}
	for _, t := range rasterTypes {
		if family(contentType) == t {
			return source
		}
	}
	return drawn
}
