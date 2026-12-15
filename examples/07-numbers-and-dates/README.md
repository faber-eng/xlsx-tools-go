# 07: Numbers and dates

This example exports the transactions with number, date and true/false cells. Excel can calculate with these cells.

```sh
go run ./examples/07-numbers-and-dates
```

Output: `examples/output/07-numbers-and-dates.xlsx`

## What it shows

- **The type is in the header.** `<th data-type="number" data-format="#,##0.00">` sets the type and the format of the column. The body rows do not need attributes.
- **Excel formats.** The amount shows as `Rp 715,358.99`, and the date shows as `02 Nov 2026`. The cell value stays the number and the date.
- **True/false values.** The `Posted` column gets `yes` or `no`, and Excel shows `TRUE` or `FALSE`.
- **A total row.** The example adds each amount to the total while it writes the row. Excel `SUM` on the amount column gives the same total.

## Write `"` in a format

Number formats can contain text in quotes, for example `"Rp" #,##0.00`. In an HTML attribute, write `"` as `&quot;`:

```html
<th data-type="number" data-format="&quot;Rp&quot; #,##0.00">Amount</th>
```

## Typed values without HTML

You can also give typed values to the writer. Use `WriteRows` with `xlsx.Number`, `xlsx.Date` and `xlsx.Bool`. Set the cell type with `xlsx.TypeNumber`, `xlsx.TypeDate` or `xlsx.TypeBoolean`.

## Values that do not match

A value that does not match the column type stays text. For example, `n/a` in a number column stays `n/a`. The export does not fail.

Previous: [06-multiple-sheets](../06-multiple-sheets/README.md). Next: [08-images](../08-images/README.md). Back to [all examples](../README.md)
