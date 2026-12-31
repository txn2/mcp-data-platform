//go:build integration

package pdfhttp

import (
	"context"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/txn2/mcp-data-platform/internal/headless"
	"github.com/txn2/mcp-data-platform/internal/headless/headlesstest"
)

// mapDoc makes one map with a runtime of the members the renderer's map
// tracker reads (internal/headless/pagemaps/maptracker.js). The map draws once the page
// has answered its tile.
const mapDoc = `<!DOCTYPE html><html><head><script>
function Map(o){this.on={};var m=this;fetch(o.tile).then(function(){m.tile=true;m.triggerRepaint();});}
Map.prototype={
  once:function(e,fn){(this.on[e]=this.on[e]||[]).push(fn);},
  triggerRepaint:function(){var m=this;requestAnimationFrame(function(){if(m.tile){(m.on.idle||[]).splice(0).forEach(function(fn){fn();});}});}
};
window.maplibregl={Map:Map};
</script></head><body><div id="map">Map</div><script>new maplibregl.Map({tile:"/tile"});</script></body></html>`

// TestPrintStep_AMapIsPrintedOnceDrawn_RealDB holds #2087 with the tracker the
// renderer brings (#3729): a document with a map is printed once the map is
// drawn, on one page the size of its screen layout, and well before the print
// step's own bound.
func TestPrintStep_AMapIsPrintedOnceDrawn_RealDB(t *testing.T) {
	var arrived atomic.Int64
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	pdf, err := headless.New(headlesstest.Start(t), nil).PrintPDF(ctx, headless.Page{
		Document: WithPrintStep([]byte(mapDoc)), Ready: Ready, Width: pageWidth, Height: pageHeight, Scale: 1,
		Files: func(path string, _ http.Header) (headless.File, bool) {
			if path != "/tile" {
				return headless.File{}, false
			}
			time.Sleep(time.Second)
			arrived.Store(time.Now().UnixNano())
			return headless.File{Body: []byte("tile"), ContentType: "text/plain"}, true
		},
	})
	require.NoError(t, err)
	require.NotZero(t, arrived.Load(), "the PDF was printed before the map's tile arrived")
	assert.Less(t, time.Since(time.Unix(0, arrived.Load())), 15*time.Second, "the PDF waited for the step's bound, not for the map")
	assert.Contains(t, string(pdf), fmt.Sprintf("MediaBox [0 0 %d ", pageWidth*3/4), "one page as wide as the screen layout, in points")
}
