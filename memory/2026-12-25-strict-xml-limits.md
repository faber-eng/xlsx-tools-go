# Limits for names and namespaces in strict XML

Date: 2026-12-25. The same rules as npm 0.30.2.

- An element name has 1,024 characters at most. The scanner keeps the names of all open elements (256 levels) to check the end tags.
- The prefixes and addresses of the declarations in scope have 1,048,576 characters together at most. The limit of 1,024 declarations did not limit their text.
- `kept_text_memory_test.go` reads 26 files with one short text in each 64 KiB block. In npm, such a text kept its full block. The Go port makes a copy with `string(bytes)`, so it did not have this problem. The test keeps it so.
- `24:00:00` is the start of the next day (ISO 8601), also in SpreadsheetML. `24:00:01` and `25:00` are not dates and stay text.
