# The insert row mark of a template table

A table part can have `insertRow="1"`. It is the mark of a table without data. A fill keeps the mark, also when it writes rows.

- Known limit, no change before 1.0.0. A template table has markers in its data row, so it has data, and the table of the Excel fixture does not have the mark.
- Nobody tested a filled file with the mark in Excel.
- After 1.0.0: remove the mark when the table gets rows.
