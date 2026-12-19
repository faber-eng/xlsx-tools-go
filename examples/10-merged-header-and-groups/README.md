# 10: Merged header and groups

This example exports order lines. The header has a title row and two levels. Each order is one group of rows.

```sh
go run ./examples/10-merged-header-and-groups
```

Output: `examples/output/10-merged-header-and-groups.xlsx`

## What it shows

- **Header with `colspan` and `rowspan`.** The title row goes across 6 columns. "Line" covers 3 columns. "Order", "Customer" and "Ordered at" cover 2 rows.
- **Groups with `rowspan`.** The first line of an order has the order number, customer and date. These 3 cells use `rowspan` for all lines of the order.
- **Groups across pages.** The program writes 4 lines in each page. An order can start in one page and end in the next page. The program counts the lines of each order first.
- **Typed header cells.** `data-type="number"` and `data-format` on a header cell set the type and the format of the column.

## Check

The files in `expected/` hold the stdout and the cell values of the output file. They also hold the merged ranges.

```sh
go test ./examples/
```

Next: [11-sales-charts](../11-sales-charts/README.md)
