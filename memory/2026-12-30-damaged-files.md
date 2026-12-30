# Damaged files in the readers

The normal readers do not check the names of end tags. They check the depth one time, at the end of the rows (`</sheetData>` or `</Table>`).

- `markElement` keeps the depth at the start tag. `endMarkedElement` compares it at the end tag. A difference is `CodeBadXML`.
- Without this check, a missing or an extra tag could drop a row, and the reader gave no error.
- One comparison for each sheet costs no time that we can measure. A name check for each tag would.
- Fixtures with a prefix, a self-closing element and nested elements are in `damaged_files_test.go`.
- The reader still stops the XML scan at the end of the rows and reads the rest only for the CRC-32. A fault after the rows gives no error, because all rows are correct.
- A SpreadsheetML cell before the first `Row` starts at column A. Before, its value was lost.
- A number can have each white space of JavaScript around it, also U+FEFF and U+00A0, as in the npm package.
- A zip directory that ends inside a record gives `CodeBadZip`, also when the name of that record is too long.
