# internal/xlsxread/

**`internal/xlsxread/`**: The Excel workbook reader (#2952): .xlsx/.xlsm parsed under limits checked from the zip directory before a byte is unzipped (file size, parts, part size, ratio, cells), shared strings, dates and comments resolved, hidden sheets marked, and the text rendering fetch and the search index read; fuzzed (FuzzRead)
