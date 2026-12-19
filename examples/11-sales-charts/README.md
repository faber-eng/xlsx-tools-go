# 11: Sales charts

This example writes monthly sales by region. A summary sheet shows a column chart and a pie chart of the same data.

```sh
go run ./examples/11-sales-charts
```

Output: `examples/output/11-sales-charts.xlsx`

## What it shows

- **Data first, charts after.** `WriteObjects` writes the `Sales` sheet. `AddSheet` then adds the `Summary` sheet at position 0, so it is the first tab.
- **Charts from ranges.** `AddChart` takes the anchor cell and a `Chart`. `Categories` and `Values` name the cells of the `Sales` sheet.
- **Whole columns.** `Categories: "A"` and `Values: "B"` use the data rows of the column. The header cell gives the name of the series.
- **Fixed ranges.** The pie chart uses `B7:D7` for the values and `B1:D1` for the labels. It shows the June sales of the 3 regions.

## Check

The files in `expected/` hold the stdout and the cell values of the output file. They also hold the number of charts.

```sh
go test ./examples/
```

Next: [12-product-catalog-pictures](../12-product-catalog-pictures/README.md)
