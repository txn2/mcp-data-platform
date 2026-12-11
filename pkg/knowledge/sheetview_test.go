package knowledge

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/xuri/excelize/v2"

	"github.com/txn2/mcp-data-platform/pkg/resource"
)

// workbookProvider serves one two-sheet workbook, larger than the inline
// limit on fetched content, and one text file.
func workbookProvider(t *testing.T) *ResourcesProvider {
	t.Helper()
	f := excelize.NewFile()
	_ = f.SetSheetName("Sheet1", "Plan")
	_ = f.SetCellValue("Plan", "A1", "the plan's first cell")
	_, _ = f.NewSheet("Notes")
	_ = f.SetCellValue("Notes", "B7", "a note in the last sheet")
	var buf bytes.Buffer
	require.NoError(t, f.Write(&buf))
	store := seededResources()
	store.resources = append(store.resources, resource.Resource{
		ID: "res_x", Scope: resource.ScopeGlobal, Path: "plans", Filename: "plan.xlsx", DisplayName: "Plan",
		MIMEType:  "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
		SizeBytes: resource.MaxInlineContentBytes + 1, S3Key: "k-x", URI: "mcp://global/plans/plan.xlsx",
	})
	return NewResourcesProvider(store, &fakeResourceBlobs{objects: map[string][]byte{
		"k-x": buf.Bytes(), "k-global": []byte("a,b\n1,2\n"),
	}}, "bucket", nil)
}

func TestResourcesProvider_FetchAWorkbookReadsItsSheets(t *testing.T) {
	p := workbookProvider(t)
	doc, _, err := p.Fetch(context.Background(), "mcp:resource:res_x", Caller{})
	require.NoError(t, err)
	assert.Contains(t, doc.Body, "Workbook: 2 sheets")
	assert.Contains(t, doc.Body, "the plan's first cell")
	assert.Contains(t, doc.Body, "a note in the last sheet")
	assert.Nil(t, doc.Attachment, "a workbook over the inline limit still reads as its values")

	page, _, err := p.Fetch(WithSheetView(context.Background(), "Notes", 7), "mcp:resource:res_x", Caller{})
	require.NoError(t, err)
	assert.Contains(t, page.Body, "| 7 |  | a note in the last sheet |")
	assert.NotContains(t, page.Body, "the plan's first cell")

	_, _, err = p.Fetch(WithSheetView(context.Background(), "Missing", 0), "mcp:resource:res_x", Caller{})
	refused, ok := AsRefused(err)
	require.True(t, ok, "an unknown sheet is a refusal the caller reads: %v", err)
	assert.Contains(t, refused.Msg, `its sheets are "Plan", "Notes"`)

	_, _, err = p.Fetch(WithSheetView(context.Background(), "Plan", 0), "mcp:resource:res_g", Caller{})
	_, ok = AsRefused(err)
	assert.True(t, ok, "a sheet named for a file that is not a workbook is refused")

	assert.Equal(t, context.Background(), WithSheetView(context.Background(), "", 3), "no sheet, no view")
}
