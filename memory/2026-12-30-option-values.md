# Values of options in the XML

A style object put `TextAlign`, `BorderStyle` and `FontSize` into `styles.xml` without a check and without an escape. A wrong value gave a damaged file.

- `checkStyle` in `styles.go` checks each new style one time, before the style gets its number. No cost for each cell.
- It takes all values of the schema, also those that the types do not name. `justify` gave a good file before, so it stays.
- The font size has the rule of `richText`: 1 to 409. 0 is the default size.
- `option_texts_test.go` sends one text with quotes, `<` and `&` to each option, and it reads each part of the file with the strict scanner. A new option that goes into the XML needs a line in this test.
