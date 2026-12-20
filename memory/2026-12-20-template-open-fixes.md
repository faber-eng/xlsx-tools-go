# Template open path: review fixes of PR #22

**Date:** 2026-12-20 · **Version:** unreleased

**Context:** The review of unit U2 (the template open path) found bugs in the template code and two bugs in the released reader. This note lists the decisions.

**Decision:**
- A table has a `headerRowCount` or a `totalsRowCount` that is not a whole number, is below 0 or is above 1,048,576. The library gives `NO_AREA` with the text "has no data row". The check runs before the sum, so the area row cannot wrap around on 32-bit systems. npm gives the same error for a count above the sheet. npm opens a negative or a text count with a wrong row. The Go code refuses them.
- `openLimits.sourceReadLimit` gives the limit of the stream copy. It is the source limit plus 1, and it stays at the largest number when the limit is already the largest number. `OpenWorkbookStream` and `OpenTemplateStream` use it.
- The reader counts relationship attributes, sheet names (also in SpreadsheetML) and XML tokens in UTF-16 units with `unitsExceed`. A fast path skips the count when the byte length is not above the limit.
- These checks still count bytes, and the messages say "bytes": a shared string, a cell text in .xlsx, SpreadsheetML and HTML (`maxXMLTokenBytes`). npm says "characters" and counts units. Both libraries must change these checks later. This change does not include them.
- `CellArea("Data", "")` gives npm's text: `The area cell "" is not a cell reference such as A5.` `TemplateAreaRef` has a `byCell` flag, so `CellArea("", "")` is not the same as no area.
- Messages that name the npm API name the Go API: `TemplateWriterOptions.Values`, `TemplateOptions{Area: xlsx.TableArea("Sales")}`, `xlsx.CellArea("Data", "A5")` and `TemplateOptions.AllowActiveContent`. The table `goAPIWordingRules` in `template_conformance_test.go` maps each npm text to one Go text. `TestTemplateOpenConformance` uses it too.
- `Template.Close` returns the error of the removal of the temporary file (joined with the close error). A missing file is not an error.
- `findTable` keeps the first 20 names and the count of all names, so the message says "and N more" and the memory stays small.
- `WithMaxCells`, `WithMaxTextBytes` and `WithMaxTextChars` do nothing for the template path. The npm `openTemplate` has no such options and ignores them. The Go code follows npm.
- Template conformance has three new cases (`cjk-sheet-name`, `cjk-hyperlink-target`, `error-active-content-cid-cjk`). The generator makes them with the pinned npm 0.28.1.

**Tests:** `template_security_test.go` has one test for each security check, and each test fails when you remove its check. `template_scanlimits_test.go` has one test for each scan limit that had no test.

**Planned (both libraries):** One expansion budget for each open. Today each scan has its own budget for expanded text. One shared budget gives one clear limit for the whole open.

- Cost of the UTF-16 rule for the token limit: a token is now refused at 1,048,576 UTF-16 units, not bytes. A token of 1,000,000 CJK characters holds about 3 MB of buffer before the check refuses it. Before, the limit refused it at 1 MiB. The check is linear: 20 tokens of 1,000,000 CJK characters scan in 43 ms.
