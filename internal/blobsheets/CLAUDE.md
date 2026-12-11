# internal/blobsheets/

**`internal/blobsheets/`**: An Excel workbook's sheets for a content route's `?sheets=` request (#2952): the sheet list and one page of one sheet as JSON, read after the route's own access check through the hook pkg/blobserve exposes (installed by internal/httpserver), a few read workbooks cached by version
