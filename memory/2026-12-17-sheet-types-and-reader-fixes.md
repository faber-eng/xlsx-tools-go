# Sheet types and reader fixes

**Date:** 2026-12-17 · **Version:** 0.14.0 · **Source:** npm 0.24.0

**Context:** A review of the readers against real files found sheets and files that the reader refused without a good reason. Each fix follows the behavior of npm 0.24.0, POI or calamine.

**Decision:**
- `SheetInfo.Type` is `SheetWorksheet`, `SheetChartsheet` or `SheetOther`. The type comes from the relationship type of the sheet in `.xlsx` and from the sheet record in `.xls`. A text format sheet is a worksheet.
- Without a `Sheet` option, the reader reads the first worksheet. A workbook that starts with a chart sheet opens. The `UNSUPPORTED` message names a chart sheet only for a chart sheet. The conversion summary names the sheet that the reader read. `xlsx-tools sheets` prints the type in a fourth column.
- The MiniFAT sector count of the header is an upper bound. The reader follows the chain, capped at the sector count of the file (ExcelLibrary writes a larger count).
- A shared strings part that is not in the zip is optional, as the styles part is. A cell that uses a shared string gives `BAD_VALUE`.
- A bare `xl/workbook.xml` gives `UNSUPPORTED` with the name of the part. The sniff took it for SpreadsheetML before.
- `isJSSpace` lists the JavaScript white space set. `unicode.IsSpace` counts U+0085, and JavaScript does not. The CSS, class and DOCTYPE splits use it too.
- The style registry refuses a `VerticalAlign` that is not top, center or bottom. The value `middle` wrote invalid XML.

**Tests:** `reader_safety_test.go`, `xls_safety_test.go`, `jsparse_test.go` and `text_reader_test.go` have a test for each fix. The conformance files compare the sheet type with npm 0.24.0.
