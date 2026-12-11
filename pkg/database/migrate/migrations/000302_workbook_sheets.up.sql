-- #2952: an Excel workbook is read by sheet. A workbook indexed before this
-- holds the text of its XML parts in archive order, where most cells are
-- indexes into a part the reader seldom reached; clearing the content stamp
-- makes the index read every stored workbook again.
UPDATE resources SET content_indexed_at = NULL
 WHERE content_indexed_at IS NOT NULL
   AND (lower(mime_type) IN ('application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
                             'application/vnd.ms-excel.sheet.macroenabled.12')
        OR lower(filename) LIKE '%.xlsx' OR lower(filename) LIKE '%.xlsm');
