# The .ods reader

Date: 2026-12-25. Version 0.21.0. It gives the same rows, limits and error codes as npm 0.31.0.

- **The value attributes win over the shown text.** The type is in each cell, so the reader needs no styles. When the attributes give the value, the reader skips the content of the cell and does not check it.
- **Results of formulas only.** OpenFormula has another syntax than Excel. A wrong translation is worse than no formula.
- **A repeat is a number, not a copy.** The handler keeps a repeated row one time and makes the copies one at a time. No two rows share a slice.
- **All sheets are in one part.** Deflate has no seek, so a late sheet costs the inflate of the sheets before it. The limit for this work is the larger of 64 MiB and 2 times the size of the part. Past it, the reader writes the part one time to a temporary file with the mode `0600`. `Close` stops the write and removes the file.
- **Namespaces decide, not prefixes.** `office:value-type` and `calcext:value-type` can be in the same cell.
- **Plain spaces stay.** The standard makes one space from a run of spaces. LibreOffice writes and reads such a run as it is in a cell with more than one paragraph. Only a run with a tab or a line break follows the standard.
- **Two old dates differ from LibreOffice on purpose.** LibreOffice gives 1899-12-31 the serial number 1, and we give 0 with `SerialDates`. LibreOffice gives 1850-01-01 the number -18260, and we give the text. Excel has no dates before 1900.
- **A duration gives a date, as in `.xlsx`.** This is a poor type for 36 hours. The review before 1.0.0 decides about it.
- **Changed on 2026-12-28 (version 0.28.0): a duration gives the number of days.** The type of a cell is still in the cell, but only its style tells a duration from a time of day. So the reader now reads the cell styles of `content.xml` and `styles.xml` for time cells. A file past the style limits fails only at a read with dates. The section of a format can come before or after the format.

Differences from npm: there is no row queue, so the rows before an error come out first. The error that comes first in the document wins. The default text budget counts bytes. The limit for the inflated bytes counts each read and not each block. A full read gives the same total. After `Close`, a loop over a small sheet that is completely in memory can end without `CodeClosed`.

`ods_conformance_test.go` compares the files in `testdata/read/ods` with the results of npm. To make them again, run `XLSX_TOOLS_WRITE_ODS_FIXTURES=1 go test -run TestWriteODSConformanceFiles .`, and then `node ods.mjs` in `conformance`.

Run `FuzzODSRows` with `-fuzzminimizetime 1x`. With the default, Go spends the time on the minimize step.

Not tested: a full disk and a read-only temporary folder.
